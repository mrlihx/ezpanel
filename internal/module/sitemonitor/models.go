package sitemonitor

// GlobalSettings 网站监控全局设置（排除规则 + 四类日志保留策略）。
type GlobalSettings struct {
	ExcludeRules ExcludeRulesConfig `json:"excludeRules"`
	LogSettings  LogSettingsConfig  `json:"logSettings"`
}

type ExcludeRulesConfig struct {
	ExcludeURIs        []string `json:"excludeUris"`
	ExcludeMethods     []string `json:"excludeMethods"`
	ExcludeStatusCodes []int    `json:"excludeStatusCodes"`
	ExcludeExtensions  []string `json:"excludeExtensions"`
	ExcludeUAs         []string `json:"excludeUas"`
	ExcludeHosts       []string `json:"excludeHosts"`
	ExcludeIPs         []string `json:"excludeIps"`
}

type LogSettingsConfig struct {
	AccessRetentionDays  int `json:"accessRetentionDays"`
	AccessMaxSizeGB      int `json:"accessMaxSizeGB"`
	SlowRetentionDays    int `json:"slowRetentionDays"`
	SlowMaxSizeMB        int `json:"slowMaxSizeMB"`
	SlowThresholdMs      int `json:"slowThresholdMs"`
	SessionRetentionDays int `json:"sessionRetentionDays"`
	SessionMaxSizeMB     int `json:"sessionMaxSizeMB"`
	ErrorRetentionDays   int `json:"errorRetentionDays"`
	ErrorMaxSizeMB       int `json:"errorMaxSizeMB"`
}

// SiteMonitorConfig 单站点监控开关与慢请求独立阈值。
type SiteMonitorConfig struct {
	SiteID          string `json:"siteId"`
	Enabled         bool   `json:"enabled"`
	SlowThresholdMs int    `json:"slowThresholdMs"`
}

// SpiderRule 自定义蜘蛛识别规则。
type SpiderRule struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Pattern string `json:"pattern"`
	Enabled bool   `json:"enabled"`
}

// CustomURIRule 自定义 URI 监控规则。
type CustomURIRule struct {
	ID        string `json:"id"`
	SiteID    string `json:"siteId"`
	Name      string `json:"name"`
	URI       string `json:"uri"`
	MatchType string `json:"matchType"` // exact | prefix | contains
	CreatedAt int64  `json:"createdAt"`
}

// DefaultGlobalSettings 返回网站监控默认全局配置。
func DefaultGlobalSettings() GlobalSettings {
	return GlobalSettings{
		ExcludeRules: ExcludeRulesConfig{
			ExcludeURIs:        []string{},
			ExcludeMethods:     []string{},
			ExcludeStatusCodes: []int{},
			ExcludeExtensions:  []string{},
			ExcludeUAs:         []string{},
			ExcludeHosts:       []string{},
			ExcludeIPs:         []string{},
		},
		LogSettings: LogSettingsConfig{
			AccessRetentionDays:  30,
			AccessMaxSizeGB:      5,
			SlowRetentionDays:    30,
			SlowMaxSizeMB:        200,
			SlowThresholdMs:      1000,
			SessionRetentionDays: 30,
			SessionMaxSizeMB:     1024,
			ErrorRetentionDays:   30,
			ErrorMaxSizeMB:       100,
		},
	}
}

type siteMonitorConfigRow struct {
	ID        uint   `gorm:"primaryKey"`
	Data      string `gorm:"type:text;not null"`
	UpdatedAt int64
}

func (siteMonitorConfigRow) TableName() string { return "site_monitor_config" }

type siteMonitorSiteRow struct {
	SiteID          string `gorm:"primaryKey;size:64"`
	Enabled         bool   `gorm:"not null;default:1"`
	SlowThresholdMs int    `gorm:"not null;default:0"`
	UpdatedAt       int64
}

func (siteMonitorSiteRow) TableName() string { return "site_monitor_sites" }

type siteMonitorSpiderRow struct {
	ID      string `gorm:"primaryKey;size:64"`
	Name    string `gorm:"size:64;not null"`
	Pattern string `gorm:"size:255;not null"`
	Enabled bool   `gorm:"not null;default:1"`
}

func (siteMonitorSpiderRow) TableName() string { return "site_monitor_spiders" }

type siteMonitorCustomURIRow struct {
	ID        string `gorm:"primaryKey;size:64" json:"id"`
	SiteID    string `gorm:"size:64;not null;default:''" json:"siteId"`
	Name      string `gorm:"size:128;not null" json:"name"`
	URI       string `gorm:"size:512;not null" json:"uri"`
	MatchType string `gorm:"size:32;not null;default:'prefix'" json:"matchType"`
	CreatedAt int64  `json:"createdAt"`
}

func (siteMonitorCustomURIRow) TableName() string { return "site_monitor_custom_uris" }

// AccessLogRow 存储在 sitemonitor.db 中的访问日志记录。
type AccessLogRow struct {
	ID         int64  `gorm:"primaryKey;autoIncrement" json:"id"`
	OccurredAt int64  `gorm:"not null;index:idx_mon_time" json:"occurredAt"`
	SiteID     string `gorm:"not null;index:idx_mon_site_time" json:"siteId"`
	Host       string `gorm:"not null" json:"host"`
	Scheme     string `gorm:"not null;default:''" json:"scheme,omitempty"`
	IP         string `gorm:"not null;index:idx_mon_ip" json:"ip"`
	PeerIP     string `gorm:"not null;default:''" json:"peerIP,omitempty"`
	Country    string `gorm:"not null;default:''" json:"country"`
	Province   string `gorm:"not null;default:''" json:"province"`
	City       string `gorm:"not null;default:''" json:"city"`
	ISP        string `gorm:"not null;default:''" json:"isp"`
	Method     string `gorm:"not null" json:"method"`
	URI        string `gorm:"not null" json:"uri"`
	Status     int    `gorm:"not null" json:"status"`
	BytesOut   int64  `gorm:"not null;default:0" json:"bytesOut"`
	BytesIn    int64  `gorm:"not null;default:0" json:"bytesIn"`
	ReqMs      int64  `gorm:"not null;default:0" json:"reqMs"`
	UA         string `gorm:"not null;default:''" json:"ua"`
	Referer    string `gorm:"not null;default:''" json:"referer"`
	ClientType string `gorm:"not null;default:''" json:"clientType"`
	SpiderType string `gorm:"not null;default:''" json:"spiderType"`
	IsPV       bool   `gorm:"not null;default:0" json:"isPv"`
	IsSlow     bool   `gorm:"not null;default:0" json:"isSlow"`
}

func (AccessLogRow) TableName() string { return "monitor_access_logs" }

// VisitorSessionRow 访客会话聚合记录。
type VisitorSessionRow struct {
	SessionKey  string `gorm:"primaryKey" json:"id"`
	SiteID      string `gorm:"not null;index:idx_sess_site_date" json:"siteId"`
	DateStr     string `gorm:"not null;index:idx_sess_site_date" json:"date"`
	IP          string `gorm:"not null" json:"ip"`
	Region      string `gorm:"not null;default:''" json:"region"`
	EntryURL    string `gorm:"not null;default:''" json:"entryUrl"`
	LastURL     string `gorm:"not null;default:''" json:"lastUrl"`
	Referer     string `gorm:"not null;default:''" json:"referer"`
	LastStatus  int    `gorm:"not null;default:200" json:"status"`
	StartedAt   int64  `gorm:"not null" json:"startedAt"`
	LastSeenAt  int64  `gorm:"not null" json:"lastSeenAt"`
	DurationSec int64  `gorm:"not null;default:0" json:"durationSec"`
	PageViews   int64  `gorm:"not null;default:1" json:"pageViews"`
}

func (VisitorSessionRow) TableName() string { return "monitor_sessions" }
