package domain

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"ezpanel/internal/localize"

	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

type aliyunClient struct {
	http            *http.Client
	accessKeyID     string
	accessKeySecret string
	baseURL         string
}

func newAliyunClient(httpClient *http.Client, akID, akSecret string) *aliyunClient {
	return &aliyunClient{
		http:            httpClient,
		accessKeyID:     strings.TrimSpace(akID),
		accessKeySecret: strings.TrimSpace(akSecret),
		baseURL:         "https://alidns.aliyuncs.com/",
	}
}

func aliyunPercentEncode(s string) string {
	escaped := url.QueryEscape(s)
	escaped = strings.ReplaceAll(escaped, "+", "%20")
	escaped = strings.ReplaceAll(escaped, "*", "%2A")
	escaped = strings.ReplaceAll(escaped, "%7E", "~")
	return escaped
}

func aliyunNonce() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func (c *aliyunClient) call(ctx context.Context, action string, extra map[string]string, out any) error {
	params := map[string]string{
		"Action":           action,
		"Format":           "JSON",
		"Version":          "2015-01-09",
		"AccessKeyId":      c.accessKeyID,
		"SignatureMethod":  "HMAC-SHA1",
		"Timestamp":        time.Now().UTC().Format("2006-01-02T15:04:05Z"),
		"SignatureVersion": "1.0",
		"SignatureNonce":   aliyunNonce(),
	}
	for k, v := range extra {
		if v != "" {
			params[k] = v
		}
	}
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var canonical strings.Builder
	for i, k := range keys {
		if i > 0 {
			canonical.WriteByte('&')
		}
		canonical.WriteString(aliyunPercentEncode(k))
		canonical.WriteByte('=')
		canonical.WriteString(aliyunPercentEncode(params[k]))
	}
	stringToSign := "GET&%2F&" + aliyunPercentEncode(canonical.String())
	mac := hmac.New(sha1.New, []byte(c.accessKeySecret+"&"))
	_, _ = mac.Write([]byte(stringToSign))
	sig := base64.StdEncoding.EncodeToString(mac.Sum(nil))

	reqURL := c.baseURL + "?" + canonical.String() + "&Signature=" + aliyunPercentEncode(sig)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return localize.Wrap("domain.provider.request", 1, localize.New("domain.provider.aliyun"), err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return err
	}
	var errResp struct {
		Code    string `json:"Code"`
		Message string `json:"Message"`
	}
	_ = json.Unmarshal(data, &errResp)
	if errResp.Code != "" || resp.StatusCode >= 400 {
		if errResp.Message != "" {
			return localize.Error("domain.provider.error", localize.New("domain.provider.aliyun"), errResp.Code, errResp.Message)
		}
		return localize.Error("domain.provider.http", localize.New("domain.provider.aliyun"), resp.StatusCode)
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			return localize.Wrap("domain.provider.decode", 1, localize.New("domain.provider.aliyun"), err)
		}
	}
	return nil
}

func (c *aliyunClient) Test(ctx context.Context) error {
	return c.call(ctx, "DescribeDomains", map[string]string{
		"PageNumber": "1",
		"PageSize":   "1",
	}, nil)
}

func (c *aliyunClient) ListZones(ctx context.Context) ([]remoteZone, error) {
	var out []remoteZone
	for page := 1; page <= 20; page++ {
		var resp struct {
			TotalCount int `json:"TotalCount"`
			Domains    struct {
				Domain []struct {
					DomainID    string `json:"DomainId"`
					DomainName  string `json:"DomainName"`
					RecordCount int    `json:"RecordCount"`
				} `json:"Domain"`
			} `json:"Domains"`
		}
		if err := c.call(ctx, "DescribeDomains", map[string]string{
			"PageNumber": strconv.Itoa(page),
			"PageSize":   "100",
		}, &resp); err != nil {
			return nil, err
		}
		for _, d := range resp.Domains.Domain {
			out = append(out, remoteZone{
				RemoteID:    d.DomainID,
				Domain:      strings.ToLower(strings.TrimSpace(d.DomainName)),
				Status:      "active",
				RecordCount: d.RecordCount,
			})
		}
		if len(out) >= resp.TotalCount || len(resp.Domains.Domain) == 0 {
			break
		}
	}
	return out, nil
}

func aliyunLineToDisplay(line string) string {
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "", "default":
		return "default"
	default:
		return strings.TrimSpace(line)
	}
}

func (c *aliyunClient) ListRecords(ctx context.Context, zone HostedDomain) ([]DNSRecord, error) {
	var out []DNSRecord
	for page := 1; page <= 20; page++ {
		var resp struct {
			TotalCount    int `json:"TotalCount"`
			DomainRecords struct {
				Record []struct {
					RecordID        string `json:"RecordId"`
					RR              string `json:"RR"`
					Type            string `json:"Type"`
					Line            string `json:"Line"`
					Value           string `json:"Value"`
					Priority        int    `json:"Priority"`
					TTL             int    `json:"TTL"`
					Remark          string `json:"Remark"`
					Status          string `json:"Status"`
					UpdateTimestamp int64  `json:"UpdateTimestamp"`
					CreateTimestamp int64  `json:"CreateTimestamp"`
				} `json:"Record"`
			} `json:"DomainRecords"`
		}
		if err := c.call(ctx, "DescribeDomainRecords", map[string]string{
			"DomainName": zone.Domain,
			"PageNumber": strconv.Itoa(page),
			"PageSize":   "100",
		}, &resp); err != nil {
			return nil, err
		}
		for _, r := range resp.DomainRecords.Record {
			st := "enabled"
			if strings.EqualFold(r.Status, "DISABLE") {
				st = "disabled"
			}
			ts := r.UpdateTimestamp
			if ts == 0 {
				ts = r.CreateTimestamp
			}
			updated := ""
			if ts > 0 {
				updated = time.UnixMilli(ts).UTC().Format(time.RFC3339)
			}
			out = append(out, DNSRecord{
				ID:        r.RecordID,
				Host:      r.RR,
				Type:      strings.ToUpper(r.Type),
				Line:      aliyunLineToDisplay(r.Line),
				Value:     r.Value,
				MX:        r.Priority,
				TTL:       r.TTL,
				Remark:    r.Remark,
				Status:    st,
				UpdatedAt: updated,
			})
		}
		if len(out) >= resp.TotalCount || len(resp.DomainRecords.Record) == 0 {
			break
		}
	}
	return out, nil
}

func (c *aliyunClient) CreateRecord(ctx context.Context, zone HostedDomain, rec DNSRecordInput) (DNSRecord, error) {
	recType := strings.ToUpper(strings.TrimSpace(rec.Type))
	host := strings.TrimSpace(rec.Host)
	if host == "" {
		host = "@"
	}
	ttl := rec.TTL
	if ttl < 600 {
		ttl = 600
	}
	line := strings.TrimSpace(rec.Line)
	if line == "" || line == "默认" {
		line = "default"
	}
	params := map[string]string{
		"DomainName": zone.Domain,
		"RR":         host,
		"Type":       recType,
		"Value":      strings.TrimSpace(rec.Value),
		"TTL":        strconv.Itoa(ttl),
		"Line":       line,
	}
	mx := 0
	if recType == "MX" {
		mx = rec.MX
		if mx <= 0 {
			mx = 10
		}
		params["Priority"] = strconv.Itoa(mx)
	}
	var resp struct {
		RecordID string `json:"RecordId"`
	}
	if err := c.call(ctx, "AddDomainRecord", params, &resp); err != nil {
		return DNSRecord{}, err
	}
	remark := strings.TrimSpace(rec.Remark)
	if remark != "" && resp.RecordID != "" {
		_ = c.call(ctx, "UpdateDomainRecordRemark", map[string]string{
			"RecordId": resp.RecordID,
			"Remark":   remark,
		}, nil)
	}
	return DNSRecord{
		ID:        resp.RecordID,
		Host:      host,
		Type:      recType,
		Line:      line,
		Value:     strings.TrimSpace(rec.Value),
		MX:        mx,
		TTL:       ttl,
		Remark:    remark,
		Status:    "enabled",
		UpdatedAt: time.Now().UTC().Format(time.RFC3339),
	}, nil
}

func (c *aliyunClient) UpdateRecord(ctx context.Context, _ HostedDomain, recordID string, rec DNSRecordInput) (DNSRecord, error) {
	recType := strings.ToUpper(strings.TrimSpace(rec.Type))
	host := strings.TrimSpace(rec.Host)
	if host == "" {
		host = "@"
	}
	ttl := rec.TTL
	if ttl < 600 {
		ttl = 600
	}
	line := strings.TrimSpace(rec.Line)
	if line == "" || line == "默认" {
		line = "default"
	}
	params := map[string]string{
		"RecordId": recordID,
		"RR":       host,
		"Type":     recType,
		"Value":    strings.TrimSpace(rec.Value),
		"TTL":      strconv.Itoa(ttl),
		"Line":     line,
	}
	mx := 0
	if recType == "MX" {
		mx = rec.MX
		if mx <= 0 {
			mx = 10
		}
		params["Priority"] = strconv.Itoa(mx)
	}
	if err := c.call(ctx, "UpdateDomainRecord", params, nil); err != nil {
		return DNSRecord{}, err
	}
	remark := strings.TrimSpace(rec.Remark)
	_ = c.call(ctx, "UpdateDomainRecordRemark", map[string]string{
		"RecordId": recordID,
		"Remark":   remark,
	}, nil)
	status := "enabled"
	if rec.Status == "disabled" {
		status = "disabled"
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
		Status:    status,
		UpdatedAt: time.Now().UTC().Format(time.RFC3339),
	}, nil
}

func (c *aliyunClient) DeleteRecord(ctx context.Context, _ HostedDomain, recordID string) error {
	return c.call(ctx, "DeleteDomainRecord", map[string]string{
		"RecordId": recordID,
	}, nil)
}

func (c *aliyunClient) SetRecordStatus(ctx context.Context, _ HostedDomain, recordID string, enabled bool) error {
	st := "Enable"
	if !enabled {
		st = "Disable"
	}
	return c.call(ctx, "SetDomainRecordStatus", map[string]string{
		"RecordId": recordID,
		"Status":   st,
	}, nil)
}
