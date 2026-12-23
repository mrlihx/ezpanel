package domain

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"ezpanel/internal/localize"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	hwDNSEndpoint = "https://dns.myhuaweicloud.com"
	hwDNSHost     = "dns.myhuaweicloud.com"
)

type huaweiCloudClient struct {
	httpClient *http.Client
	ak         string
	sk         string
	endpoint   string
	host       string
	now        func() time.Time
}

func newHuaweiCloudClient(httpClient *http.Client, ak, sk string) *huaweiCloudClient {
	return &huaweiCloudClient{
		httpClient: httpClient,
		ak:         strings.TrimSpace(ak),
		sk:         strings.TrimSpace(sk),
		endpoint:   hwDNSEndpoint,
		host:       hwDNSHost,
		now:        time.Now,
	}
}

func rfc3986Escape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') ||
			c == '-' || c == '_' || c == '.' || c == '~' {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func canonicalQueryRFC3986(q url.Values) string {
	if len(q) == 0 {
		return ""
	}
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		vals := append([]string(nil), q[k]...)
		sort.Strings(vals)
		ek := rfc3986Escape(k)
		for _, v := range vals {
			parts = append(parts, ek+"="+rfc3986Escape(v))
		}
	}
	return strings.Join(parts, "&")
}

func canonicalPathRFC3986(rawPath string, trailingSlash bool) string {
	if rawPath == "" {
		return "/"
	}
	segs := strings.Split(rawPath, "/")
	for i, seg := range segs {
		segs[i] = rfc3986Escape(seg)
	}
	out := strings.Join(segs, "/")
	if !strings.HasPrefix(out, "/") {
		out = "/" + out
	}
	if trailingSlash && !strings.HasSuffix(out, "/") {
		out += "/"
	}
	return out
}

func (c *huaweiCloudClient) signSDK(method, path string, query url.Values, payload []byte, ts time.Time) (authHeader, sdkDate string) {
	sdkDate = ts.UTC().Format("20060102T150405Z")
	contentType := "application/json"

	canonicalURI := canonicalPathRFC3986(path, true)
	canonicalQuery := canonicalQueryRFC3986(query)
	canonicalHeaders := fmt.Sprintf("content-type:%s\nhost:%s\nx-sdk-date:%s\n", contentType, c.host, sdkDate)
	signedHeaders := "content-type;host;x-sdk-date"

	canonicalRequest := strings.Join([]string{
		method,
		canonicalURI,
		canonicalQuery,
		canonicalHeaders,
		signedHeaders,
		sha256Hex(payload),
	}, "\n")

	stringToSign := strings.Join([]string{
		"SDK-HMAC-SHA256",
		sdkDate,
		sha256Hex([]byte(canonicalRequest)),
	}, "\n")

	sig := hex.EncodeToString(hmacSHA256([]byte(c.sk), stringToSign))
	authHeader = fmt.Sprintf("SDK-HMAC-SHA256 Access=%s, SignedHeaders=%s, Signature=%s", c.ak, signedHeaders, sig)
	return authHeader, sdkDate
}

func (c *huaweiCloudClient) do(ctx context.Context, method, path string, query url.Values, body any, out any) error {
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
	authHeader, sdkDate := c.signSDK(method, path, query, payload, nowFn())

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
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Sdk-Date", sdkDate)
	req.Header.Set("Authorization", authHeader)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return localize.Wrap("domain.provider.request", 1, localize.New("domain.provider.huaweicloud"), err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return localize.Wrap("domain.provider.read", 1, localize.New("domain.provider.huaweicloud"), err)
	}
	if resp.StatusCode >= 400 {
		var apiErr struct {
			Code    string `json:"code"`
			Message string `json:"message"`
			ErrMsg  string `json:"error_msg"`
		}
		if json.Unmarshal(raw, &apiErr) == nil {
			msg := apiErr.Message
			if msg == "" {
				msg = apiErr.ErrMsg
			}
			if msg != "" {
				return localize.Error("domain.provider.error", localize.New("domain.provider.huaweicloud"), apiErr.Code, msg)
			}
		}
		return localize.Error("domain.provider.http_detail", localize.New("domain.provider.huaweicloud"), resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return localize.Wrap("domain.provider.decode", 1, localize.New("domain.provider.huaweicloud"), err)
		}
	}
	return nil
}

func (c *huaweiCloudClient) resolveZoneID(ctx context.Context, zone HostedDomain) (string, error) {
	if strings.TrimSpace(zone.RemoteID) != "" {
		return strings.TrimSpace(zone.RemoteID), nil
	}
	zones, err := c.ListZones(ctx)
	if err != nil {
		return "", err
	}
	target := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(zone.Domain), "."))
	for _, z := range zones {
		if strings.EqualFold(z.Domain, target) {
			return z.RemoteID, nil
		}
	}
	return "", localize.Error("domain.provider.domain_not_found", localize.New("domain.provider.huaweicloud"), zone.Domain)
}

func (c *huaweiCloudClient) Test(ctx context.Context) error {
	q := url.Values{"type": {"public"}, "limit": {"1"}}
	return c.do(ctx, http.MethodGet, "/v2/zones", q, nil, nil)
}

func (c *huaweiCloudClient) ListZones(ctx context.Context) ([]remoteZone, error) {
	var out []remoteZone
	const limit = 500
	for offset := 0; offset < 5000; offset += limit {
		var resp struct {
			Zones []struct {
				ID        string `json:"id"`
				Name      string `json:"name"`
				Status    string `json:"status"`
				RecordNum int    `json:"record_num"`
			} `json:"zones"`
			Metadata struct {
				TotalCount int `json:"total_count"`
			} `json:"metadata"`
		}
		q := url.Values{
			"type":   {"public"},
			"limit":  {strconv.Itoa(limit)},
			"offset": {strconv.Itoa(offset)},
		}
		if err := c.do(ctx, http.MethodGet, "/v2/zones", q, nil, &resp); err != nil {
			return nil, err
		}
		for _, item := range resp.Zones {
			status := "active"
			if strings.EqualFold(item.Status, "DISABLE") {
				status = "disabled"
			} else if strings.EqualFold(item.Status, "FREEZE") {
				status = "paused"
			}
			out = append(out, remoteZone{
				RemoteID:    item.ID,
				Domain:      strings.ToLower(strings.TrimSuffix(strings.TrimSpace(item.Name), ".")),
				Status:      status,
				RecordCount: item.RecordNum,
			})
		}
		if len(resp.Zones) < limit || (resp.Metadata.TotalCount > 0 && len(out) >= resp.Metadata.TotalCount) {
			break
		}
	}
	return out, nil
}

func hwFQDN(host, domain string) string {
	d := strings.TrimSuffix(strings.TrimSpace(domain), ".")
	h := normalizeTCHost(host, d)
	if h == "@" {
		return d + "."
	}
	return h + "." + d + "."
}

func hwFormatRecordValue(recType, value string, mx int) string {
	v := strings.TrimSpace(value)
	switch recType {
	case "TXT":
		if !strings.HasPrefix(v, `"`) || !strings.HasSuffix(v, `"`) {
			v = `"` + strings.Trim(v, `"`) + `"`
		}
	case "MX":
		if mx <= 0 {
			mx = 10
		}
		fields := strings.Fields(v)
		if len(fields) == 1 {
			v = fmt.Sprintf("%d %s", mx, v)
		}
	}
	return v
}

func hwParseRecordValue(recType, raw string) (value string, mx int) {
	v := strings.TrimSpace(raw)
	switch recType {
	case "TXT":
		v = strings.Trim(v, `"`)
	case "MX":
		fields := strings.Fields(v)
		if len(fields) >= 2 {
			if n, err := strconv.Atoi(fields[0]); err == nil {
				mx = n
				v = strings.Join(fields[1:], " ")
			}
		}
	}
	return v, mx
}

func hwNormalizeLine(line string) string {
	line = strings.TrimSpace(line)
	switch {
	case line == "", line == "默认", strings.EqualFold(line, "default"), strings.EqualFold(line, "default_view"):
		return "default_view"
	case line == "电信", strings.EqualFold(line, "telecom"), strings.EqualFold(line, "dianxin"):
		return "Dianxin"
	case line == "联通", strings.EqualFold(line, "unicom"), strings.EqualFold(line, "liantong"):
		return "Liantong"
	case line == "移动", strings.EqualFold(line, "mobile"), strings.EqualFold(line, "yidong"):
		return "Yidong"
	case line == "教育网", strings.EqualFold(line, "edu"), strings.EqualFold(line, "jiaoyuwang"):
		return "Jiaoyuwang"
	case line == "境外", strings.EqualFold(line, "oversea"), strings.EqualFold(line, "abroad"):
		return "Abroad"
	default:
		return line
	}
}

func hwDisplayLine(line string) string {
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "", "default_view", "default":
		return "默认"
	case "dianxin":
		return "电信"
	case "liantong":
		return "联通"
	case "yidong":
		return "移动"
	case "jiaoyuwang":
		return "教育网"
	case "abroad":
		return "境外"
	default:
		return line
	}
}

func (c *huaweiCloudClient) ListRecords(ctx context.Context, zone HostedDomain) ([]DNSRecord, error) {
	zoneID, err := c.resolveZoneID(ctx, zone)
	if err != nil {
		return nil, err
	}
	var out []DNSRecord
	const limit = 500
	for offset := 0; offset < 10000; offset += limit {
		var resp struct {
			Recordsets []struct {
				ID          string   `json:"id"`
				Name        string   `json:"name"`
				Type        string   `json:"type"`
				Records     []string `json:"records"`
				TTL         int      `json:"ttl"`
				Status      string   `json:"status"`
				Line        string   `json:"line"`
				Description string   `json:"description"`
				UpdatedAt   string   `json:"updated_at"`
			} `json:"recordsets"`
			Metadata struct {
				TotalCount int `json:"total_count"`
			} `json:"metadata"`
		}
		q := url.Values{
			"limit":  {strconv.Itoa(limit)},
			"offset": {strconv.Itoa(offset)},
		}
		path := "/v2.1/zones/" + url.PathEscape(zoneID) + "/recordsets"
		if err := c.do(ctx, http.MethodGet, path, q, nil, &resp); err != nil {
			return nil, err
		}
		for _, r := range resp.Recordsets {
			recType := strings.ToUpper(r.Type)
			rawVal := ""
			if len(r.Records) > 0 {
				rawVal = r.Records[0]
			}
			val, mx := hwParseRecordValue(recType, rawVal)
			status := "enabled"
			if strings.EqualFold(r.Status, "DISABLE") {
				status = "disabled"
			}
			out = append(out, DNSRecord{
				ID:        r.ID,
				Host:      normalizeTCHost(strings.TrimSuffix(r.Name, "."), zone.Domain),
				Type:      recType,
				Line:      hwDisplayLine(r.Line),
				Value:     val,
				Values:    r.Records,
				MX:        mx,
				TTL:       r.TTL,
				Remark:    r.Description,
				Status:    status,
				UpdatedAt: r.UpdatedAt,
			})
		}
		if len(resp.Recordsets) < limit || (resp.Metadata.TotalCount > 0 && len(out) >= resp.Metadata.TotalCount) {
			break
		}
	}
	return out, nil
}

func hwRecordValues(recType string, rec DNSRecordInput) []string {
	if len(rec.Values) == 0 {
		return []string{hwFormatRecordValue(recType, rec.Value, rec.MX)}
	}
	values := make([]string, 0, len(rec.Values))
	for _, value := range rec.Values {
		formatted := hwFormatRecordValue(recType, value, rec.MX)
		if !slices.Contains(values, formatted) {
			values = append(values, formatted)
		}
	}
	return values
}

func (c *huaweiCloudClient) CreateRecord(ctx context.Context, zone HostedDomain, rec DNSRecordInput) (DNSRecord, error) {
	zoneID, err := c.resolveZoneID(ctx, zone)
	if err != nil {
		return DNSRecord{}, err
	}
	recType := strings.ToUpper(strings.TrimSpace(rec.Type))
	ttl := rec.TTL
	if ttl <= 0 {
		ttl = 300
	}
	line := hwNormalizeLine(rec.Line)
	values := hwRecordValues(recType, rec)
	body := map[string]any{
		"name":        hwFQDN(rec.Host, zone.Domain),
		"type":        recType,
		"records":     values,
		"ttl":         ttl,
		"line":        line,
		"description": strings.TrimSpace(rec.Remark),
	}
	var resp struct {
		ID string `json:"id"`
	}
	path := "/v2.1/zones/" + url.PathEscape(zoneID) + "/recordsets"
	if err := c.do(ctx, http.MethodPost, path, nil, body, &resp); err != nil {
		return DNSRecord{}, err
	}
	status := "enabled"
	if strings.EqualFold(rec.Status, "disabled") && resp.ID != "" {
		if err := c.SetRecordStatus(ctx, zone, resp.ID, false); err == nil {
			status = "disabled"
		}
	}
	value, mx := hwParseRecordValue(recType, values[0])
	return DNSRecord{
		ID:     resp.ID,
		Host:   normalizeTCHost(rec.Host, zone.Domain),
		Type:   recType,
		Line:   hwDisplayLine(line),
		Value:  value,
		Values: values,
		MX:     mx,
		TTL:    ttl,
		Remark: strings.TrimSpace(rec.Remark),
		Status: status,
	}, nil
}

func (c *huaweiCloudClient) UpdateRecord(ctx context.Context, zone HostedDomain, recordID string, rec DNSRecordInput) (DNSRecord, error) {
	zoneID, err := c.resolveZoneID(ctx, zone)
	if err != nil {
		return DNSRecord{}, err
	}
	recType := strings.ToUpper(strings.TrimSpace(rec.Type))
	ttl := rec.TTL
	if ttl <= 0 {
		ttl = 300
	}
	path := "/v2.1/zones/" + url.PathEscape(zoneID) + "/recordsets/" + url.PathEscape(recordID)
	var current struct {
		Type    string   `json:"type"`
		Records []string `json:"records"`
	}
	if err := c.do(ctx, http.MethodGet, path, nil, nil, &current); err != nil {
		return DNSRecord{}, err
	}
	values := hwRecordValues(recType, rec)
	if rec.PreviousValues != nil {
		if !slices.Equal(rec.PreviousValues, current.Records) {
			return DNSRecord{}, errors.New("华为云记录值已变化，请同步解析记录后重试")
		}
	} else if len(current.Records) > 1 {
		if len(rec.Values) > 0 || recType != current.Type || values[0] != current.Records[0] {
			return DNSRecord{}, errors.New("请同步解析记录后编辑完整的华为云记录集")
		}
		values = current.Records
	}
	body := map[string]any{
		"name":        hwFQDN(rec.Host, zone.Domain),
		"type":        recType,
		"records":     values,
		"ttl":         ttl,
		"description": strings.TrimSpace(rec.Remark),
	}
	if err := c.do(ctx, http.MethodPut, path, nil, body, nil); err != nil {
		return DNSRecord{}, err
	}
	status := "enabled"
	if strings.EqualFold(rec.Status, "disabled") {
		status = "disabled"
	}
	value, mx := hwParseRecordValue(recType, values[0])
	return DNSRecord{
		ID:     recordID,
		Host:   normalizeTCHost(rec.Host, zone.Domain),
		Type:   recType,
		Line:   hwDisplayLine(hwNormalizeLine(rec.Line)),
		Value:  value,
		Values: values,
		MX:     mx,
		TTL:    ttl,
		Remark: strings.TrimSpace(rec.Remark),
		Status: status,
	}, nil
}

func (c *huaweiCloudClient) DeleteRecord(ctx context.Context, zone HostedDomain, recordID string) error {
	zoneID, err := c.resolveZoneID(ctx, zone)
	if err != nil {
		return err
	}
	path := "/v2.1/zones/" + url.PathEscape(zoneID) + "/recordsets/" + url.PathEscape(recordID)
	return c.do(ctx, http.MethodDelete, path, nil, nil, nil)
}

func (c *huaweiCloudClient) SetRecordStatus(ctx context.Context, _ HostedDomain, recordID string, enabled bool) error {
	status := "DISABLE"
	if enabled {
		status = "ENABLE"
	}
	path := "/v2.1/recordsets/" + url.PathEscape(recordID) + "/statuses/set"
	return c.do(ctx, http.MethodPut, path, nil, map[string]string{"status": status}, nil)
}
