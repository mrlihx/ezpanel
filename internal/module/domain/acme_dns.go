package domain

import (
	"context"
	"errors"
	"strings"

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
	return errors.New("DNS 服务商不可用")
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
	var dom HostedDomain
	if err := m.db.WithContext(ctx).First(&dom, "id = ?", domainID).Error; err != nil {
		return errors.New("托管域名不存在")
	}
	var p DNSProvider
	if err := m.db.WithContext(ctx).First(&p, "id = ?", dom.ProviderID).Error; err != nil {
		return errors.New("关联 DNS 服务商不存在")
	}
	creds, err := m.decryptCredentials(p.CredentialsEnc)
	if err != nil {
		return errors.New("读取 DNS 服务商凭据失败")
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
			_, err := m.pluginDNS.CallDomainDNS(ctx, pluginID, PluginDNSRequest{
				Action: action,
				Domain: record.Name,
				Record: &DNSRecordInput{Value: record.Value},
			})
			return err
		}
	}

	host := cfFQDNToHost(record.Name, dom.Domain)
	switch action {
	case "present":
		_, err := client.CreateRecord(ctx, dom, DNSRecordInput{
			Host:   host,
			Type:   "TXT",
			Value:  record.Value,
			TTL:    120,
			Remark: "EzPanel ACME DNS-01",
		})
		return err
	case "remove":
		recs, err := client.ListRecords(ctx, dom)
		if err != nil {
			return err
		}
		var firstErr error
		for _, r := range recs {
			if strings.EqualFold(r.Type, "TXT") &&
				strings.EqualFold(r.Host, host) &&
				strings.Trim(r.Value, `"`) == strings.Trim(record.Value, `"`) {
				if derr := client.DeleteRecord(ctx, dom, r.ID); derr != nil && firstErr == nil {
					firstErr = derr
				}
			}
		}
		return firstErr
	default:
		return errors.New("不支持的 DNS 验证操作")
	}
}
