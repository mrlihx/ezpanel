package cron

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"ezpanel/internal/localize"
	"ezpanel/internal/pathsafe"
	"ezpanel/internal/response"
	"ezpanel/internal/task"

	"github.com/gin-gonic/gin"
)

type urlParameter struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type urlSettings struct {
	URL       string         `json:"url,omitempty"`
	Method    string         `json:"urlMethod,omitempty"`
	UserAgent string         `json:"userAgent,omitempty"`
	Params    []urlParameter `json:"urlParams,omitempty"`
}

func (settings *urlSettings) validate() error {
	settings.URL = strings.TrimSpace(settings.URL)
	if _, err := parseURL(settings.URL); err != nil {
		return err
	}
	switch settings.Method {
	case "", http.MethodGet:
		settings.Method = http.MethodGet
		settings.Params = nil
	case http.MethodPost:
		size := 0
		for i := range settings.Params {
			p := &settings.Params[i]
			p.Name = strings.TrimSpace(p.Name)
			if p.Name == "" {
				return localize.Error("error.post_parameter_name_cannot_be_empty")
			}
			size += len(p.Name) + len(p.Value)
		}
		if len(settings.Params) > 100 || size > 64<<10 {
			return localize.Error("error.post_parameters_up_to_100_items_total")
		}
	default:
		return localize.Error("error.request_mode_only_supports_get_or_post")
	}
	settings.UserAgent = strings.TrimSpace(settings.UserAgent)
	if len(settings.UserAgent) > 1024 || strings.IndexFunc(settings.UserAgent, func(r rune) bool { return r < 32 || r == 127 }) >= 0 {
		return localize.Error("error.user_agent_shall_be_a_single_line")
	}
	return nil
}

type urlResult struct {
	StatusCode    int    `json:"statusCode"`
	DurationMs    int64  `json:"durationMs"`
	ResponseBytes int64  `json:"responseBytes"`
	Body          string `json:"body,omitempty"`
	Truncated     bool   `json:"truncated,omitempty"`
	Error         string `json:"error,omitempty"`
}

func (m *Module) testURL(c *gin.Context) {
	var settings urlSettings
	if !response.Bind(c, &settings) {
		return
	}
	if err := settings.validate(); err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	result, err := m.requestURL(c.Request.Context(), settings, true)
	if err != nil {
		result.Error = err.Error()
	}
	response.OK(c, result)
}

func parseURL(raw string) (*url.URL, error) {
	u, e := url.Parse(raw)
	if e != nil || len(raw) > 8192 || u.Host == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Opaque != "" || u.Fragment != "" || strings.Contains(u.Hostname(), "%") {
		return nil, localize.Error("error.url_is_a_http_https_address_without")
	}
	if p := u.Port(); p != "" {
		n, e := strconv.Atoi(p)
		if e != nil || n < 1 || n > 65535 {
			return nil, localize.Error("error.url_port_invalid")
		}
	}
	return u, nil
}
func safeURL(raw string) string {
	u, e := url.Parse(raw)
	if e != nil {
		return "URL任务"
	}
	u.User = nil
	u.RawQuery = ""
	u.Fragment = ""
	return u.String()
}
func (m *Module) visitURL(ctx context.Context, settings urlSettings, log *task.Log) (any, error) {
	result, err := m.requestURL(ctx, settings, false)
	if result.StatusCode != 0 {
		log.Event(localize.New("task.http_in_ms_response_bytes", fmt.Sprintf("%d", result.StatusCode), fmt.Sprintf("%d", result.DurationMs), fmt.Sprintf("%d", result.ResponseBytes)))
	}
	if err == nil && (result.StatusCode < 200 || result.StatusCode >= 300) {
		err = localize.Error("error.url_returns_non_2x_state")
	}
	return result, err
}

func (m *Module) requestURL(parent context.Context, settings urlSettings, preview bool) (result urlResult, err error) {
	u, e := parseURL(settings.URL)
	if e != nil {
		return result, e
	}
	started := time.Now()
	defer func() { result.DurationMs = time.Since(started).Milliseconds() }()
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	defer cancel()
	m.mu.Lock()
	portsFn := m.blockedPorts
	m.mu.Unlock()
	currentCfg := m.cfg.Current()
	transport := &http.Transport{
		Proxy:                 nil,
		DisableKeepAlives:     true,
		ResponseHeaderTimeout: 30 * time.Second,
		DialContext: pathsafe.NewSSRFDialContext(pathsafe.SSRFOptions{
			DialTimeout:       5 * time.Second,
			PanelPort:         currentCfg.Port,
			PanelOrigin:       currentCfg.PanelOrigin(""),
			PublicURL:         currentCfg.PublicURL,
			ExtraBlockedPorts: portsFn(),
			InvalidAddrError:  "error.url_address_invalid",
			ResolveFailError:  "error.url_domain_resolution_failed",
			LinkLocalError:    "error.disable_access_to_links_local_or_cloud",
			ManagementError:   "error.disable_access_to_this_panel_host_api",
		}),
	}
	defer transport.CloseIdleConnections()
	client := http.Client{Transport: transport, Timeout: 30 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) > 5 {
			return localize.Error("error.redirecting_more_than_five_times")
		}
		_, e := parseURL(req.URL.String())
		if e == nil && req.Method == http.MethodPost && (req.URL.Host != via[0].URL.Host || req.URL.Scheme != via[0].URL.Scheme) {
			return http.ErrUseLastResponse
		}
		return e
	}}
	method := settings.Method
	if method == "" {
		method = http.MethodGet
	}
	var body io.Reader
	if method == http.MethodPost {
		values := url.Values{}
		for _, p := range settings.Params {
			values.Add(p.Name, p.Value)
		}
		body = strings.NewReader(values.Encode())
	}
	request, e := http.NewRequestWithContext(ctx, method, u.String(), body)
	if e != nil {
		return result, localize.Error("error.url_requested_to_create_failed")
	}
	if method == http.MethodPost {
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if settings.UserAgent != "" {
		request.Header.Set("User-Agent", settings.UserAgent)
	}
	res, e := client.Do(request)
	if e != nil {
		return result, localize.Error("error.url_access_failed_check_address_security_limit")
	}
	defer res.Body.Close()
	result.StatusCode = res.StatusCode
	if preview {
		const limit = 64 << 10
		content, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
		result.ResponseBytes = int64(len(content))
		result.Truncated = len(content) > limit
		result.Body = strings.ToValidUTF8(string(content[:min(len(content), limit)]), "�")
		e = err
	} else {
		result.ResponseBytes, e = io.Copy(io.Discard, res.Body)
	}
	if e != nil {
		return result, localize.Error("error.response_incomplete_or_timed_out")
	}
	return result, nil
}
