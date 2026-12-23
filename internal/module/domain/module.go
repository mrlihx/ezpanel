package domain

import (
	"context"
	"encoding/json"
	"ezpanel/internal/localize"

	"net/http"
	"sync"
	"time"

	"ezpanel/internal/auth"
	"ezpanel/internal/config"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type Module struct {
	recordMu    sync.Mutex
	db          *gorm.DB
	cfg         config.Config
	auth        *auth.Service
	client      *http.Client
	pluginDNS   PluginDNSBridge
	alertSender func(ctx context.Context, ruleID string, channelIDs []string, title, message string) error
}

func (m *Module) SetPluginDNS(bridge PluginDNSBridge) {
	m.pluginDNS = bridge
}

func (m *Module) SetAlertSender(fn func(ctx context.Context, ruleID string, channelIDs []string, title, message string) error) {
	m.alertSender = fn
}

func New(db *gorm.DB, cfg config.Config, a *auth.Service) (*Module, error) {
	if db != nil {
		if err := db.AutoMigrate(&DNSProvider{}, &HostedDomain{}, &HostedDNSRecord{}); err != nil {
			return nil, err
		}
	}
	return &Module{
		db:   db,
		cfg:  cfg,
		auth: a,
		client: &http.Client{
			Timeout: 20 * time.Second,
		},
	}, nil
}

func (m *Module) Name() string { return "domain" }

func (m *Module) Routes(g *gin.RouterGroup) {
	r := g.Group("/api/domains")

	r.GET("/provider-types", m.listProviderTypes)
	r.GET("/providers", m.listProviders)
	r.POST("/providers", m.createProvider)
	r.POST("/providers/test", m.testProviderDraft)
	r.GET("/providers/:id", m.getProvider)
	r.PUT("/providers/:id", m.updateProvider)
	r.DELETE("/providers/:id", m.deleteProvider)
	r.POST("/providers/:id/test", m.testProvider)
	r.GET("/providers/:id/remote-domains", m.listRemoteDomains)

	r.GET("", m.listDomains)
	r.POST("", m.createDomain)
	r.POST("/batch", m.batchCreateDomains)
	r.GET("/expiry-alert", m.getExpiryAlert)
	r.PUT("/expiry-alert", m.saveExpiryAlert)
	r.PUT("/:id", m.updateDomain)
	r.DELETE("/:id", m.deleteDomain)
	r.POST("/:id/whois", m.syncDomainWHOIS)

	r.GET("/:id/records", m.listRecords)
	r.POST("/:id/records/sync", m.syncRecords)
	r.POST("/:id/records", m.createRecord)
	r.PUT("/:id/records/:recordId", m.updateRecord)
	r.DELETE("/:id/records/:recordId", m.deleteRecord)
	r.PATCH("/:id/records/:recordId/status", m.setRecordStatus)
}

func (m *Module) decryptCredentials(enc string) (ProviderCredentials, error) {
	plain, err := store.Decrypt(m.cfg.Current().AESKey, enc)
	if err != nil {
		return ProviderCredentials{}, err
	}
	var creds ProviderCredentials
	if err := json.Unmarshal([]byte(plain), &creds); err != nil {
		return ProviderCredentials{}, err
	}
	return creds, nil
}

func (m *Module) pluginSpec(ctx context.Context, provider string) (PluginProviderSpec, bool) {
	pluginID, ok := IsPluginProvider(provider)
	if !ok || m.pluginDNS == nil {
		return PluginProviderSpec{}, false
	}
	specs, err := m.pluginDNS.DomainDNSProviders(ctx)
	if err != nil {
		return PluginProviderSpec{}, false
	}
	for _, s := range specs {
		if s.PluginID == pluginID || s.Type == provider {
			return s, true
		}
	}
	return PluginProviderSpec{}, false
}

func (m *Module) pluginSpecsMap(ctx context.Context) map[string]PluginProviderSpec {
	out := map[string]PluginProviderSpec{}
	if m.pluginDNS == nil {
		return out
	}
	specs, err := m.pluginDNS.DomainDNSProviders(ctx)
	if err != nil {
		return out
	}
	for _, s := range specs {
		out[s.Type] = s
		if s.PluginID != "" {
			out[PluginProviderPrefix+s.PluginID] = s
		}
	}
	return out
}

func capabilitiesForProvider(provider string, pluginMap map[string]PluginProviderSpec) []string {
	switch provider {
	case ProviderCloudflare:
		return []string{"zones", "records", "proxy"}
	case ProviderAliyun, ProviderDNSPod, ProviderTencentCloud,
		ProviderHuaweiCloud, ProviderVolcengine, ProviderBaiduYun:
		return []string{"zones", "records", "line", "status"}
	default:
		if spec, ok := pluginMap[provider]; ok {
			return spec.Capabilities
		}
		return []string{}
	}
}

func (m *Module) providerCapabilities(ctx context.Context, provider string) []string {
	switch provider {
	case ProviderCloudflare:
		return []string{"zones", "records", "proxy"}
	case ProviderAliyun, ProviderDNSPod, ProviderTencentCloud,
		ProviderHuaweiCloud, ProviderVolcengine, ProviderBaiduYun:
		return []string{"zones", "records", "line", "status"}
	default:
		if spec, ok := m.pluginSpec(ctx, provider); ok {
			return spec.Capabilities
		}
		return []string{}
	}
}

func (m *Module) newDNSClient(ctx context.Context, provider string, creds ProviderCredentials) (dnsClient, error) {
	if pluginID, ok := IsPluginProvider(provider); ok {
		if m.pluginDNS == nil {
			return nil, localize.Error("domain.plugin_unavailable")
		}
		caps := m.providerCapabilities(ctx, provider)
		return newPluginDNSClient(m.pluginDNS, pluginID, creds.PluginFields, caps), nil
	}
	switch provider {
	case ProviderCloudflare:
		return newCloudflareClient(m.client, creds.APIToken), nil
	case ProviderAliyun:
		return newAliyunClient(m.client, creds.AccessKeyID, creds.AccessKeySecret), nil
	case ProviderDNSPod:
		if dnspodUsesAPIKey(creds) {
			return newTencentCloudClient(m.client, creds.SecretID, creds.SecretKey), nil
		}
		return newDNSPodClient(m.client, creds.TokenID, creds.Token), nil
	case ProviderTencentCloud:
		return newTencentCloudClient(m.client, creds.SecretID, creds.SecretKey), nil
	case ProviderHuaweiCloud:
		return newHuaweiCloudClient(m.client, creds.AccessKeyID, creds.AccessKeySecret), nil
	case ProviderVolcengine:
		return newVolcengineClient(m.client, creds.AccessKeyID, creds.AccessKeySecret), nil
	case ProviderBaiduYun:
		return newBaiduYunClient(m.client, creds.AccessKeyID, creds.AccessKeySecret), nil
	default:
		return nil, localize.Error("domain.provider_unsupported")
	}
}
