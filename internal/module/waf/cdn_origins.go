package waf

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"

	"ezpanel/internal/auth"
	"ezpanel/internal/localize"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
)

const (
	cdnOriginCustomKey  = "waf_cdn_origins_custom"
	cloudflareOriginKey = "waf_cdn_origins_Cloudflare"
	cloudflareOriginURL = "https://api.cloudflare.com/client/v4/ips"
	cdnOriginMaxAge     = 30 * 24 * time.Hour
)

//go:embed cdn_origin_seed.json
var cdnOriginSeed []byte

type cdnOriginRule struct {
	Provider  string   `json:"provider,omitempty"`
	Header    string   `json:"header"`
	Ranges    []string `json:"ranges"`
	ExpiresAt int64    `json:"expiresAt,omitempty"`
}

type cdnOriginSnapshot struct {
	Ranges    []string `json:"ranges"`
	UpdatedAt int64    `json:"updatedAt"`
}

func (m *Module) loadCDNOrigins(ctx context.Context) ([]cdnOriginRule, cdnOriginRule, error) {
	var settings []store.Setting
	keys := []string{cdnOriginCustomKey, cloudflareOriginKey}
	if err := m.db.WithContext(ctx).Where("key IN ?", keys).Find(&settings).Error; err != nil {
		return nil, cdnOriginRule{}, err
	}
	rows := make(map[string]string, len(settings))
	for _, row := range settings {
		rows[row.Key] = row.Value
	}
	snapshot := cdnOriginSnapshot{UpdatedAt: time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC).Unix()}
	if err := json.Unmarshal(cdnOriginSeed, &snapshot.Ranges); err != nil {
		return nil, cdnOriginRule{}, err
	}
	if raw := rows[cloudflareOriginKey]; raw != "" {
		var cached cdnOriginSnapshot
		if err := json.Unmarshal([]byte(raw), &cached); err == nil && len(cached.Ranges) > 0 && cached.UpdatedAt >= snapshot.UpdatedAt {
			snapshot = cached
		}
	}
	builtins := []cdnOriginRule{{
		Provider: "Cloudflare", Header: "CF-Connecting-IP", Ranges: snapshot.Ranges,
		ExpiresAt: snapshot.UpdatedAt + int64(cdnOriginMaxAge/time.Second),
	}}
	custom := cdnOriginRule{Header: "X-Forwarded-For", Ranges: []string{}}
	if raw := rows[cdnOriginCustomKey]; raw != "" {
		if err := json.Unmarshal([]byte(raw), &custom); err != nil {
			return nil, cdnOriginRule{}, err
		}
	}
	return builtins, custom, nil
}

func (m *Module) getCDNOrigins(c *gin.Context) {
	if !auth.RequireAdminSession(c) {
		return
	}
	builtins, custom, err := m.loadCDNOrigins(c.Request.Context())
	if err != nil {
		response.FailEvent(c, response.System, "api.failed_to_read_trusted_proxy_settings")
		return
	}
	response.OK(c, gin.H{"builtins": builtins, "custom": custom})
}

func (m *Module) saveCDNOrigins(c *gin.Context) {
	if !auth.RequireAdminSession(c) {
		return
	}
	var in cdnOriginRule
	if !response.Bind(c, &in) {
		return
	}
	header := strings.TrimSpace(in.Header)
	if len(header) > 64 || !validHeaderName.MatchString(header) {
		response.FailEvent(c, response.Invalid, "api.please_enter_a_valid_visitor_ip_header")
		return
	}
	ranges, err := normalizeIPOrCIDRList(in.Ranges, 256)
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	if slices.ContainsFunc(ranges, unrestrictedProxy) {
		response.FailEvent(c, response.Invalid, "api.the_trusted_proxies_cannot_include_all_ip")
		return
	}
	raw, _ := json.Marshal(cdnOriginRule{Header: header, Ranges: ranges})
	c.Set("panel.auditAction", "audit.change_waf_trusted_proxies")
	if err := m.db.WithContext(c.Request.Context()).Save(&store.Setting{Key: cdnOriginCustomKey, Value: string(raw)}).Error; err != nil {
		response.FailEvent(c, response.System, "api.failed_to_save_trusted_proxy_settings")
		return
	}
	m.syncSiteCDN(c)
}

func fetchCloudflareOrigins(ctx context.Context, client *http.Client) ([]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, cloudflareOriginURL, nil)
	if err != nil {
		return nil, err
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", res.StatusCode)
	}
	var data struct {
		Success bool `json:"success"`
		Result  struct {
			IPv4 []string `json:"ipv4_cidrs"`
			IPv6 []string `json:"ipv6_cidrs"`
		} `json:"result"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&data); err != nil || !data.Success {
		return nil, localize.Error("error.failed_response_for_cloudflare_ip_interface")
	}
	ranges := append(data.Result.IPv4, data.Result.IPv6...)
	if len(ranges) == 0 || len(ranges) > 4096 {
		return nil, localize.Error("error.the_number_of_official_return_message_list")
	}
	for i, raw := range ranges {
		prefix, err := netip.ParsePrefix(raw)
		if err != nil || prefix.Bits() == 0 || !prefix.Addr().IsGlobalUnicast() || prefix.Addr().IsPrivate() {
			return nil, localize.Error("error.the_list_of_official_return_messages_contains")
		}
		ranges[i] = prefix.Masked().String()
	}
	slices.Sort(ranges)
	return slices.Compact(ranges), nil
}

func (m *Module) runCDNOriginRefresh(ctx context.Context) {
	client := &http.Client{Timeout: 15 * time.Second}
	refresh := func() {
		ranges, err := fetchCloudflareOrigins(ctx, client)
		if err == nil {
			raw, _ := json.Marshal(cdnOriginSnapshot{Ranges: ranges, UpdatedAt: time.Now().Unix()})
			err = m.db.WithContext(ctx).Save(&store.Setting{Key: cloudflareOriginKey, Value: string(raw)}).Error
		}
		if err != nil {
			if ctx.Err() == nil {
				slog.Warn("runtime.waf_cloudflare_network_synchronization_failed", "error", err)
			}
			return
		}
		if err := m.SyncEngine(ctx, false); err != nil && !isNonFatalSyncErr(err, m.cfg.Dev) {
			slog.Warn("runtime.waf_cloudflare_network_application_failed", "error", err)
		}
	}
	refresh()
	ticker := time.NewTicker(24 * time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			refresh()
		}
	}
}
