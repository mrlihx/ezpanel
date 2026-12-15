package plugin

import (
	"context"
	"encoding/json"
	"time"

	"ezpanel/internal/localize"
	"ezpanel/internal/module/certificate"
	"ezpanel/internal/module/domain"
	"ezpanel/internal/store"
)

const dnsCallback = "_panel/dns"

func (m *Module) DNSProviderReady(id string) bool {
	_, manifest, err := m.readyPlugin(id)
	return err == nil && manifest.DNSProvider != nil && m.checkPermission(id, manifest, "acme.dns") == nil
}

func (m *Module) ChangeDNSRecord(ctx context.Context, id, action string, record certificate.DNSRecord) error {
	run, manifest, err := m.readyPlugin(id)
	if err != nil || manifest.DNSProvider == nil {
		return localize.Error("error.dns_validation_plugin_not_running")
	}
	if err := m.checkPermission(id, manifest, "acme.dns"); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	_, err = invokePlugin(ctx, run, id, dnsCallback, map[string]string{"action": action, "name": record.Name, "value": record.Value})
	return err
}

func (m *Module) DomainDNSProviders(ctx context.Context) ([]domain.PluginProviderSpec, error) {
	var rows []store.Plugin
	if err := m.db.WithContext(ctx).Select("id", "enabled", "manifest").Where("enabled = ? AND type = ?", true, "process").Order("id").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := []domain.PluginProviderSpec{}
	locale := localize.InContext(ctx)
	for _, p := range rows {
		var manifest Manifest
		if m.status(p) == "running" && json.Unmarshal([]byte(p.Manifest), &manifest) == nil && manifest.DNSProvider != nil && m.checkPermission(p.ID, manifest, "acme.dns") == nil {
			ext := manifest.presentation(locale).DNSProvider
			fields := ext.Fields
			if fields == nil {
				fields = []domain.PluginProviderField{}
			}
			caps := ext.Capabilities
			if caps == nil {
				caps = []string{}
			}
			out = append(out, domain.PluginProviderSpec{
				Type:         domain.PluginProviderPrefix + p.ID,
				PluginID:     p.ID,
				Name:         ext.Title,
				Description:  ext.Description,
				Fields:       fields,
				Capabilities: caps,
			})
		}
	}
	return out, nil
}

func (m *Module) CallDomainDNS(ctx context.Context, pluginID string, req domain.PluginDNSRequest) (json.RawMessage, error) {
	run, manifest, err := m.readyPlugin(pluginID)
	if err != nil || manifest.DNSProvider == nil {
		return nil, localize.Error("error.dns_validation_plugin_not_running")
	}
	if err := m.checkPermission(pluginID, manifest, "acme.dns"); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	// 兼容旧版 _panel/dns 回调格式（present/remove 时保留 name/value）。
	if (req.Action == "present" || req.Action == "remove") && req.Record != nil {
		reply, err := invokePlugin(ctx, run, pluginID, dnsCallback, map[string]string{
			"action": req.Action,
			"name":   req.Domain,
			"value":  req.Record.Value,
		})
		return reply.Data, err
	}
	reply, err := invokePlugin(ctx, run, pluginID, dnsCallback, req)
	return reply.Data, err
}
