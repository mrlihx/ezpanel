package domain

import (
	"context"
	"encoding/json"
	"ezpanel/internal/localize"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type dnspodClient struct {
	http       *http.Client
	loginToken string
	baseURL    string
}

func newDNSPodClient(httpClient *http.Client, tokenID, token string) *dnspodClient {
	return &dnspodClient{
		http:       httpClient,
		loginToken: strings.TrimSpace(tokenID) + "," + strings.TrimSpace(token),
		baseURL:    "https://dnsapi.cn",
	}
}

type dnspodStatus struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// flexString 兼容 DNSPod API 同一个字段有时返回数字有时返回字符串的情况。
type flexString string

func (f *flexString) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "" || s == "null" {
		*f = ""
		return nil
	}
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		var unquoted string
		if err := json.Unmarshal(b, &unquoted); err != nil {
			return err
		}
		*f = flexString(unquoted)
		return nil
	}
	*f = flexString(s)
	return nil
}

func (f flexString) Int() int {
	n, _ := strconv.Atoi(strings.TrimSpace(string(f)))
	return n
}

func (c *dnspodClient) post(ctx context.Context, endpoint string, extra map[string]string, out any, okCodes ...string) (string, error) {
	form := url.Values{}
	form.Set("login_token", c.loginToken)
	form.Set("format", "json")
	form.Set("lang", "cn")
	for k, v := range extra {
		form.Set(k, v)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "EzPanel/1.0 (panel@ezpanel.local)")
	resp, err := c.http.Do(req)
	if err != nil {
		return "", localize.Wrap("domain.provider.request", 1, localize.New("domain.provider.dnspod"), err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return "", err
	}
	var head struct {
		Status dnspodStatus `json:"status"`
	}
	if err := json.Unmarshal(data, &head); err != nil {
		return "", localize.Error("domain.provider.http", localize.New("domain.provider.dnspod"), resp.StatusCode)
	}
	code := strings.TrimSpace(head.Status.Code)
	allowed := code == "1"
	if !allowed {
		for _, ok := range okCodes {
			if code == ok {
				allowed = true
				break
			}
		}
	}
	if !allowed {
		msg := strings.TrimSpace(head.Status.Message)
		if msg == "" {
			msg = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		return code, localize.Error("domain.provider.error", localize.New("domain.provider.dnspod"), code, msg)
	}
	if out != nil && code == "1" {
		if err := json.Unmarshal(data, out); err != nil {
			return code, localize.Wrap("domain.provider.decode", 1, localize.New("domain.provider.dnspod"), err)
		}
	}
	return code, nil
}

func (c *dnspodClient) Test(ctx context.Context) error {
	// code "9" 表示域名列表为空，也说明 Token 认证成功。
	_, err := c.post(ctx, "/Domain.List", map[string]string{"offset": "0", "length": "1"}, nil, "9")
	return err
}

func (c *dnspodClient) ListZones(ctx context.Context) ([]remoteZone, error) {
	var out []remoteZone
	for offset := 0; offset < 2000; offset += 100 {
		var resp struct {
			Domains []struct {
				ID      flexString `json:"id"`
				Name    string     `json:"name"`
				Status  string     `json:"status"`
				Records flexString `json:"records"`
			} `json:"domains"`
		}
		code, err := c.post(ctx, "/Domain.List", map[string]string{
			"offset": strconv.Itoa(offset),
			"length": "100",
		}, &resp, "9")
		if err != nil {
			return nil, err
		}
		if code == "9" || len(resp.Domains) == 0 {
			break
		}
		for _, d := range resp.Domains {
			st := "active"
			switch strings.ToLower(strings.TrimSpace(d.Status)) {
			case "pause":
				st = "paused"
			case "disable":
				st = "disabled"
			}
			out = append(out, remoteZone{
				RemoteID:    string(d.ID),
				Domain:      strings.ToLower(strings.TrimSpace(d.Name)),
				Status:      st,
				RecordCount: d.Records.Int(),
			})
		}
		if len(resp.Domains) < 100 {
			break
		}
	}
	return out, nil
}

func (c *dnspodClient) ListRecords(ctx context.Context, zone HostedDomain) ([]DNSRecord, error) {
	var out []DNSRecord
	for offset := 0; offset < 3000; offset += 100 {
		var resp struct {
			Records []struct {
				ID        flexString `json:"id"`
				Name      string     `json:"name"`
				Type      string     `json:"type"`
				Line      string     `json:"line"`
				Value     string     `json:"value"`
				MX        flexString `json:"mx"`
				TTL       flexString `json:"ttl"`
				Remark    string     `json:"remark"`
				Enabled   flexString `json:"enabled"`
				UpdatedOn string     `json:"updated_on"`
			} `json:"records"`
		}
		// code "10" 表示记录列表为空。
		code, err := c.post(ctx, "/Record.List", map[string]string{
			"domain": zone.Domain,
			"offset": strconv.Itoa(offset),
			"length": "100",
		}, &resp, "10")
		if err != nil {
			return nil, err
		}
		if code == "10" || len(resp.Records) == 0 {
			break
		}
		for _, r := range resp.Records {
			st := "enabled"
			if string(r.Enabled) == "0" {
				st = "disabled"
			}
			out = append(out, DNSRecord{
				ID:        string(r.ID),
				Host:      r.Name,
				Type:      strings.ToUpper(r.Type),
				Line:      r.Line,
				Value:     r.Value,
				MX:        r.MX.Int(),
				TTL:       r.TTL.Int(),
				Remark:    r.Remark,
				Status:    st,
				UpdatedAt: r.UpdatedOn,
			})
		}
		if len(resp.Records) < 100 {
			break
		}
	}
	return out, nil
}

func (c *dnspodClient) CreateRecord(ctx context.Context, zone HostedDomain, rec DNSRecordInput) (DNSRecord, error) {
	recType := strings.ToUpper(strings.TrimSpace(rec.Type))
	host := strings.TrimSpace(rec.Host)
	if host == "" {
		host = "@"
	}
	line := strings.TrimSpace(rec.Line)
	if line == "" || line == "default" {
		line = "默认"
	}
	ttl := rec.TTL
	if ttl <= 0 {
		ttl = 600
	}
	params := map[string]string{
		"domain":      zone.Domain,
		"sub_domain":  host,
		"record_type": recType,
		"record_line": line,
		"value":       strings.TrimSpace(rec.Value),
		"ttl":         strconv.Itoa(ttl),
	}
	mx := 0
	if recType == "MX" {
		mx = rec.MX
		if mx <= 0 {
			mx = 10
		}
		params["mx"] = strconv.Itoa(mx)
	}
	var resp struct {
		Record struct {
			ID flexString `json:"id"`
		} `json:"record"`
	}
	if _, err := c.post(ctx, "/Record.Create", params, &resp); err != nil {
		return DNSRecord{}, err
	}
	recordID := string(resp.Record.ID)
	remark := strings.TrimSpace(rec.Remark)
	if remark != "" && recordID != "" {
		_, _ = c.post(ctx, "/Record.Remark", map[string]string{
			"domain":    zone.Domain,
			"record_id": recordID,
			"remark":    remark,
		}, nil)
	}
	return DNSRecord{
		ID:        recordID,
		Host:      host,
		Type:      recType,
		Line:      line,
		Value:     strings.TrimSpace(rec.Value),
		MX:        mx,
		TTL:       ttl,
		Remark:    remark,
		Status:    "enabled",
		UpdatedAt: time.Now().Format("2006-01-02 15:04:05"),
	}, nil
}

func (c *dnspodClient) UpdateRecord(ctx context.Context, zone HostedDomain, recordID string, rec DNSRecordInput) (DNSRecord, error) {
	recType := strings.ToUpper(strings.TrimSpace(rec.Type))
	host := strings.TrimSpace(rec.Host)
	if host == "" {
		host = "@"
	}
	line := strings.TrimSpace(rec.Line)
	if line == "" || line == "default" {
		line = "默认"
	}
	ttl := rec.TTL
	if ttl <= 0 {
		ttl = 600
	}
	status := "enable"
	dtoStatus := "enabled"
	if rec.Status == "disabled" {
		status = "disable"
		dtoStatus = "disabled"
	}
	params := map[string]string{
		"domain":      zone.Domain,
		"record_id":   recordID,
		"sub_domain":  host,
		"record_type": recType,
		"record_line": line,
		"value":       strings.TrimSpace(rec.Value),
		"ttl":         strconv.Itoa(ttl),
		"status":      status,
	}
	mx := 0
	if recType == "MX" {
		mx = rec.MX
		if mx <= 0 {
			mx = 10
		}
		params["mx"] = strconv.Itoa(mx)
	}
	if _, err := c.post(ctx, "/Record.Modify", params, nil); err != nil {
		return DNSRecord{}, err
	}
	remark := strings.TrimSpace(rec.Remark)
	_, _ = c.post(ctx, "/Record.Remark", map[string]string{
		"domain":    zone.Domain,
		"record_id": recordID,
		"remark":    remark,
	}, nil)
	return DNSRecord{
		ID:        recordID,
		Host:      host,
		Type:      recType,
		Line:      line,
		Value:     strings.TrimSpace(rec.Value),
		MX:        mx,
		TTL:       ttl,
		Remark:    remark,
		Status:    dtoStatus,
		UpdatedAt: time.Now().Format("2006-01-02 15:04:05"),
	}, nil
}

func (c *dnspodClient) DeleteRecord(ctx context.Context, zone HostedDomain, recordID string) error {
	_, err := c.post(ctx, "/Record.Remove", map[string]string{
		"domain":    zone.Domain,
		"record_id": recordID,
	}, nil)
	return err
}

func (c *dnspodClient) SetRecordStatus(ctx context.Context, zone HostedDomain, recordID string, enabled bool) error {
	st := "enable"
	if !enabled {
		st = "disable"
	}
	_, err := c.post(ctx, "/Record.Status", map[string]string{
		"domain":    zone.Domain,
		"record_id": recordID,
		"status":    st,
	}, nil)
	return err
}
