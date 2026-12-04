package waf

import "time"

// GlobalConfig 存储在 panel.db 的 waf_config 表（JSON）。
type GlobalConfig struct {
	Enabled             bool                         `json:"enabled"`
	Mode                string                       `json:"mode"`                  // block | observe
	CCEnabled           bool                         `json:"ccEnabled"`             // CC 限频总开关
	CCWindowSeconds     int                          `json:"ccWindowSeconds"`       // 访问时间（秒）
	CCMaxRequests       int                          `json:"ccMaxRequests"`         // 访问次数
	CCBlockSeconds      int                          `json:"ccBlockSeconds"`        // 封锁时间（秒）
	CCURLLevel          bool                         `json:"ccURLLevel"`            // URL 级防御
	CCSingleIPEnabled   bool                         `json:"ccSingleIPEnabled"`     // 单 IP 今日防御
	CCDailyMaxRequests  int                          `json:"ccDailyMaxRequests"`    // 单 IP 今日最大访问次数（≥5000）
	CCDailyMaxTrafficMB int                          `json:"ccDailyMaxTrafficMB"`   // 单 IP 今日最大流量（MB）
	CCVerifyMode        string                       `json:"ccVerifyMode"`          // 访问验证方式：off | browser | human | js
	CCAction            string                       `json:"ccAction"`              // 兼容字段
	AutoBanEnabled      bool                         `json:"autoBanEnabled"`        // 高频拦截自动封禁
	AutoBanWindow       int                          `json:"autoBanWindow"`         // 触发窗口（秒）
	AutoBanThreshold    int                          `json:"autoBanThreshold"`      // 窗口内命中次数阈值
	AutoBanDuration     int                          `json:"autoBanDuration"`       // 自动封禁时长（秒）
	SyncFirewall        bool                         `json:"syncFirewall"`          // 自动封禁是否同步至系统防火墙
	RetentionDays       int                          `json:"retentionDays"`         // 攻击日志保留天数
	AllowIPs            []string                     `json:"allowIPs"`              // 全局 IP/CIDR/IP段 白名单
	DenyIPs             []string                     `json:"denyIPs"`               // 全局 IP/CIDR/IP段 黑名单
	AllowUAs            []string                     `json:"allowUAs"`              // 全局 UA 白名单
	DenyUAs             []string                     `json:"denyUAs"`               // 全局 UA 黑名单
	AllowPaths          []string                     `json:"allowPaths"`            // 全局 URL 前缀白名单
	DenyPaths           []string                     `json:"denyPaths"`             // 全局 URL 前缀黑名单
	ListRemarks         map[string]map[string]string `json:"listRemarks,omitempty"` // 黑白名单备注：{ kind: { entry: remark } }
	BlockHTML           string                       `json:"blockHtml"`             // 自定义拦截页 HTML（留空使用默认）
	DisabledRuleGroups  []string                     `json:"disabledRuleGroups"`    // 全局关闭的规则分组

	RealIP             RealIPConfig             `json:"realIP"`
	AttackAlert        AttackAlertConfig        `json:"attackAlert"`
	StaticProtect      StaticProtectConfig      `json:"staticProtect"`
	SingleURLCC        SingleURLCCConfig        `json:"singleURLCC"`
	URLEnhanced        URLEnhancedConfig        `json:"urlEnhanced"`
	ChallengeWhitelist ChallengeWhitelistConfig `json:"challengeWhitelist"`

	NonBrowser       NonBrowserConfig   `json:"nonBrowser"`
	HTTPFilter       HTTPFilterConfig   `json:"httpFilter"`
	GeoBlockForeign  GeoBlockConfig     `json:"geoBlockForeign"`
	GeoBlockDomestic GeoBlockConfig     `json:"geoBlockDomestic"`
	URLTypeBlock     URLTypeBlockConfig `json:"urlTypeBlock"`
	APIProtect       APIProtectConfig   `json:"apiProtect"`
	SpiderPool       SpiderPoolConfig   `json:"spiderPool"`

	VulnDefense VulnDefenseConfig `json:"vulnDefense"`

	SensitiveReplace SensitiveReplaceConfig `json:"sensitiveReplace"`
	URLKeywords      KeywordBlockConfig     `json:"urlKeywords"`
	ForbiddenWords   KeywordBlockConfig     `json:"forbiddenWords"`
}

type RealIPConfig struct {
	Enabled         bool     `json:"enabled"`
	Headers         []string `json:"headers"`
	TrustedProxies  []string `json:"trustedProxies"`
	TrustAllProxies bool     `json:"trustAllProxies"`
}

type AttackAlertConfig struct {
	Enabled          bool     `json:"enabled"`
	WindowSeconds    int      `json:"windowSeconds"`
	Threshold        int      `json:"threshold"`
	CooldownSeconds  int      `json:"cooldownSeconds"`
	ChannelIDs       []string `json:"channelIds"`
	DigestEnabled    bool     `json:"digestEnabled"`
	DigestFrequency  string   `json:"digestFrequency"` // daily | weekly
	DigestChannelIDs []string `json:"digestChannelIds"`
}

type StaticProtectConfig struct {
	Enabled           bool     `json:"enabled"`
	Extensions        []string `json:"extensions"`
	HotlinkEnabled    bool     `json:"hotlinkEnabled"`
	AllowEmptyReferer bool     `json:"allowEmptyReferer"`
	AllowedReferers   []string `json:"allowedReferers"`
	CCWindowSeconds   int      `json:"ccWindowSeconds"`
	CCMaxRequests     int      `json:"ccMaxRequests"`
}

type SingleURLCCRule struct {
	Path          string `json:"path"`
	WindowSeconds int    `json:"windowSeconds"`
	MaxRequests   int    `json:"maxRequests"`
	Action        string `json:"action"` // block | observe | challenge
}

type SingleURLCCConfig struct {
	Enabled bool              `json:"enabled"`
	Rules   []SingleURLCCRule `json:"rules"`
}

type URLEnhancedRule struct {
	MatchType  string   `json:"matchType"` // url | regex
	URL        string   `json:"url"`
	Params     []string `json:"params"`
	VerifyMode string   `json:"verifyMode"` // js | browser | human
}

type URLEnhancedConfig struct {
	Enabled       bool              `json:"enabled"`
	Rules         []URLEnhancedRule `json:"rules"`
	Paths         []string          `json:"paths"`
	Action        string            `json:"action"` // challenge | block
	WindowSeconds int               `json:"windowSeconds"`
	MaxRequests   int               `json:"maxRequests"`
}

type ChallengeWhitelistConfig struct {
	Enabled         bool     `json:"enabled"`
	TTLSeconds      int      `json:"ttlSeconds"`
	IPs             []string `json:"ips"`
	Paths           []string `json:"paths"`
	AllowSearchBots bool     `json:"allowSearchBots"`
}

type NonBrowserConfig struct {
	Enabled       bool     `json:"enabled"`
	Action        string   `json:"action"` // block | challenge | observe
	BlockEmptyUA  bool     `json:"blockEmptyUA"`
	BlockScriptUA bool     `json:"blockScriptUA"`
	RequireAccept bool     `json:"requireAccept"`
	ExcludePaths  []string `json:"excludePaths"`
}

type HeaderLimitRule struct {
	Name      string `json:"name"`
	MaxLength int    `json:"maxLength"`
}

type HTTPFilterConfig struct {
	Enabled          bool              `json:"enabled"`
	Action           string            `json:"action"` // block | observe
	ResponseStatus   int               `json:"responseStatus"`
	AllowedMethods   []string          `json:"allowedMethods"`
	HeaderLimits     []HeaderLimitRule `json:"headerLimits"`
	DecodeBase64     bool              `json:"decodeBase64"`
	MaxContentLength int               `json:"maxContentLength"`
	MaxPostParams    int               `json:"maxPostParams"`
	MaxGetParams     int               `json:"maxGetParams"`
	MaxURILength     int               `json:"maxURILength"`
	MaxHeaders       int               `json:"maxHeaders"`
	BlockEmptyHost   bool              `json:"blockEmptyHost"`
	BlockIPHost      bool              `json:"blockIPHost"`
}

type GeoBlockConfig struct {
	Enabled      bool     `json:"enabled"`
	Action       string   `json:"action"` // block | observe
	ExcludePaths []string `json:"excludePaths"`
}

type URLMethodRule struct {
	URL     string   `json:"url"`
	Mode    string   `json:"mode"` // block | allow_only
	Methods []string `json:"methods"`
}

type URLTypeBlockConfig struct {
	Enabled             bool            `json:"enabled"`
	Action              string          `json:"action"` // block | observe
	ResponseStatus      int             `json:"responseStatus"`
	Rules               []URLMethodRule `json:"rules"`
	Extensions          []string        `json:"extensions"`
	BlockedContentTypes []string        `json:"blockedContentTypes"`
}

type APIProtectConfig struct {
	Enabled        bool     `json:"enabled"`
	Paths          []string `json:"paths"`
	WindowSeconds  int      `json:"windowSeconds"`
	MaxRequests    int      `json:"maxRequests"`
	RequireJSON    bool     `json:"requireJSON"`
	MaxBodyKB      int      `json:"maxBodyKB"`
	RequiredHeader string   `json:"requiredHeader"`
	ResponseStatus int      `json:"responseStatus"`
	Action         string   `json:"action"` // block | observe
}

type SpiderPoolConfig struct {
	Enabled         bool     `json:"enabled"`
	AllowSearchBots bool     `json:"allowSearchBots"`
	BlockFakeBots   bool     `json:"blockFakeBots"`
	AllowedBots     []string `json:"allowedBots"`
	BlockedBots     []string `json:"blockedBots"`
	ResponseStatus  int      `json:"responseStatus"`
	Action          string   `json:"action"` // block | observe
}

type VulnDefenseConfig struct {
	SQLiEnabled           bool     `json:"sqliEnabled"`
	SQLiAction            string   `json:"sqliAction"`
	SQLiStatus            int      `json:"sqliStatus"`
	SQLiHTML              string   `json:"sqliHtml"`
	XSSEnabled            bool     `json:"xssEnabled"`
	XSSAction             string   `json:"xssAction"`
	XSSStatus             int      `json:"xssStatus"`
	XSSHTML               string   `json:"xssHtml"`
	RCEEnabled            bool     `json:"rceEnabled"`
	RCEAction             string   `json:"rceAction"`
	SensitiveEnabled      bool     `json:"sensitiveEnabled"`
	SensitiveAction       string   `json:"sensitiveAction"`
	SensitiveResponseMask bool     `json:"sensitiveResponseMask"`
	UploadEnabled         bool     `json:"uploadEnabled"`
	UploadAction          string   `json:"uploadAction"`
	UploadStatus          int      `json:"uploadStatus"`
	UploadHTML            string   `json:"uploadHtml"`
	UploadBlockedExts     []string `json:"uploadBlockedExts"`
	CustomRulesEnabled    bool     `json:"customRulesEnabled"`
	ScannerEnabled        bool     `json:"scannerEnabled"`
	ScannerAction         string   `json:"scannerAction"`
	ScannerStatus         int      `json:"scannerStatus"`
	ScannerHeaderRegex    string   `json:"scannerHeaderRegex"`
	ScannerCookieRegex    string   `json:"scannerCookieRegex"`
	ScannerArgsRegex      string   `json:"scannerArgsRegex"`
	ScannerAutoBan        bool     `json:"scannerAutoBan"`
	ScannerExtraUAs       []string `json:"scannerExtraUAs"`
	DirScanEnabled        bool     `json:"dirScanEnabled"`
	DirScanAction         string   `json:"dirScanAction"`
	DirScanStatus         int      `json:"dirScanStatus"`
	DirScanWindow         int      `json:"dirScanWindow"`
	DirScanThreshold      int      `json:"dirScanThreshold"`
	DirScanBanDuration    int      `json:"dirScanBanDuration"`
	LoggingEnabled        bool     `json:"loggingEnabled"`
	LogObserved           bool     `json:"logObserved"`
	LogMaxMatchLen        int      `json:"logMaxMatchLen"`
	CheckBody             bool     `json:"checkBody"`
	MaxInspectBodyKB      int      `json:"maxInspectBodyKB"`
}

type SensitiveReplaceRule struct {
	Find    string `json:"find"`
	Replace string `json:"replace"`
}

type SensitiveReplaceConfig struct {
	Enabled bool                   `json:"enabled"`
	Rules   []SensitiveReplaceRule `json:"rules"`
}

type KeywordBlockConfig struct {
	Enabled        bool     `json:"enabled"`
	Action         string   `json:"action"` // block | observe
	ResponseStatus int      `json:"responseStatus"`
	IsRegex        bool     `json:"isRegex"`
	Keywords       []string `json:"keywords"`
	CheckBody      bool     `json:"checkBody"`
}

// DefaultGlobalConfig 返回默认全局 WAF 配置。
func DefaultGlobalConfig() GlobalConfig {
	return GlobalConfig{
		Enabled:             false,
		Mode:                "block",
		CCEnabled:           false,
		CCWindowSeconds:     60,
		CCMaxRequests:       120,
		CCBlockSeconds:      7200,
		CCURLLevel:          false,
		CCSingleIPEnabled:   false,
		CCDailyMaxRequests:  5000,
		CCDailyMaxTrafficMB: 1024,
		CCVerifyMode:        "off",
		CCAction:            "block",
		AutoBanEnabled:      true,
		AutoBanWindow:       300,
		AutoBanThreshold:    10,
		AutoBanDuration:     86400,
		SyncFirewall:        false,
		RetentionDays:       30,
		AllowIPs:            []string{},
		DenyIPs:             []string{},
		AllowUAs:            []string{},
		DenyUAs:             []string{},
		AllowPaths:          []string{},
		DenyPaths:           []string{},
		DisabledRuleGroups:  []string{},
		RealIP: RealIPConfig{
			Enabled:         false,
			Headers:         []string{"CF-Connecting-IP", "True-Client-IP", "X-Real-IP", "X-Forwarded-For"},
			TrustedProxies:  []string{"127.0.0.1", "::1", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16"},
			TrustAllProxies: false,
		},
		AttackAlert: AttackAlertConfig{
			Enabled:          false,
			WindowSeconds:    300,
			Threshold:        30,
			CooldownSeconds:  600,
			ChannelIDs:       []string{},
			DigestEnabled:    false,
			DigestFrequency:  "daily",
			DigestChannelIDs: []string{},
		},
		StaticProtect: StaticProtectConfig{
			Enabled:           false,
			Extensions:        []string{"jpg", "jpeg", "png", "gif", "webp", "svg", "css", "js", "woff", "woff2", "ico"},
			HotlinkEnabled:    false,
			AllowEmptyReferer: true,
			AllowedReferers:   []string{},
			CCWindowSeconds:   60,
			CCMaxRequests:     600,
		},
		SingleURLCC: SingleURLCCConfig{
			Enabled: false,
			Rules:   []SingleURLCCRule{},
		},
		URLEnhanced: URLEnhancedConfig{
			Enabled:       false,
			Rules:         []URLEnhancedRule{},
			Paths:         []string{},
			Action:        "challenge",
			WindowSeconds: 60,
			MaxRequests:   20,
		},
		ChallengeWhitelist: ChallengeWhitelistConfig{
			Enabled:         true,
			TTLSeconds:      1800,
			IPs:             []string{},
			Paths:           []string{},
			AllowSearchBots: true,
		},
		NonBrowser: NonBrowserConfig{
			Enabled:       false,
			Action:        "challenge",
			BlockEmptyUA:  true,
			BlockScriptUA: true,
			RequireAccept: false,
			ExcludePaths:  []string{"/api/", "/webhook/"},
		},
		HTTPFilter: HTTPFilterConfig{
			Enabled:        true,
			Action:         "block",
			ResponseStatus: 403,
			AllowedMethods: []string{"GET", "POST", "HEAD", "PUT", "DELETE", "PATCH", "OPTIONS"},
			HeaderLimits: []HeaderLimitRule{
				{Name: "host", MaxLength: 500},
				{Name: "connection", MaxLength: 100},
				{Name: "content-length", MaxLength: 100},
				{Name: "cache-control", MaxLength: 100},
				{Name: "upgrade-insecure-requests", MaxLength: 100},
				{Name: "origin", MaxLength: 500},
				{Name: "content-type", MaxLength: 300},
				{Name: "user-agent", MaxLength: 500},
				{Name: "accept", MaxLength: 500},
				{Name: "referer", MaxLength: 10000},
				{Name: "accept-encoding", MaxLength: 500},
				{Name: "accept-language", MaxLength: 500},
				{Name: "cookie", MaxLength: 10000},
			},
			DecodeBase64:     false,
			MaxContentLength: 800000,
			MaxPostParams:    8000,
			MaxGetParams:     1000,
			MaxURILength:     4096,
			MaxHeaders:       100,
			BlockEmptyHost:   true,
			BlockIPHost:      false,
		},
		GeoBlockForeign: GeoBlockConfig{
			Enabled:      false,
			Action:       "block",
			ExcludePaths: []string{},
		},
		GeoBlockDomestic: GeoBlockConfig{
			Enabled:      false,
			Action:       "block",
			ExcludePaths: []string{},
		},
		URLTypeBlock: URLTypeBlockConfig{
			Enabled:             false,
			Action:              "block",
			ResponseStatus:      403,
			Rules:               []URLMethodRule{},
			Extensions:          []string{"bak", "sql", "swp", "old", "orig", "env", "log"},
			BlockedContentTypes: []string{},
		},
		APIProtect: APIProtectConfig{
			Enabled:        false,
			Paths:          []string{"/api/"},
			WindowSeconds:  60,
			MaxRequests:    300,
			RequireJSON:    false,
			MaxBodyKB:      2048,
			RequiredHeader: "",
			ResponseStatus: 403,
			Action:         "block",
		},
		SpiderPool: SpiderPoolConfig{
			Enabled:         false,
			AllowSearchBots: true,
			BlockFakeBots:   false,
			AllowedBots:     []string{"Googlebot", "Baiduspider", "Bingbot", "Sogou", "360Spider", "Bytespider", "YisouSpider"},
			BlockedBots:     []string{"MJ12bot", "AhrefsBot", "SemrushBot", "DotBot"},
			ResponseStatus:  403,
			Action:          "block",
		},
		VulnDefense: VulnDefenseConfig{
			SQLiEnabled:           true,
			SQLiAction:            "block",
			SQLiStatus:            403,
			XSSEnabled:            true,
			XSSAction:             "block",
			XSSStatus:             403,
			RCEEnabled:            true,
			RCEAction:             "block",
			SensitiveEnabled:      true,
			SensitiveAction:       "block",
			SensitiveResponseMask: false,
			UploadEnabled:         true,
			UploadAction:          "block",
			UploadStatus:          403,
			UploadBlockedExts:     []string{"php", "php3", "php4", "php5", "php7", "php8", "phtml", "phar", "jsp", "jspx", "asp", "aspx", "sh", "cgi"},
			CustomRulesEnabled:    true,
			ScannerEnabled:        true,
			ScannerAction:         "block",
			ScannerStatus:         403,
			ScannerHeaderRegex:    `Acunetix-Aspect|Acunetix-Aspect-Password|Acunetix-Aspect-Queries|X-WIPP|X-RequestManager-Memo|X-Request-Memo|X-Scan-Memo`,
			ScannerCookieRegex:    `CustomCookie|acunetixCookie`,
			ScannerArgsRegex:      `/acunetix-wvs-test-for-some-inexistent-file|netsparker|acunetix_wvs_security_test|AppScan|XSS@HERE`,
			ScannerAutoBan:        true,
			ScannerExtraUAs:       []string{},
			DirScanEnabled:        false,
			DirScanAction:         "block",
			DirScanStatus:         444,
			DirScanWindow:         60,
			DirScanThreshold:      30,
			DirScanBanDuration:    1800,
			LoggingEnabled:        true,
			LogObserved:           true,
			LogMaxMatchLen:        256,
			CheckBody:             true,
			MaxInspectBodyKB:      256,
		},
		SensitiveReplace: SensitiveReplaceConfig{
			Enabled: false,
			Rules:   []SensitiveReplaceRule{},
		},
		URLKeywords: KeywordBlockConfig{
			Enabled:        false,
			Action:         "block",
			ResponseStatus: 403,
			IsRegex:        false,
			Keywords:       []string{},
			CheckBody:      false,
		},
		ForbiddenWords: KeywordBlockConfig{
			Enabled:        false,
			Action:         "block",
			ResponseStatus: 403,
			IsRegex:        false,
			Keywords:       []string{},
			CheckBody:      true,
		},
	}
}

type wafConfigRow struct {
	ID        int       `gorm:"column:id;primaryKey"`
	Data      string    `gorm:"column:data"`
	UpdatedAt time.Time `gorm:"column:updated_at"`
}

func (wafConfigRow) TableName() string { return "waf_config" }

type BuiltinOverride struct {
	RuleID    string    `json:"ruleId" gorm:"column:rule_id;primaryKey"`
	Enabled   bool      `json:"enabled" gorm:"column:enabled"`
	Action    string    `json:"action" gorm:"column:action"`
	UpdatedAt time.Time `json:"updatedAt" gorm:"column:updated_at"`
}

func (BuiltinOverride) TableName() string { return "waf_builtin_overrides" }

type CustomRule struct {
	ID            string    `json:"id" gorm:"column:id;primaryKey"`
	Name          string    `json:"name" gorm:"column:name"`
	SiteID        string    `json:"siteId" gorm:"column:site_id"`
	SiteIDs       []string  `json:"siteIds" gorm:"-"`
	HitCount      int64     `json:"hitCount" gorm:"-"`
	Enabled       bool      `json:"enabled" gorm:"column:enabled"`
	Priority      int       `json:"priority" gorm:"column:priority"`
	Action        string    `json:"action" gorm:"column:action"`                // block | observe | allow
	MatchField    string    `json:"matchField" gorm:"column:match_field"`       // uri | query | user_agent | method | ip | header | args
	MatchOperator string    `json:"matchOperator" gorm:"column:match_operator"` // contains | prefix | exact | regex
	MatchValue    string    `json:"matchValue" gorm:"column:match_value"`
	HeaderName    string    `json:"headerName" gorm:"column:header_name"`
	Remark        string    `json:"remark" gorm:"column:remark"`
	CreatedAt     time.Time `json:"createdAt" gorm:"column:created_at"`
	UpdatedAt     time.Time `json:"updatedAt" gorm:"column:updated_at"`
}

func (CustomRule) TableName() string { return "waf_custom_rules" }

type SitePolicy struct {
	SiteID            string    `json:"siteId" gorm:"column:site_id;primaryKey"`
	InheritGlobal     bool      `json:"inheritGlobal" gorm:"column:inherit_global"`
	InheritMode       bool      `json:"inheritMode" gorm:"column:inherit_mode"`
	ProtectionEnabled *bool     `json:"protectionEnabled,omitempty" gorm:"column:protection_enabled"` // nil 沿用原策略的启停状态
	Mode              string    `json:"mode" gorm:"column:mode"`                                      // off | observe | block
	CCEnabled         bool      `json:"ccEnabled" gorm:"column:cc_enabled"`
	CCWindowSeconds   int       `json:"ccWindowSeconds" gorm:"column:cc_window_seconds"`
	CCMaxRequests     int       `json:"ccMaxRequests" gorm:"column:cc_max_requests"`
	CCAction          string    `json:"ccAction" gorm:"column:cc_action"`
	GeoBlockForeign   bool      `json:"geoBlockForeign" gorm:"column:geo_block_foreign"`
	GeoBlockDomestic  bool      `json:"geoBlockDomestic" gorm:"column:geo_block_domestic"`
	CDNEnabled        bool      `json:"cdnEnabled" gorm:"column:cdn_enabled"`
	CDNConfigJSON     string    `json:"-" gorm:"column:cdn_config_json"`
	CrawlerProtect    bool      `json:"crawlerProtect" gorm:"column:crawler_protect"`
	AllowIPs          []string  `json:"allowIPs" gorm:"column:allow_ips;serializer:json"`
	DenyIPs           []string  `json:"denyIPs" gorm:"column:deny_ips;serializer:json"`
	AllowPaths        []string  `json:"allowPaths" gorm:"column:allow_paths;serializer:json"`
	DenyPaths         []string  `json:"denyPaths" gorm:"column:deny_paths;serializer:json"`
	DisabledGroups    []string  `json:"disabledGroups" gorm:"column:disabled_groups;serializer:json"`
	ConfigJSON        string    `json:"-" gorm:"column:config_json;type:text"`
	UpdatedAt         time.Time `json:"updatedAt" gorm:"column:updated_at"`
}

func (SitePolicy) TableName() string { return "waf_site_policies" }

type Exemption struct {
	ID        string    `json:"id" gorm:"column:id;primaryKey"`
	SiteID    string    `json:"siteId" gorm:"column:site_id"`
	RuleID    string    `json:"ruleId" gorm:"column:rule_id"`
	URI       string    `json:"uri" gorm:"column:uri"`
	Remark    string    `json:"remark" gorm:"column:remark"`
	CreatedAt time.Time `json:"createdAt" gorm:"column:created_at"`
}

func (Exemption) TableName() string { return "waf_exemptions" }

// ---- 以下模型存储在独立 waf.db ----

type Event struct {
	ID           int64  `json:"id" gorm:"column:id;primaryKey;autoIncrement"`
	OccurredAt   int64  `json:"occurredAt" gorm:"column:occurred_at"`
	SiteID       string `json:"siteId" gorm:"column:site_id"`
	Domain       string `json:"domain" gorm:"column:domain"`
	Scheme       string `json:"scheme,omitempty" gorm:"column:scheme"`
	ClientIP     string `json:"clientIP" gorm:"column:client_ip"`
	ReportedIP   string `json:"reportedIP,omitempty" gorm:"column:reported_ip"`
	UnverifiedIP bool   `json:"unverifiedIP,omitempty" gorm:"column:unverified_ip"`
	Location     string `json:"location" gorm:"column:location"`
	Method       string `json:"method" gorm:"column:method"`
	URI          string `json:"uri" gorm:"column:uri"`
	UserAgent    string `json:"userAgent" gorm:"column:user_agent"`
	RuleGroup    string `json:"ruleGroup" gorm:"column:rule_group"`
	RuleID       string `json:"ruleId" gorm:"column:rule_id"`
	RuleName     string `json:"ruleName" gorm:"column:rule_name"`
	Action       string `json:"action" gorm:"column:action"` // block | observe | challenge
	MatchBytes   int    `json:"matchBytes,omitempty" gorm:"column:match_bytes"`
	StatusCode   int    `json:"statusCode" gorm:"column:status_code"`
	HitCount     int64  `json:"hitCount,omitempty" gorm:"-"`
}

func (Event) TableName() string { return "waf_events" }

type Ban struct {
	ID         int64  `json:"id" gorm:"column:id;primaryKey;autoIncrement"`
	IP         string `json:"ip" gorm:"column:ip"`
	SiteID     string `json:"siteId" gorm:"column:site_id"`
	Location   string `json:"location" gorm:"column:location"`
	Reason     string `json:"reason" gorm:"column:reason"`
	Source     string `json:"source" gorm:"column:source"`                  // auto | cc | manual
	Status     string `json:"status" gorm:"column:status;default:'active'"` // active | unbanned | expired
	UnbannedAt int64  `json:"unbannedAt" gorm:"column:unbanned_at;default:0"`
	Duration   int64  `json:"duration" gorm:"column:duration;default:0"`
	NFTSynced  bool   `json:"nftSynced" gorm:"column:nft_synced"`
	ExpiresAt  int64  `json:"expiresAt" gorm:"column:expires_at"` // 0 表示永久
	CreatedAt  int64  `json:"createdAt" gorm:"column:created_at"`
}

func (Ban) TableName() string { return "waf_bans" }

type HourlyStat struct {
	HourTS        int64  `json:"hourTs" gorm:"column:hour_ts;primaryKey"`
	SiteID        string `json:"siteId" gorm:"column:site_id;primaryKey"`
	RuleGroup     string `json:"ruleGroup" gorm:"column:rule_group;primaryKey"`
	BlockedCount  int64  `json:"blockedCount" gorm:"column:blocked_count"`
	ObservedCount int64  `json:"observedCount" gorm:"column:observed_count"`
}

func (HourlyStat) TableName() string { return "waf_hourly_stats" }

type logOffset struct {
	FilePath string `gorm:"column:file_path;primaryKey"`
	Inode    uint64 `gorm:"column:inode"`
	Offset   int64  `gorm:"column:offset"`
}

func (logOffset) TableName() string { return "waf_log_offsets" }
