package domain

import (
	"bytes"
	"context"
	"encoding/json"
	"ezpanel/internal/localize"

	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

type cloudflareClient struct {
	http    *http.Client
	token   string
	baseURL string
}

func newCloudflareClient(httpClient *http.Client, token string) *cloudflareClient {
	return &cloudflareClient{
		http:    httpClient,
		token:   strings.TrimSpace(token),
		baseURL: "https://api.cloudflare.com/client/v4",
	}
}

type cfEnvelope[T any] struct {
	Success bool `json:"success"`
	Errors  []struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"errors"`
	Result     T `json:"result"`
	ResultInfo *struct {
		Page       int `json:"page"`
		PerPage    int `json:"per_page"`
		Count      int `json:"count"`
		TotalCount int `json:"total_count"`
		TotalPages int `json:"total_pages"`
	} `json:"result_info"`
}

func cfDo[T any](ctx context.Context, c *cloudflareClient, method, path string, body any) (cfEnvelope[T], error) {
	var env cfEnvelope[T]
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return env, err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return env, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return env, localize.Wrap("domain.provider.request", 1, localize.New("domain.provider.cloudflare"), err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return env, err
	}
	if err := json.Unmarshal(data, &env); err != nil {
		return env, localize.Error("domain.provider.http", localize.New("domain.provider.cloudflare"), resp.StatusCode)
	}
	if !env.Success || resp.StatusCode >= 400 {
		if len(env.Errors) > 0 {
			return env, localize.Error("domain.provider.error", localize.New("domain.provider.cloudflare"), env.Errors[0].Code, env.Errors[0].Message)
		}
		return env, localize.Error("domain.provider.http", localize.New("domain.provider.cloudflare"), resp.StatusCode)
	}
	return env, nil
}

func (c *cloudflareClient) Test(ctx context.Context) error {
	_, err := cfDo[[]json.RawMessage](ctx, c, http.MethodGet, "/zones?per_page=1", nil)
	return err
}

func (c *cloudflareClient) ListZones(ctx context.Context) ([]remoteZone, error) {
	type cfZone struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Status string `json:"status"`
		Paused bool   `json:"paused"`
	}
	var out []remoteZone
	for page := 1; page <= 20; page++ {
		env, err := cfDo[[]cfZone](ctx, c, http.MethodGet, fmt.Sprintf("/zones?per_page=50&page=%d", page), nil)
		if err != nil {
			return nil, err
		}
		for _, z := range env.Result {
			st := strings.ToLower(strings.TrimSpace(z.Status))
			if z.Paused {
				st = "paused"
			}
			if st == "" {
				st = "active"
			}
			out = append(out, remoteZone{
				RemoteID: z.ID,
				Domain:   strings.ToLower(strings.TrimSpace(z.Name)),
				Status:   st,
			})
		}
		if env.ResultInfo == nil || page >= env.ResultInfo.TotalPages || len(env.Result) == 0 {
			break
		}
	}
	return out, nil
}

func (c *cloudflareClient) resolveZoneID(ctx context.Context, zone HostedDomain) (string, error) {
	if strings.TrimSpace(zone.RemoteID) != "" {
		return zone.RemoteID, nil
	}
	type cfZone struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	env, err := cfDo[[]cfZone](ctx, c, http.MethodGet, "/zones?name="+url.QueryEscape(zone.Domain), nil)
	if err != nil {
		return "", err
	}
	for _, z := range env.Result {
		if strings.EqualFold(z.Name, zone.Domain) {
			return z.ID, nil
		}
	}
	return "", localize.Error("domain.provider.domain_not_found", localize.New("domain.provider.cloudflare"), zone.Domain)
}

type cfRecord struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Type       string `json:"type"`
	Content    string `json:"content"`
	Proxied    bool   `json:"proxied"`
	TTL        int    `json:"ttl"`
	Priority   int    `json:"priority"`
	Comment    string `json:"comment"`
	ModifiedOn string `json:"modified_on"`
}

func cfFQDNToHost(fqdn, domain string) string {
	fqdn = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(fqdn)), ".")
	domain = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(domain)), ".")
	if fqdn == "" || fqdn == domain {
		return "@"
	}
	suffix := "." + domain
	if strings.HasSuffix(fqdn, suffix) {
		return strings.TrimSuffix(fqdn, suffix)
	}
	return fqdn
}

func cfHostToFQDN(host, domain string) string {
	host = strings.TrimSuffix(strings.TrimSpace(host), ".")
	domain = strings.TrimSuffix(strings.TrimSpace(domain), ".")
	if host == "" || host == "@" {
		return domain
	}
	if strings.EqualFold(host, domain) || strings.HasSuffix(strings.ToLower(host), "."+strings.ToLower(domain)) {
		return host
	}
	return host + "." + domain
}

func cfProxyableType(recType string) bool {
	switch strings.ToUpper(strings.TrimSpace(recType)) {
	case "A", "AAAA", "CNAME":
		return true
	default:
		return false
	}
}

func cfRecordToDTO(r cfRecord, domain string) DNSRecord {
	return DNSRecord{
		ID:        r.ID,
		Host:      cfFQDNToHost(r.Name, domain),
		Type:      strings.ToUpper(r.Type),
		Proxied:   r.Proxied,
		Value:     r.Content,
		MX:        r.Priority,
		TTL:       r.TTL,
		Remark:    r.Comment,
		Status:    "enabled",
		UpdatedAt: r.ModifiedOn,
	}
}

func (c *cloudflareClient) ListRecords(ctx context.Context, zone HostedDomain) ([]DNSRecord, error) {
	zoneID, err := c.resolveZoneID(ctx, zone)
	if err != nil {
		return nil, err
	}
	var out []DNSRecord
	for page := 1; page <= 20; page++ {
		env, err := cfDo[[]cfRecord](ctx, c, http.MethodGet, fmt.Sprintf("/zones/%s/dns_records?per_page=100&page=%d", url.PathEscape(zoneID), page), nil)
		if err != nil {
			return nil, err
		}
		for _, r := range env.Result {
			out = append(out, cfRecordToDTO(r, zone.Domain))
		}
		if env.ResultInfo == nil || page >= env.ResultInfo.TotalPages || len(env.Result) == 0 {
			break
		}
	}
	return out, nil
}

func cfBuildPayload(zone HostedDomain, rec DNSRecordInput) map[string]any {
	recType := strings.ToUpper(strings.TrimSpace(rec.Type))
	ttl := rec.TTL
	if ttl <= 0 {
		ttl = 1 // Cloudflare Auto TTL
	}
	payload := map[string]any{
		"type":    recType,
		"name":    cfHostToFQDN(rec.Host, zone.Domain),
		"content": strings.TrimSpace(rec.Value),
		"ttl":     ttl,
		"comment": strings.TrimSpace(rec.Remark),
	}
	if cfProxyableType(recType) {
		payload["proxied"] = rec.Proxied
		if rec.Proxied {
			payload["ttl"] = 1
		}
	}
	if recType == "MX" {
		mx := rec.MX
		if mx <= 0 {
			mx = 10
		}
		payload["priority"] = mx
	}
	return payload
}

func (c *cloudflareClient) CreateRecord(ctx context.Context, zone HostedDomain, rec DNSRecordInput) (DNSRecord, error) {
	zoneID, err := c.resolveZoneID(ctx, zone)
	if err != nil {
		return DNSRecord{}, err
	}
	env, err := cfDo[cfRecord](ctx, c, http.MethodPost, fmt.Sprintf("/zones/%s/dns_records", url.PathEscape(zoneID)), cfBuildPayload(zone, rec))
	if err != nil {
		return DNSRecord{}, err
	}
	return cfRecordToDTO(env.Result, zone.Domain), nil
}

func (c *cloudflareClient) UpdateRecord(ctx context.Context, zone HostedDomain, recordID string, rec DNSRecordInput) (DNSRecord, error) {
	zoneID, err := c.resolveZoneID(ctx, zone)
	if err != nil {
		return DNSRecord{}, err
	}
	env, err := cfDo[cfRecord](ctx, c, http.MethodPatch, fmt.Sprintf("/zones/%s/dns_records/%s", url.PathEscape(zoneID), url.PathEscape(recordID)), cfBuildPayload(zone, rec))
	if err != nil {
		return DNSRecord{}, err
	}
	return cfRecordToDTO(env.Result, zone.Domain), nil
}

func (c *cloudflareClient) DeleteRecord(ctx context.Context, zone HostedDomain, recordID string) error {
	zoneID, err := c.resolveZoneID(ctx, zone)
	if err != nil {
		return err
	}
	_, err = cfDo[json.RawMessage](ctx, c, http.MethodDelete, fmt.Sprintf("/zones/%s/dns_records/%s", url.PathEscape(zoneID), url.PathEscape(recordID)), nil)
	return err
}

func (c *cloudflareClient) SetRecordStatus(_ context.Context, _ HostedDomain, _ string, _ bool) error {
	return localize.Error("domain.cloudflare_pause_unsupported")
}
