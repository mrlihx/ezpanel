package domain

import (
	"context"
	"encoding/json"
	"ezpanel/internal/localize"

	"strings"
	"time"
)

const (
	ProviderCloudflare   = "cloudflare"
	ProviderAliyun       = "aliyun"
	ProviderDNSPod       = "dnspod"
	ProviderTencentCloud = "tencentcloud" // 兼容旧记录别名，新配置统一归入 dnspod + authMode=api_key
	ProviderHuaweiCloud  = "huaweicloud"
	ProviderVolcengine   = "volcengine"
	ProviderBaiduYun     = "baiduyun"
)

// DNSProvider 存储已接入的 DNS 服务商账号凭据（敏感字段加密存储）。
type DNSProvider struct {
	ID             string    `gorm:"primaryKey;size:32" json:"id"`
	Name           string    `gorm:"not null;size:128" json:"name"`
	Provider       string    `gorm:"not null;size:32;index" json:"provider"`
	CredentialsEnc string    `gorm:"not null" json:"-"`
	CredentialHint string    `gorm:"size:128" json:"credentialHint"`
	Remark         string    `gorm:"size:512" json:"remark"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

func (DNSProvider) TableName() string { return "dns_providers" }

// HostedDomain 存储托管在面板中的域名信息。
type HostedDomain struct {
	ID          string     `gorm:"primaryKey;size:32" json:"id"`
	ProviderID  string     `gorm:"not null;size:32;index;uniqueIndex:idx_provider_domain" json:"providerId"`
	Domain      string     `gorm:"not null;size:255;uniqueIndex:idx_provider_domain" json:"domain"`
	RemoteID    string     `gorm:"size:128" json:"remoteId"`
	Status      string     `gorm:"size:32;default:active" json:"status"`
	RecordCount int        `gorm:"default:0" json:"recordCount"`
	Remark      string     `gorm:"size:512" json:"remark"`
	ExpiresAt   *time.Time `json:"expiresAt"`
	ExpiresAuto bool       `gorm:"default:false" json:"expiresAuto"`
	CreatedAt   time.Time  `json:"createdAt"`
	UpdatedAt   time.Time  `json:"updatedAt"`
}

func (HostedDomain) TableName() string { return "hosted_domains" }

// ProviderCredentials 统一承接各类 DNS 服务商的认证凭据。
type ProviderCredentials struct {
	// 接入方式（腾讯云支持 api_key / token）
	AuthMode string `json:"authMode,omitempty"`
	// Cloudflare API Token
	APIToken string `json:"apiToken,omitempty"`
	// 阿里云 / 华为云 / 火山引擎 / 百度云 AccessKey
	AccessKeyID     string `json:"accessKeyId,omitempty"`
	AccessKeySecret string `json:"accessKeySecret,omitempty"`
	// 腾讯云 DNSPod Token (ID + Token)
	TokenID string `json:"tokenId,omitempty"`
	Token   string `json:"token,omitempty"`
	// 腾讯云 API 密钥 (SecretId + SecretKey)
	SecretID  string `json:"secretId,omitempty"`
	SecretKey string `json:"secretKey,omitempty"`
	// 插件 DNS 服务商动态凭据字段
	PluginFields map[string]string `json:"pluginFields,omitempty"`
}

func dnspodUsesAPIKey(creds ProviderCredentials) bool {
	switch strings.ToLower(strings.TrimSpace(creds.AuthMode)) {
	case "api_key":
		return true
	case "token":
		return false
	default:
		return strings.TrimSpace(creds.SecretID) != "" && strings.TrimSpace(creds.TokenID) == ""
	}
}

func validProviderType(p string) bool {
	if _, ok := IsPluginProvider(p); ok {
		return true
	}
	switch p {
	case ProviderCloudflare, ProviderAliyun, ProviderDNSPod, ProviderTencentCloud,
		ProviderHuaweiCloud, ProviderVolcengine, ProviderBaiduYun:
		return true
	default:
		return false
	}
}

func validateCredentials(provider string, creds ProviderCredentials) error {
	if _, ok := IsPluginProvider(provider); ok {
		return nil
	}
	switch provider {
	case ProviderCloudflare:
		if strings.TrimSpace(creds.APIToken) == "" {
			return localize.Error("domain.cloudflare_token_required")
		}
	case ProviderAliyun:
		if strings.TrimSpace(creds.AccessKeyID) == "" || strings.TrimSpace(creds.AccessKeySecret) == "" {
			return localize.Error("domain.aliyun_credentials_required")
		}
	case ProviderHuaweiCloud:
		if strings.TrimSpace(creds.AccessKeyID) == "" || strings.TrimSpace(creds.AccessKeySecret) == "" {
			return localize.Error("domain.huawei_credentials_required")
		}
	case ProviderVolcengine:
		if strings.TrimSpace(creds.AccessKeyID) == "" || strings.TrimSpace(creds.AccessKeySecret) == "" {
			return localize.Error("domain.volcengine_credentials_required")
		}
	case ProviderBaiduYun:
		if strings.TrimSpace(creds.AccessKeyID) == "" || strings.TrimSpace(creds.AccessKeySecret) == "" {
			return localize.Error("domain.baidu_credentials_required")
		}
	case ProviderDNSPod:
		if dnspodUsesAPIKey(creds) {
			if strings.TrimSpace(creds.SecretID) == "" || strings.TrimSpace(creds.SecretKey) == "" {
				return localize.Error("domain.tencent_credentials_required")
			}
		} else {
			if strings.TrimSpace(creds.TokenID) == "" || strings.TrimSpace(creds.Token) == "" {
				return localize.Error("domain.dnspod_credentials_required")
			}
		}
	case ProviderTencentCloud:
		if strings.TrimSpace(creds.SecretID) == "" || strings.TrimSpace(creds.SecretKey) == "" {
			return localize.Error("domain.tencent_credentials_required")
		}
	default:
		return localize.Error("domain.provider_unsupported")
	}
	return nil
}

func maskSecret(s string) string {
	s = strings.TrimSpace(s)
	if len(s) <= 4 {
		if s == "" {
			return ""
		}
		return "****"
	}
	if len(s) <= 8 {
		return s[:2] + "****" + s[len(s)-2:]
	}
	return s[:4] + "****" + s[len(s)-4:]
}

func credentialHint(provider string, creds ProviderCredentials) string {
	if _, ok := IsPluginProvider(provider); ok {
		for _, v := range creds.PluginFields {
			if strings.TrimSpace(v) != "" {
				return maskSecret(v)
			}
		}
		return "插件托管"
	}
	switch provider {
	case ProviderCloudflare:
		return maskSecret(creds.APIToken)
	case ProviderAliyun, ProviderHuaweiCloud, ProviderVolcengine, ProviderBaiduYun:
		return maskSecret(creds.AccessKeyID)
	case ProviderDNSPod:
		if dnspodUsesAPIKey(creds) {
			return "API: " + maskSecret(creds.SecretID)
		}
		return "Token: " + strings.TrimSpace(creds.TokenID)
	case ProviderTencentCloud:
		return "API: " + maskSecret(creds.SecretID)
	default:
		return ""
	}
}

func marshalCredentials(creds ProviderCredentials) (string, error) {
	b, err := json.Marshal(creds)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// DNSRecord 为前端展示的统一解析记录结构。
type DNSRecord struct {
	ID        string   `json:"id"`
	Host      string   `json:"host"`
	Type      string   `json:"type"`
	Line      string   `json:"line,omitempty"`
	Proxied   bool     `json:"proxied"`
	Value     string   `json:"value"`
	Values    []string `json:"values,omitempty"`
	MX        int      `json:"mx"`
	TTL       int      `json:"ttl"`
	Remark    string   `json:"remark"`
	Status    string   `json:"status"`
	UpdatedAt string   `json:"updatedAt"`
}

// HostedDNSRecord 保存在面板数据库中的域名解析记录，避免每次打开列表都实时请求服务商。
type HostedDNSRecord struct {
	ID        string    `gorm:"primaryKey;size:64" json:"id"`
	DomainID  string    `gorm:"size:64;index;not null" json:"domainId"`
	RemoteID  string    `gorm:"size:128;index;not null" json:"remoteId"`
	Host      string    `gorm:"size:255;not null" json:"host"`
	Type      string    `gorm:"size:16;not null" json:"type"`
	Line      string    `gorm:"size:64" json:"line"`
	Proxied   bool      `json:"proxied"`
	Value     string    `gorm:"type:text;not null" json:"value"`
	Values    []string  `gorm:"serializer:json;type:text" json:"values,omitempty"`
	MX        int       `json:"mx"`
	TTL       int       `json:"ttl"`
	Remark    string    `gorm:"size:512" json:"remark"`
	Status    string    `gorm:"size:16;not null" json:"status"`
	UpdatedAt string    `gorm:"size:64" json:"updatedAt"`
	CreatedAt time.Time `json:"createdAt"`
}

func (HostedDNSRecord) TableName() string { return "hosted_dns_records" }

// DNSRecordInput 为新增/更新解析记录的入参。
type DNSRecordInput struct {
	Host           string   `json:"host"`
	Type           string   `json:"type"`
	Line           string   `json:"line"`
	Proxied        bool     `json:"proxied"`
	Value          string   `json:"value"`
	Values         []string `json:"values,omitempty"`
	PreviousValues []string `json:"previousValues,omitempty"`
	MX             int      `json:"mx"`
	TTL            int      `json:"ttl"`
	Remark         string   `json:"remark"`
	Status         string   `json:"status"`
}

type remoteZone struct {
	RemoteID    string
	Domain      string
	Status      string
	RecordCount int
	ExpiresAt   *time.Time
}

type dnsClient interface {
	Test(ctx context.Context) error
	ListZones(ctx context.Context) ([]remoteZone, error)
	ListRecords(ctx context.Context, zone HostedDomain) ([]DNSRecord, error)
	CreateRecord(ctx context.Context, zone HostedDomain, rec DNSRecordInput) (DNSRecord, error)
	UpdateRecord(ctx context.Context, zone HostedDomain, recordID string, rec DNSRecordInput) (DNSRecord, error)
	DeleteRecord(ctx context.Context, zone HostedDomain, recordID string) error
	SetRecordStatus(ctx context.Context, zone HostedDomain, recordID string, enabled bool) error
}
