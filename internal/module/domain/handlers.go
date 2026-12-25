package domain

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"ezpanel/internal/auth"
	"ezpanel/internal/localize"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type providerView struct {
	DNSProvider
	DomainCount  int64    `json:"domainCount"`
	IsPlugin     bool     `json:"isPlugin"`
	Capabilities []string `json:"capabilities"`
}

type providerDetailView struct {
	providerView
	Credentials ProviderCredentials `json:"credentials"`
}

type remoteDomainItem struct {
	RemoteID    string `json:"remoteId"`
	Domain      string `json:"domain"`
	Status      string `json:"status"`
	RecordCount int    `json:"recordCount"`
	Imported    bool   `json:"imported"`
}

type domainView struct {
	HostedDomain
	ProviderName string   `json:"providerName"`
	ProviderType string   `json:"providerType"`
	Capabilities []string `json:"capabilities"`
}

type providerInput struct {
	Name        string              `json:"name"`
	Provider    string              `json:"provider"`
	Credentials ProviderCredentials `json:"credentials"`
	Remark      string              `json:"remark"`
}

type domainInput struct {
	ProviderID string  `json:"providerId"`
	Domain     string  `json:"domain"`
	Remark     string  `json:"remark"`
	ExpiresAt  *string `json:"expiresAt"`
}

func parseExpiresAtInput(raw *string) (*time.Time, error) {
	if raw == nil {
		return nil, nil
	}
	s := strings.TrimSpace(*raw)
	if s == "" {
		return nil, nil
	}
	if len(s) >= 10 {
		if t, err := time.Parse("2006-01-02", s[:10]); err == nil {
			noon := time.Date(t.Year(), t.Month(), t.Day(), 12, 0, 0, 0, time.UTC)
			return &noon, nil
		}
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		utc := t.UTC()
		return &utc, nil
	}
	return nil, localize.Error("domain.expiry_format")
}

func normalizeDomainName(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.TrimPrefix(s, "https://")
	s = strings.TrimPrefix(s, "http://")
	if idx := strings.IndexByte(s, '/'); idx >= 0 {
		s = s[:idx]
	}
	if strings.ContainsAny(s, "\r\n\t ") {
		return ""
	}
	s = strings.TrimSuffix(s, ".")
	return s
}

func (m *Module) listProviderTypes(c *gin.Context) {
	ctx := c.Request.Context()
	locale := localize.FromRequest(c.Request)
	types := []PluginProviderSpec{
		{
			Type:         ProviderCloudflare,
			Name:         locale.Render(localize.New("domain.type.cloudflare.name")),
			Description:  locale.Render(localize.New("domain.type.cloudflare.description")),
			Fields:       []PluginProviderField{},
			Capabilities: []string{"zones", "records", "proxy"},
		},
		{
			Type:         ProviderAliyun,
			Name:         locale.Render(localize.New("domain.type.aliyun.name")),
			Description:  locale.Render(localize.New("domain.type.aliyun.description")),
			Fields:       []PluginProviderField{},
			Capabilities: []string{"zones", "records", "line", "status"},
		},
		{
			Type:         ProviderDNSPod,
			Name:         locale.Render(localize.New("domain.type.dnspod.name")),
			Description:  locale.Render(localize.New("domain.type.dnspod.description")),
			Fields:       []PluginProviderField{},
			Capabilities: []string{"zones", "records", "line", "status"},
		},
		{
			Type:         ProviderHuaweiCloud,
			Name:         locale.Render(localize.New("domain.type.huaweicloud.name")),
			Description:  locale.Render(localize.New("domain.type.huaweicloud.description")),
			Fields:       []PluginProviderField{},
			Capabilities: []string{"zones", "records", "line", "status"},
		},
		{
			Type:         ProviderVolcengine,
			Name:         locale.Render(localize.New("domain.type.volcengine.name")),
			Description:  locale.Render(localize.New("domain.type.volcengine.description")),
			Fields:       []PluginProviderField{},
			Capabilities: []string{"zones", "records", "line", "status"},
		},
		{
			Type:         ProviderBaiduYun,
			Name:         locale.Render(localize.New("domain.type.baiduyun.name")),
			Description:  locale.Render(localize.New("domain.type.baiduyun.description")),
			Fields:       []PluginProviderField{},
			Capabilities: []string{"zones", "records", "line", "status"},
		},
	}
	if m.pluginDNS != nil {
		if pluginSpecs, err := m.pluginDNS.DomainDNSProviders(ctx); err == nil {
			types = append(types, pluginSpecs...)
		}
	}
	response.OK(c, types)
}

func (m *Module) listProviders(c *gin.Context) {
	ctx := c.Request.Context()
	var providers []DNSProvider
	if err := m.db.WithContext(ctx).Order("created_at DESC, id DESC").Find(&providers).Error; err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	counts := map[string]int64{}
	var rows []struct {
		ProviderID string
		Count      int64
	}
	_ = m.db.WithContext(ctx).Model(&HostedDomain{}).
		Select("provider_id, count(*) as count").Group("provider_id").Scan(&rows).Error
	for _, r := range rows {
		counts[r.ProviderID] = r.Count
	}
	pluginMap := m.pluginSpecsMap(ctx)
	out := make([]providerView, 0, len(providers))
	for _, p := range providers {
		_, isPlugin := IsPluginProvider(p.Provider)
		out = append(out, providerView{
			DNSProvider:  p,
			DomainCount:  counts[p.ID],
			IsPlugin:     isPlugin,
			Capabilities: capabilitiesForProvider(p.Provider, pluginMap),
		})
	}
	response.OK(c, out)
}

func (m *Module) createProvider(c *gin.Context) {
	if !auth.RequireAdminSession(c) {
		return
	}
	var in providerInput
	if !response.Bind(c, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Provider = strings.ToLower(strings.TrimSpace(in.Provider))
	if in.Name == "" {
		response.FailEvent(c, response.Invalid, "domain.provider_name_required")
		return
	}
	if !validProviderType(in.Provider) {
		response.FailEvent(c, response.Invalid, "domain.provider_unsupported")
		return
	}
	if err := validateCredentials(in.Provider, in.Credentials); err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	plain, err := marshalCredentials(in.Credentials)
	if err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	enc, err := store.Encrypt(m.cfg.Current().AESKey, plain)
	if err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	now := time.Now().UTC()
	row := DNSProvider{
		ID:             store.ID(),
		Name:           in.Name,
		Provider:       in.Provider,
		CredentialsEnc: enc,
		CredentialHint: credentialHint(in.Provider, in.Credentials),
		Remark:         strings.TrimSpace(in.Remark),
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if err := m.db.WithContext(c.Request.Context()).Create(&row).Error; err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	c.Set("panel.auditEvent", localize.New("audit.domain.add_provider", fmt.Sprintf("%s (%s)", row.Name, row.Provider)))
	response.OK(c, providerView{DNSProvider: row, DomainCount: 0})
}

func (m *Module) updateProvider(c *gin.Context) {
	if !auth.RequireAdminSession(c) {
		return
	}
	id := c.Param("id")
	var old DNSProvider
	if err := m.db.WithContext(c.Request.Context()).First(&old, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			response.FailEvent(c, response.NotFound, "domain.provider_not_found")
		} else {
			response.Fail(c, response.Internal, "")
		}
		return
	}
	var in providerInput
	if !response.Bind(c, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		response.FailEvent(c, response.Invalid, "domain.provider_name_required")
		return
	}
	creds, err := m.decryptCredentials(old.CredentialsEnc)
	if err != nil {
		creds = ProviderCredentials{}
	}
	// 留空的密钥字段保留原值，方便只修改名称或备注。
	if _, isPlugin := IsPluginProvider(old.Provider); isPlugin {
		if creds.PluginFields == nil {
			creds.PluginFields = map[string]string{}
		}
		for k, v := range in.Credentials.PluginFields {
			if strings.TrimSpace(v) != "" {
				creds.PluginFields[k] = strings.TrimSpace(v)
			}
		}
	} else {
		switch old.Provider {
		case ProviderCloudflare:
			if strings.TrimSpace(in.Credentials.APIToken) != "" {
				creds.APIToken = strings.TrimSpace(in.Credentials.APIToken)
			}
		case ProviderAliyun, ProviderHuaweiCloud, ProviderVolcengine, ProviderBaiduYun:
			if strings.TrimSpace(in.Credentials.AccessKeyID) != "" {
				creds.AccessKeyID = strings.TrimSpace(in.Credentials.AccessKeyID)
			}
			if strings.TrimSpace(in.Credentials.AccessKeySecret) != "" {
				creds.AccessKeySecret = strings.TrimSpace(in.Credentials.AccessKeySecret)
			}
		case ProviderDNSPod:
			if mode := strings.TrimSpace(in.Credentials.AuthMode); mode != "" {
				creds.AuthMode = mode
			}
			if strings.TrimSpace(in.Credentials.TokenID) != "" {
				creds.TokenID = strings.TrimSpace(in.Credentials.TokenID)
			}
			if strings.TrimSpace(in.Credentials.Token) != "" {
				creds.Token = strings.TrimSpace(in.Credentials.Token)
			}
			if strings.TrimSpace(in.Credentials.SecretID) != "" {
				creds.SecretID = strings.TrimSpace(in.Credentials.SecretID)
			}
			if strings.TrimSpace(in.Credentials.SecretKey) != "" {
				creds.SecretKey = strings.TrimSpace(in.Credentials.SecretKey)
			}
		case ProviderTencentCloud:
			if strings.TrimSpace(in.Credentials.SecretID) != "" {
				creds.SecretID = strings.TrimSpace(in.Credentials.SecretID)
			}
			if strings.TrimSpace(in.Credentials.SecretKey) != "" {
				creds.SecretKey = strings.TrimSpace(in.Credentials.SecretKey)
			}
		}
	}
	if err := validateCredentials(old.Provider, creds); err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	plain, err := marshalCredentials(creds)
	if err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	enc, err := store.Encrypt(m.cfg.Current().AESKey, plain)
	if err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	old.Name = in.Name
	old.CredentialsEnc = enc
	old.CredentialHint = credentialHint(old.Provider, creds)
	old.Remark = strings.TrimSpace(in.Remark)
	old.UpdatedAt = time.Now().UTC()
	if err := m.db.WithContext(c.Request.Context()).Save(&old).Error; err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	c.Set("panel.auditEvent", localize.New("audit.domain.edit_provider", old.Name))
	var count int64
	_ = m.db.WithContext(c.Request.Context()).Model(&HostedDomain{}).Where("provider_id = ?", old.ID).Count(&count).Error
	response.OK(c, providerView{DNSProvider: old, DomainCount: count})
}

func (m *Module) deleteProvider(c *gin.Context) {
	if !auth.RequireAdminSession(c) {
		return
	}
	id := c.Param("id")
	var count int64
	if err := m.db.WithContext(c.Request.Context()).Model(&HostedDomain{}).Where("provider_id = ?", id).Count(&count).Error; err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	if count > 0 {
		response.FailEvent(c, response.Conflict, "domain.provider_has_domains")
		return
	}
	var existingProvider DNSProvider
	_ = m.db.WithContext(c.Request.Context()).First(&existingProvider, "id = ?", id).Error
	res := m.db.WithContext(c.Request.Context()).Delete(&DNSProvider{}, "id = ?", id)
	if res.Error != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	if res.RowsAffected == 0 {
		response.FailEvent(c, response.NotFound, "domain.provider_not_found")
		return
	}
	if existingProvider.Name != "" {
		c.Set("panel.auditEvent", localize.New("audit.domain.delete_provider", existingProvider.Name))
	}
	response.OK(c, nil)
}

func (m *Module) testProviderDraft(c *gin.Context) {
	if !auth.RequireAdminSession(c) {
		return
	}
	var in providerInput
	if !response.Bind(c, &in) {
		return
	}
	in.Provider = strings.ToLower(strings.TrimSpace(in.Provider))
	if err := validateCredentials(in.Provider, in.Credentials); err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	client, err := m.newDNSClient(c.Request.Context(), in.Provider, in.Credentials)
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	if err := client.Test(c.Request.Context()); err != nil {
		response.FailError(c, response.System, err)
		return
	}
	response.OK(c, gin.H{"ok": true})
}

func (m *Module) testProvider(c *gin.Context) {
	if !auth.RequireAdminSession(c) {
		return
	}
	var p DNSProvider
	if err := m.db.WithContext(c.Request.Context()).First(&p, "id = ?", c.Param("id")).Error; err != nil {
		response.FailEvent(c, response.NotFound, "domain.provider_not_found")
		return
	}
	creds, err := m.decryptCredentials(p.CredentialsEnc)
	if err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	client, err := m.newDNSClient(c.Request.Context(), p.Provider, creds)
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	if err := client.Test(c.Request.Context()); err != nil {
		response.FailError(c, response.System, err)
		return
	}
	response.OK(c, gin.H{"ok": true})
}

func (m *Module) listDomains(c *gin.Context) {
	var domains []HostedDomain
	q := m.db.WithContext(c.Request.Context()).Order("created_at DESC, id DESC")
	if pid := strings.TrimSpace(c.Query("providerId")); pid != "" {
		q = q.Where("provider_id = ?", pid)
	}
	if err := q.Find(&domains).Error; err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	var providers []DNSProvider
	_ = m.db.WithContext(c.Request.Context()).Find(&providers).Error
	pmap := make(map[string]DNSProvider, len(providers))
	for _, p := range providers {
		pmap[p.ID] = p
	}
	pluginMap := m.pluginSpecsMap(c.Request.Context())
	out := make([]domainView, 0, len(domains))
	for _, d := range domains {
		p := pmap[d.ProviderID]
		out = append(out, domainView{
			HostedDomain: d,
			ProviderName: p.Name,
			ProviderType: p.Provider,
			Capabilities: capabilitiesForProvider(p.Provider, pluginMap),
		})
	}
	response.OK(c, out)
}

func (m *Module) createDomain(c *gin.Context) {
	var in domainInput
	if !response.Bind(c, &in) {
		return
	}
	in.ProviderID = strings.TrimSpace(in.ProviderID)
	name := normalizeDomainName(in.Domain)
	if in.ProviderID == "" || name == "" || !strings.Contains(name, ".") {
		response.FailEvent(c, response.Invalid, "domain.domain_required")
		return
	}
	var p DNSProvider
	if err := m.db.WithContext(c.Request.Context()).First(&p, "id = ?", in.ProviderID).Error; err != nil {
		response.FailEvent(c, response.NotFound, "domain.provider_selection_missing")
		return
	}
	expiresAt, err := parseExpiresAtInput(in.ExpiresAt)
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	var dup int64
	_ = m.db.WithContext(c.Request.Context()).Model(&HostedDomain{}).
		Where("provider_id = ? AND domain = ?", p.ID, name).Count(&dup).Error
	if dup > 0 {
		response.FailEvent(c, response.Conflict, "domain.domain_duplicate")
		return
	}
	now := time.Now().UTC()
	var expiresAuto bool
	if expiresAt == nil {
		if exp, werr := m.LookupDomainExpiry(c.Request.Context(), name); werr == nil && exp != nil {
			expiresAt = exp
			expiresAuto = true
		}
	}
	row := HostedDomain{
		ID:          store.ID(),
		ProviderID:  p.ID,
		Domain:      name,
		Status:      "active",
		Remark:      strings.TrimSpace(in.Remark),
		ExpiresAt:   expiresAt,
		ExpiresAuto: expiresAuto,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	// 尝试从服务商拉取该域名的远程 ID 与记录数（失败不阻断添加）。
	var initialRecords []DNSRecord
	if creds, derr := m.decryptCredentials(p.CredentialsEnc); derr == nil {
		if client, cerr := m.newDNSClient(c.Request.Context(), p.Provider, creds); cerr == nil {
			if zones, zerr := client.ListZones(c.Request.Context()); zerr == nil {
				for _, z := range zones {
					if strings.EqualFold(z.Domain, name) {
						row.RemoteID = z.RemoteID
						row.Status = z.Status
						row.RecordCount = z.RecordCount
						break
					}
				}
			}
			if recs, rerr := client.ListRecords(c.Request.Context(), row); rerr == nil {
				row.RecordCount = len(recs)
				initialRecords = recs
			}
		}
	}
	if err := m.db.WithContext(c.Request.Context()).Create(&row).Error; err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	if initialRecords != nil {
		_ = m.replaceDomainRecords(c.Request.Context(), row.ID, initialRecords)
	}
	c.Set("panel.auditEvent", localize.New("audit.domain.add_domain", row.Domain))
	response.OK(c, domainView{
		HostedDomain: row,
		ProviderName: p.Name,
		ProviderType: p.Provider,
		Capabilities: m.providerCapabilities(c.Request.Context(), p.Provider),
	})
}

func (m *Module) getProvider(c *gin.Context) {
	if !auth.RequireAdminSession(c) {
		return
	}
	var p DNSProvider
	if err := m.db.WithContext(c.Request.Context()).First(&p, "id = ?", c.Param("id")).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			response.FailEvent(c, response.NotFound, "domain.provider_not_found")
		} else {
			response.Fail(c, response.Internal, "")
		}
		return
	}
	creds, err := m.decryptCredentials(p.CredentialsEnc)
	if err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	var count int64
	_ = m.db.WithContext(c.Request.Context()).Model(&HostedDomain{}).Where("provider_id = ?", p.ID).Count(&count).Error
	_, isPlugin := IsPluginProvider(p.Provider)
	c.Header("Cache-Control", "no-store")
	response.OK(c, providerDetailView{
		providerView: providerView{
			DNSProvider:  p,
			DomainCount:  count,
			IsPlugin:     isPlugin,
			Capabilities: m.providerCapabilities(c.Request.Context(), p.Provider),
		},
		Credentials: creds,
	})
}

func (m *Module) listRemoteDomains(c *gin.Context) {
	var p DNSProvider
	if err := m.db.WithContext(c.Request.Context()).First(&p, "id = ?", c.Param("id")).Error; err != nil {
		response.FailEvent(c, response.NotFound, "domain.provider_not_found")
		return
	}
	creds, err := m.decryptCredentials(p.CredentialsEnc)
	if err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	client, err := m.newDNSClient(c.Request.Context(), p.Provider, creds)
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	zones, err := client.ListZones(c.Request.Context())
	if err != nil {
		response.FailError(c, response.System, err)
		return
	}
	var existing []HostedDomain
	_ = m.db.WithContext(c.Request.Context()).Where("provider_id = ?", p.ID).Find(&existing).Error
	importedSet := make(map[string]bool, len(existing))
	for _, e := range existing {
		importedSet[strings.ToLower(e.Domain)] = true
	}
	items := make([]remoteDomainItem, 0, len(zones))
	for _, z := range zones {
		if z.Domain == "" {
			continue
		}
		items = append(items, remoteDomainItem{
			RemoteID:    z.RemoteID,
			Domain:      z.Domain,
			Status:      z.Status,
			RecordCount: z.RecordCount,
			Imported:    importedSet[strings.ToLower(z.Domain)],
		})
	}
	response.OK(c, items)
}

func (m *Module) batchCreateDomains(c *gin.Context) {
	var in struct {
		ProviderID string `json:"providerId"`
		Domains    []struct {
			Domain      string `json:"domain"`
			RemoteID    string `json:"remoteId"`
			Status      string `json:"status"`
			RecordCount int    `json:"recordCount"`
		} `json:"domains"`
	}
	if !response.Bind(c, &in) {
		return
	}
	in.ProviderID = strings.TrimSpace(in.ProviderID)
	if in.ProviderID == "" || len(in.Domains) == 0 {
		response.FailEvent(c, response.Invalid, "domain.domains_select")
		return
	}
	var p DNSProvider
	if err := m.db.WithContext(c.Request.Context()).First(&p, "id = ?", in.ProviderID).Error; err != nil {
		response.FailEvent(c, response.NotFound, "domain.provider_selection_missing")
		return
	}
	var client dnsClient
	if creds, derr := m.decryptCredentials(p.CredentialsEnc); derr == nil {
		client, _ = m.newDNSClient(c.Request.Context(), p.Provider, creds)
	}
	type batchCandidate struct {
		name        string
		remoteID    string
		status      string
		recordCount int
	}
	candidates := make([]batchCandidate, 0, len(in.Domains))
	seen := make(map[string]bool, len(in.Domains))
	skipped := 0
	for _, item := range in.Domains {
		name := normalizeDomainName(item.Domain)
		if name == "" || !strings.Contains(name, ".") || seen[name] {
			continue
		}
		seen[name] = true
		var dup int64
		_ = m.db.WithContext(c.Request.Context()).Model(&HostedDomain{}).
			Where("provider_id = ? AND domain = ?", p.ID, name).Count(&dup).Error
		if dup > 0 {
			skipped++
			continue
		}
		status := strings.TrimSpace(item.Status)
		if status == "" {
			status = "active"
		}
		candidates = append(candidates, batchCandidate{
			name:        name,
			remoteID:    strings.TrimSpace(item.RemoteID),
			status:      status,
			recordCount: item.RecordCount,
		})
	}

	now := time.Now().UTC()
	rows := make([]HostedDomain, len(candidates))
	recordsByIdx := make([][]DNSRecord, len(candidates))
	sem := make(chan struct{}, 5)
	var wg sync.WaitGroup
	for i, cand := range candidates {
		wg.Add(1)
		go func(idx int, cnd batchCandidate) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			row := HostedDomain{
				ID:          store.ID(),
				ProviderID:  p.ID,
				Domain:      cnd.name,
				RemoteID:    cnd.remoteID,
				Status:      cnd.status,
				RecordCount: cnd.recordCount,
				CreatedAt:   now,
				UpdatedAt:   now,
			}
			if client != nil && (row.RecordCount == 0 || p.Provider == ProviderCloudflare) {
				if recs, rerr := client.ListRecords(c.Request.Context(), row); rerr == nil {
					row.RecordCount = len(recs)
					recordsByIdx[idx] = recs
				}
			}
			if exp, werr := m.LookupDomainExpiry(c.Request.Context(), cnd.name); werr == nil && exp != nil {
				row.ExpiresAt = exp
				row.ExpiresAuto = true
			}
			rows[idx] = row
		}(i, cand)
	}
	wg.Wait()

	added := make([]domainView, 0, len(rows))
	for i, row := range rows {
		if row.ID == "" {
			continue
		}
		if err := m.db.WithContext(c.Request.Context()).Create(&row).Error; err == nil {
			if recordsByIdx[i] != nil {
				_ = m.replaceDomainRecords(c.Request.Context(), row.ID, recordsByIdx[i])
			}
			added = append(added, domainView{
				HostedDomain: row,
				ProviderName: p.Name,
				ProviderType: p.Provider,
			})
		}
	}
	if len(added) == 1 {
		c.Set("panel.auditEvent", localize.New("audit.domain.add_domain", added[0].Domain))
	} else if len(added) > 1 {
		c.Set("panel.auditEvent", localize.New("audit.domain.batch_add_domain", fmt.Sprintf("%s 等 %d 个", added[0].Domain, len(added))))
	}
	response.OK(c, gin.H{"added": len(added), "skipped": skipped, "list": added})
}

func (m *Module) syncDomainWHOIS(c *gin.Context) {
	var row HostedDomain
	if err := m.db.WithContext(c.Request.Context()).First(&row, "id = ?", c.Param("id")).Error; err != nil {
		response.FailEvent(c, response.NotFound, "domain.not_found")
		return
	}
	exp, err := m.LookupDomainExpiry(c.Request.Context(), row.Domain)
	if err != nil || exp == nil {
		response.FailEvent(c, response.System, "domain.whois_missing_expiry")
		return
	}
	row.ExpiresAt = exp
	row.ExpiresAuto = true
	row.UpdatedAt = time.Now().UTC()
	if err := m.db.WithContext(c.Request.Context()).Save(&row).Error; err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	c.Set("panel.auditEvent", localize.New("audit.domain.sync_whois", row.Domain))
	var p DNSProvider
	_ = m.db.WithContext(c.Request.Context()).First(&p, "id = ?", row.ProviderID).Error
	response.OK(c, domainView{
		HostedDomain: row,
		ProviderName: p.Name,
		ProviderType: p.Provider,
		Capabilities: m.providerCapabilities(c.Request.Context(), p.Provider),
	})
}

func (m *Module) updateDomain(c *gin.Context) {
	var row HostedDomain
	if err := m.db.WithContext(c.Request.Context()).First(&row, "id = ?", c.Param("id")).Error; err != nil {
		response.FailEvent(c, response.NotFound, "domain.not_found")
		return
	}
	var in struct {
		Remark    *string `json:"remark"`
		ExpiresAt *string `json:"expiresAt"`
	}
	if !response.Bind(c, &in) {
		return
	}
	if in.Remark != nil {
		row.Remark = strings.TrimSpace(*in.Remark)
	}
	if in.ExpiresAt != nil {
		if row.ExpiresAuto {
			response.FailEvent(c, response.Invalid, "domain.whois_read_only")
			return
		}
		exp, err := parseExpiresAtInput(in.ExpiresAt)
		if err != nil {
			response.FailError(c, response.Invalid, err)
			return
		}
		row.ExpiresAt = exp
	}
	row.UpdatedAt = time.Now().UTC()
	if err := m.db.WithContext(c.Request.Context()).Save(&row).Error; err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	c.Set("panel.auditEvent", localize.New("audit.domain.edit_domain", row.Domain))
	var p DNSProvider
	_ = m.db.WithContext(c.Request.Context()).First(&p, "id = ?", row.ProviderID).Error
	response.OK(c, domainView{
		HostedDomain: row,
		ProviderName: p.Name,
		ProviderType: p.Provider,
		Capabilities: m.providerCapabilities(c.Request.Context(), p.Provider),
	})
}

func (m *Module) deleteDomain(c *gin.Context) {
	var existing HostedDomain
	_ = m.db.WithContext(c.Request.Context()).First(&existing, "id = ?", c.Param("id")).Error
	res := m.db.WithContext(c.Request.Context()).Delete(&HostedDomain{}, "id = ?", c.Param("id"))
	if res.Error != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	if res.RowsAffected == 0 {
		response.FailEvent(c, response.NotFound, "domain.not_found")
		return
	}
	if existing.Domain != "" {
		c.Set("panel.auditEvent", localize.New("audit.domain.delete_domain", existing.Domain))
	}
	_ = m.db.WithContext(c.Request.Context()).Delete(&HostedDNSRecord{}, "domain_id = ?", c.Param("id")).Error
	_ = m.db.WithContext(c.Request.Context()).Delete(&store.Setting{}, "key = ?", "domain.expiry_notified."+c.Param("id")).Error
	response.OK(c, nil)
}

func (m *Module) loadDomainClient(c *gin.Context) (HostedDomain, DNSProvider, dnsClient, bool) {
	var dom HostedDomain
	if err := m.db.WithContext(c.Request.Context()).First(&dom, "id = ?", c.Param("id")).Error; err != nil {
		response.FailEvent(c, response.NotFound, "domain.not_found")
		return dom, DNSProvider{}, nil, false
	}
	var p DNSProvider
	if err := m.db.WithContext(c.Request.Context()).First(&p, "id = ?", dom.ProviderID).Error; err != nil {
		response.FailEvent(c, response.NotFound, "domain.provider_link_missing")
		return dom, p, nil, false
	}
	creds, err := m.decryptCredentials(p.CredentialsEnc)
	if err != nil {
		response.Fail(c, response.Internal, "")
		return dom, p, nil, false
	}
	client, err := m.newDNSClient(c.Request.Context(), p.Provider, creds)
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return dom, p, nil, false
	}
	return dom, p, client, true
}

func (m *Module) replaceDomainRecords(ctx context.Context, domainID string, records []DNSRecord) error {
	now := time.Now().UTC()
	return m.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Delete(&HostedDNSRecord{}, "domain_id = ?", domainID).Error; err != nil {
			return err
		}
		if len(records) > 0 {
			rows := make([]HostedDNSRecord, 0, len(records))
			for _, r := range records {
				rows = append(rows, HostedDNSRecord{
					ID:        store.ID(),
					DomainID:  domainID,
					RemoteID:  r.ID,
					Host:      r.Host,
					Type:      r.Type,
					Line:      r.Line,
					Proxied:   r.Proxied,
					Value:     r.Value,
					Values:    r.Values,
					MX:        r.MX,
					TTL:       r.TTL,
					Remark:    r.Remark,
					Status:    r.Status,
					UpdatedAt: r.UpdatedAt,
					CreatedAt: now,
				})
			}
			if err := tx.CreateInBatches(&rows, 200).Error; err != nil {
				return err
			}
		}
		return tx.Model(&HostedDomain{}).Where("id = ?", domainID).
			Updates(map[string]any{"record_count": len(records), "updated_at": now}).Error
	})
}

func (m *Module) loadDomainRecordsFromDB(ctx context.Context, domainID string) ([]DNSRecord, error) {
	var rows []HostedDNSRecord
	if err := m.db.WithContext(ctx).Where("domain_id = ?", domainID).Order("host, type, id").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]DNSRecord, 0, len(rows))
	for _, r := range rows {
		out = append(out, DNSRecord{
			ID:        r.RemoteID,
			Host:      r.Host,
			Type:      r.Type,
			Line:      r.Line,
			Proxied:   r.Proxied,
			Value:     r.Value,
			Values:    r.Values,
			MX:        r.MX,
			TTL:       r.TTL,
			Remark:    r.Remark,
			Status:    r.Status,
			UpdatedAt: r.UpdatedAt,
		})
	}
	return out, nil
}

func (m *Module) listRecords(c *gin.Context) {
	var dom HostedDomain
	if err := m.db.WithContext(c.Request.Context()).First(&dom, "id = ?", c.Param("id")).Error; err != nil {
		response.FailEvent(c, response.NotFound, "domain.not_found")
		return
	}
	var p DNSProvider
	if err := m.db.WithContext(c.Request.Context()).First(&p, "id = ?", dom.ProviderID).Error; err != nil {
		response.FailEvent(c, response.NotFound, "domain.provider_link_missing")
		return
	}
	records, err := m.loadDomainRecordsFromDB(c.Request.Context(), dom.ID)
	if err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	// 兼容升级前已导入的域名：若数据库尚未缓存解析记录且远端记录数 > 0，首次自动回填一次。
	if (len(records) == 0 && dom.RecordCount > 0) ||
		(p.Provider == ProviderHuaweiCloud && slices.ContainsFunc(records, func(r DNSRecord) bool { return r.Values == nil })) {
		if creds, derr := m.decryptCredentials(p.CredentialsEnc); derr == nil {
			if client, cerr := m.newDNSClient(c.Request.Context(), p.Provider, creds); cerr == nil {
				if remoteRecs, rerr := client.ListRecords(c.Request.Context(), dom); rerr == nil {
					if remoteRecs == nil {
						remoteRecs = []DNSRecord{}
					}
					_ = m.replaceDomainRecords(c.Request.Context(), dom.ID, remoteRecs)
					records = remoteRecs
				}
			}
		}
	}
	response.OK(c, gin.H{
		"domain":       dom.Domain,
		"providerType": p.Provider,
		"providerName": p.Name,
		"capabilities": m.providerCapabilities(c.Request.Context(), p.Provider),
		"records":      records,
	})
}

func (m *Module) syncRecords(c *gin.Context) {
	dom, p, client, ok := m.loadDomainClient(c)
	if !ok {
		return
	}
	records, err := client.ListRecords(c.Request.Context(), dom)
	if err != nil {
		response.FailError(c, response.System, err)
		return
	}
	if records == nil {
		records = []DNSRecord{}
	}
	if err := m.replaceDomainRecords(c.Request.Context(), dom.ID, records); err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	c.Set("panel.auditEvent", localize.New("audit.domain.sync_records", dom.Domain))
	response.OK(c, gin.H{
		"domain":       dom.Domain,
		"providerType": p.Provider,
		"providerName": p.Name,
		"capabilities": m.providerCapabilities(c.Request.Context(), p.Provider),
		"records":      records,
	})
}

func validateRecordInput(in *DNSRecordInput) error {
	in.Host = strings.TrimSpace(in.Host)
	if in.Host == "" {
		in.Host = "@"
	}
	in.Type = strings.ToUpper(strings.TrimSpace(in.Type))
	if in.Type == "" {
		return localize.Error("domain.record_type_required")
	}
	in.Value = strings.TrimSpace(in.Value)
	if in.Values != nil {
		if len(in.Values) == 0 {
			return localize.Error("domain.record_value_required")
		}
		for i, value := range in.Values {
			in.Values[i] = strings.TrimSpace(value)
			if in.Values[i] == "" {
				return localize.Error("domain.record_value_required")
			}
		}
		in.Value = in.Values[0]
	}
	if in.Value == "" {
		return localize.Error("domain.record_value_required")
	}
	if in.TTL < 0 {
		return localize.Error("domain.record_ttl_negative")
	}
	return nil
}

func (m *Module) createRecord(c *gin.Context) {
	dom, p, client, ok := m.loadDomainClient(c)
	if !ok {
		return
	}
	var in DNSRecordInput
	if !response.Bind(c, &in) {
		return
	}
	if err := validateRecordInput(&in); err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	if in.Values != nil && p.Provider != ProviderHuaweiCloud {
		response.Fail(c, response.Invalid, "仅华为云支持编辑记录集")
		return
	}
	m.recordMu.Lock()
	defer m.recordMu.Unlock()
	rec, err := client.CreateRecord(c.Request.Context(), dom, in)
	if err != nil {
		response.FailError(c, response.System, err)
		return
	}
	c.Set("panel.auditEvent", localize.New("audit.domain.add_record", dom.Domain, rec.Type, rec.Host, rec.Value))
	now := time.Now().UTC()
	// 若此前未缓存过该域名的远端记录（如批量导入后未先打开解析列表），先回填远端全量记录避免 record_count 被覆盖为 1。
	var localCount int64
	_ = m.db.WithContext(c.Request.Context()).Model(&HostedDNSRecord{}).Where("domain_id = ?", dom.ID).Count(&localCount).Error
	if localCount == 0 && dom.RecordCount > 0 {
		if remoteRecs, rerr := client.ListRecords(c.Request.Context(), dom); rerr == nil {
			if remoteRecs == nil {
				remoteRecs = []DNSRecord{}
			}
			_ = m.replaceDomainRecords(c.Request.Context(), dom.ID, remoteRecs)
			_ = m.db.WithContext(c.Request.Context()).Model(&dom).
				Updates(map[string]any{"record_count": len(remoteRecs), "updated_at": now}).Error
			response.OK(c, rec)
			return
		}
	}
	_ = m.db.WithContext(c.Request.Context()).Create(&HostedDNSRecord{
		ID:        store.ID(),
		DomainID:  dom.ID,
		RemoteID:  rec.ID,
		Host:      rec.Host,
		Type:      rec.Type,
		Line:      rec.Line,
		Proxied:   rec.Proxied,
		Value:     rec.Value,
		Values:    rec.Values,
		MX:        rec.MX,
		TTL:       rec.TTL,
		Remark:    rec.Remark,
		Status:    rec.Status,
		UpdatedAt: rec.UpdatedAt,
		CreatedAt: now,
	}).Error
	var total int64
	_ = m.db.WithContext(c.Request.Context()).Model(&HostedDNSRecord{}).Where("domain_id = ?", dom.ID).Count(&total).Error
	_ = m.db.WithContext(c.Request.Context()).Model(&dom).
		Updates(map[string]any{"record_count": int(total), "updated_at": now}).Error
	response.OK(c, rec)
}

func (m *Module) updateRecord(c *gin.Context) {
	dom, p, client, ok := m.loadDomainClient(c)
	if !ok {
		return
	}
	recordID := strings.TrimSpace(c.Param("recordId"))
	if recordID == "" {
		response.FailEvent(c, response.Invalid, "domain.record_id_required")
		return
	}
	var in DNSRecordInput
	if !response.Bind(c, &in) {
		return
	}
	if err := validateRecordInput(&in); err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	if in.Values != nil && p.Provider != ProviderHuaweiCloud {
		response.Fail(c, response.Invalid, "仅华为云支持编辑记录集")
		return
	}
	m.recordMu.Lock()
	defer m.recordMu.Unlock()
	rec, err := client.UpdateRecord(c.Request.Context(), dom, recordID, in)
	if err != nil {
		response.FailError(c, response.System, err)
		return
	}
	c.Set("panel.auditEvent", localize.New("audit.domain.edit_record", dom.Domain, rec.Type, rec.Host, rec.Value))
	_ = m.db.WithContext(c.Request.Context()).Model(&HostedDNSRecord{}).
		Where("domain_id = ? AND remote_id = ?", dom.ID, recordID).
		Select("remote_id", "host", "type", "line", "proxied", "value", "values", "mx", "ttl", "remark", "status", "updated_at").
		Updates(HostedDNSRecord{
			RemoteID: rec.ID, Host: rec.Host, Type: rec.Type, Line: rec.Line, Proxied: rec.Proxied,
			Value: rec.Value, Values: rec.Values, MX: rec.MX, TTL: rec.TTL, Remark: rec.Remark,
			Status: rec.Status, UpdatedAt: rec.UpdatedAt,
		}).Error
	response.OK(c, rec)
}

func (m *Module) deleteRecord(c *gin.Context) {
	dom, _, client, ok := m.loadDomainClient(c)
	if !ok {
		return
	}
	recordID := strings.TrimSpace(c.Param("recordId"))
	if recordID == "" {
		response.FailEvent(c, response.Invalid, "domain.record_id_required")
		return
	}
	var existing HostedDNSRecord
	_ = m.db.WithContext(c.Request.Context()).First(&existing, "domain_id = ? AND remote_id = ?", dom.ID, recordID).Error
	m.recordMu.Lock()
	defer m.recordMu.Unlock()
	if err := client.DeleteRecord(c.Request.Context(), dom, recordID); err != nil {
		response.FailError(c, response.System, err)
		return
	}
	if existing.Host != "" {
		c.Set("panel.auditEvent", localize.New("audit.domain.delete_record", dom.Domain, existing.Type, existing.Host, existing.Value))
	} else {
		c.Set("panel.auditEvent", localize.New("audit.domain.delete_record", dom.Domain, "DNS", recordID, "-"))
	}
	_ = m.db.WithContext(c.Request.Context()).Delete(&HostedDNSRecord{}, "domain_id = ? AND remote_id = ?", dom.ID, recordID).Error
	var total int64
	_ = m.db.WithContext(c.Request.Context()).Model(&HostedDNSRecord{}).Where("domain_id = ?", dom.ID).Count(&total).Error
	_ = m.db.WithContext(c.Request.Context()).Model(&dom).
		Updates(map[string]any{"record_count": int(total), "updated_at": time.Now().UTC()}).Error
	response.OK(c, nil)
}

const domainExpiryAlertKey = "domain.expiry_alert"

type domainExpiryAlertConfig struct {
	Enabled    bool     `json:"enabled"`
	Days       int      `json:"days"`
	ChannelIDs []string `json:"channelIds"`
}

func (m *Module) getExpiryAlert(c *gin.Context) {
	cfg := domainExpiryAlertConfig{Enabled: false, Days: 30, ChannelIDs: []string{}}
	var row store.Setting
	if err := m.db.WithContext(c.Request.Context()).First(&row, "key = ?", domainExpiryAlertKey).Error; err == nil && row.Value != "" {
		_ = json.Unmarshal([]byte(row.Value), &cfg)
	}
	if cfg.Days <= 0 {
		cfg.Days = 30
	}
	if cfg.ChannelIDs == nil {
		cfg.ChannelIDs = []string{}
	}
	response.OK(c, cfg)
}

func (m *Module) saveExpiryAlert(c *gin.Context) {
	var in domainExpiryAlertConfig
	if !response.Bind(c, &in) {
		return
	}
	if in.Days < 1 || in.Days > 365 {
		response.FailEvent(c, response.Invalid, "domain.alert_days_range")
		return
	}
	if in.ChannelIDs == nil {
		in.ChannelIDs = []string{}
	}
	if in.Enabled && len(in.ChannelIDs) == 0 {
		response.FailEvent(c, response.Invalid, "domain.alert_channel_required")
		return
	}
	raw, err := json.Marshal(in)
	if err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	if err := m.db.WithContext(c.Request.Context()).Save(&store.Setting{
		Key:   domainExpiryAlertKey,
		Value: string(raw),
	}).Error; err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	response.OK(c, in)
}

func (m *Module) RunExpiryAlertLoop(ctx context.Context) {
	select {
	case <-ctx.Done():
		return
	case <-time.After(30 * time.Second):
	}
	m.checkDomainExpiryAlerts(ctx)

	for {
		now := time.Now()
		next := time.Date(now.Year(), now.Month(), now.Day(), 9, 0, 0, 0, now.Location())
		if !next.After(now) {
			next = next.AddDate(0, 0, 1)
		}
		timer := time.NewTimer(time.Until(next))
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
			m.checkDomainExpiryAlerts(ctx)
		}
	}
}

func (m *Module) checkDomainExpiryAlerts(ctx context.Context) {
	m.checkDomainExpiryAlertsAt(ctx, time.Now())
}

func (m *Module) checkDomainExpiryAlertsAt(ctx context.Context, now time.Time) {
	if m.db == nil || m.alertSender == nil {
		return
	}
	cfg := domainExpiryAlertConfig{Enabled: false, Days: 30}
	var setting store.Setting
	if err := m.db.WithContext(ctx).First(&setting, "key = ?", domainExpiryAlertKey).Error; err != nil || setting.Value == "" {
		return
	}
	if err := json.Unmarshal([]byte(setting.Value), &cfg); err != nil || !cfg.Enabled || len(cfg.ChannelIDs) == 0 {
		return
	}
	if cfg.Days <= 0 {
		cfg.Days = 30
	}
	var domains []HostedDomain
	if err := m.db.WithContext(ctx).Where("expires_at IS NOT NULL").Find(&domains).Error; err != nil || len(domains) == 0 {
		return
	}
	// 仅在服务器本地时间 09:00 之后发送域名到期提醒，避免夜间打扰。
	if now.Hour() < 9 {
		return
	}
	today := now.Format("2006-01-02")
	cutoff := now.Add(time.Duration(cfg.Days) * 24 * time.Hour)
	var expiring []HostedDomain
	for _, d := range domains {
		if d.ExpiresAt == nil || d.ExpiresAt.After(cutoff) {
			continue
		}
		key := "domain.expiry_notified." + d.ID
		var marker store.Setting
		if err := m.db.WithContext(ctx).First(&marker, "key = ?", key).Error; err == nil && marker.Value == today {
			continue
		}
		expiring = append(expiring, d)
	}
	if len(expiring) == 0 {
		return
	}
	locale := store.SystemLocale(m.db)
	ctx = localize.WithLocale(ctx, locale)
	lines := make([]string, 0, len(expiring))
	for _, d := range expiring {
		daysLeft := int(d.ExpiresAt.Sub(now).Hours() / 24)
		dateStr := d.ExpiresAt.Format("2006-01-02")
		if daysLeft < 0 {
			lines = append(lines, locale.Render(localize.New("domain.notice.expired", d.Domain, dateStr, -daysLeft)))
		} else {
			lines = append(lines, locale.Render(localize.New("domain.notice.expiring", d.Domain, dateStr, daysLeft)))
		}
	}
	title := locale.Render(localize.New("domain.notice.title", len(expiring)))
	msg := strings.Join(lines, "\n")
	if err := m.alertSender(ctx, "domain-expiry", cfg.ChannelIDs, title, msg); err == nil {
		for _, d := range expiring {
			_ = m.db.WithContext(ctx).Save(&store.Setting{
				Key:   "domain.expiry_notified." + d.ID,
				Value: today,
			}).Error
		}
	}
}

func (m *Module) setRecordStatus(c *gin.Context) {
	dom, _, client, ok := m.loadDomainClient(c)
	if !ok {
		return
	}
	recordID := strings.TrimSpace(c.Param("recordId"))
	var in struct {
		Enabled bool `json:"enabled"`
	}
	if !response.Bind(c, &in) {
		return
	}
	var existing HostedDNSRecord
	_ = m.db.WithContext(c.Request.Context()).First(&existing, "domain_id = ? AND remote_id = ?", dom.ID, recordID).Error
	m.recordMu.Lock()
	defer m.recordMu.Unlock()
	if err := client.SetRecordStatus(c.Request.Context(), dom, recordID, in.Enabled); err != nil {
		response.FailError(c, response.System, err)
		return
	}
	recType := existing.Type
	recHost := existing.Host
	if recType == "" {
		recType = "DNS"
	}
	if recHost == "" {
		recHost = recordID
	}
	if in.Enabled {
		c.Set("panel.auditEvent", localize.New("audit.domain.enable_record", dom.Domain, recType, recHost))
	} else {
		c.Set("panel.auditEvent", localize.New("audit.domain.disable_record", dom.Domain, recType, recHost))
	}
	nextStatus := "disabled"
	if in.Enabled {
		nextStatus = "enabled"
	}
	_ = m.db.WithContext(c.Request.Context()).Model(&HostedDNSRecord{}).
		Where("domain_id = ? AND remote_id = ?", dom.ID, recordID).
		Updates(map[string]any{"status": nextStatus, "updated_at": time.Now().UTC().Format(time.RFC3339)}).Error
	response.OK(c, gin.H{"enabled": in.Enabled})
}
