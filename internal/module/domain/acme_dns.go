package domain

import (
	"context"
	"errors"
	"slices"
	"strings"

	"ezpanel/internal/localize"
	"ezpanel/internal/module/certificate"
)

const acmeDNSProviderPrefix = "domain:"

type compositeDNSProviders struct {
	domains  *Module
	fallback certificate.DNSProviders
}

// CompositeDNSProviders 将面板托管域名 DNS 服务商与插件 DNS 服务商组合，供证书模块自动执行 DNS-01 验证。
func (m *Module) CompositeDNSProviders(fallback certificate.DNSProviders) certificate.DNSProviders {
	return &compositeDNSProviders{domains: m, fallback: fallback}
}

func (c *compositeDNSProviders) DNSProviderReady(id string) bool {
	if domID, ok := strings.CutPrefix(id, acmeDNSProviderPrefix); ok {
		return c.domains.acmeDNSReady(domID)
	}
	if c.fallback != nil {
		return c.fallback.DNSProviderReady(id)
	}
	return false
}

func (c *compositeDNSProviders) ChangeDNSRecord(ctx context.Context, id, action string, record certificate.DNSRecord) error {
	if domID, ok := strings.CutPrefix(id, acmeDNSProviderPrefix); ok {
		return c.domains.acmeChangeDNSRecord(ctx, domID, action, record)
	}
	if c.fallback != nil {
		return c.fallback.ChangeDNSRecord(ctx, id, action, record)
	}
	return localize.Error("domain.provider_unavailable")
}

func (m *Module) acmeDNSReady(domainID string) bool {
	if m.db == nil || strings.TrimSpace(domainID) == "" {
		return false
	}
	var dom HostedDomain
	if err := m.db.First(&dom, "id = ?", domainID).Error; err != nil {
		return false
	}
	var p DNSProvider
	return m.db.First(&p, "id = ?", dom.ProviderID).Error == nil
}

func (m *Module) acmeChangeDNSRecord(ctx context.Context, domainID, action string, record certificate.DNSRecord) error {
	if action == "present" && record.Untouched != nil {
		*record.Untouched = true
	}
	var dom HostedDomain
	if err := m.db.WithContext(ctx).First(&dom, "id = ?", domainID).Error; err != nil {
		return localize.Error("domain.hosted_not_found")
	}
	var p DNSProvider
	if err := m.db.WithContext(ctx).First(&p, "id = ?", dom.ProviderID).Error; err != nil {
		return localize.Error("domain.dns_provider_link_missing")
	}
	creds, err := m.decryptCredentials(p.CredentialsEnc)
	if err != nil {
		return localize.Error("domain.credentials_read")
	}
	client, err := m.newDNSClient(ctx, p.Provider, creds)
	if err != nil {
		return err
	}
	// 旧版插件 DNS 服务商仅实现 _panel/dns present/remove 时，直接透传完整记录名。
	if pluginID, isPlugin := IsPluginProvider(p.Provider); isPlugin && m.pluginDNS != nil {
		caps := m.providerCapabilities(ctx, p.Provider)
		hasRecords := false
		for _, c := range caps {
			if c == "records" {
				hasRecords = true
				break
			}
		}
		if !hasRecords {
			if action == "remove" && (record.OwnershipTag != "" || record.ManagedID != nil && *record.ManagedID != "") {
				return errors.New("当前 DNS 插件无法核对原验证记录的归属，请手动清理")
			}
			if action == "present" && record.Untouched != nil {
				*record.Untouched = false
			}
			_, err := m.pluginDNS.CallDomainDNS(ctx, pluginID, PluginDNSRequest{
				Action: action,
				Domain: record.Name,
				Record: &DNSRecordInput{Value: record.Value},
			})
			return err
		}
	}

	m.recordMu.Lock()
	defer m.recordMu.Unlock()
	return changeACMETXT(ctx, client, dom, p.Provider, action, record)
}

func changeACMETXT(ctx context.Context, client dnsClient, dom HostedDomain, provider, action string, record certificate.DNSRecord) error {
	if action == "present" && record.Untouched != nil {
		*record.Untouched = true
	}
	host := cfFQDNToHost(record.Name, dom.Domain)
	id := ""
	if record.ManagedID != nil {
		id = *record.ManagedID
	}
	if action == "remove" && id == "" && record.OwnershipTag == "" {
		return nil
	}
	recs, err := client.ListRecords(ctx, dom)
	if err != nil {
		return err
	}
	target := strings.Trim(record.Value, `"`)
	var recordset *DNSRecord
	unconfirmed := false
	for i := range recs {
		r := &recs[i]
		if r.Type != "TXT" || !strings.EqualFold(r.Host, host) {
			continue
		}
		matches := strings.Trim(r.Value, `"`) == target ||
			slices.ContainsFunc(r.Values, func(v string) bool { return strings.Trim(v, `"`) == target })
		if action == "remove" {
			if (id != "" && r.ID == id) || (id == "" && matches && r.Remark == record.OwnershipTag && r.ID != "") {
				recordset = r
				break
			}
			unconfirmed = unconfirmed || (id == "" && matches)
			continue
		}
		if provider == ProviderHuaweiCloud {
			if hwNormalizeLine(r.Line) != "default_view" {
				continue
			}
			recordset = r
		}
		if r.Status != "disabled" && matches {
			return nil
		}
	}
	switch action {
	case "present":
		ttl := 120
		switch provider {
		case ProviderAliyun, ProviderDNSPod, ProviderTencentCloud, ProviderVolcengine, ProviderBaiduYun:
			ttl = 600
		case ProviderHuaweiCloud:
			ttl = 300
		}
		in := DNSRecordInput{Host: host, Type: "TXT", Value: record.Value, TTL: ttl, Remark: "EzPanel ACME DNS-01"}
		var saved DNSRecord
		if recordset != nil {
			if recordset.Status == "disabled" {
				return errors.New("同名的华为云 TXT 记录集已停用，请先在 DNS 管理中处理")
			}
			// 记录集 ID 已知，先保存归属，再更新远端。
			if record.TrackManaged != nil {
				if err := record.TrackManaged(recordset.ID); err != nil {
					return err
				}
			}
			if record.ManagedID != nil {
				*record.ManagedID = recordset.ID
			}
			in = acmeRecordsetInput(*recordset, append(slices.Clone(recordset.Values), hwFormatRecordValue("TXT", record.Value, 0)))
			if record.Untouched != nil {
				*record.Untouched = false
			}
			saved, err = client.UpdateRecord(ctx, dom, recordset.ID, in)
		} else {
			if record.TrackManaged != nil {
				if err := record.TrackManaged(""); err != nil {
					return err
				}
			}
			if record.OwnershipTag != "" {
				in.Remark = record.OwnershipTag
			}
			if record.Untouched != nil {
				*record.Untouched = false
			}
			saved, err = client.CreateRecord(ctx, dom, in)
		}
		if err != nil {
			return err
		}
		if saved.ID == "" {
			return errors.New("DNS 服务商未返回新验证记录的 ID")
		}
		if record.ManagedID != nil {
			*record.ManagedID = saved.ID
		}
		if record.TrackManaged != nil && recordset == nil {
			return record.TrackManaged(saved.ID)
		}
		return nil
	case "remove":
		if unconfirmed && recordset == nil {
			return errors.New("无法确认 DNS 验证记录的归属，请在证书订单中核对并手动清理")
		}
		if recordset == nil {
			return nil
		}
		if provider != ProviderHuaweiCloud {
			if strings.Trim(recordset.Value, `"`) != target {
				return nil
			}
			return client.DeleteRecord(ctx, dom, recordset.ID)
		}
		remaining := slices.DeleteFunc(slices.Clone(recordset.Values), func(v string) bool {
			return strings.Trim(v, `"`) == target
		})
		if len(remaining) == len(recordset.Values) {
			return nil
		}
		if len(remaining) == 0 {
			return client.DeleteRecord(ctx, dom, recordset.ID)
		}
		_, err := client.UpdateRecord(ctx, dom, recordset.ID, acmeRecordsetInput(*recordset, remaining))
		return err
	default:
		return localize.Error("domain.acme_action_unsupported")
	}
}

func acmeRecordsetInput(r DNSRecord, values []string) DNSRecordInput {
	return DNSRecordInput{
		Host: r.Host, Type: r.Type, Line: r.Line, TTL: r.TTL, Remark: r.Remark, Status: r.Status,
		Values: values, PreviousValues: r.Values,
	}
}
