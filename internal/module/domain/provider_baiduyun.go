package domain

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"ezpanel/internal/localize"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	baiduDNSEndpoint = "https://dns.baidubce.com"
	baiduDNSHost     = "dns.baidubce.com"
)

type baiduYunClient struct {
	httpClient *http.Client
	ak         string
	sk         string
	endpoint   string
	host       string
	now        func() time.Time
}

func newBaiduYunClient(httpClient *http.Client, ak, sk string) *baiduYunClient {
	return &baiduYunClient{
		httpClient: httpClient,
		ak:         strings.TrimSpace(ak),
		sk:         strings.TrimSpace(sk),
		endpoint:   baiduDNSEndpoint,
		host:       baiduDNSHost,
		now:        time.Now,
	}
}

func bceClientToken() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func (c *baiduYunClient) signBCE(method, path string, query url.Values, ts time.Time) string {
	timestamp := ts.UTC().Format("2006-01-02T15:04:05Z")
	authPrefix := fmt.Sprintf("bce-auth-v1/%s/%s/1800", c.ak, timestamp)
	signingKey := hex.EncodeToString(hmacSHA256([]byte(c.sk), authPrefix))

	canonicalURI := canonicalPathRFC3986(path, false)
	canonicalQuery := canonicalQueryRFC3986(query)
	canonicalHeaders := "host:" + rfc3986Escape(c.host)

	canonicalRequest := strings.Join([]string{
		method,
		canonicalURI,
		canonicalQuery,
		canonicalHeaders,
	}, "\n")

	signature := hex.EncodeToString(hmacSHA256([]byte(signingKey), canonicalRequest))
	return authPrefix + "/host/" + signature
}

func (c *baiduYunClient) do(ctx context.Context, method, path string, query url.Values, body any, out any) error {
	var payload []byte
	if body != nil {
		var err error
		payload, err = json.Marshal(body)
		if err != nil {
			return err
		}
	}
	nowFn := c.now
	if nowFn == nil {
		nowFn = time.Now
	}
	authHeader := c.signBCE(method, path, query, nowFn())

	reqURL := c.endpoint + path
	if qs := canonicalQueryRFC3986(query); qs != "" {
		reqURL += "?" + qs
	}
	var bodyReader io.Reader
	if len(payload) > 0 {
		bodyReader = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, reqURL, bodyReader)
	if err != nil {
		return err
	}
	req.Host = c.host
	req.Header.Set("Authorization", authHeader)
	if len(payload) > 0 {
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return localize.Wrap("domain.provider.request", 1, localize.New("domain.provider.baiduyun"), err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return localize.Wrap("domain.provider.read", 1, localize.New("domain.provider.baiduyun"), err)
	}
	if resp.StatusCode >= 400 {
		var apiErr struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		}
		if json.Unmarshal(raw, &apiErr) == nil && apiErr.Message != "" {
			return localize.Error("domain.provider.error", localize.New("domain.provider.baiduyun"), apiErr.Code, apiErr.Message)
		}
		return localize.Error("domain.provider.http_detail", localize.New("domain.provider.baiduyun"), resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return localize.Wrap("domain.provider.decode", 1, localize.New("domain.provider.baiduyun"), err)
		}
	}
	return nil
}

func (c *baiduYunClient) Test(ctx context.Context) error {
	return c.do(ctx, http.MethodGet, "/v1/dns/zone", url.Values{"maxKeys": {"1"}}, nil, nil)
}

type bceFlexID string

func (id *bceFlexID) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		*id = ""
		return nil
	}
	if strings.HasPrefix(trimmed, `"`) {
		var s string
		if err := json.Unmarshal(data, &s); err != nil {
			return err
		}
		*id = bceFlexID(s)
		return nil
	}
	*id = bceFlexID(trimmed)
	return nil
}

func (c *baiduYunClient) ListZones(ctx context.Context) ([]remoteZone, error) {
	var out []remoteZone
	marker := ""
	for page := 0; page < 50; page++ {
		q := url.Values{"maxKeys": {"1000"}}
		if marker != "" {
			q.Set("marker", marker)
		}
		var resp struct {
			IsTruncated bool   `json:"isTruncated"`
			NextMarker  string `json:"nextMarker"`
			Zones       []struct {
				ID     bceFlexID `json:"id"`
				Name   string    `json:"name"`
				Status string    `json:"status"`
			} `json:"zones"`
		}
		if err := c.do(ctx, http.MethodGet, "/v1/dns/zone", q, nil, &resp); err != nil {
			return nil, err
		}
		for _, item := range resp.Zones {
			status := "active"
			if strings.EqualFold(item.Status, "PAUSE") {
				status = "paused"
			} else if strings.EqualFold(item.Status, "DISABLE") {
				status = "disabled"
			}
			out = append(out, remoteZone{
				RemoteID: string(item.ID),
				Domain:   strings.ToLower(strings.TrimSuffix(strings.TrimSpace(item.Name), ".")),
				Status:   status,
			})
		}
		if !resp.IsTruncated || resp.NextMarker == "" {
			break
		}
		marker = resp.NextMarker
	}
	return out, nil
}

func baiduNormalizeLine(line string) string {
	line = strings.TrimSpace(line)
	switch {
	case line == "", line == "默认", strings.EqualFold(line, "default"):
		return "default"
	case line == "电信", strings.EqualFold(line, "telecom"), strings.EqualFold(line, "ct"):
		return "ct"
	case line == "联通", strings.EqualFold(line, "unicom"), strings.EqualFold(line, "cnc"):
		return "cnc"
	case line == "移动", strings.EqualFold(line, "mobile"), strings.EqualFold(line, "cmnet"):
		return "cmnet"
	case line == "教育网", strings.EqualFold(line, "edu"):
		return "edu"
	case line == "搜索引擎", strings.EqualFold(line, "search"):
		return "search"
	case line == "境外", strings.EqualFold(line, "oversea"), strings.EqualFold(line, "abroad"):
		// 百度云基础版未提供独立境外线路，回落为 default 避免接口报无效线路。
		return "default"
	default:
		return line
	}
}

func baiduDisplayLine(line string) string {
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "", "default":
		return "默认"
	case "ct":
		return "电信"
	case "cnc":
		return "联通"
	case "cmnet":
		return "移动"
	case "edu":
		return "教育网"
	case "search":
		return "搜索引擎"
	default:
		return line
	}
}

func (c *baiduYunClient) ListRecords(ctx context.Context, zone HostedDomain) ([]DNSRecord, error) {
	var out []DNSRecord
	marker := ""
	path := "/v1/dns/zone/" + url.PathEscape(zone.Domain) + "/record"
	for page := 0; page < 50; page++ {
		q := url.Values{"maxKeys": {"1000"}}
		if marker != "" {
			q.Set("marker", marker)
		}
		var resp struct {
			IsTruncated bool   `json:"isTruncated"`
			NextMarker  string `json:"nextMarker"`
			Records     []struct {
				ID          bceFlexID `json:"id"`
				RR          string    `json:"rr"`
				Type        string    `json:"type"`
				Value       string    `json:"value"`
				TTL         int       `json:"ttl"`
				Line        string    `json:"line"`
				Description string    `json:"description"`
				Priority    int       `json:"priority"`
				Status      string    `json:"status"`
			} `json:"records"`
		}
		if err := c.do(ctx, http.MethodGet, path, q, nil, &resp); err != nil {
			return nil, err
		}
		for _, r := range resp.Records {
			status := "enabled"
			if strings.EqualFold(r.Status, "pause") || strings.EqualFold(r.Status, "disable") || strings.EqualFold(r.Status, "disabled") {
				status = "disabled"
			}
			out = append(out, DNSRecord{
				ID:     string(r.ID),
				Host:   normalizeTCHost(r.RR, zone.Domain),
				Type:   strings.ToUpper(r.Type),
				Line:   baiduDisplayLine(r.Line),
				Value:  r.Value,
				MX:     r.Priority,
				TTL:    r.TTL,
				Remark: r.Description,
				Status: status,
			})
		}
		if !resp.IsTruncated || resp.NextMarker == "" {
			break
		}
		marker = resp.NextMarker
	}
	return out, nil
}

func (c *baiduYunClient) CreateRecord(ctx context.Context, zone HostedDomain, rec DNSRecordInput) (DNSRecord, error) {
	host := normalizeTCHost(rec.Host, zone.Domain)
	recType := strings.ToUpper(strings.TrimSpace(rec.Type))
	line := baiduNormalizeLine(rec.Line)
	ttl := rec.TTL
	if ttl <= 0 {
		ttl = 600
	}
	body := map[string]any{
		"rr":          host,
		"type":        recType,
		"value":       strings.TrimSpace(rec.Value),
		"ttl":         ttl,
		"line":        line,
		"description": strings.TrimSpace(rec.Remark),
	}
	if recType == "MX" {
		mx := rec.MX
		if mx <= 0 {
			mx = 10
		}
		body["priority"] = mx
	}
	path := "/v1/dns/zone/" + url.PathEscape(zone.Domain) + "/record"
	q := url.Values{"clientToken": {bceClientToken()}}
	var resp struct {
		ID bceFlexID `json:"id"`
	}
	if err := c.do(ctx, http.MethodPost, path, q, body, &resp); err != nil {
		return DNSRecord{}, err
	}
	recID := string(resp.ID)
	if recID == "" {
		// 百度云部分版本创建接口返回空 body，回查刚创建的记录 ID。
		if recs, err := c.ListRecords(ctx, zone); err == nil {
			for _, item := range recs {
				if strings.EqualFold(item.Host, host) && item.Type == recType && item.Value == strings.TrimSpace(rec.Value) {
					recID = item.ID
					break
				}
			}
		}
	}
	status := "enabled"
	if strings.EqualFold(rec.Status, "disabled") && recID != "" {
		if err := c.SetRecordStatus(ctx, zone, recID, false); err == nil {
			status = "disabled"
		}
	}
	return DNSRecord{
		ID:     recID,
		Host:   host,
		Type:   recType,
		Line:   baiduDisplayLine(line),
		Value:  strings.TrimSpace(rec.Value),
		MX:     rec.MX,
		TTL:    ttl,
		Remark: strings.TrimSpace(rec.Remark),
		Status: status,
	}, nil
}

func (c *baiduYunClient) UpdateRecord(ctx context.Context, zone HostedDomain, recordID string, rec DNSRecordInput) (DNSRecord, error) {
	host := normalizeTCHost(rec.Host, zone.Domain)
	recType := strings.ToUpper(strings.TrimSpace(rec.Type))
	line := baiduNormalizeLine(rec.Line)
	ttl := rec.TTL
	if ttl <= 0 {
		ttl = 600
	}
	body := map[string]any{
		"rr":          host,
		"type":        recType,
		"value":       strings.TrimSpace(rec.Value),
		"ttl":         ttl,
		"line":        line,
		"description": strings.TrimSpace(rec.Remark),
	}
	if recType == "MX" {
		mx := rec.MX
		if mx <= 0 {
			mx = 10
		}
		body["priority"] = mx
	}
	path := "/v1/dns/zone/" + url.PathEscape(zone.Domain) + "/record/" + url.PathEscape(recordID)
	q := url.Values{"clientToken": {bceClientToken()}}
	if err := c.do(ctx, http.MethodPut, path, q, body, nil); err != nil {
		return DNSRecord{}, err
	}
	status := "enabled"
	if strings.EqualFold(rec.Status, "disabled") {
		status = "disabled"
	}
	return DNSRecord{
		ID:     recordID,
		Host:   host,
		Type:   recType,
		Line:   baiduDisplayLine(line),
		Value:  strings.TrimSpace(rec.Value),
		MX:     rec.MX,
		TTL:    ttl,
		Remark: strings.TrimSpace(rec.Remark),
		Status: status,
	}, nil
}

func (c *baiduYunClient) DeleteRecord(ctx context.Context, zone HostedDomain, recordID string) error {
	path := "/v1/dns/zone/" + url.PathEscape(zone.Domain) + "/record/" + url.PathEscape(recordID)
	q := url.Values{"clientToken": {bceClientToken()}}
	return c.do(ctx, http.MethodDelete, path, q, nil, nil)
}

func (c *baiduYunClient) SetRecordStatus(ctx context.Context, zone HostedDomain, recordID string, enabled bool) error {
	path := "/v1/dns/zone/" + url.PathEscape(zone.Domain) + "/record/" + url.PathEscape(recordID)
	q := url.Values{"clientToken": {bceClientToken()}}
	if enabled {
		q.Set("enable", "")
	} else {
		q.Set("disable", "")
	}
	return c.do(ctx, http.MethodPut, path, q, nil, nil)
}
