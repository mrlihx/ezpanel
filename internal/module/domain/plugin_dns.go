package domain

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

const PluginProviderPrefix = "plugin:"

type PluginProviderField struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Type     string `json:"type"`
	Required bool   `json:"required"`
	Hint     string `json:"hint,omitempty"`
}

type PluginProviderSpec struct {
	Type         string                `json:"type"`
	PluginID     string                `json:"pluginId"`
	Name         string                `json:"name"`
	Description  string                `json:"description,omitempty"`
	Fields       []PluginProviderField `json:"fields"`
	Capabilities []string              `json:"capabilities"`
}

type PluginDNSRequest struct {
	Action      string            `json:"action"`
	Credentials map[string]string `json:"credentials,omitempty"`
	Domain      string            `json:"domain,omitempty"`
	RemoteID    string            `json:"remoteId,omitempty"`
	RecordID    string            `json:"recordId,omitempty"`
	Record      *DNSRecordInput   `json:"record,omitempty"`
	Enabled     *bool             `json:"enabled,omitempty"`
}

// PluginDNSBridge 桥接插件系统的 dnsProvider 扩展，为域名托管提供插件化 DNS 服务商支持。
type PluginDNSBridge interface {
	DomainDNSProviders(ctx context.Context) ([]PluginProviderSpec, error)
	CallDomainDNS(ctx context.Context, pluginID string, req PluginDNSRequest) (json.RawMessage, error)
}

func IsPluginProvider(provider string) (string, bool) {
	id, ok := strings.CutPrefix(strings.TrimSpace(provider), PluginProviderPrefix)
	return id, ok && id != ""
}

func (s PluginProviderSpec) HasCapability(capName string) bool {
	return slices.Contains(s.Capabilities, capName)
}

type pluginDNSClient struct {
	bridge   PluginDNSBridge
	pluginID string
	creds    map[string]string
	caps     []string
}

func newPluginDNSClient(bridge PluginDNSBridge, pluginID string, creds map[string]string, caps []string) *pluginDNSClient {
	return &pluginDNSClient{
		bridge:   bridge,
		pluginID: pluginID,
		creds:    creds,
		caps:     caps,
	}
}

func (c *pluginDNSClient) Test(ctx context.Context) error {
	if c.bridge == nil {
		return errors.New("插件服务不可用")
	}
	if len(c.caps) > 0 && !slices.Contains(c.caps, "test") && !slices.Contains(c.caps, "zones") && !slices.Contains(c.caps, "records") {
		return nil
	}
	_, err := c.bridge.CallDomainDNS(ctx, c.pluginID, PluginDNSRequest{
		Action:      "test",
		Credentials: c.creds,
	})
	return err
}

func (c *pluginDNSClient) ListZones(ctx context.Context) ([]remoteZone, error) {
	if c.bridge == nil {
		return nil, errors.New("插件服务不可用")
	}
	if !slices.Contains(c.caps, "zones") {
		return nil, errors.New("该插件未声明云端域名列表能力，请使用手动输入域名添加")
	}
	raw, err := c.bridge.CallDomainDNS(ctx, c.pluginID, PluginDNSRequest{
		Action:      "zones",
		Credentials: c.creds,
	})
	if err != nil {
		return nil, err
	}
	var items []struct {
		RemoteID    string `json:"remoteId"`
		Domain      string `json:"domain"`
		Status      string `json:"status"`
		RecordCount int    `json:"recordCount"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &items); err != nil {
			var wrapped struct {
				List []struct {
					RemoteID    string `json:"remoteId"`
					Domain      string `json:"domain"`
					Status      string `json:"status"`
					RecordCount int    `json:"recordCount"`
				} `json:"list"`
			}
			if werr := json.Unmarshal(raw, &wrapped); werr != nil {
				return nil, err
			}
			items = wrapped.List
		}
	}
	out := make([]remoteZone, 0, len(items))
	for _, it := range items {
		d := normalizeDomainName(it.Domain)
		if d == "" {
			continue
		}
		st := strings.TrimSpace(it.Status)
		if st == "" {
			st = "active"
		}
		out = append(out, remoteZone{
			RemoteID:    it.RemoteID,
			Domain:      d,
			Status:      st,
			RecordCount: it.RecordCount,
		})
	}
	return out, nil
}

func (c *pluginDNSClient) ListRecords(ctx context.Context, zone HostedDomain) ([]DNSRecord, error) {
	if c.bridge == nil {
		return nil, errors.New("插件服务不可用")
	}
	if !slices.Contains(c.caps, "records") {
		return nil, errors.New("该插件未实现域名解析记录管理接口（仅支持 ACME DNS-01 自动验证）")
	}
	raw, err := c.bridge.CallDomainDNS(ctx, c.pluginID, PluginDNSRequest{
		Action:      "records.list",
		Credentials: c.creds,
		Domain:      zone.Domain,
		RemoteID:    zone.RemoteID,
	})
	if err != nil {
		return nil, err
	}
	var recs []DNSRecord
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &recs); err != nil {
			var wrapped struct {
				Records []DNSRecord `json:"records"`
			}
			if werr := json.Unmarshal(raw, &wrapped); werr != nil {
				return nil, err
			}
			recs = wrapped.Records
		}
	}
	if recs == nil {
		recs = []DNSRecord{}
	}
	return recs, nil
}

func (c *pluginDNSClient) CreateRecord(ctx context.Context, zone HostedDomain, rec DNSRecordInput) (DNSRecord, error) {
	if c.bridge == nil {
		return DNSRecord{}, errors.New("插件服务不可用")
	}
	// 仅支持旧版 _panel/dns present/remove 的插件，遇到 TXT 验证记录时自动降级调用。
	if !slices.Contains(c.caps, "records") {
		if strings.EqualFold(rec.Type, "TXT") {
			fqdn := cfHostToFQDN(rec.Host, zone.Domain)
			_, err := c.bridge.CallDomainDNS(ctx, c.pluginID, PluginDNSRequest{
				Action: "present",
				Domain: fqdn,
				Record: &rec,
			})
			return DNSRecord{Host: rec.Host, Type: "TXT", Value: rec.Value, TTL: rec.TTL, Status: "enabled"}, err
		}
		return DNSRecord{}, errors.New("该插件未实现解析记录创建接口")
	}
	raw, err := c.bridge.CallDomainDNS(ctx, c.pluginID, PluginDNSRequest{
		Action:      "records.create",
		Credentials: c.creds,
		Domain:      zone.Domain,
		RemoteID:    zone.RemoteID,
		Record:      &rec,
	})
	if err != nil {
		return DNSRecord{}, err
	}
	var out DNSRecord
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &out)
	}
	return out, nil
}

func (c *pluginDNSClient) UpdateRecord(ctx context.Context, zone HostedDomain, recordID string, rec DNSRecordInput) (DNSRecord, error) {
	if c.bridge == nil {
		return DNSRecord{}, errors.New("插件服务不可用")
	}
	if !slices.Contains(c.caps, "records") {
		return DNSRecord{}, errors.New("该插件未实现解析记录编辑接口")
	}
	raw, err := c.bridge.CallDomainDNS(ctx, c.pluginID, PluginDNSRequest{
		Action:      "records.update",
		Credentials: c.creds,
		Domain:      zone.Domain,
		RemoteID:    zone.RemoteID,
		RecordID:    recordID,
		Record:      &rec,
	})
	if err != nil {
		return DNSRecord{}, err
	}
	var out DNSRecord
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &out)
	}
	return out, nil
}

func (c *pluginDNSClient) DeleteRecord(ctx context.Context, zone HostedDomain, recordID string) error {
	if c.bridge == nil {
		return errors.New("插件服务不可用")
	}
	if !slices.Contains(c.caps, "records") {
		return errors.New("该插件未实现解析记录删除接口")
	}
	_, err := c.bridge.CallDomainDNS(ctx, c.pluginID, PluginDNSRequest{
		Action:      "records.delete",
		Credentials: c.creds,
		Domain:      zone.Domain,
		RemoteID:    zone.RemoteID,
		RecordID:    recordID,
	})
	return err
}

func (c *pluginDNSClient) SetRecordStatus(ctx context.Context, zone HostedDomain, recordID string, enabled bool) error {
	if c.bridge == nil {
		return errors.New("插件服务不可用")
	}
	if !slices.Contains(c.caps, "status") {
		return errors.New("该插件不支持切换解析记录状态")
	}
	_, err := c.bridge.CallDomainDNS(ctx, c.pluginID, PluginDNSRequest{
		Action:      "records.status",
		Credentials: c.creds,
		Domain:      zone.Domain,
		RemoteID:    zone.RemoteID,
		RecordID:    recordID,
		Enabled:     &enabled,
	})
	return err
}
