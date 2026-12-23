package alerts

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"ezpanel/internal/localize"

	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"ezpanel/internal/store"
)

const (
	clawbotDefaultAPIBase = "https://ilinkai.weixin.qq.com"
	clawbotClientVersion  = "1"
)

func (m *Module) newDeliveryHTTPClient(verifyTLS bool, timeout time.Duration) (*http.Client, func()) {
	if timeout <= 0 {
		timeout = deliveryTimeout
	}
	transport := &http.Transport{
		DialContext:       m.dialDelivery,
		DisableKeepAlives: true,
		TLSClientConfig:   &tls.Config{InsecureSkipVerify: !verifyTLS},
	}
	client := &http.Client{
		Transport: transport,
		Timeout:   timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return client, transport.CloseIdleConnections
}

func wrapDeliveryNetErr(channelCode string, err error) error {
	switch {
	case errors.Is(err, errDeliveryPanel):
		return errDeliveryPanel
	case errors.Is(err, errDeliveryMetadata):
		return errDeliveryMetadata
	default:
		return localize.Error("alert.delivery_connection_failed", localize.New(channelCode))
	}
}

func truncateUTF8Bytes(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	if maxBytes <= 3 {
		return ""
	}
	limit := maxBytes - 3
	for limit > 0 && !utf8.RuneStart(s[limit]) {
		limit--
	}
	return s[:limit] + "..."
}

func prependTitleIfNeeded(title, message string) string {
	title = strings.TrimSpace(title)
	message = strings.TrimSpace(message)
	if title == "" {
		return message
	}
	if message == "" {
		return title
	}
	if strings.HasPrefix(message, title) || strings.HasPrefix(message, "【"+title+"】") || strings.HasPrefix(message, "## "+title) || strings.HasPrefix(message, "### "+title) {
		return message
	}
	return title + "\n\n" + message
}

// ---------- 企业微信机器人 ----------

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func (m *Module) sendWeCom(ctx context.Context, s channelSettings, title, message string) error {
	mode := resolvedMentionMode(s)
	msgType := s.MsgType
	if msgType == "" {
		msgType = "markdown"
	}
	var mentionedUsers, mentionedMobiles []string
	if mode == "users" {
		for _, target := range s.MentionTargets {
			t := strings.TrimSpace(target)
			if t == "" {
				continue
			}
			if isAllDigits(t) && len(t) >= 7 {
				mentionedMobiles = append(mentionedMobiles, t)
			} else {
				mentionedUsers = append(mentionedUsers, t)
			}
		}
	}

	// 企业微信 markdown 不支持 @all 和手机号 @，需要时自动使用 text 发送以确保提醒生效。
	useText := msgType == "text" || mode == "all" || len(mentionedMobiles) > 0
	var bodyObj map[string]any
	if useText {
		textBody := map[string]any{
			"content": truncateUTF8Bytes(prependTitleIfNeeded(title, message), 2048),
		}
		if mode == "all" {
			textBody["mentioned_list"] = []string{"@all"}
		} else if mode == "users" {
			if len(mentionedUsers) > 0 {
				textBody["mentioned_list"] = mentionedUsers
			}
			if len(mentionedMobiles) > 0 {
				textBody["mentioned_mobile_list"] = mentionedMobiles
			}
		}
		bodyObj = map[string]any{
			"msgtype": "text",
			"text":    textBody,
		}
	} else {
		md := strings.TrimSpace(message)
		if t := strings.TrimSpace(title); t != "" && !strings.HasPrefix(md, t) && !strings.HasPrefix(md, "## ") && !strings.HasPrefix(md, "【") {
			md = "## " + t + "\n" + md
		}
		if mode == "users" && len(mentionedUsers) > 0 {
			var tags []string
			for _, u := range mentionedUsers {
				tags = append(tags, "<@"+u+">")
			}
			md += "\n" + strings.Join(tags, " ")
		}
		bodyObj = map[string]any{
			"msgtype": "markdown",
			"markdown": map[string]any{
				"content": truncateUTF8Bytes(md, 4096),
			},
		}
	}
	payload, err := json.Marshal(bodyObj)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.URL, strings.NewReader(string(payload)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")

	client, cleanup := m.newDeliveryHTTPClient(s.VerifyTLS, deliveryTimeout)
	defer cleanup()
	res, err := client.Do(req)
	if err != nil {
		return wrapDeliveryNetErr("alert.channel.wecom", err)
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return localize.Error("alert.webhook_http", localize.New("alert.channel.wecom"), res.StatusCode)
	}
	var resp struct {
		ErrCode *int   `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
	}
	if err := readBotResponse(res.Body, &resp, "alert.channel.wecom"); err != nil {
		return err
	}
	if resp.ErrCode == nil {
		return localize.Error("alert.provider_response_invalid", localize.New("alert.channel.wecom"))
	}
	if *resp.ErrCode != 0 {
		return localize.Error("alert.provider_error", localize.New("alert.channel.wecom"), *resp.ErrCode, resp.ErrMsg)
	}
	return nil
}

// ---------- 钉钉机器人 ----------

func signDingTalk(secret string, tsMilli int64) (timestamp, sign string) {
	timestamp = strconv.FormatInt(tsMilli, 10)
	stringToSign := timestamp + "\n" + secret
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(stringToSign))
	sign = base64.StdEncoding.EncodeToString(mac.Sum(nil))
	return timestamp, sign
}

func (m *Module) sendDingTalk(ctx context.Context, s channelSettings, title, message string) error {
	u, err := url.Parse(s.URL)
	if err != nil {
		return localize.Error("alert.dingtalk_url_invalid")
	}
	if secret := strings.TrimSpace(s.SignSecret); secret != "" {
		ts, sign := signDingTalk(secret, time.Now().UnixMilli())
		q := u.Query()
		q.Set("timestamp", ts)
		q.Set("sign", sign)
		u.RawQuery = q.Encode()
	}

	mode := resolvedMentionMode(s)
	displayTitle := strings.TrimSpace(title)
	if displayTitle == "" {
		displayTitle = "EzPanel 告警通知"
	}
	body := strings.ReplaceAll(strings.TrimSpace(message), "\r\n", "\n")
	// 钉钉 Markdown 需行尾双空格才能正确换行。
	body = strings.ReplaceAll(body, "\n", "  \n")
	if !strings.HasPrefix(body, "### ") {
		body = "### " + displayTitle + "\n\n" + body
	}
	atObj := map[string]any{
		"isAtAll": mode == "all",
	}
	if mode == "all" {
		body += "\n\n@所有人"
	} else if mode == "users" && len(s.MentionTargets) > 0 {
		var mobiles, userIDs, inlineTags []string
		for _, target := range s.MentionTargets {
			t := strings.TrimSpace(target)
			if t == "" {
				continue
			}
			if isAllDigits(t) && len(t) >= 7 {
				mobiles = append(mobiles, t)
			} else {
				userIDs = append(userIDs, t)
			}
			inlineTags = append(inlineTags, "@"+t)
		}
		if len(mobiles) > 0 {
			atObj["atMobiles"] = mobiles
		}
		if len(userIDs) > 0 {
			atObj["atUserIds"] = userIDs
		}
		if len(inlineTags) > 0 {
			// 钉钉 Markdown 需在正文同时包含 @手机号/@用户ID 才会触发高亮提醒。
			body += "\n\n" + strings.Join(inlineTags, " ")
		}
	}

	payload, err := json.Marshal(map[string]any{
		"msgtype": "markdown",
		"markdown": map[string]any{
			"title": displayTitle,
			"text":  truncateUTF8Bytes(body, 18000),
		},
		"at": atObj,
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), strings.NewReader(string(payload)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")

	client, cleanup := m.newDeliveryHTTPClient(s.VerifyTLS, deliveryTimeout)
	defer cleanup()
	res, err := client.Do(req)
	if err != nil {
		return wrapDeliveryNetErr("alert.channel.dingtalk", err)
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return localize.Error("alert.webhook_http", localize.New("alert.channel.dingtalk"), res.StatusCode)
	}
	var resp struct {
		ErrCode *int   `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
	}
	if err := readBotResponse(res.Body, &resp, "alert.channel.dingtalk"); err != nil {
		return err
	}
	if resp.ErrCode == nil {
		return localize.Error("alert.provider_response_invalid", localize.New("alert.channel.dingtalk"))
	}
	if *resp.ErrCode != 0 {
		return localize.Error("alert.provider_error", localize.New("alert.channel.dingtalk"), *resp.ErrCode, resp.ErrMsg)
	}
	return nil
}

// ---------- 飞书机器人 ----------

func signFeishu(secret string, tsSec int64) (timestamp, sign string) {
	timestamp = strconv.FormatInt(tsSec, 10)
	stringToSign := timestamp + "\n" + secret
	mac := hmac.New(sha256.New, []byte(stringToSign))
	sign = base64.StdEncoding.EncodeToString(mac.Sum(nil))
	return timestamp, sign
}

func (m *Module) sendFeishu(ctx context.Context, s channelSettings, title, message string) error {
	displayTitle := strings.TrimSpace(title)
	if displayTitle == "" {
		displayTitle = "EzPanel 告警通知"
	}
	headerColor := "red"
	if strings.Contains(displayTitle, "恢复") || strings.Contains(displayTitle, "测试") || strings.Contains(strings.ToLower(displayTitle), "recover") {
		headerColor = "green"
	}
	mode := resolvedMentionMode(s)
	mdContent := strings.TrimSpace(message)
	if mode == "all" {
		mdContent += "\n\n<at id=all></at>"
	} else if mode == "users" && len(s.MentionTargets) > 0 {
		var tags []string
		for _, target := range s.MentionTargets {
			t := strings.TrimSpace(target)
			if t == "" {
				continue
			}
			tags = append(tags, "<at id="+t+"></at>")
		}
		if len(tags) > 0 {
			mdContent += "\n\n" + strings.Join(tags, " ")
		}
	}
	bodyObj := map[string]any{
		"msg_type": "interactive",
		"card": map[string]any{
			"config": map[string]any{
				"wide_screen_mode": true,
			},
			"header": map[string]any{
				"template": headerColor,
				"title": map[string]any{
					"tag":     "plain_text",
					"content": displayTitle,
				},
			},
			"elements": []map[string]any{
				{
					"tag":     "markdown",
					"content": truncateUTF8Bytes(mdContent, 28000),
				},
			},
		},
	}
	if secret := strings.TrimSpace(s.SignSecret); secret != "" {
		ts, sign := signFeishu(secret, time.Now().Unix())
		bodyObj["timestamp"] = ts
		bodyObj["sign"] = sign
	}

	payload, err := json.Marshal(bodyObj)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.URL, strings.NewReader(string(payload)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")

	client, cleanup := m.newDeliveryHTTPClient(s.VerifyTLS, deliveryTimeout)
	defer cleanup()
	res, err := client.Do(req)
	if err != nil {
		return wrapDeliveryNetErr("alert.channel.feishu", err)
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return localize.Error("alert.webhook_http", localize.New("alert.channel.feishu"), res.StatusCode)
	}
	var resp struct {
		Code          *int   `json:"code"`
		Msg           string `json:"msg"`
		StatusCode    *int   `json:"StatusCode"`
		StatusMessage string `json:"StatusMessage"`
	}
	if err := readBotResponse(res.Body, &resp, "alert.channel.feishu"); err != nil {
		return err
	}
	if resp.Code == nil && resp.StatusCode == nil {
		return localize.Error("alert.provider_response_invalid", localize.New("alert.channel.feishu"))
	}
	if resp.Code != nil && *resp.Code != 0 {
		return localize.Error("alert.provider_error", localize.New("alert.channel.feishu"), *resp.Code, resp.Msg)
	}
	if resp.StatusCode != nil && *resp.StatusCode != 0 {
		return localize.Error("alert.provider_error", localize.New("alert.channel.feishu"), *resp.StatusCode, resp.StatusMessage)
	}
	return nil
}

// ---------- 微信 ClawBot (iLink 协议) ----------

func clawbotRandomUIN() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	n := binary.BigEndian.Uint32(b[:])
	if n < 100000000 {
		n += 100000000
	}
	return base64.StdEncoding.EncodeToString([]byte(strconv.FormatUint(uint64(n), 10)))
}

func clawbotClientID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return "ezpanel-" + hex.EncodeToString(b[:])
}

func clawbotBaseURL(raw string) string {
	base := strings.TrimRight(strings.TrimSpace(raw), "/")
	if base == "" {
		return clawbotDefaultAPIBase
	}
	return base
}

func setClawbotHeaders(req *http.Request, botToken string) {
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("AuthorizationType", "ilink_bot_token")
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(botToken))
	req.Header.Set("iLink-App-Id", "bot")
	req.Header.Set("iLink-App-ClientVersion", clawbotClientVersion)
	req.Header.Set("X-WECHAT-UIN", clawbotRandomUIN())
}

type clawbotQRCodeResult struct {
	QRCode           string `json:"qrcode"`
	QRCodeImgContent string `json:"qrcodeImgContent"`
}

func (m *Module) fetchClawbotQRCode(ctx context.Context, apiBase string, verifyTLS bool) (clawbotQRCodeResult, error) {
	endpoint := clawbotBaseURL(apiBase) + "/ilink/bot/get_bot_qrcode?bot_type=3"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return clawbotQRCodeResult{}, err
	}
	req.Header.Set("iLink-App-Id", "bot")
	req.Header.Set("iLink-App-ClientVersion", clawbotClientVersion)

	client, cleanup := m.newDeliveryHTTPClient(verifyTLS, deliveryTimeout)
	defer cleanup()
	res, err := client.Do(req)
	if err != nil {
		return clawbotQRCodeResult{}, wrapDeliveryNetErr("alert.channel.weixin", err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return clawbotQRCodeResult{}, localize.Error("alert.weixin_qr_http", res.StatusCode)
	}
	var resp struct {
		QRCode           string `json:"qrcode"`
		QRCodeImgContent string `json:"qrcode_img_content"`
		Ret              int    `json:"ret"`
		ErrMsg           string `json:"errmsg"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return clawbotQRCodeResult{}, localize.Error("alert.weixin_qr_parse")
	}
	if resp.Ret != 0 {
		return clawbotQRCodeResult{}, localize.Error("alert.provider_error", localize.New("alert.channel.weixin"), resp.Ret, resp.ErrMsg)
	}
	if resp.QRCode == "" || resp.QRCodeImgContent == "" {
		return clawbotQRCodeResult{}, localize.Error("alert.weixin_qr_empty")
	}
	return clawbotQRCodeResult{
		QRCode:           resp.QRCode,
		QRCodeImgContent: resp.QRCodeImgContent,
	}, nil
}

type clawbotQRStatusResult struct {
	Status      string `json:"status"`
	BotToken    string `json:"botToken,omitempty"`
	IlinkBotID  string `json:"ilinkBotId,omitempty"`
	IlinkUserID string `json:"ilinkUserId,omitempty"`
	BaseURL     string `json:"baseUrl,omitempty"`
}

func (m *Module) pollClawbotQRCodeStatus(ctx context.Context, apiBase, qrcode string, verifyTLS bool) (clawbotQRStatusResult, error) {
	endpoint := clawbotBaseURL(apiBase) + "/ilink/bot/get_qrcode_status?qrcode=" + url.QueryEscape(strings.TrimSpace(qrcode))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return clawbotQRStatusResult{}, err
	}
	req.Header.Set("iLink-App-Id", "bot")
	req.Header.Set("iLink-App-ClientVersion", clawbotClientVersion)

	client, cleanup := m.newDeliveryHTTPClient(verifyTLS, 10*time.Second)
	defer cleanup()
	res, err := client.Do(req)
	if err != nil {
		// 长轮询超时属于正常等待扫码状态。
		if errors.Is(err, context.DeadlineExceeded) || strings.Contains(strings.ToLower(err.Error()), "timeout") {
			return clawbotQRStatusResult{Status: "wait"}, nil
		}
		return clawbotQRStatusResult{}, wrapDeliveryNetErr("alert.channel.weixin", err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return clawbotQRStatusResult{}, localize.Error("alert.weixin_qr_status_http", res.StatusCode)
	}
	var resp struct {
		Status      string `json:"status"`
		BotToken    string `json:"bot_token"`
		IlinkBotID  string `json:"ilink_bot_id"`
		IlinkUserID string `json:"ilink_user_id"`
		BaseURL     string `json:"baseurl"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return clawbotQRStatusResult{}, localize.Error("alert.weixin_qr_status_parse")
	}
	if resp.Status == "" {
		resp.Status = "wait"
	}
	return clawbotQRStatusResult{
		Status:      resp.Status,
		BotToken:    resp.BotToken,
		IlinkBotID:  resp.IlinkBotID,
		IlinkUserID: resp.IlinkUserID,
		BaseURL:     strings.TrimRight(strings.TrimSpace(resp.BaseURL), "/"),
	}, nil
}

type clawbotSessionResult struct {
	UserID       string `json:"userId,omitempty"`
	ContextToken string `json:"contextToken,omitempty"`
	SyncCursor   string `json:"syncCursor,omitempty"`
}

func (m *Module) fetchClawbotSession(ctx context.Context, apiBase, botToken, syncCursor, targetUserID string, verifyTLS bool, timeout time.Duration) (clawbotSessionResult, error) {
	endpoint := clawbotBaseURL(apiBase) + "/ilink/bot/getupdates"
	payload, err := json.Marshal(map[string]any{
		"get_updates_buf": syncCursor,
		"base_info": map[string]any{
			"channel_version": "1.0.0",
		},
	})
	if err != nil {
		return clawbotSessionResult{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(string(payload)))
	if err != nil {
		return clawbotSessionResult{}, err
	}
	setClawbotHeaders(req, botToken)

	client, cleanup := m.newDeliveryHTTPClient(verifyTLS, timeout)
	defer cleanup()
	res, err := client.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || strings.Contains(strings.ToLower(err.Error()), "timeout") {
			return clawbotSessionResult{SyncCursor: syncCursor}, nil
		}
		return clawbotSessionResult{}, wrapDeliveryNetErr("alert.channel.weixin", err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 2<<20))
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return clawbotSessionResult{}, localize.Error("alert.weixin_sync_http", res.StatusCode)
	}
	var resp struct {
		Ret           int    `json:"ret"`
		ErrCode       *int   `json:"errcode"`
		ErrMsg        string `json:"errmsg"`
		GetUpdatesBuf string `json:"get_updates_buf"`
		Msgs          []struct {
			FromUserID   string `json:"from_user_id"`
			ContextToken string `json:"context_token"`
		} `json:"msgs"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return clawbotSessionResult{}, localize.Error("alert.weixin_sync_parse")
	}
	if resp.Ret == -14 || (resp.ErrCode != nil && *resp.ErrCode == -14) {
		return clawbotSessionResult{}, localize.Error("alert.weixin_expired")
	}
	if resp.Ret != 0 || (resp.ErrCode != nil && *resp.ErrCode != 0) {
		code := resp.Ret
		if resp.ErrCode != nil && *resp.ErrCode != 0 {
			code = *resp.ErrCode
		}
		return clawbotSessionResult{}, localize.Error("alert.provider_error", localize.New("alert.channel.weixin"), code, resp.ErrMsg)
	}

	out := clawbotSessionResult{SyncCursor: syncCursor}
	if resp.GetUpdatesBuf != "" {
		out.SyncCursor = resp.GetUpdatesBuf
	}
	target := strings.TrimSpace(targetUserID)
	for i := len(resp.Msgs) - 1; i >= 0; i-- {
		msg := resp.Msgs[i]
		if strings.TrimSpace(msg.ContextToken) == "" {
			continue
		}
		if target != "" && msg.FromUserID != "" && !strings.EqualFold(msg.FromUserID, target) {
			continue
		}
		out.ContextToken = strings.TrimSpace(msg.ContextToken)
		if msg.FromUserID != "" {
			out.UserID = strings.TrimSpace(msg.FromUserID)
		}
		break
	}
	return out, nil
}

func (m *Module) persistClawbotSettings(ctx context.Context, item channel, s channelSettings) {
	if m == nil || m.db == nil || item.ID == "" {
		return
	}
	payload, err := json.Marshal(s)
	if err != nil {
		return
	}
	enc, err := store.Encrypt(m.cfg.AESKey, string(payload))
	if err != nil {
		return
	}
	_ = m.db.WithContext(ctx).Model(&channel{}).Where("id = ?", item.ID).Update("secret", enc).Error
}

func (m *Module) postClawbotMessage(ctx context.Context, apiBase string, s channelSettings, text string) (int, string, error) {
	msgBody := map[string]any{
		"from_user_id":  "",
		"to_user_id":    strings.TrimSpace(s.ChatID),
		"client_id":     clawbotClientID(),
		"message_type":  2,
		"message_state": 2,
		"item_list": []map[string]any{
			{
				"type": 1,
				"text_item": map[string]any{
					"text": text,
				},
			},
		},
	}
	if ct := strings.TrimSpace(s.ContextToken); ct != "" {
		msgBody["context_token"] = ct
	}

	payload, err := json.Marshal(map[string]any{"msg": msgBody})
	if err != nil {
		return 0, "", err
	}
	endpoint := apiBase + "/ilink/bot/sendmessage"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(string(payload)))
	if err != nil {
		return 0, "", err
	}
	setClawbotHeaders(req, s.BotToken)

	client, cleanup := m.newDeliveryHTTPClient(s.VerifyTLS, deliveryTimeout)
	defer cleanup()
	res, err := client.Do(req)
	if err != nil {
		return 0, "", wrapDeliveryNetErr("alert.channel.weixin", err)
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return 0, "", localize.Error("alert.weixin_send_http", res.StatusCode)
	}
	var resp struct {
		Ret     *int   `json:"ret"`
		ErrCode *int   `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
	}
	if err := readBotResponse(res.Body, &resp, "alert.channel.weixin"); err != nil {
		return 0, "", err
	}
	if resp.ErrCode != nil && *resp.ErrCode != 0 {
		return *resp.ErrCode, resp.ErrMsg, nil
	}
	if resp.Ret != nil {
		return *resp.Ret, resp.ErrMsg, nil
	}
	if resp.ErrCode != nil {
		return *resp.ErrCode, resp.ErrMsg, nil
	}
	return 0, "", localize.Error("alert.provider_response_invalid", localize.New("alert.channel.weixin"))
}

func (m *Module) sendWeixinClawbot(ctx context.Context, item channel, s channelSettings, title, message string) error {
	apiBase := clawbotBaseURL(s.APIBase)
	// 若尚未保存 context_token，尝试快速拉取一次最近入站消息以补全会话上下文。
	if strings.TrimSpace(s.ContextToken) == "" {
		if synced, err := m.fetchClawbotSession(ctx, apiBase, s.BotToken, s.SyncCursor, s.ChatID, s.VerifyTLS, 3*time.Second); err == nil && synced.ContextToken != "" {
			s.ContextToken = synced.ContextToken
			if synced.SyncCursor != "" {
				s.SyncCursor = synced.SyncCursor
			}
			if s.ChatID == "" && synced.UserID != "" {
				s.ChatID = synced.UserID
			}
			m.persistClawbotSettings(ctx, item, s)
		}
	}

	text := truncateUTF8Bytes(prependTitleIfNeeded(title, message), 4096)
	code, errmsg, err := m.postClawbotMessage(ctx, apiBase, s, text)
	if err != nil {
		return err
	}
	// 若旧 context_token 过期导致 ret=-2，自动拉取一次最新会话上下文并重试一次。
	if code == -2 {
		if synced, serr := m.fetchClawbotSession(ctx, apiBase, s.BotToken, s.SyncCursor, s.ChatID, s.VerifyTLS, 3*time.Second); serr == nil && synced.ContextToken != "" && synced.ContextToken != s.ContextToken {
			s.ContextToken = synced.ContextToken
			if synced.SyncCursor != "" {
				s.SyncCursor = synced.SyncCursor
			}
			m.persistClawbotSettings(ctx, item, s)
			code, errmsg, err = m.postClawbotMessage(ctx, apiBase, s, text)
			if err != nil {
				return err
			}
		}
	}
	if code == -14 {
		return localize.Error("alert.weixin_expired")
	}
	if code == -2 {
		return localize.Error("alert.weixin_context_missing", errmsg)
	}
	if code != 0 {
		return localize.Error("alert.provider_error", localize.New("alert.channel.weixin"), code, errmsg)
	}
	return nil
}

func readBotResponse(body io.Reader, out any, channel string) error {
	const limit = 1 << 20
	raw, err := io.ReadAll(io.LimitReader(body, limit+1))
	if err != nil {
		return localize.Wrap("alert.provider_response_invalid", 1, localize.New(channel), err)
	}
	if len(raw) > limit || json.Unmarshal(raw, out) != nil {
		return localize.Error("alert.provider_response_invalid", localize.New(channel))
	}
	return nil
}
