package domain

import (
	"bytes"
	"context"
	"encoding/hex"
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

const (
	volcDNSEndpoint = "https://open.volcengineapi.com"
	volcDNSHost     = "open.volcengineapi.com"
	volcDNSRegion   = "cn-north-1"
	volcDNSService  = "DNS"
	volcDNSVersion  = "2018-08-01"
)

type volcengineClient struct {
	httpClient *http.Client
	ak         string
	sk         string
	endpoint   string
	host       string
	region     string
	service    string
	now        func() time.Time
}

func newVolcengineClient(httpClient *http.Client, ak, sk string) *volcengineClient {
	return &volcengineClient{
		httpClient: httpClient,
		ak:         strings.TrimSpace(ak),
		sk:         strings.TrimSpace(sk),
		endpoint:   volcDNSEndpoint,
		host:       volcDNSHost,
		region:     volcDNSRegion,
		service:    volcDNSService,
		now:        time.Now,
	}
}

func (c *volcengineClient) signVolc(method string, query url.Values, payload []byte, contentType string, ts time.Time) (authHeader, xDate, bodyHash string) {
	utc := ts.UTC()
	xDate = utc.Format("20060102T150405Z")
	shortDate := utc.Format("20060102")
	bodyHash = sha256Hex(payload)

	var canonicalHeaders, signedHeaders string
	if contentType != "" {
		canonicalHeaders = fmt.Sprintf("content-type:%s\nhost:%s\nx-content-sha256:%s\nx-date:%s\n", contentType, c.host, bodyHash, xDate)
		signedHeaders = "content-type;host;x-content-sha256;x-date"
	} else {
		canonicalHeaders = fmt.Sprintf("host:%s\nx-content-sha256:%s\nx-date:%s\n", c.host, bodyHash, xDate)
		signedHeaders = "host;x-content-sha256;x-date"
	}

	canonicalRequest := strings.Join([]string{
		method,
		"/",
		canonicalQueryRFC3986(query),
		canonicalHeaders,
		signedHeaders,
		bodyHash,
	}, "\n")

	credentialScope := fmt.Sprintf("%s/%s/%s/request", shortDate, c.region, c.service)
	stringToSign := strings.Join([]string{
		"HMAC-SHA256",
		xDate,
		credentialScope,
		sha256Hex([]byte(canonicalRequest)),
	}, "\n")

	kDate := hmacSHA256([]byte(c.sk), shortDate)
	kRegion := hmacSHA256(kDate, c.region)
	kService := hmacSHA256(kRegion, c.service)
	kSigning := hmacSHA256(kService, "request")
	signature := hex.EncodeToString(hmacSHA256(kSigning, stringToSign))

	authHeader = fmt.Sprintf(
		"HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		c.ak, credentialScope, signedHeaders, signature,
	)
	return authHeader, xDate, bodyHash
}

func (c *volcengineClient) call(ctx context.Context, method, action string, extraQuery url.Values, body any, out any) error {
	q := url.Values{
		"Action":  {action},
		"Version": {volcDNSVersion},
	}
	for k, vals := range extraQuery {
		for _, v := range vals {
			q.Add(k, v)
		}
	}

	var payload []byte
	contentType := ""
	if body != nil {
		var err error
		payload, err = json.Marshal(body)
		if err != nil {
			return err
		}
		contentType = "application/json; charset=utf-8"
	}

	nowFn := c.now
	if nowFn == nil {
		nowFn = time.Now
	}
	authHeader, xDate, bodyHash := c.signVolc(method, q, payload, contentType, nowFn())

	reqURL := c.endpoint + "/?" + canonicalQueryRFC3986(q)
	var bodyReader io.Reader
	if len(payload) > 0 {
		bodyReader = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, reqURL, bodyReader)
	if err != nil {
		return err
	}
	req.Host = c.host
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set("X-Date", xDate)
	req.Header.Set("X-Content-Sha256", bodyHash)
	req.Header.Set("Authorization", authHeader)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return localize.Wrap("domain.provider.request", 1, localize.New("domain.provider.volcengine"), err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return localize.Wrap("domain.provider.read", 1, localize.New("domain.provider.volcengine"), err)
	}

	var envelope struct {
		ResponseMetadata struct {
			Error *struct {
				Code    string `json:"Code"`
				Message string `json:"Message"`
			} `json:"Error"`
		} `json:"ResponseMetadata"`
		Result json.RawMessage `json:"Result"`
	}
	if err := json.Unmarshal(raw, &envelope); err == nil && envelope.ResponseMetadata.Error != nil {
		e := envelope.ResponseMetadata.Error
		return localize.Error("domain.provider.error", localize.New("domain.provider.volcengine"), e.Code, e.Message)
	}
	if resp.StatusCode >= 400 {
		return localize.Error("domain.provider.http_detail", localize.New("domain.provider.volcengine"), resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	if out != nil && len(envelope.Result) > 0 {
		if err := json.Unmarshal(envelope.Result, out); err != nil {
			return localize.Wrap("domain.provider.decode", 1, localize.New("domain.provider.volcengine"), err)
		}
	}
	return nil
}

func (c *volcengineClient) resolveZID(ctx context.Context, zone HostedDomain) (int64, error) {
	if s := strings.TrimSpace(zone.RemoteID); s != "" {
		if zid, err := strconv.ParseInt(s, 10, 64); err == nil && zid > 0 {
			return zid, nil
		}
	}
	zones, err := c.ListZones(ctx)
	if err != nil {
		return 0, err
	}
	target := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(zone.Domain), "."))
	for _, z := range zones {
		if strings.EqualFold(z.Domain, target) {
			return strconv.ParseInt(z.RemoteID, 10, 64)
		}
	}
	return 0, localize.Error("domain.provider.domain_not_found", localize.New("domain.provider.volcengine"), zone.Domain)
}

func (c *volcengineClient) Test(ctx context.Context) error {
	return c.call(ctx, http.MethodGet, "ListZones", url.Values{"PageSize": {"1"}}, nil, nil)
}

func (c *volcengineClient) ListZones(ctx context.Context) ([]remoteZone, error) {
	var out []remoteZone
	const pageSize = 100
	for page := 1; page <= 50; page++ {
		var resp struct {
			Total int `json:"Total"`
			Zones []struct {
				ZID         int64  `json:"ZID"`
				ZoneName    string `json:"ZoneName"`
				RecordCount int    `json:"RecordCount"`
			} `json:"Zones"`
		}
		q := url.Values{
			"PageNumber": {strconv.Itoa(page)},
			"PageSize":   {strconv.Itoa(pageSize)},
		}
		if err := c.call(ctx, http.MethodGet, "ListZones", q, nil, &resp); err != nil {
			return nil, err
		}
		for _, item := range resp.Zones {
			out = append(out, remoteZone{
				RemoteID:    strconv.FormatInt(item.ZID, 10),
				Domain:      strings.ToLower(strings.TrimSuffix(strings.TrimSpace(item.ZoneName), ".")),
				Status:      "active",
				RecordCount: item.RecordCount,
			})
		}
		if len(resp.Zones) < pageSize || (resp.Total > 0 && len(out) >= resp.Total) {
			break
		}
	}
	return out, nil
}

func volcNormalizeLine(line string) string {
	line = strings.TrimSpace(line)
	switch {
	case line == "", line == "默认", strings.EqualFold(line, "default"):
		return "default"
	case line == "电信", strings.EqualFold(line, "telecom"):
		return "telecom"
	case line == "联通", strings.EqualFold(line, "unicom"):
		return "unicom"
	case line == "移动", strings.EqualFold(line, "mobile"):
		return "mobile"
	case line == "教育网", strings.EqualFold(line, "edu"):
		return "edu"
	case line == "境外", strings.EqualFold(line, "oversea"), strings.EqualFold(line, "abroad"):
		return "oversea"
	default:
		return line
	}
}

func volcDisplayLine(line string) string {
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "", "default":
		return "默认"
	case "telecom":
		return "电信"
	case "unicom":
		return "联通"
	case "mobile":
		return "移动"
	case "edu":
		return "教育网"
	case "oversea":
		return "境外"
	default:
		return line
	}
}

func (c *volcengineClient) ListRecords(ctx context.Context, zone HostedDomain) ([]DNSRecord, error) {
	zid, err := c.resolveZID(ctx, zone)
	if err != nil {
		return nil, err
	}
	var out []DNSRecord
	const pageSize = 500
	for page := 1; page <= 50; page++ {
		var resp struct {
			TotalCount int `json:"TotalCount"`
			Records    []struct {
				RecordID  string `json:"RecordID"`
				Host      string `json:"Host"`
				Type      string `json:"Type"`
				Line      string `json:"Line"`
				Value     string `json:"Value"`
				TTL       int    `json:"TTL"`
				Enable    bool   `json:"Enable"`
				Remark    string `json:"Remark"`
				UpdatedAt string `json:"UpdatedAt"`
			} `json:"Records"`
		}
		q := url.Values{
			"ZID":        {strconv.FormatInt(zid, 10)},
			"PageNumber": {strconv.Itoa(page)},
			"PageSize":   {strconv.Itoa(pageSize)},
		}
		if err := c.call(ctx, http.MethodGet, "ListRecords", q, nil, &resp); err != nil {
			return nil, err
		}
		for _, r := range resp.Records {
			recType := strings.ToUpper(r.Type)
			val := strings.TrimSpace(r.Value)
			mx := 0
			if recType == "MX" {
				fields := strings.Fields(val)
				if len(fields) >= 2 {
					if n, err := strconv.Atoi(fields[0]); err == nil {
						mx = n
						val = strings.Join(fields[1:], " ")
					}
				}
			}
			status := "enabled"
			if !r.Enable {
				status = "disabled"
			}
			out = append(out, DNSRecord{
				ID:        r.RecordID,
				Host:      normalizeTCHost(r.Host, zone.Domain),
				Type:      recType,
				Line:      volcDisplayLine(r.Line),
				Value:     val,
				MX:        mx,
				TTL:       r.TTL,
				Remark:    r.Remark,
				Status:    status,
				UpdatedAt: r.UpdatedAt,
			})
		}
		if len(resp.Records) < pageSize || (resp.TotalCount > 0 && len(out) >= resp.TotalCount) {
			break
		}
	}
	return out, nil
}

func volcFormatValue(recType, value string, mx int) string {
	v := strings.TrimSpace(value)
	if recType == "MX" {
		if mx <= 0 {
			mx = 10
		}
		if len(strings.Fields(v)) == 1 {
			v = fmt.Sprintf("%d %s", mx, v)
		}
	}
	return v
}

func (c *volcengineClient) CreateRecord(ctx context.Context, zone HostedDomain, rec DNSRecordInput) (DNSRecord, error) {
	zid, err := c.resolveZID(ctx, zone)
	if err != nil {
		return DNSRecord{}, err
	}
	recType := strings.ToUpper(strings.TrimSpace(rec.Type))
	host := normalizeTCHost(rec.Host, zone.Domain)
	line := volcNormalizeLine(rec.Line)
	ttl := rec.TTL
	if ttl <= 0 {
		ttl = 600
	}
	payload := map[string]any{
		"ZID":    zid,
		"Host":   host,
		"Type":   recType,
		"Line":   line,
		"Value":  volcFormatValue(recType, rec.Value, rec.MX),
		"TTL":    ttl,
		"Remark": strings.TrimSpace(rec.Remark),
	}
	var resp struct {
		RecordID string `json:"RecordID"`
	}
	if err := c.call(ctx, http.MethodPost, "CreateRecord", nil, payload, &resp); err != nil {
		return DNSRecord{}, err
	}
	status := "enabled"
	if strings.EqualFold(rec.Status, "disabled") && resp.RecordID != "" {
		if err := c.SetRecordStatus(ctx, zone, resp.RecordID, false); err == nil {
			status = "disabled"
		}
	}
	return DNSRecord{
		ID:     resp.RecordID,
		Host:   host,
		Type:   recType,
		Line:   volcDisplayLine(line),
		Value:  strings.TrimSpace(rec.Value),
		MX:     rec.MX,
		TTL:    ttl,
		Remark: strings.TrimSpace(rec.Remark),
		Status: status,
	}, nil
}

func (c *volcengineClient) UpdateRecord(ctx context.Context, zone HostedDomain, recordID string, rec DNSRecordInput) (DNSRecord, error) {
	recType := strings.ToUpper(strings.TrimSpace(rec.Type))
	host := normalizeTCHost(rec.Host, zone.Domain)
	line := volcNormalizeLine(rec.Line)
	ttl := rec.TTL
	if ttl <= 0 {
		ttl = 600
	}
	payload := map[string]any{
		"RecordID": strings.TrimSpace(recordID),
		"Host":     host,
		"Type":     recType,
		"Line":     line,
		"Value":    volcFormatValue(recType, rec.Value, rec.MX),
		"TTL":      ttl,
		"Remark":   strings.TrimSpace(rec.Remark),
	}
	if err := c.call(ctx, http.MethodPost, "UpdateRecord", nil, payload, nil); err != nil {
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
		Line:   volcDisplayLine(line),
		Value:  strings.TrimSpace(rec.Value),
		MX:     rec.MX,
		TTL:    ttl,
		Remark: strings.TrimSpace(rec.Remark),
		Status: status,
	}, nil
}

func (c *volcengineClient) DeleteRecord(ctx context.Context, _ HostedDomain, recordID string) error {
	return c.call(ctx, http.MethodPost, "DeleteRecord", nil, map[string]any{
		"RecordID": strings.TrimSpace(recordID),
	}, nil)
}

func (c *volcengineClient) SetRecordStatus(ctx context.Context, _ HostedDomain, recordID string, enabled bool) error {
	return c.call(ctx, http.MethodPost, "UpdateRecordStatus", nil, map[string]any{
		"RecordID": strings.TrimSpace(recordID),
		"Enable":   enabled,
	}, nil)
}
