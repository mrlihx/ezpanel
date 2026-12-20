package alerts

import (
	"context"
	"errors"
	"ezpanel/internal/localize"
	"html"
	"net"
	"os"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"ezpanel/internal/response"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type notificationTemplate struct {
	Kind      string    `json:"kind" gorm:"primaryKey"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func (notificationTemplate) TableName() string { return "alert_templates" }

type templatePayload struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

const defaultEmailBodyTemplate = `<!DOCTYPE html>
<html lang="zh-CN">
<head><meta charset="UTF-8" /></head>
<body style="margin:0;padding:24px;background:#f3f5f8;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,'Helvetica Neue',Arial,sans-serif;color:#1f2937;">
  <table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="max-width:600px;margin:0 auto;background:#ffffff;border-radius:12px;overflow:hidden;border:1px solid #e5e7eb;box-shadow:0 4px 16px rgba(15,23,42,0.06);">
    <tr>
      <td style="padding:20px 24px;background:linear-gradient(135deg,#166534 0%,#15803d 100%);color:#ffffff;">
        <div style="font-size:12px;letter-spacing:0.08em;text-transform:uppercase;opacity:0.85;">{{panel}} 告警通知</div>
        <div style="margin-top:6px;font-size:18px;font-weight:600;line-height:1.4;">{{title}}</div>
      </td>
    </tr>
    <tr>
      <td style="padding:20px 24px;">
        <table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="border-collapse:collapse;font-size:13px;color:#4b5563;margin-bottom:16px;">
          <tr>
            <td style="padding:6px 0;width:84px;color:#6b7280;">主机名称</td>
            <td style="padding:6px 0;color:#111827;font-weight:500;">{{host}}</td>
          </tr>
          <tr>
            <td style="padding:6px 0;color:#6b7280;">服务器 IP</td>
            <td style="padding:6px 0;color:#111827;font-family:ui-monospace,SFMono-Regular,Menlo,monospace;">{{ip}}</td>
          </tr>
          <tr>
            <td style="padding:6px 0;color:#6b7280;">触发时间</td>
            <td style="padding:6px 0;color:#111827;font-family:ui-monospace,SFMono-Regular,Menlo,monospace;">{{time}}</td>
          </tr>
        </table>
        <div style="padding:14px 16px;background:#f8fafc;border-left:4px solid #16a34a;border-radius:6px;font-size:14px;line-height:1.7;color:#1f2937;word-break:break-word;">
          {{message}}
        </div>
      </td>
    </tr>
    <tr>
      <td style="padding:12px 24px;background:#f9fafb;border-top:1px solid #f1f5f9;font-size:12px;color:#9ca3af;">
        此邮件由 {{panel}} 自动发送，请勿直接回复。
      </td>
    </tr>
  </table>
</body>
</html>`

const defaultWebhookTitleTemplate = "[EzPanel] {{title}}"

const defaultWebhookBodyTemplate = `【{{title}}】
主机：{{host}} ({{ip}})
时间：{{time}}
详情：{{message}}`

const defaultMarkdownBodyTemplate = `- 主机：{{host}} ({{ip}})
- 时间：{{time}}
- 详情：{{message}}`

func isValidTemplateKind(kind string) bool {
	switch kind {
	case "email", "webhook", "telegram", "wecom", "dingtalk", "feishu", "weixin_clawbot":
		return true
	default:
		return false
	}
}

func defaultNotificationTemplate(kind string, locale localize.Locale) notificationTemplate {
	text := func(key string) string { return locale.Render(localize.New("alert.template." + key)) }
	plain := strings.NewReplacer("主机：", text("host"), "时间：", text("time"), "详情：", text("details"), "【", text("title_open"), "】", text("title_close"))
	switch kind {
	case "email":
		return notificationTemplate{
			Kind: kind, Title: text("email_subject") + " {{title}}",
			Body: strings.NewReplacer(
				"zh-CN", text("language"),
				"告警通知", text("header"),
				"主机名称", text("host_name"),
				"服务器 IP", text("server_ip"),
				"触发时间", text("trigger_time"),
				"此邮件由 {{panel}} 自动发送，请勿直接回复。", text("footer"),
			).Replace(defaultEmailBodyTemplate),
		}
	case "webhook", "telegram", "weixin_clawbot":
		return notificationTemplate{Kind: kind, Title: defaultWebhookTitleTemplate, Body: plain.Replace(defaultWebhookBodyTemplate)}
	case "wecom", "dingtalk", "feishu":
		return notificationTemplate{Kind: kind, Title: defaultWebhookTitleTemplate, Body: plain.Replace(defaultMarkdownBodyTemplate)}
	default:
		return notificationTemplate{Kind: kind, Title: "{{title}}", Body: "{{message}}"}
	}
}

func (m *Module) initTemplates() {
	if m.db == nil {
		return
	}
	_ = m.db.AutoMigrate(&notificationTemplate{})
}

func (m *Module) templateRoutes(r *gin.RouterGroup) {
	r.GET("/templates", m.getTemplates)
	r.PUT("/templates/:kind", m.saveTemplate)
	r.POST("/templates/:kind/reset", m.resetTemplate)
}

func (m *Module) loadTemplate(ctx context.Context, kind string, locale localize.Locale) notificationTemplate {
	def := defaultNotificationTemplate(kind, locale)
	if m == nil || m.db == nil {
		return def
	}
	var row notificationTemplate
	err := m.db.WithContext(ctx).First(&row, "kind = ?", kind).Error
	if err != nil {
		return def
	}
	// 历史版本可能把内置模板原样存进了数据库。
	zh := defaultNotificationTemplate(kind, localize.Chinese)
	en := defaultNotificationTemplate(kind, localize.English)
	if strings.TrimSpace(row.Title) == "" || row.Title == zh.Title || row.Title == en.Title {
		row.Title = def.Title
	}
	if strings.TrimSpace(row.Body) == "" || row.Body == zh.Body || row.Body == en.Body {
		row.Body = def.Body
	}
	return row
}

func (m *Module) getTemplates(c *gin.Context) {
	ctx := c.Request.Context()
	locale := localize.FromRequest(c.Request)
	kinds := []string{"email", "webhook", "telegram", "wecom", "dingtalk", "feishu", "weixin_clawbot"}
	res := gin.H{}
	defaults := gin.H{}
	for _, k := range kinds {
		res[k] = m.loadTemplate(ctx, k, locale)
		defaults[k] = defaultNotificationTemplate(k, locale)
	}
	res["defaults"] = defaults
	response.OK(c, res)
}

func (m *Module) saveTemplate(c *gin.Context) {
	kind := c.Param("kind")
	if !isValidTemplateKind(kind) {
		response.FailEvent(c, response.Invalid, "error.the_type_of_alarm_channel_is_not")
		return
	}
	var in templatePayload
	if !response.Bind(c, &in) {
		return
	}
	in.Title = strings.TrimSpace(in.Title)
	in.Body = strings.TrimSpace(in.Body)
	if in.Title == "" || utf8.RuneCountInString(in.Title) > 200 || strings.IndexFunc(in.Title, unicode.IsControl) >= 0 {
		response.FailEvent(c, response.Invalid, "alert.template_title_invalid")
		return
	}
	if in.Body == "" || len(in.Body) > 32<<10 {
		response.FailEvent(c, response.Invalid, "alert.template_body_invalid")
		return
	}
	row := notificationTemplate{
		Kind:      kind,
		Title:     in.Title,
		Body:      in.Body,
		UpdatedAt: time.Now().UTC(),
	}
	if err := m.db.WithContext(c.Request.Context()).Save(&row).Error; err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	response.OK(c, row)
}

func (m *Module) resetTemplate(c *gin.Context) {
	kind := c.Param("kind")
	if !isValidTemplateKind(kind) {
		response.FailEvent(c, response.Invalid, "error.the_type_of_alarm_channel_is_not")
		return
	}
	if err := m.db.WithContext(c.Request.Context()).Delete(&notificationTemplate{}, "kind = ?", kind).Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		response.Fail(c, response.Internal, "")
		return
	}
	response.OK(c, defaultNotificationTemplate(kind, localize.FromRequest(c.Request)))
}

func (m *Module) templateContext(ctx context.Context) (host, ip, ts, panel string) {
	host, _ = os.Hostname()
	if strings.TrimSpace(host) == "" {
		host = "localhost"
	}
	if m != nil && m.publicIP != nil {
		ip = strings.TrimSpace(m.publicIP(ctx))
	}
	if ip == "" {
		ip = firstLocalIPv4()
	}
	if ip == "" {
		ip = "127.0.0.1"
	}
	ts = time.Now().Format("2006-01-02 15:04:05")
	panel = "EzPanel"
	return host, ip, ts, panel
}

func firstLocalIPv4() string {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return ""
	}
	for _, addr := range addrs {
		ipNet, ok := addr.(*net.IPNet)
		if !ok || ipNet.IP == nil || ipNet.IP.IsLoopback() {
			continue
		}
		if v4 := ipNet.IP.To4(); v4 != nil {
			return v4.String()
		}
	}
	return ""
}

func isHTMLTemplate(body string) bool {
	lower := strings.ToLower(strings.TrimSpace(body))
	return strings.Contains(lower, "<html") || strings.Contains(lower, "<body") || strings.Contains(lower, "<table") || strings.Contains(lower, "<div")
}

func (m *Module) renderNotification(ctx context.Context, kind, title, message string) (string, string, bool) {
	if !isValidTemplateKind(kind) {
		return title, message, false
	}
	tpl := m.loadTemplate(ctx, kind, localize.InContext(ctx))
	host, ip, ts, panel := m.templateContext(ctx)
	plainReplacer := strings.NewReplacer(
		"{{title}}", title,
		"{{message}}", message,
		"{{host}}", host,
		"{{ip}}", ip,
		"{{time}}", ts,
		"{{panel}}", panel,
	)
	renderedTitle := plainReplacer.Replace(tpl.Title)
	if kind == "email" && isHTMLTemplate(tpl.Body) {
		htmlMessage := strings.ReplaceAll(html.EscapeString(message), "\r\n", "\n")
		htmlMessage = strings.ReplaceAll(htmlMessage, "\n", "<br/>")
		htmlReplacer := strings.NewReplacer(
			"{{title}}", html.EscapeString(title),
			"{{message}}", htmlMessage,
			"{{host}}", html.EscapeString(host),
			"{{ip}}", html.EscapeString(ip),
			"{{time}}", html.EscapeString(ts),
			"{{panel}}", html.EscapeString(panel),
		)
		return renderedTitle, htmlReplacer.Replace(tpl.Body), true
	}
	return renderedTitle, plainReplacer.Replace(tpl.Body), false
}
