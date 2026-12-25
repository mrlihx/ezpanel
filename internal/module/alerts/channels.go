package alerts

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/mail"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"ezpanel/internal/auth"
	"ezpanel/internal/localize"
	"ezpanel/internal/response"
	"ezpanel/internal/store"

	"github.com/gin-gonic/gin"
	"golang.org/x/net/http/httpguts"
	"gorm.io/gorm"
)

type channel struct {
	ID        string
	Kind      string
	Name      string
	Enabled   bool
	IsDefault bool
	Secret    string `json:"-"`
	CreatedAt time.Time
	UpdatedAt time.Time
}

func (channel) TableName() string { return "alert_channels" }

type channelSettings struct {
	Target     string
	SMTPHost   string
	SMTPPort   int
	SMTPMode   string
	From       string
	Username   string
	Password   string
	Recipients []string

	URL       string
	Method    string
	Format    string
	VerifyTLS bool
	Params    map[string]any
	RawParams string `json:",omitempty"`
	Headers   map[string]string

	BotToken string `json:",omitempty"`
	ChatID   string `json:",omitempty"`
	APIBase  string `json:",omitempty"`

	SignSecret     string   `json:",omitempty"`
	MentionAll     bool     `json:",omitempty"`
	MentionMode    string   `json:",omitempty"`
	MentionTargets []string `json:",omitempty"`
	MsgType        string   `json:",omitempty"`
	ContextToken   string   `json:",omitempty"`
	SyncCursor     string   `json:",omitempty"`
}

type channelDTO struct {
	Target        string   `json:"target,omitempty"`
	ID            string   `json:"id,omitempty"`
	Kind          string   `json:"kind"`
	Name          string   `json:"name"`
	Enabled       bool     `json:"enabled"`
	IsDefault     bool     `json:"isDefault"`
	SMTPHost      string   `json:"smtpHost,omitempty"`
	SMTPPort      int      `json:"smtpPort,omitempty"`
	SMTPMode      string   `json:"smtpMode,omitempty"`
	From          string   `json:"from,omitempty"`
	Username      string   `json:"username,omitempty"`
	Password      string   `json:"password,omitempty"`
	ClearPassword bool     `json:"clearPassword,omitempty"`
	HasPassword   bool     `json:"hasPassword,omitempty"`
	Recipients    []string `json:"recipients,omitempty"`
	URL           string   `json:"url,omitempty"`
	HasURL        bool     `json:"hasURL,omitempty"`
	Method        string   `json:"method,omitempty"`
	Format        string   `json:"format,omitempty"`
	VerifyTLS     *bool    `json:"verifyTLS,omitempty"`
	Params        string   `json:"params,omitempty"`
	HasParams     bool     `json:"hasParams,omitempty"`
	Headers       string   `json:"headers,omitempty"`
	HasHeaders    bool     `json:"hasHeaders,omitempty"`

	WebhookAddress string `json:"webhookAddress,omitempty"`

	BotToken        string   `json:"botToken,omitempty"`
	HasBotToken     bool     `json:"hasBotToken,omitempty"`
	ChatID          string   `json:"chatId,omitempty"`
	APIBase         string   `json:"apiBase,omitempty"`
	SignSecret      string   `json:"signSecret,omitempty"`
	HasSignSecret   bool     `json:"hasSignSecret,omitempty"`
	ClearSignSecret bool     `json:"clearSignSecret,omitempty"`
	MentionAll      bool     `json:"mentionAll,omitempty"`
	MentionMode     string   `json:"mentionMode,omitempty"`
	MentionTargets  []string `json:"mentionTargets,omitempty"`
	MsgType         string   `json:"msgType,omitempty"`
	ContextToken    string   `json:"contextToken,omitempty"`
	HasContextToken bool     `json:"hasContextToken,omitempty"`
}

func resolvedMentionMode(s channelSettings) string {
	switch s.MentionMode {
	case "all", "users", "none":
		return s.MentionMode
	default:
		if s.MentionAll {
			return "all"
		}
		return "none"
	}
}

func (item channel) dto(settings channelSettings) channelDTO {
	dto := channelDTO{ID: item.ID, Kind: item.Kind, Name: item.Name, Enabled: item.Enabled, IsDefault: item.IsDefault}
	if item.Kind == "email" {
		dto.SMTPHost, dto.SMTPPort, dto.SMTPMode = settings.SMTPHost, settings.SMTPPort, settings.SMTPMode
		dto.From, dto.Username, dto.Recipients = settings.From, settings.Username, settings.Recipients
		dto.HasPassword = settings.Password != ""
	} else if item.Kind == "webhook" {
		dto.Method, dto.Format, dto.VerifyTLS = settings.Method, settings.Format, &settings.VerifyTLS
		dto.HasURL = settings.URL != ""
		dto.HasParams = settings.Params != nil
		dto.HasHeaders = len(settings.Headers) > 0
	} else if item.Kind == "telegram" {
		dto.ChatID = settings.ChatID
		dto.APIBase = settings.APIBase
		dto.VerifyTLS = &settings.VerifyTLS
		dto.HasBotToken = settings.BotToken != ""
	} else if item.Kind == "wecom" {
		dto.HasURL = settings.URL != ""
		dto.MentionMode = resolvedMentionMode(settings)
		dto.MentionAll = dto.MentionMode == "all"
		dto.MentionTargets = settings.MentionTargets
		dto.MsgType = settings.MsgType
		if dto.MsgType == "" {
			dto.MsgType = "markdown"
		}
		dto.VerifyTLS = &settings.VerifyTLS
	} else if item.Kind == "dingtalk" {
		dto.HasURL = settings.URL != ""
		dto.HasSignSecret = settings.SignSecret != ""
		dto.MentionMode = resolvedMentionMode(settings)
		dto.MentionAll = dto.MentionMode == "all"
		dto.MentionTargets = settings.MentionTargets
		dto.VerifyTLS = &settings.VerifyTLS
	} else if item.Kind == "feishu" {
		dto.HasURL = settings.URL != ""
		dto.HasSignSecret = settings.SignSecret != ""
		dto.MentionMode = resolvedMentionMode(settings)
		dto.MentionAll = dto.MentionMode == "all"
		dto.MentionTargets = settings.MentionTargets
		dto.VerifyTLS = &settings.VerifyTLS
	} else if item.Kind == "weixin_clawbot" {
		dto.ChatID = settings.ChatID
		dto.APIBase = settings.APIBase
		dto.VerifyTLS = &settings.VerifyTLS
		dto.HasBotToken = settings.BotToken != ""
		dto.HasContextToken = settings.ContextToken != ""
	} else {
		dto.Target = settings.Target
	}
	return dto
}

func (item channel) readSettings(key string) (channelSettings, error) {
	var settings channelSettings
	raw, err := store.Decrypt(key, item.Secret)
	if err == nil {
		dec := json.NewDecoder(strings.NewReader(raw))
		dec.UseNumber()
		err = dec.Decode(&settings)
	}
	if err != nil {
		return settings, localize.Error("error.unable_to_read_alarm_channel_configuration")
	}
	return settings, nil
}

func (in channelDTO) settings(kind string, old channelSettings) (channelSettings, error) {
	switch kind {
	case "email":
		s := channelSettings{
			SMTPHost: strings.TrimSpace(in.SMTPHost), SMTPPort: in.SMTPPort, SMTPMode: in.SMTPMode,
			Username: strings.TrimSpace(in.Username), Password: old.Password,
		}
		if strings.HasPrefix(s.SMTPHost, "[") && strings.HasSuffix(s.SMTPHost, "]") {
			s.SMTPHost = s.SMTPHost[1 : len(s.SMTPHost)-1]
		}
		if s.SMTPHost == "" || len(s.SMTPHost) > 253 || (net.ParseIP(s.SMTPHost) == nil &&
			(strings.ContainsAny(s.SMTPHost, ":/\\?#@%[]") || strings.ContainsFunc(s.SMTPHost, func(r rune) bool {
				return unicode.IsSpace(r) || unicode.IsControl(r)
			}))) {
			return s, localize.Error("error.please_enter_a_valid_smtp_hostname_or")
		}
		if s.SMTPPort < 1 || s.SMTPPort > 65535 {
			return s, localize.Error("error.smtp_port_must_be_between_1_and")
		}
		if s.SMTPMode == "" {
			s.SMTPMode = "starttls"
		}
		switch s.SMTPMode {
		case "tls", "starttls", "plain":
		default:
			return s, localize.Error("error.invalid_smtp_encryption")
		}
		if in.ClearPassword && in.Password != "" {
			return s, localize.Error("error.could_not_fill_new_password_while_clearing")
		}
		if old.Password != "" && in.Password == "" && !in.ClearPassword &&
			(s.SMTPHost != old.SMTPHost || s.SMTPPort != old.SMTPPort || s.Username != old.Username) {
			s.Password = ""
		}
		if in.ClearPassword {
			s.Password = ""
		} else if in.Password != "" {
			s.Password = in.Password
		}
		if strings.ContainsRune(s.Username, 0) || strings.ContainsRune(s.Password, 0) {
			return s, localize.Error("error.invalid_authentication_information_for_smtp")
		}
		if s.SMTPMode == "plain" && (s.Password != "" || s.Username != "") {
			return s, localize.Error("error.smtp_authentication_requires_tls_or_starttls")
		}
		if s.Username != "" && s.Password == "" {
			return s, localize.Error("error.please_enter_smtp_password")
		}
		from, err := smtpMailbox(in.From)
		if err != nil {
			return s, localize.Error("error.sender_mailbox_invalid")
		}
		s.From = from
		if len(in.Recipients) == 0 {
			return s, localize.Error("error.please_fill_in_at_least_one_recipient")
		}
		for _, recipient := range in.Recipients {
			address, err := smtpMailbox(recipient)
			if err != nil {
				return s, localize.Error("error.invalid_recipient_mailbox_exists")
			}
			s.Recipients = append(s.Recipients, address)
		}
		return s, nil
	case "webhook":
		s := channelSettings{URL: old.URL, Params: old.Params, RawParams: old.RawParams, Headers: old.Headers, VerifyTLS: true}
		if old.URL != "" {
			s.VerifyTLS = old.VerifyTLS
		}
		if in.VerifyTLS != nil {
			s.VerifyTLS = *in.VerifyTLS
		}
		if value := strings.TrimSpace(in.URL); value != "" {
			if old.URL != "" && value != old.URL {
				s.Headers = nil
				s.Params = nil
				s.RawParams = ""
			}
			s.URL = value
		}
		if err := validateHTTPChannelURL(s.URL); err != nil {
			return s, err
		}
		s.Method = strings.ToUpper(strings.TrimSpace(in.Method))
		switch s.Method {
		case "":
			s.Method = http.MethodPost
		case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch:
		default:
			return s, localize.Error("error.webhook_requests_by_get_post_put_or")
		}
		s.Format = in.Format
		switch s.Format {
		case "":
			s.Format = "json"
		case "json", "form":
		default:
			return s, localize.Error("error.webhook_request_must_be_formatted_as_json")
		}

		if raw := strings.TrimSpace(in.Params); raw != "" {
			params, err := parseWebhookParams(raw)
			if err != nil {
				return s, err
			}
			s.Params = params
			s.RawParams = raw
		}
		if raw := strings.TrimSpace(in.Headers); raw != "" {
			var headers map[string]*string
			if err := json.Unmarshal([]byte(raw), &headers); err != nil || headers == nil {
				return s, localize.Error("error.webhook_requests_header_to_be_a_json")
			}
			s.Headers = make(map[string]string, len(headers))
			for name, value := range headers {
				name = http.CanonicalHeaderKey(name)
				if !httpguts.ValidHeaderFieldName(name) || value == nil || !httpguts.ValidHeaderFieldValue(*value) {
					return s, localize.Error("error.webhook_is_not_valid_for_header_name")
				}
				switch name {
				case "Host", "Content-Length", "Transfer-Encoding", "Connection", "Keep-Alive", "Proxy-Connection",
					"Proxy-Authorization", "Upgrade", "Trailer", "Te":
					return s, localize.Error("error.webhook_request_header_contains_reserved_fields")
				}
				if _, exists := s.Headers[name]; exists {
					return s, localize.Error("error.webhook_requested_header_duplicate")
				}
				s.Headers[name] = *value
			}
		}
		return s, nil
	case "telegram":
		s := channelSettings{BotToken: old.BotToken, ChatID: old.ChatID, APIBase: old.APIBase, VerifyTLS: true}
		if old.BotToken != "" {
			s.VerifyTLS = old.VerifyTLS
		}
		if in.VerifyTLS != nil {
			s.VerifyTLS = *in.VerifyTLS
		}
		if value := strings.TrimSpace(in.BotToken); value != "" {
			s.BotToken = value
		}
		if value := strings.TrimSpace(in.ChatID); value != "" {
			s.ChatID = value
		}
		if s.BotToken == "" || strings.ContainsAny(s.BotToken, " \t\r\n/?#") {
			return s, localize.Error("error.please_enter_a_valid_informant")
		}
		if s.ChatID == "" || len(s.ChatID) > 128 {
			return s, localize.Error("error.please_enter_a_valid_informant")
		}
		apiBase := strings.TrimRight(strings.TrimSpace(in.APIBase), "/")
		if apiBase == "" {
			apiBase = "https://api.telegram.org"
		}
		if err := validateHTTPChannelURL(apiBase); err != nil {
			return s, err
		}
		oldAPIBase := strings.TrimRight(strings.TrimSpace(old.APIBase), "/")
		if oldAPIBase == "" {
			oldAPIBase = "https://api.telegram.org"
		}
		if old.BotToken != "" && strings.TrimSpace(in.BotToken) == "" && apiBase != oldAPIBase {
			return s, localize.Error("error.please_enter_a_valid_informant")
		}
		s.APIBase = apiBase
		return s, nil
	case "wecom", "dingtalk", "feishu":
		s := channelSettings{
			URL:        old.URL,
			SignSecret: old.SignSecret,
			VerifyTLS:  true,
		}
		if old.URL != "" {
			s.VerifyTLS = old.VerifyTLS
		}
		if in.VerifyTLS != nil {
			s.VerifyTLS = *in.VerifyTLS
		}
		if value := strings.TrimSpace(in.URL); value != "" {
			if old.URL != "" && value != old.URL {
				s.Headers = nil
				s.Params = nil
				s.RawParams = ""
			}
			s.URL = value
		}
		if err := validateHTTPChannelURL(s.URL); err != nil {
			return s, err
		}
		mode := strings.TrimSpace(in.MentionMode)
		if mode == "" {
			if in.MentionAll {
				mode = "all"
			} else {
				mode = "none"
			}
		}
		switch mode {
		case "none", "all", "users":
		default:
			return s, localize.Error("alert.mention_mode_invalid")
		}
		s.MentionMode = mode
		s.MentionAll = mode == "all"
		if mode == "users" {
			seen := make(map[string]struct{}, len(in.MentionTargets))
			for _, rawTarget := range in.MentionTargets {
				t := strings.TrimSpace(rawTarget)
				if t == "" || strings.IndexFunc(t, unicode.IsControl) >= 0 {
					continue
				}
				if _, ok := seen[t]; ok {
					continue
				}
				seen[t] = struct{}{}
				s.MentionTargets = append(s.MentionTargets, t)
				if len(s.MentionTargets) >= 50 {
					break
				}
			}
			if len(s.MentionTargets) == 0 {
				return s, localize.Error("alert.mention_users_required")
			}
		}
		if kind == "wecom" {
			msgType := strings.ToLower(strings.TrimSpace(in.MsgType))
			if msgType == "" {
				msgType = "markdown"
			}
			if msgType != "markdown" && msgType != "text" {
				return s, localize.Error("alert.message_type_invalid")
			}
			s.MsgType = msgType
			s.SignSecret = ""
		} else {
			if in.ClearSignSecret && strings.TrimSpace(in.SignSecret) != "" {
				return s, localize.Error("alert.signing_secret_conflict")
			}
			if in.ClearSignSecret {
				s.SignSecret = ""
			} else if value := strings.TrimSpace(in.SignSecret); value != "" {
				s.SignSecret = value
			}
		}
		return s, nil
	case "weixin_clawbot":
		s := channelSettings{
			BotToken:     old.BotToken,
			ChatID:       old.ChatID,
			APIBase:      old.APIBase,
			ContextToken: old.ContextToken,
			SyncCursor:   old.SyncCursor,
			VerifyTLS:    true,
		}
		if old.BotToken != "" {
			s.VerifyTLS = old.VerifyTLS
		}
		if in.VerifyTLS != nil {
			s.VerifyTLS = *in.VerifyTLS
		}
		if value := strings.TrimSpace(in.BotToken); value != "" {
			s.BotToken = value
		}
		if value := strings.TrimSpace(in.ChatID); value != "" {
			s.ChatID = value
		}
		if value := strings.TrimSpace(in.ContextToken); value != "" {
			s.ContextToken = value
		}
		if s.BotToken == "" || strings.ContainsAny(s.BotToken, " \t\r\n") {
			return s, localize.Error("error.please_enter_a_valid_informant")
		}
		if s.ChatID == "" || len(s.ChatID) > 256 || strings.ContainsAny(s.ChatID, " \t\r\n") {
			return s, localize.Error("error.please_enter_a_valid_informant")
		}
		apiBase := strings.TrimRight(strings.TrimSpace(in.APIBase), "/")
		if apiBase == "" {
			apiBase = clawbotDefaultAPIBase
		}
		if err := validateHTTPChannelURL(apiBase); err != nil {
			return s, err
		}
		if old.BotToken != "" && apiBase != clawbotBaseURL(old.APIBase) {
			if strings.TrimSpace(in.BotToken) == "" {
				return s, localize.Error("error.please_enter_a_valid_informant")
			}
			if strings.TrimSpace(in.ContextToken) == "" {
				s.ContextToken = ""
			}
		}
		s.APIBase = apiBase
		return s, nil
	default:
		return channelSettings{}, localize.Error("error.the_type_of_alarm_channel_is_not")
	}
}

func validateHTTPChannelURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Fragment != "" ||
		(u.Scheme != "http" && u.Scheme != "https") || strings.Contains(u.Hostname(), "%") {
		return localize.Error("error.webhook_addresses_should_be_http_or_https")
	}
	if rawPort := u.Port(); rawPort != "" {
		port, err := strconv.Atoi(rawPort)
		if err != nil || port < 1 || port > 65535 {
			return localize.Error("error.the_webbook_port_is_invalid")
		}
	}
	return nil
}

func parseWebhookParams(raw string) (map[string]any, error) {
	if strings.HasPrefix(raw, "{") {
		dec := json.NewDecoder(strings.NewReader(raw))
		dec.UseNumber()
		var params map[string]any
		if err := dec.Decode(&params); err != nil || params == nil || dec.Decode(new(any)) != io.EOF {
			return nil, localize.Error("error.webhook_parameter_should_be_a_json_object")
		}
		return params, nil
	}
	params := make(map[string]any)
	for line := range strings.SplitSeq(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		key = strings.TrimSpace(key)
		if !ok || key == "" {
			return nil, localize.Error("error.webhook_parameter_should_be_a_json_object")
		}
		params[key] = strings.TrimSpace(value)
	}
	if len(params) == 0 {
		return nil, localize.Error("error.webhook_parameter_should_be_a_json_object")
	}
	return params, nil
}

func smtpMailbox(raw string) (string, error) {
	address, err := mail.ParseAddress(raw)
	if err != nil {
		return "", err
	}
	address.Name = ""
	// 用标准库格式保留带引号的本地部分，去掉信封会另行添加的尖括号。
	return strings.TrimSuffix(strings.TrimPrefix(address.String(), "<"), ">"), nil
}

func (m *Module) channelRoutes(r *gin.RouterGroup) {
	r.GET("/channels", m.listChannels)
	r.POST("/channels", m.saveChannel)
	r.PUT("/channels/:id", m.saveChannel)
	r.PATCH("/channels/:id", m.setChannelEnabled)
	r.DELETE("/channels/:id", m.deleteChannel)
	r.POST("/channels/:id/test", m.testChannel)
	r.POST("/clawbot/qrcode", m.clawbotQRCode)
	r.GET("/clawbot/qrcode/status", m.clawbotQRCodeStatus)
	r.POST("/clawbot/sync-session", m.clawbotSyncSession)
}

func (m *Module) setChannelEnabled(c *gin.Context) {
	if !auth.RequireAdminSession(c) {
		return
	}
	var in struct {
		Enabled bool `json:"enabled"`
	}
	if !response.Bind(c, &in) {
		return
	}
	var item channel
	if err := m.db.WithContext(c.Request.Context()).First(&item, "id = ?", c.Param("id")).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			response.FailEvent(c, response.NotFound, "api.there_s_no_police_channel")
		} else {
			response.FailEvent(c, response.System, "api.failed_to_save_alarm_channels")
		}
		return
	}
	c.Set("panel.auditName", item.Name)
	if err := m.db.WithContext(c.Request.Context()).Model(&item).Update("enabled", in.Enabled).Error; err != nil {
		response.FailEvent(c, response.System, "api.failed_to_save_alarm_channels")
		return
	}
	response.OK(c, gin.H{"id": item.ID, "enabled": in.Enabled})
}

func (m *Module) clawbotQRCode(c *gin.Context) {
	if !auth.RequireAdminSession(c) {
		return
	}
	var in struct {
		APIBase   string `json:"apiBase"`
		VerifyTLS *bool  `json:"verifyTLS"`
	}
	_ = c.ShouldBindJSON(&in)
	apiBase := clawbotBaseURL(in.APIBase)
	if err := validateHTTPChannelURL(apiBase); err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	verifyTLS := true
	if in.VerifyTLS != nil {
		verifyTLS = *in.VerifyTLS
	}
	res, err := m.fetchClawbotQRCode(c.Request.Context(), apiBase, verifyTLS)
	if err != nil {
		response.FailError(c, response.System, err)
		return
	}
	response.OK(c, res)
}

func (m *Module) clawbotQRCodeStatus(c *gin.Context) {
	if !auth.RequireAdminSession(c) {
		return
	}
	qrcode := strings.TrimSpace(c.Query("qrcode"))
	if qrcode == "" {
		response.FailEvent(c, response.Invalid, "alert.qr_id_required")
		return
	}
	apiBase := clawbotBaseURL(c.Query("apiBase"))
	if err := validateHTTPChannelURL(apiBase); err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	verifyTLS := c.Query("verifyTLS") != "false"
	res, err := m.pollClawbotQRCodeStatus(c.Request.Context(), apiBase, qrcode, verifyTLS)
	if err != nil {
		response.FailError(c, response.System, err)
		return
	}
	response.OK(c, res)
}

func (m *Module) clawbotSyncSession(c *gin.Context) {
	if !auth.RequireAdminSession(c) {
		return
	}
	var in struct {
		ChannelID string `json:"channelId"`
		BotToken  string `json:"botToken"`
		ChatID    string `json:"chatId"`
		APIBase   string `json:"apiBase"`
		VerifyTLS *bool  `json:"verifyTLS"`
	}
	if !response.Bind(c, &in) {
		return
	}
	var item channel
	var settings channelSettings
	if id := strings.TrimSpace(in.ChannelID); id != "" {
		if err := m.db.WithContext(c.Request.Context()).First(&item, "id = ? AND kind = ?", id, "weixin_clawbot").Error; err == nil {
			if loaded, derr := item.readSettings(m.cfg.AESKey); derr == nil {
				settings = loaded
			}
		}
	}
	apiBase := clawbotBaseURL(in.APIBase)
	if strings.TrimSpace(in.APIBase) == "" && settings.APIBase != "" {
		apiBase = clawbotBaseURL(settings.APIBase)
	}
	if err := validateHTTPChannelURL(apiBase); err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	botToken := strings.TrimSpace(in.BotToken)
	if botToken == "" {
		if settings.BotToken != "" && strings.TrimSpace(in.APIBase) != "" && apiBase != clawbotBaseURL(settings.APIBase) {
			response.FailEvent(c, response.Invalid, "alert.bot_token_required")
			return
		}
		botToken = settings.BotToken
	}
	if botToken == "" {
		response.FailEvent(c, response.Invalid, "alert.bot_token_required")
		return
	}
	chatID := strings.TrimSpace(in.ChatID)
	if chatID == "" {
		chatID = settings.ChatID
	}
	verifyTLS := true
	if in.VerifyTLS != nil {
		verifyTLS = *in.VerifyTLS
	} else if settings.BotToken != "" {
		verifyTLS = settings.VerifyTLS
	}
	res, err := m.fetchClawbotSession(c.Request.Context(), apiBase, botToken, settings.SyncCursor, chatID, verifyTLS, 5*time.Second)
	if err != nil {
		response.FailError(c, response.System, err)
		return
	}
	if item.ID != "" && (res.ContextToken != "" || res.SyncCursor != settings.SyncCursor) {
		if res.ContextToken != "" {
			settings.ContextToken = res.ContextToken
		}
		if res.SyncCursor != "" {
			settings.SyncCursor = res.SyncCursor
		}
		if settings.ChatID == "" && res.UserID != "" {
			settings.ChatID = res.UserID
		}
		m.persistClawbotSettings(c.Request.Context(), item, settings)
	}
	response.OK(c, res)
}

func (m *Module) listChannels(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	var items []channel
	if err := m.db.WithContext(c.Request.Context()).Order("created_at, id").Find(&items).Error; err != nil {
		response.FailEvent(c, response.System, "api.failed_to_read_alarm_channels")
		return
	}
	list := make([]channelDTO, 0, len(items))
	showWebhookAddress := auth.Current(c).IsAdminSession()
	for _, item := range items {
		settings, err := item.readSettings(m.cfg.AESKey)
		if err != nil {
			response.FailError(c, response.System, err)
			return
		}
		dto := item.dto(settings)
		// Webhook 的地址、请求参数与请求头可能包含令牌，仅向管理员返回以便列表展示和编辑回显。
		if showWebhookAddress && item.Kind == "webhook" {
			dto.WebhookAddress = settings.URL
			if settings.RawParams != "" {
				dto.Params = settings.RawParams
			} else if settings.Params != nil {
				if formatted, err := json.MarshalIndent(settings.Params, "", "  "); err == nil {
					dto.Params = string(formatted)
				}
			}
			if len(settings.Headers) > 0 {
				if formatted, err := json.MarshalIndent(settings.Headers, "", "  "); err == nil {
					dto.Headers = string(formatted)
				}
			}
		}
		if showWebhookAddress && item.Kind == "telegram" {
			dto.BotToken = settings.BotToken
		}
		if showWebhookAddress && (item.Kind == "wecom" || item.Kind == "dingtalk" || item.Kind == "feishu") {
			dto.WebhookAddress = settings.URL
			if item.Kind == "dingtalk" || item.Kind == "feishu" {
				dto.SignSecret = settings.SignSecret
			}
		}
		if showWebhookAddress && item.Kind == "weixin_clawbot" {
			dto.BotToken = settings.BotToken
			dto.ContextToken = settings.ContextToken
		}
		list = append(list, dto)
	}
	response.OK(c, gin.H{"list": list})
}

func (m *Module) saveChannel(c *gin.Context) {
	if !auth.RequireAdminSession(c) {
		return
	}
	var in channelDTO
	if !response.Bind(c, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	c.Set("panel.auditName", in.Name)
	if in.Name == "" || len([]rune(in.Name)) > 80 || strings.IndexFunc(in.Name, unicode.IsControl) >= 0 {
		response.FailEvent(c, response.Invalid, "api.channel_name_must_be_1_to_80")
		return
	}

	id := c.Param("id")
	if provider, ok := strings.CutPrefix(in.Kind, "plugin:"); ok && id == "" && (m.providers == nil || !m.providers.NotificationProviderReady(provider)) {
		response.FailEvent(c, response.Invalid, "api.notifier_channel_plugin_not_running")
		return
	}
	var item channel
	var settings channelSettings
	var inputErr error
	err := m.db.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		if id == "" {
			item.ID, item.Kind = store.ID(), in.Kind
		} else {
			if err := tx.First(&item, "id = ?", id).Error; err != nil {
				return err
			}
			if in.Kind != "" && in.Kind != item.Kind {
				inputErr = localize.Error("error.channel_type_cannot_be_modified")
				return inputErr
			}
			var err error
			settings, err = item.readSettings(m.cfg.AESKey)
			if err != nil {
				return err
			}
		}

		if strings.HasPrefix(item.Kind, "plugin:") {
			target := strings.TrimSpace(in.Target)
			if len(target) > 256 || strings.IndexFunc(target, unicode.IsControl) >= 0 {
				inputErr = localize.Error("error.notified_target_invalid")
			}
			settings = channelSettings{Target: target}
		} else {
			settings, inputErr = in.settings(item.Kind, settings)
		}
		if inputErr != nil {
			return inputErr
		}
		payload, err := json.Marshal(settings)
		if err != nil {
			return err
		}
		item.Secret, err = store.Encrypt(m.cfg.AESKey, string(payload))
		if err != nil {
			return err
		}
		item.Name, item.Enabled, item.IsDefault = in.Name, in.Enabled, in.IsDefault
		if item.IsDefault {
			if err := tx.Model(&channel{}).Where("kind = ? AND id <> ? AND is_default = ?", item.Kind, item.ID, true).
				Update("is_default", false).Error; err != nil {
				return err
			}
		}
		if id == "" {
			return tx.Create(&item).Error
		}
		return tx.Model(&item).Select("name", "enabled", "is_default", "secret").Updates(item).Error
	})
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		response.FailEvent(c, response.NotFound, "api.there_s_no_police_channel")
	case inputErr != nil:
		response.FailError(c, response.Invalid, inputErr)
	case err != nil:
		response.FailEvent(c, response.System, "api.failed_to_save_alarm_channels")
	default:
		response.OK(c, item.dto(settings))
	}
}

func (m *Module) deleteChannel(c *gin.Context) {
	if !auth.RequireAdminSession(c) {
		return
	}
	id := c.Param("id")
	referenced := localize.Error("error.the_alarm_channels_are_still_used_according")
	err := m.db.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		var count int64
		if err := tx.Model(&ruleChannel{}).Where("channel_id = ?", id).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return referenced
		}
		var existing channel
		_ = tx.First(&existing, "id = ?", id).Error
		if existing.Name != "" {
			c.Set("panel.auditName", existing.Name)
		}
		result := tx.Delete(&channel{}, "id = ?", id)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		return nil
	})
	switch {
	case errors.Is(err, referenced):
		response.FailError(c, response.Conflict, err)
	case errors.Is(err, gorm.ErrRecordNotFound):
		response.FailEvent(c, response.NotFound, "api.there_s_no_police_channel")
	case err != nil:
		response.FailEvent(c, response.System, "api.failed_to_delete_alarm_channel")
	default:
		response.OK(c, nil)
	}
}

func (m *Module) testChannel(c *gin.Context) {
	if !auth.RequireAdminSession(c) {
		return
	}
	var item channel
	if err := m.db.WithContext(c.Request.Context()).First(&item, "id = ?", c.Param("id")).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			response.FailEvent(c, response.NotFound, "api.there_s_no_police_channel")
		} else {
			response.FailEvent(c, response.System, "api.failed_to_read_alarm_channels")
		}
		return
	}
	c.Set("panel.auditName", item.Name)
	title := localize.New("alert.channel_test.title")
	locale := localize.FromRequest(c.Request)
	err := m.send(localize.WithLocale(c.Request.Context(), locale), item, localize.Encode(title), localize.Encode(localize.New("alert.channel_test.body")))
	if logErr := m.writeDelivery("", localize.Encode(title), item, err); logErr != nil {
		response.FailEvent(c, response.System, "api.failed_to_record_alarm_test_results")
		return
	}
	if err != nil {
		response.OK(c, gin.H{"success": false, "error": locale.RenderError(err)})
		return
	}
	response.OK(c, gin.H{"success": true})
}
