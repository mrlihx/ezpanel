package alerts

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

func TestWeComDelivery(t *testing.T) {
	var lastBody map[string]any
	returnErr := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&lastBody)
		w.Header().Set("Content-Type", "application/json")
		if returnErr {
			_, _ = w.Write([]byte(`{"errcode":93000,"errmsg":"invalid webhook"}`))
			return
		}
		_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
	}))
	defer srv.Close()

	m := &Module{}
	s, err := (channelDTO{URL: srv.URL}).settings("wecom", channelSettings{})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.sendWeCom(t.Context(), s, "磁盘告警", "使用率 92%"); err != nil {
		t.Fatalf("sendWeCom markdown failed: %v", err)
	}
	if lastBody["msgtype"] != "markdown" {
		t.Fatalf("expected markdown msgtype, got %v", lastBody["msgtype"])
	}

	sAll, err := (channelDTO{URL: srv.URL, MentionAll: true}).settings("wecom", channelSettings{})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.sendWeCom(t.Context(), sAll, "磁盘告警", "使用率 92%"); err != nil {
		t.Fatalf("sendWeCom mentionAll failed: %v", err)
	}
	if lastBody["msgtype"] != "text" {
		t.Fatalf("expected text msgtype when MentionAll=true, got %v", lastBody["msgtype"])
	}

	returnErr = true
	if err := m.sendWeCom(t.Context(), s, "磁盘告警", "使用率 92%"); err == nil || !strings.Contains(err.Error(), "93000") {
		t.Fatalf("expected errcode 93000 error, got %v", err)
	}
}

func TestDingTalkDeliveryAndSigning(t *testing.T) {
	const secret = "SECtestsecret123456"
	var gotTS, gotSign string
	var gotBody map[string]any
	returnErr := false

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotTS = r.URL.Query().Get("timestamp")
		gotSign = r.URL.Query().Get("sign")
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		if returnErr {
			_, _ = w.Write([]byte(`{"errcode":310000,"errmsg":"sign not match"}`))
			return
		}
		_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
	}))
	defer srv.Close()

	m := &Module{}
	s, err := (channelDTO{URL: srv.URL + "?access_token=abc", SignSecret: secret, MentionAll: true}).settings("dingtalk", channelSettings{})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.sendDingTalk(t.Context(), s, "CPU 告警", "负载过高\n请检查"); err != nil {
		t.Fatalf("sendDingTalk failed: %v", err)
	}
	tsInt, err := strconv.ParseInt(gotTS, 10, 64)
	if err != nil || tsInt <= 0 {
		t.Fatalf("invalid timestamp: %q", gotTS)
	}
	_, wantSign := signDingTalk(secret, tsInt)
	if gotSign != wantSign {
		t.Fatalf("sign mismatch: got %q want %q", gotSign, wantSign)
	}
	if gotBody["msgtype"] != "markdown" {
		t.Fatalf("expected markdown msgtype, got %v", gotBody["msgtype"])
	}
	atObj, _ := gotBody["at"].(map[string]any)
	if atObj["isAtAll"] != true {
		t.Fatalf("expected isAtAll=true, got %v", atObj)
	}

	returnErr = true
	if err := m.sendDingTalk(t.Context(), s, "CPU 告警", "负载过高"); err == nil || !strings.Contains(err.Error(), "310000") {
		t.Fatalf("expected errcode 310000 error, got %v", err)
	}
}

func TestFeishuDeliveryAndSigning(t *testing.T) {
	const secret = "feishu-secret-key"
	var gotBody map[string]any
	returnErr := false

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		if returnErr {
			_, _ = w.Write([]byte(`{"code":19021,"msg":"sign match fail"}`))
			return
		}
		_, _ = w.Write([]byte(`{"code":0,"msg":"success"}`))
	}))
	defer srv.Close()

	m := &Module{}
	s, err := (channelDTO{URL: srv.URL, SignSecret: secret}).settings("feishu", channelSettings{})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.sendFeishu(t.Context(), s, "节点离线告警", "节点 HK-1 离线"); err != nil {
		t.Fatalf("sendFeishu alert failed: %v", err)
	}
	tsStr, _ := gotBody["timestamp"].(string)
	signStr, _ := gotBody["sign"].(string)
	tsInt, err := strconv.ParseInt(tsStr, 10, 64)
	if err != nil || tsInt <= 0 {
		t.Fatalf("invalid feishu timestamp: %q", tsStr)
	}
	_, wantSign := signFeishu(secret, tsInt)
	if signStr != wantSign {
		t.Fatalf("feishu sign mismatch: got %q want %q", signStr, wantSign)
	}
	card, _ := gotBody["card"].(map[string]any)
	header, _ := card["header"].(map[string]any)
	if header["template"] != "red" {
		t.Fatalf("expected red card header for alert, got %v", header["template"])
	}

	if err := m.sendFeishu(t.Context(), s, "节点已恢复", "节点 HK-1 恢复在线"); err != nil {
		t.Fatalf("sendFeishu recovery failed: %v", err)
	}
	card, _ = gotBody["card"].(map[string]any)
	header, _ = card["header"].(map[string]any)
	if header["template"] != "green" {
		t.Fatalf("expected green card header for recovery, got %v", header["template"])
	}

	returnErr = true
	if err := m.sendFeishu(t.Context(), s, "节点离线告警", "离线"); err == nil || !strings.Contains(err.Error(), "19021") {
		t.Fatalf("expected code 19021 error, got %v", err)
	}
}

func TestWeixinClawbotFlow(t *testing.T) {
	var sendResp string = `{"ret":0}`
	var gotSendBody map[string]any
	var gotHeaders http.Header

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/ilink/bot/get_bot_qrcode":
			_, _ = w.Write([]byte(`{"qrcode":"qr-123","qrcode_img_content":"https://liteapp.weixin.qq.com/q/demo"}`))
		case "/ilink/bot/get_qrcode_status":
			_, _ = w.Write([]byte(`{"status":"confirmed","bot_token":"bot-tok-xyz","ilink_bot_id":"123@im.bot","ilink_user_id":"user1@im.wechat","baseurl":"` + "https://ilinkai.weixin.qq.com" + `"}`))
		case "/ilink/bot/getupdates":
			_, _ = w.Write([]byte(`{"ret":0,"get_updates_buf":"cursor-2","msgs":[{"from_user_id":"user1@im.wechat","context_token":"ctx-tok-888"}]}`))
		case "/ilink/bot/sendmessage":
			gotHeaders = r.Header.Clone()
			_ = json.NewDecoder(r.Body).Decode(&gotSendBody)
			_, _ = w.Write([]byte(sendResp))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	m := &Module{}
	qr, err := m.fetchClawbotQRCode(t.Context(), srv.URL, true)
	if err != nil || qr.QRCode != "qr-123" {
		t.Fatalf("fetchClawbotQRCode: %+v, %v", qr, err)
	}
	st, err := m.pollClawbotQRCodeStatus(t.Context(), srv.URL, "qr-123", true)
	if err != nil || st.Status != "confirmed" || st.BotToken != "bot-tok-xyz" || st.IlinkUserID != "user1@im.wechat" {
		t.Fatalf("pollClawbotQRCodeStatus: %+v, %v", st, err)
	}

	s, err := (channelDTO{
		BotToken: "bot-tok-xyz",
		ChatID:   "user1@im.wechat",
		APIBase:  srv.URL,
	}).settings("weixin_clawbot", channelSettings{})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.sendWeixinClawbot(t.Context(), channel{}, s, "测试告警", "内存正常"); err != nil {
		t.Fatalf("sendWeixinClawbot failed: %v", err)
	}
	if gotHeaders.Get("AuthorizationType") != "ilink_bot_token" || gotHeaders.Get("Authorization") != "Bearer bot-tok-xyz" {
		t.Fatalf("unexpected auth headers: %v", gotHeaders)
	}
	if uinRaw, err := base64.StdEncoding.DecodeString(gotHeaders.Get("X-Wechat-Uin")); err != nil || len(uinRaw) == 0 {
		t.Fatalf("invalid X-WECHAT-UIN header: %q (%v)", gotHeaders.Get("X-Wechat-Uin"), err)
	}
	msg, _ := gotSendBody["msg"].(map[string]any)
	if msg["to_user_id"] != "user1@im.wechat" || msg["context_token"] != "ctx-tok-888" {
		t.Fatalf("unexpected msg payload: %+v", msg)
	}

	sendResp = `{"ret":-2,"errmsg":"prepare failed"}`
	if err := m.sendWeixinClawbot(t.Context(), channel{}, s, "测试告警", "内存正常"); err == nil || !strings.Contains(err.Error(), "同步会话") {
		t.Fatalf("expected session hint for ret=-2, got %v", err)
	}

	sendResp = `{"ret":-14,"errmsg":"session timeout"}`
	if err := m.sendWeixinClawbot(t.Context(), channel{}, s, "测试告警", "内存正常"); err == nil || !strings.Contains(err.Error(), "重新扫码") {
		t.Fatalf("expected relogin hint for ret=-14, got %v", err)
	}
}

func TestNewChannelsSecretRedaction(t *testing.T) {
	s, err := (channelDTO{URL: "https://oapi.dingtalk.com/robot/send?access_token=topsecret", SignSecret: "SECsecret"}).settings("dingtalk", channelSettings{})
	if err != nil {
		t.Fatal(err)
	}
	dto := (channel{Kind: "dingtalk", Name: "钉钉"}).dto(s)
	raw, _ := json.Marshal(dto)
	if strings.Contains(string(raw), "topsecret") || strings.Contains(string(raw), "SECsecret") {
		t.Fatalf("dingtalk dto leaked secret: %s", raw)
	}
	if !dto.HasURL || !dto.HasSignSecret {
		t.Fatalf("expected HasURL & HasSignSecret: %+v", dto)
	}
	// Editing with blank secret preserves existing secret
	updated, err := (channelDTO{}).settings("dingtalk", s)
	if err != nil || updated.URL != s.URL || updated.SignSecret != s.SignSecret {
		t.Fatalf("expected blank edit to preserve secrets: %+v (%v)", updated, err)
	}
	// ClearSignSecret clears secret
	cleared, err := (channelDTO{ClearSignSecret: true}).settings("dingtalk", s)
	if err != nil || cleared.SignSecret != "" {
		t.Fatalf("expected ClearSignSecret to clear secret: %+v (%v)", cleared, err)
	}
}

func TestMentionUsersDeliveryAcrossBots(t *testing.T) {
	var lastBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastBody = nil
		_ = json.NewDecoder(r.Body).Decode(&lastBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"errcode":0,"code":0,"errmsg":"ok","msg":"success"}`))
	}))
	defer srv.Close()

	m := &Module{}

	// 1. WeCom: users with mobile -> text with mentioned_mobile_list
	wcMobile, err := (channelDTO{URL: srv.URL, MentionMode: "users", MentionTargets: []string{"13800138000"}}).settings("wecom", channelSettings{})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.sendWeCom(t.Context(), wcMobile, "告警", "详情"); err != nil {
		t.Fatal(err)
	}
	if lastBody["msgtype"] != "text" {
		t.Fatalf("expected text for wecom mobile mention, got %v", lastBody["msgtype"])
	}
	textObj, _ := lastBody["text"].(map[string]any)
	if mobiles, _ := textObj["mentioned_mobile_list"].([]any); len(mobiles) != 1 || mobiles[0] != "13800138000" {
		t.Fatalf("expected mentioned_mobile_list, got %+v", textObj)
	}

	// 2. WeCom: users with userid + markdown -> markdown with <@userid>
	wcUser, err := (channelDTO{URL: srv.URL, MentionMode: "users", MentionTargets: []string{"zhangsan"}, MsgType: "markdown"}).settings("wecom", channelSettings{})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.sendWeCom(t.Context(), wcUser, "告警", "详情"); err != nil {
		t.Fatal(err)
	}
	if lastBody["msgtype"] != "markdown" {
		t.Fatalf("expected markdown for wecom userid mention, got %v", lastBody["msgtype"])
	}
	mdObj, _ := lastBody["markdown"].(map[string]any)
	if content, _ := mdObj["content"].(string); !strings.Contains(content, "<@zhangsan>") {
		t.Fatalf("expected <@zhangsan> in wecom markdown, got %q", content)
	}

	// 3. DingTalk: users with mobile -> atMobiles + @mobile in text
	dtUser, err := (channelDTO{URL: srv.URL, MentionMode: "users", MentionTargets: []string{"13900139000"}}).settings("dingtalk", channelSettings{})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.sendDingTalk(t.Context(), dtUser, "告警", "详情"); err != nil {
		t.Fatal(err)
	}
	atObj, _ := lastBody["at"].(map[string]any)
	if mobiles, _ := atObj["atMobiles"].([]any); len(mobiles) != 1 || mobiles[0] != "13900139000" {
		t.Fatalf("expected atMobiles, got %+v", atObj)
	}
	dtMD, _ := lastBody["markdown"].(map[string]any)
	if text, _ := dtMD["text"].(string); !strings.Contains(text, "@13900139000") {
		t.Fatalf("expected @13900139000 in dingtalk markdown text, got %q", text)
	}

	// 4. Feishu: users with open_id -> <at id=ou_xxx></at> in card markdown
	fsUser, err := (channelDTO{URL: srv.URL, MentionMode: "users", MentionTargets: []string{"ou_123456"}}).settings("feishu", channelSettings{})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.sendFeishu(t.Context(), fsUser, "告警", "详情"); err != nil {
		t.Fatal(err)
	}
	card, _ := lastBody["card"].(map[string]any)
	elems, _ := card["elements"].([]any)
	elem0, _ := elems[0].(map[string]any)
	if content, _ := elem0["content"].(string); !strings.Contains(content, "<at id=ou_123456></at>") {
		t.Fatalf("expected feishu <at> tag, got %q", content)
	}

	// 5. Validation rejects users mode with empty targets
	if _, err := (channelDTO{URL: srv.URL, MentionMode: "users"}).settings("dingtalk", channelSettings{}); err == nil {
		t.Fatal("expected error when MentionMode=users with empty MentionTargets")
	}
}
