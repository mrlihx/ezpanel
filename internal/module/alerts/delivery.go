package alerts

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"ezpanel/internal/store"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/http"
	"net/smtp"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"ezpanel/internal/localize"
)

const deliveryTimeout = 15 * time.Second

var (
	errDeliveryMetadata = localize.Error("error.disable_access_to_links_local_or_cloud")
	errDeliveryPanel    = localize.Error("error.disable_access_to_panels_host_api_or")
)

// 无请求的后台通知沿用系统管理员的面板语言，定时报表可显式指定自己的语言。
func (m *Module) noticeLocale(ctx context.Context) localize.Locale {
	if locale := localize.ContextLocale(ctx); locale.Valid() {
		return locale
	}
	return store.SystemLocale(m.db)
}

func (m *Module) send(ctx context.Context, item channel, title, message string) error {
	locale := m.noticeLocale(ctx)
	ctx = localize.WithLocale(ctx, locale)
	title, message = locale.Record(title), locale.Record(message)
	settings, err := item.readSettings(m.cfg.AESKey)
	if err != nil {
		return err
	}
	if id, ok := strings.CutPrefix(item.Kind, "plugin:"); ok && m.providers != nil {
		return m.providers.SendProviderNotification(ctx, id, ProviderNotice{ChannelID: item.ID, Target: settings.Target, Title: title, Message: message})
	}
	switch item.Kind {
	case "email":
		renderedTitle, renderedBody, isHTML := m.renderNotification(ctx, "email", title, message)
		return m.sendEmail(ctx, settings, renderedTitle, renderedBody, isHTML)
	case "webhook":
		renderedTitle, renderedBody, _ := m.renderNotification(ctx, "webhook", title, message)
		return m.sendWebhook(ctx, settings, renderedTitle, renderedBody)
	case "telegram":
		renderedTitle, renderedBody, _ := m.renderNotification(ctx, "telegram", title, message)
		return m.sendTelegram(ctx, settings, renderedTitle, renderedBody)
	case "wecom":
		renderedTitle, renderedBody, _ := m.renderNotification(ctx, "wecom", title, message)
		return m.sendWeCom(ctx, settings, renderedTitle, renderedBody)
	case "dingtalk":
		renderedTitle, renderedBody, _ := m.renderNotification(ctx, "dingtalk", title, message)
		return m.sendDingTalk(ctx, settings, renderedTitle, renderedBody)
	case "feishu":
		renderedTitle, renderedBody, _ := m.renderNotification(ctx, "feishu", title, message)
		return m.sendFeishu(ctx, settings, renderedTitle, renderedBody)
	case "weixin_clawbot":
		renderedTitle, renderedBody, _ := m.renderNotification(ctx, "weixin_clawbot", title, message)
		return m.sendWeixinClawbot(ctx, item, settings, renderedTitle, renderedBody)
	default:
		return localize.Error("error.the_type_of_alarm_channel_is_not")
	}
}

type ProviderNotice struct {
	ChannelID string `json:"channelId"`
	Target    string `json:"target"`
	Title     string `json:"title"`
	Message   string `json:"message"`
}

type NotificationProviders interface {
	NotificationProviderReady(id string) bool
	SendProviderNotification(ctx context.Context, id string, notice ProviderNotice) error
}

func (m *Module) SetNotificationProviders(providers NotificationProviders) { m.providers = providers }

func (m *Module) PluginProviderInUse(id string) error {
	var count int64
	if err := m.db.Model(&channel{}).Where("kind = ?", "plugin:"+id).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return localize.Error("error.there_are_still_channels_for_notification_of")
	}
	return nil
}

type PluginChannel struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (m *Module) PluginChannels(ctx context.Context) ([]PluginChannel, error) {
	rows := []PluginChannel{}
	err := m.db.WithContext(ctx).Model(&channel{}).Select("id, name").Where("enabled = ?", true).Order("name, id").Find(&rows).Error
	return rows, err
}

func (m *Module) SendPluginNotice(ctx context.Context, pluginID, channelID, title, message string) error {
	var item channel
	if err := m.db.WithContext(ctx).First(&item, "id = ? AND enabled = ?", channelID, true).Error; err != nil {
		return err
	}
	title = "[" + pluginID + "] " + title
	err := m.send(ctx, item, title, message)
	return errors.Join(err, m.writeDelivery("plugin:"+pluginID, title, item, err))
}

func (m *Module) sendWebhook(ctx context.Context, s channelSettings, title, message string) error {
	u, err := url.Parse(s.URL)
	if err != nil {
		return localize.Error("error.the_webhook_address_is_invalid")
	}
	var params map[string]any
	if s.Params == nil {
		params = map[string]any{"title": title, "message": message}
	} else {
		replacer := strings.NewReplacer("{{title}}", title, "{{message}}", message)
		params = make(map[string]any, len(s.Params))
		for key, value := range s.Params {
			params[key] = renderWebhookParams(value, replacer)
		}
	}

	var body io.Reader
	var contentType string
	switch {
	case s.Method == http.MethodGet || s.Format == "form":
		values := make(url.Values)
		for key, value := range params {
			if str, ok := value.(string); ok {
				values.Add(key, str)
			} else {
				encoded, err := json.Marshal(value)
				if err != nil {
					return localize.Error("error.failed_to_encode_webbook_parameters")
				}
				values.Add(key, string(encoded))
			}
		}
		if s.Method == http.MethodGet {
			if query := values.Encode(); query != "" {
				// 保留已配置查询串的原始编码与顺序，避免改写 URL 签名参数。
				if u.RawQuery != "" {
					u.RawQuery += "&"
				}
				u.RawQuery += query
			}
		} else {
			body = strings.NewReader(values.Encode())
			contentType = "application/x-www-form-urlencoded"
		}
	default:
		data, err := json.Marshal(params)
		if err != nil {
			return localize.Error("error.failed_to_encode_webbook_parameters")
		}
		body = strings.NewReader(string(data))
		contentType = "application/json"
	}
	req, err := http.NewRequestWithContext(ctx, s.Method, u.String(), body)
	if err != nil {
		return localize.Error("error.cannot_construct_webbook_request")
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	for key, value := range s.Headers {
		req.Header.Set(key, value)
	}

	transport := &http.Transport{
		DialContext: m.dialDelivery, DisableKeepAlives: true,
		// 只有渠道显式关闭证书验证时才允许自签名证书。
		TLSClientConfig: &tls.Config{InsecureSkipVerify: !s.VerifyTLS},
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{
		Transport: transport, Timeout: deliveryTimeout,
		CheckRedirect: func(next *http.Request, via []*http.Request) error {
			first := via[0]
			if len(via) >= 5 || next.Method != first.Method || next.URL.User != nil ||
				next.URL.Scheme != first.URL.Scheme || !strings.EqualFold(next.URL.Host, first.URL.Host) {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
	res, err := client.Do(req)
	if err != nil {
		switch {
		case errors.Is(err, errDeliveryPanel):
			return errDeliveryPanel
		case errors.Is(err, errDeliveryMetadata):
			return errDeliveryMetadata
		default:
			return localize.Error("error.webhook_connection_failed_check_the_target_address")
		}
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return localize.Error("error.webhook_returns_http", fmt.Sprintf("%d", res.StatusCode))
	}
	return nil
}

func renderWebhookParams(value any, replacer *strings.Replacer) any {
	switch v := value.(type) {
	case string:
		return replacer.Replace(v)
	case map[string]any:
		result := make(map[string]any, len(v))
		for key, child := range v {
			result[key] = renderWebhookParams(child, replacer)
		}
		return result
	case []any:
		result := make([]any, len(v))
		for i, child := range v {
			result[i] = renderWebhookParams(child, replacer)
		}
		return result
	default:
		return value
	}
}

func (m *Module) sendTelegram(ctx context.Context, s channelSettings, title, message string) error {
	apiBase := strings.TrimRight(strings.TrimSpace(s.APIBase), "/")
	if apiBase == "" {
		apiBase = "https://api.telegram.org"
	}
	endpoint := fmt.Sprintf("%s/bot%s/sendMessage", apiBase, s.BotToken)
	title = strings.TrimSpace(title)
	if title != "" && !strings.HasPrefix(strings.TrimSpace(message), title) {
		message = title + "\n\n" + message
	}
	if utf8.RuneCountInString(message) > 4096 {
		runes := []rune(message)
		message = string(runes[:4093]) + "..."
	}
	payload, err := json.Marshal(map[string]any{
		"chat_id":                  s.ChatID,
		"text":                     message,
		"disable_web_page_preview": true,
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(string(payload)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	client, cleanup := m.newDeliveryHTTPClient(s.VerifyTLS, deliveryTimeout)
	defer cleanup()
	res, err := client.Do(req)
	if err != nil {
		switch {
		case errors.Is(err, errDeliveryPanel):
			return errDeliveryPanel
		case errors.Is(err, errDeliveryMetadata):
			return errDeliveryMetadata
		default:
			return localize.Error("alert.telegram_connect")
		}
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return localize.Error("alert.telegram_http", res.StatusCode)
	}
	return nil
}

func (m *Module) sendEmail(parent context.Context, s channelSettings, title, message string, isHTML bool) error {
	ctx, cancel := context.WithTimeout(parent, deliveryTimeout)
	defer cancel()
	conn, err := m.dialDelivery(ctx, "tcp", net.JoinHostPort(s.SMTPHost, strconv.Itoa(s.SMTPPort)))
	if err != nil {
		if errors.Is(err, errDeliveryMetadata) || errors.Is(err, errDeliveryPanel) {
			return err
		}
		return localize.Error("error.smtp_connection_failed_check_server_address_or")
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()

	tlsConfig := &tls.Config{ServerName: s.SMTPHost}
	var session net.Conn = conn
	if s.SMTPMode == "tls" {
		secure := tls.Client(conn, tlsConfig)
		if err := secure.HandshakeContext(ctx); err != nil {
			return localize.Error("error.smtp_tls_handshake_failed_check_encryption_and")
		}
		session = secure
	}
	client, err := smtp.NewClient(session, s.SMTPHost)
	if err != nil {
		return smtpFailure("alert.smtp.handshake", err)
	}
	defer client.Close()
	if s.SMTPMode == "starttls" {
		if err := client.StartTLS(tlsConfig); err != nil {
			return smtpFailure("alert.smtp.start_tls", err)
		}
	}

	if s.Password != "" {
		username := s.Username
		if username == "" {
			username = s.From
		}
		ok, methods := client.Extension("AUTH")
		if !ok {
			return localize.Error("error.smtp_server_not_enabled_authentication")
		}
		auth := smtp.PlainAuth("", username, s.Password, s.SMTPHost)
		advertised := " " + strings.ToUpper(methods) + " "
		if !strings.Contains(advertised, " PLAIN ") && strings.Contains(advertised, " LOGIN ") {
			auth = smtpLoginAuth{username: username, password: s.Password}
		}
		if err := client.Auth(auth); err != nil {
			return smtpFailure("alert.smtp.authentication", err)
		}
	}
	if err := client.Mail(s.From); err != nil {
		return smtpFailure("alert.smtp.sender_rejected", err)
	}
	for _, recipient := range s.Recipients {
		if err := client.Rcpt(recipient); err != nil {
			return smtpFailure("alert.smtp.recipient_rejected", err)
		}
	}
	writer, err := client.Data()
	if err != nil {
		return smtpFailure("alert.smtp.message_rejected", err)
	}

	subject := mime.BEncoding.Encode("UTF-8", strings.NewReplacer("\r", " ", "\n", " ").Replace(title))
	contentType := "text/plain; charset=UTF-8"
	if isHTML {
		contentType = "text/html; charset=UTF-8"
	}
	if _, err := fmt.Fprintf(writer, "From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\nMIME-Version: 1.0\r\nContent-Type: %s\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n",
		s.From, strings.Join(s.Recipients, ",\r\n "), subject, time.Now().Format(time.RFC1123Z), contentType); err != nil {
		return smtpFailure("alert.smtp.write_failed", err)
	}
	content := quotedprintable.NewWriter(writer)
	if _, err := io.WriteString(content, message); err != nil {
		return smtpFailure("alert.smtp.write_failed", err)
	}
	if err := content.Close(); err != nil {
		return smtpFailure("alert.smtp.write_failed", err)
	}
	if err := writer.Close(); err != nil {
		return smtpFailure("alert.smtp.unconfirmed", err)
	}
	// DATA 已确认投递，退出会话失败不能将已发送的邮件记为失败。
	_ = client.Quit()
	return nil
}

type smtpLoginAuth struct {
	username string
	password string
}

func (a smtpLoginAuth) Start(server *smtp.ServerInfo) (string, []byte, error) {
	if !server.TLS {
		return "", nil, localize.Error("error.smtp_authentication_requires_tls")
	}
	return "LOGIN", nil, nil
}

func (a smtpLoginAuth) Next(challenge []byte, more bool) ([]byte, error) {
	if !more {
		return nil, nil
	}
	switch strings.ToLower(strings.TrimSpace(string(challenge))) {
	case "username:", "user name:":
		return []byte(a.username), nil
	case "password:":
		return []byte(a.password), nil
	default:
		return nil, localize.Error("error.smtp_authentication_method_not_supported")
	}
}

func smtpFailure(code string, err error) error {
	var reply *textproto.Error
	if errors.As(err, &reply) {
		return localize.Error("alert.smtp.reply", localize.New(code), reply.Code)
	}
	return localize.Error(code)
}

func (m *Module) dialDelivery(ctx context.Context, network, address string) (net.Conn, error) {
	host, portText, err := net.SplitHostPort(address)
	if err != nil {
		return nil, localize.Error("error.invalid_delivery_destination")
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		return nil, localize.Error("error.the_delivery_target_port_is_invalid")
	}

	cfg := m.cfg.Current()
	blockedPort := port == cfg.Port
	if m.blockedPorts != nil {
		for _, value := range m.blockedPorts() {
			blockedPort = blockedPort || port == value
		}
	}
	if public, err := url.Parse(cfg.PublicURL); err == nil && public.Hostname() != "" {
		publicPort, _ := strconv.Atoi(public.Port())
		if publicPort == 0 {
			publicPort = 443
			if public.Scheme == "http" {
				publicPort = 80
			}
		}
		if port == publicPort {
			blockedPort = true
			if strings.EqualFold(strings.TrimSuffix(host, "."), strings.TrimSuffix(public.Hostname(), ".")) {
				return nil, errDeliveryPanel
			}
		}
	}

	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil || len(ips) == 0 {
		return nil, localize.Error("error.can_not_open_message")
	}
	var interfaces []net.Addr
	if blockedPort {
		interfaces, err = net.InterfaceAddrs()
		if err != nil {
			return nil, errDeliveryPanel
		}
	}
	for _, addr := range ips {
		ip := addr.IP
		if ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() ||
			ip.Equal(net.IPv4(100, 100, 100, 200)) || ip.Equal(net.ParseIP("fd00:ec2::254")) {
			return nil, errDeliveryMetadata
		}
		if blockedPort && ip.IsLoopback() {
			return nil, errDeliveryPanel
		}
		for _, local := range interfaces {
			if ipNet, ok := local.(*net.IPNet); ok && ip.Equal(ipNet.IP) {
				return nil, errDeliveryPanel
			}
		}
	}

	// 用已校验的 IP 拨号，避免域名在连接前被重新解析。
	dialer := net.Dialer{Timeout: 5 * time.Second}
	for _, addr := range ips {
		conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(addr.IP.String(), portText))
		if err == nil {
			return conn, nil
		}
	}
	return nil, localize.Error("error.failed_to_connect_to_the_delivery_destination")
}

// SendSystemNotice sends a system alert (such as WAF attack alerts) to enabled panel notification channels.
func (m *Module) SendSystemNotice(ctx context.Context, ruleID string, channelIDs []string, title, message string) error {
	return m.sendSystemNotice(ctx, ruleID, channelIDs, title, message, false)
}

// SendSelectedSystemNotice 只投递给显式选择且仍启用的渠道。
func (m *Module) SendSelectedSystemNotice(ctx context.Context, ruleID string, channelIDs []string, title, message string) error {
	return m.sendSystemNotice(ctx, ruleID, channelIDs, title, message, true)
}

func (m *Module) sendSystemNotice(ctx context.Context, ruleID string, channelIDs []string, title, message string, requireSelected bool) error {
	ctx = localize.WithLocale(ctx, m.noticeLocale(ctx))
	uniqueIDs := make([]string, 0, len(channelIDs))
	seen := make(map[string]struct{}, len(channelIDs))
	for _, id := range channelIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		uniqueIDs = append(uniqueIDs, id)
	}
	if requireSelected && len(uniqueIDs) == 0 {
		return localize.Error("error.at_least_choose_a_channel_for_the")
	}
	q := m.db.WithContext(ctx).Where("enabled = ?", true)
	if len(uniqueIDs) > 0 {
		q = q.Where("id IN ?", uniqueIDs)
	}
	var items []channel
	if err := q.Order("name, id").Find(&items).Error; err != nil {
		return err
	}
	if requireSelected && len(items) != len(uniqueIDs) {
		return localize.Error("error.monitor_report_channels_unavailable")
	}
	var errs []error
	for _, item := range items {
		sendErr := m.send(ctx, item, title, message)
		if logErr := m.writeDelivery(ruleID, title, item, sendErr); logErr != nil {
			if requireSelected {
				slog.Warn("system notice delivery audit", "channel", item.ID, "error", logErr)
			} else {
				errs = append(errs, logErr)
			}
		}
		if sendErr != nil {
			errs = append(errs, sendErr)
		}
	}
	return errors.Join(errs...)
}
