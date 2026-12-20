package domain

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"ezpanel/internal/localize"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	tcDNSPodEndpoint = "https://dnspod.tencentcloudapi.com"
	tcDNSPodHost     = "dnspod.tencentcloudapi.com"
	tcDNSPodService  = "dnspod"
	tcDNSPodVersion  = "2021-03-23"
)

type tencentCloudClient struct {
	httpClient *http.Client
	secretID   string
	secretKey  string
	endpoint   string
	host       string
	now        func() time.Time
}

func newTencentCloudClient(httpClient *http.Client, secretID, secretKey string) *tencentCloudClient {
	return &tencentCloudClient{
		httpClient: httpClient,
		secretID:   strings.TrimSpace(secretID),
		secretKey:  strings.TrimSpace(secretKey),
		endpoint:   tcDNSPodEndpoint,
		host:       tcDNSPodHost,
		now:        time.Now,
	}
}

func hmacSHA256(key []byte, msg string) []byte {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(msg))
	return mac.Sum(nil)
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (c *tencentCloudClient) signTC3(payload []byte, ts time.Time) (authorization, timestamp string) {
	utc := ts.UTC()
	timestamp = strconv.FormatInt(utc.Unix(), 10)
	date := utc.Format("2006-01-02")

	contentType := "application/json; charset=utf-8"
	canonicalHeaders := fmt.Sprintf("content-type:%s\nhost:%s\n", contentType, c.host)
	signedHeaders := "content-type;host"
	canonicalRequest := strings.Join([]string{
		http.MethodPost,
		"/",
		"",
		canonicalHeaders,
		signedHeaders,
		sha256Hex(payload),
	}, "\n")

	credentialScope := fmt.Sprintf("%s/%s/tc3_request", date, tcDNSPodService)
	stringToSign := strings.Join([]string{
		"TC3-HMAC-SHA256",
		timestamp,
		credentialScope,
		sha256Hex([]byte(canonicalRequest)),
	}, "\n")

	secretDate := hmacSHA256([]byte("TC3"+c.secretKey), date)
	secretService := hmacSHA256(secretDate, tcDNSPodService)
	secretSigning := hmacSHA256(secretService, "tc3_request")
	signature := hex.EncodeToString(hmacSHA256(secretSigning, stringToSign))

	authorization = fmt.Sprintf(
		"TC3-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		c.secretID, credentialScope, signedHeaders, signature,
	)
	return authorization, timestamp
}

type tcAPIError struct {
	Code    string `json:"Code"`
	Message string `json:"Message"`
}

func (e *tcAPIError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("腾讯云 DNS API 错误（%s）: %s", e.Code, e.Message)
	}
	return fmt.Sprintf("腾讯云 DNS API 错误（%s）", e.Code)
}

func (c *tencentCloudClient) call(ctx context.Context, action string, body any, out any) error {
	if body == nil {
		body = map[string]any{}
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return err
	}
	nowFn := c.now
	if nowFn == nil {
		nowFn = time.Now
	}
	authHeader, timestamp := c.signTC3(payload, nowFn())

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Host = c.host
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("Authorization", authHeader)
	req.Header.Set("X-TC-Action", action)
	req.Header.Set("X-TC-Version", tcDNSPodVersion)
	req.Header.Set("X-TC-Timestamp", timestamp)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return localize.Wrap("domain.provider.request", 1, localize.New("domain.provider.tencentcloud"), err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return localize.Wrap("domain.provider.read", 1, localize.New("domain.provider.tencentcloud"), err)
	}
	if resp.StatusCode >= 400 {
		return localize.Error("domain.provider.http_detail", localize.New("domain.provider.tencentcloud"), resp.StatusCode, strings.TrimSpace(string(raw)))
	}

	var envelope struct {
		Response json.RawMessage `json:"Response"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return localize.Wrap("domain.provider.decode", 1, localize.New("domain.provider.tencentcloud"), err)
	}
	var errCheck struct {
		Error *tcAPIError `json:"Error"`
	}
	if err := json.Unmarshal(envelope.Response, &errCheck); err == nil && errCheck.Error != nil {
		return errCheck.Error
	}
	if out != nil && len(envelope.Response) > 0 {
		if err := json.Unmarshal(envelope.Response, out); err != nil {
			return localize.Wrap("domain.provider.decode", 1, localize.New("domain.provider.tencentcloud"), err)
		}
	}
	return nil
}

func isTCNotFoundCode(err error, code string) bool {
	var apiErr *tcAPIError
	return errors.As(err, &apiErr) && apiErr.Code == code
}

func (c *tencentCloudClient) Test(ctx context.Context) error {
	err := c.call(ctx, "DescribeDomainList", map[string]any{"Limit": 1}, nil)
	if isTCNotFoundCode(err, "ResourceNotFound.NoDataOfDomain") {
		return nil
	}
	return err
}

func (c *tencentCloudClient) ListZones(ctx context.Context) ([]remoteZone, error) {
	var out []remoteZone
	const limit = 100
	for offset := 0; offset < 5000; offset += limit {
		var resp struct {
			DomainCountInfo struct {
				AllTotal int `json:"AllTotal"`
			} `json:"DomainCountInfo"`
			DomainList []struct {
				DomainID    uint64 `json:"DomainId"`
				Name        string `json:"Name"`
				Status      string `json:"Status"`
				RecordCount int    `json:"RecordCount"`
			} `json:"DomainList"`
		}
		err := c.call(ctx, "DescribeDomainList", map[string]any{
			"Offset": offset,
			"Limit":  limit,
		}, &resp)
		if isTCNotFoundCode(err, "ResourceNotFound.NoDataOfDomain") {
			break
		}
		if err != nil {
			return nil, err
		}
		for _, item := range resp.DomainList {
			status := "active"
			if strings.EqualFold(item.Status, "PAUSE") {
				status = "paused"
			} else if strings.EqualFold(item.Status, "SPAM") {
				status = "disabled"
			}
			out = append(out, remoteZone{
				RemoteID:    strconv.FormatUint(item.DomainID, 10),
				Domain:      strings.ToLower(strings.TrimSpace(item.Name)),
				Status:      status,
				RecordCount: item.RecordCount,
			})
		}
		if len(resp.DomainList) < limit || (resp.DomainCountInfo.AllTotal > 0 && len(out) >= resp.DomainCountInfo.AllTotal) {
			break
		}
	}
	return out, nil
}

func normalizeTCHost(host, domain string) string {
	host = strings.TrimSpace(host)
	if host == "" || host == "@" || strings.EqualFold(host, domain) {
		return "@"
	}
	suffix := "." + strings.ToLower(strings.TrimSpace(domain))
	if strings.HasSuffix(strings.ToLower(host), suffix) {
		host = host[:len(host)-len(suffix)]
	}
	if host == "" {
		return "@"
	}
	return host
}

func (c *tencentCloudClient) ListRecords(ctx context.Context, zone HostedDomain) ([]DNSRecord, error) {
	var out []DNSRecord
	const limit = 3000
	for offset := 0; offset < 30000; offset += limit {
		var resp struct {
			RecordCountInfo struct {
				TotalCount int `json:"TotalCount"`
			} `json:"RecordCountInfo"`
			RecordList []struct {
				RecordID  uint64 `json:"RecordId"`
				Name      string `json:"Name"`
				Type      string `json:"Type"`
				Line      string `json:"Line"`
				Value     string `json:"Value"`
				MX        int    `json:"MX"`
				TTL       int    `json:"TTL"`
				Status    string `json:"Status"`
				Remark    string `json:"Remark"`
				UpdatedOn string `json:"UpdatedOn"`
			} `json:"RecordList"`
		}
		err := c.call(ctx, "DescribeRecordList", map[string]any{
			"Domain": zone.Domain,
			"Offset": offset,
			"Limit":  limit,
		}, &resp)
		if isTCNotFoundCode(err, "ResourceNotFound.NoDataOfRecord") {
			break
		}
		if err != nil {
			return nil, err
		}
		for _, r := range resp.RecordList {
			status := "enabled"
			if strings.EqualFold(r.Status, "DISABLE") {
				status = "disabled"
			}
			out = append(out, DNSRecord{
				ID:        strconv.FormatUint(r.RecordID, 10),
				Host:      normalizeTCHost(r.Name, zone.Domain),
				Type:      strings.ToUpper(r.Type),
				Line:      r.Line,
				Value:     r.Value,
				MX:        r.MX,
				TTL:       r.TTL,
				Remark:    r.Remark,
				Status:    status,
				UpdatedAt: r.UpdatedOn,
			})
		}
		if len(resp.RecordList) < limit || (resp.RecordCountInfo.TotalCount > 0 && len(out) >= resp.RecordCountInfo.TotalCount) {
			break
		}
	}
	return out, nil
}

func (c *tencentCloudClient) CreateRecord(ctx context.Context, zone HostedDomain, rec DNSRecordInput) (DNSRecord, error) {
	host := normalizeTCHost(rec.Host, zone.Domain)
	line := strings.TrimSpace(rec.Line)
	if line == "" || line == "default" {
		line = "默认"
	}
	ttl := rec.TTL
	if ttl <= 0 {
		ttl = 600
	}
	recType := strings.ToUpper(strings.TrimSpace(rec.Type))
	status := "ENABLE"
	if strings.EqualFold(rec.Status, "disabled") {
		status = "DISABLE"
	}
	payload := map[string]any{
		"Domain":     zone.Domain,
		"SubDomain":  host,
		"RecordType": recType,
		"RecordLine": line,
		"Value":      strings.TrimSpace(rec.Value),
		"TTL":        ttl,
		"Status":     status,
	}
	if recType == "MX" {
		mx := rec.MX
		if mx <= 0 {
			mx = 10
		}
		payload["MX"] = mx
	}
	var resp struct {
		RecordID uint64 `json:"RecordId"`
	}
	if err := c.call(ctx, "CreateRecord", payload, &resp); err != nil {
		return DNSRecord{}, err
	}
	remark := strings.TrimSpace(rec.Remark)
	if remark != "" && resp.RecordID > 0 {
		_ = c.call(ctx, "ModifyRecordRemark", map[string]any{
			"Domain":   zone.Domain,
			"RecordId": resp.RecordID,
			"Remark":   remark,
		}, nil)
	}
	outStatus := "enabled"
	if status == "DISABLE" {
		outStatus = "disabled"
	}
	return DNSRecord{
		ID:     strconv.FormatUint(resp.RecordID, 10),
		Host:   host,
		Type:   recType,
		Line:   line,
		Value:  strings.TrimSpace(rec.Value),
		MX:     rec.MX,
		TTL:    ttl,
		Remark: remark,
		Status: outStatus,
	}, nil
}

func parseTCRecordID(recordID string) (uint64, error) {
	id, err := strconv.ParseUint(strings.TrimSpace(recordID), 10, 64)
	if err != nil {
		return 0, localize.Error("domain.invalid_record_id", recordID)
	}
	return id, nil
}

func (c *tencentCloudClient) UpdateRecord(ctx context.Context, zone HostedDomain, recordID string, rec DNSRecordInput) (DNSRecord, error) {
	id, err := parseTCRecordID(recordID)
	if err != nil {
		return DNSRecord{}, err
	}
	host := normalizeTCHost(rec.Host, zone.Domain)
	line := strings.TrimSpace(rec.Line)
	if line == "" || line == "default" {
		line = "默认"
	}
	ttl := rec.TTL
	if ttl <= 0 {
		ttl = 600
	}
	recType := strings.ToUpper(strings.TrimSpace(rec.Type))
	status := "ENABLE"
	if strings.EqualFold(rec.Status, "disabled") {
		status = "DISABLE"
	}
	payload := map[string]any{
		"Domain":     zone.Domain,
		"RecordId":   id,
		"SubDomain":  host,
		"RecordType": recType,
		"RecordLine": line,
		"Value":      strings.TrimSpace(rec.Value),
		"TTL":        ttl,
		"Status":     status,
	}
	if recType == "MX" {
		mx := rec.MX
		if mx <= 0 {
			mx = 10
		}
		payload["MX"] = mx
	}
	if err := c.call(ctx, "ModifyRecord", payload, nil); err != nil {
		return DNSRecord{}, err
	}
	remark := strings.TrimSpace(rec.Remark)
	_ = c.call(ctx, "ModifyRecordRemark", map[string]any{
		"Domain":   zone.Domain,
		"RecordId": id,
		"Remark":   remark,
	}, nil)
	outStatus := "enabled"
	if status == "DISABLE" {
		outStatus = "disabled"
	}
	return DNSRecord{
		ID:     strconv.FormatUint(id, 10),
		Host:   host,
		Type:   recType,
		Line:   line,
		Value:  strings.TrimSpace(rec.Value),
		MX:     rec.MX,
		TTL:    ttl,
		Remark: remark,
		Status: outStatus,
	}, nil
}

func (c *tencentCloudClient) DeleteRecord(ctx context.Context, zone HostedDomain, recordID string) error {
	id, err := parseTCRecordID(recordID)
	if err != nil {
		return err
	}
	return c.call(ctx, "DeleteRecord", map[string]any{
		"Domain":   zone.Domain,
		"RecordId": id,
	}, nil)
}

func (c *tencentCloudClient) SetRecordStatus(ctx context.Context, zone HostedDomain, recordID string, enabled bool) error {
	id, err := parseTCRecordID(recordID)
	if err != nil {
		return err
	}
	status := "DISABLE"
	if enabled {
		status = "ENABLE"
	}
	return c.call(ctx, "ModifyRecordStatus", map[string]any{
		"Domain":   zone.Domain,
		"RecordId": id,
		"Status":   status,
	}, nil)
}
