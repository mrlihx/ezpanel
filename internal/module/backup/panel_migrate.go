package backup

import (
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"ezpanel/internal/auth"
	"ezpanel/internal/localize"
	"ezpanel/internal/module/alerts"
	"ezpanel/internal/module/waf"
	"ezpanel/internal/response"
	"ezpanel/internal/store"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	panelConfigBackupVersion  = "ezpanel-config-backup-v2"
	legacyConfigBackupVersion = "ezpanel-config-backup-v1"
	maxPanelImportBytes       = 20 << 20 // 20 MiB
)

type panelConfigBundle struct {
	WAFPolicies    *waf.MigrationPolicies     `json:"wafPolicies,omitempty"`
	Version        string                     `json:"version"`
	ExportedAt     string                     `json:"exportedAt"`
	Settings       []store.Setting            `json:"settings"`
	Websites       []panelWebsiteRecord       `json:"websites"`
	Certificates   []panelCertificateRecord   `json:"certificates"`
	CronJobs       []store.CronJob            `json:"cronJobs"`
	BackupChannels []panelBackupChannelRecord `json:"backupChannels"`
	AlertChannels  []panelAlertChannelRecord  `json:"alertChannels"`
	AlertRules     []panelAlertRuleRecord     `json:"alertRules"`
}

type panelWebsiteRecord struct {
	ID                    string    `json:"id" gorm:"column:id;primaryKey"`
	Name                  string    `json:"name" gorm:"column:name"`
	Domains               string    `json:"domains" gorm:"column:domains"`
	Type                  string    `json:"type" gorm:"column:type"`
	Root                  string    `json:"root" gorm:"column:root"`
	RootCreatedByPanel    bool      `json:"rootCreatedByPanel" gorm:"column:root_created_by_panel"`
	ProxyTarget           string    `json:"proxyTarget" gorm:"column:proxy_target"`
	ProxyRoutes           string    `json:"proxyRoutes" gorm:"column:proxy_routes"`
	SSLEnabled            bool      `json:"sslEnabled" gorm:"column:ssl_enabled"`
	ForceHTTPS            bool      `json:"forceHttps" gorm:"column:force_https"`
	SSLBindings           string    `json:"sslBindings" gorm:"column:ssl_bindings"`
	SSLAllowMismatch      bool      `json:"sslAllowMismatch" gorm:"column:ssl_allow_mismatch"`
	CertificateID         string    `json:"certificateId" gorm:"column:certificate_id"`
	Enabled               bool      `json:"enabled" gorm:"column:enabled"`
	Remark                string    `json:"remark" gorm:"column:remark"`
	PHPVersion            string    `json:"phpVersion" gorm:"column:php_version"`
	RewriteRule           string    `json:"rewriteRule" gorm:"column:rewrite_rule"`
	RedirectEnabled       bool      `json:"redirectEnabled" gorm:"column:redirect_enabled"`
	RedirectTarget        string    `json:"redirectTarget" gorm:"column:redirect_target"`
	RedirectCode          int       `json:"redirectCode" gorm:"column:redirect_code"`
	RedirectKeepURI       bool      `json:"redirectKeepUri" gorm:"column:redirect_keep_uri"`
	LogDirectory          string    `json:"logDirectory" gorm:"column:log_directory"`
	ProjectType           string    `json:"projectType" gorm:"column:project_type"`
	RuntimeEnvironment    string    `json:"runtimeEnvironment" gorm:"column:runtime_environment"`
	RuntimeVersion        string    `json:"runtimeVersion" gorm:"column:runtime_version"`
	RuntimeLaunch         string    `json:"runtimeLaunch" gorm:"column:runtime_launch"`
	RuntimeEntry          string    `json:"runtimeEntry" gorm:"column:runtime_entry"`
	RuntimeCommand        string    `json:"runtimeCommand" gorm:"column:runtime_command"`
	RuntimePort           int       `json:"runtimePort" gorm:"column:runtime_port"`
	RuntimeHostPort       int       `json:"runtimeHostPort" gorm:"column:runtime_host_port"`
	RuntimeExposePort     bool      `json:"runtimeExposePort" gorm:"column:runtime_expose_port"`
	RuntimeWorkers        int       `json:"runtimeWorkers" gorm:"column:runtime_workers"`
	RuntimeThreads        int       `json:"runtimeThreads" gorm:"column:runtime_threads"`
	RuntimeTimeout        int       `json:"runtimeTimeout" gorm:"column:runtime_timeout"`
	RuntimeFile           string    `json:"runtimeFile" gorm:"column:runtime_file"`
	RuntimeAutoStart      bool      `json:"runtimeAutoStart" gorm:"column:runtime_auto_start"`
	RuntimePackageManager string    `json:"runtimePackageManager" gorm:"column:runtime_package_manager"`
	RuntimeScript         string    `json:"runtimeScript" gorm:"column:runtime_script"`
	RuntimeRequirements   string    `json:"runtimeRequirements" gorm:"column:runtime_requirements"`
	RuntimeRegistry       string    `json:"runtimeRegistry" gorm:"column:runtime_registry"`
	RuntimePending        bool      `json:"runtimePending" gorm:"column:runtime_pending"`
	RuntimeEnv            string    `json:"runtimeEnv,omitempty" gorm:"column:runtime_env"`
	WAF                   string    `json:"waf" gorm:"column:waf"`
	CreatedAt             time.Time `json:"createdAt" gorm:"column:created_at"`
	UpdatedAt             time.Time `json:"updatedAt" gorm:"column:updated_at"`
}

func (panelWebsiteRecord) TableName() string { return "websites" }

type panelCertificateRecord struct {
	ID               string    `json:"id" gorm:"column:id;primaryKey"`
	Domains          string    `json:"domains" gorm:"column:domains"`
	Certificate      string    `json:"certificate" gorm:"column:certificate"`
	KeyEnc           string    `json:"keyEnc,omitempty" gorm:"column:key_enc"`
	Fingerprint      string    `json:"fingerprint" gorm:"column:fingerprint"`
	Issuer           string    `json:"issuer" gorm:"column:issuer"`
	NotBefore        time.Time `json:"notBefore" gorm:"column:not_before"`
	NotAfter         time.Time `json:"notAfter" gorm:"column:not_after"`
	Source           string    `json:"source" gorm:"column:source"`
	ValidationMethod string    `json:"validationMethod" gorm:"column:validation_method"`
	Email            string    `json:"email" gorm:"column:email"`
	Algorithm        string    `json:"algorithm" gorm:"column:algorithm"`
	CreatedAt        time.Time `json:"createdAt" gorm:"column:created_at"`
	UpdatedAt        time.Time `json:"updatedAt" gorm:"column:updated_at"`
}

func (panelCertificateRecord) TableName() string { return "certificates" }

type panelBackupChannelRecord struct {
	ID          string `json:"id" gorm:"column:id;primaryKey"`
	Name        string `json:"name" gorm:"column:name"`
	Protocol    string `json:"protocol" gorm:"column:protocol"`
	Endpoint    string `json:"endpoint" gorm:"column:endpoint"`
	Username    string `json:"username" gorm:"column:username"`
	Secret      string `json:"secret,omitempty" gorm:"column:secret"`
	Fingerprint string `json:"fingerprint" gorm:"column:fingerprint"`
	Enabled     bool   `json:"enabled" gorm:"column:enabled"`
}

func (panelBackupChannelRecord) TableName() string { return "backup_channels" }

type panelAlertChannelRecord struct {
	ID        string    `json:"id" gorm:"column:id;primaryKey"`
	Kind      string    `json:"kind" gorm:"column:kind"`
	Name      string    `json:"name" gorm:"column:name"`
	Enabled   bool      `json:"enabled" gorm:"column:enabled"`
	IsDefault bool      `json:"isDefault" gorm:"column:is_default"`
	Secret    string    `json:"secret,omitempty" gorm:"column:secret"`
	CreatedAt time.Time `json:"createdAt" gorm:"column:created_at"`
	UpdatedAt time.Time `json:"updatedAt" gorm:"column:updated_at"`
}

func (panelAlertChannelRecord) TableName() string { return "alert_channels" }

type panelAlertRuleRecord struct {
	ID              string     `json:"id" gorm:"column:id;primaryKey"`
	Title           string     `json:"title" gorm:"column:title"`
	Enabled         bool       `json:"enabled" gorm:"column:enabled"`
	Kind            string     `json:"kind" gorm:"column:kind"`
	Target          string     `json:"target" gorm:"column:target"`
	TargetName      string     `json:"targetName" gorm:"column:target_name"`
	IntervalSeconds int        `json:"intervalSeconds" gorm:"column:interval_seconds"`
	MaxDaily        int        `json:"maxDaily" gorm:"column:max_daily"`
	Days            int        `json:"days" gorm:"column:days"`
	Threshold       float64    `json:"threshold" gorm:"column:threshold"`
	State           string     `json:"state" gorm:"column:state"`
	LastCheckedAt   *time.Time `json:"lastCheckedAt" gorm:"column:last_checked_at"`
	NextCheckAt     time.Time  `json:"nextCheckAt" gorm:"column:next_check_at"`
	SentDate        string     `json:"sentDate" gorm:"column:sent_date"`
	SentToday       int        `json:"sentToday" gorm:"column:sent_today"`
	CreatedAt       time.Time  `json:"createdAt" gorm:"column:created_at"`
	UpdatedAt       time.Time  `json:"updatedAt" gorm:"column:updated_at"`
	ChannelIDs      []string   `json:"channelIds,omitempty" gorm:"-"`
}

func (panelAlertRuleRecord) TableName() string { return "alert_rules" }

type panelAlertRuleChannel struct {
	RuleID    string `gorm:"column:rule_id;primaryKey"`
	ChannelID string `gorm:"column:channel_id;primaryKey"`
}

func (panelAlertRuleChannel) TableName() string { return "alert_rule_channels" }

type panelImportSummary struct {
	Preview   bool           `json:"preview"`
	Warnings  []string       `json:"warnings"`
	Version   string         `json:"version"`
	Overwrite bool           `json:"overwrite"`
	Imported  map[string]int `json:"imported"`
	Skipped   map[string]int `json:"skipped"`
	Total     int            `json:"total"`
}

var migrationID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

func isExcludedPanelSettingKey(key string) bool {
	switch key {
	case "panel.hidden_menus", "panel.menu_order", "panel.menu_groups", "trash.enabled":
		return false
	default:
		return true
	}
}

func (m *Module) exportPanelConfig(c *gin.Context) {
	if !auth.RequireAdminSession(c) {
		return
	}
	ctx := c.Request.Context()
	bundle := panelConfigBundle{
		Version:        panelConfigBackupVersion,
		ExportedAt:     time.Now().UTC().Format(time.RFC3339),
		Settings:       []store.Setting{},
		Websites:       []panelWebsiteRecord{},
		Certificates:   []panelCertificateRecord{},
		CronJobs:       []store.CronJob{},
		BackupChannels: []panelBackupChannelRecord{},
		AlertChannels:  []panelAlertChannelRecord{},
		AlertRules:     []panelAlertRuleRecord{},
	}

	var allSettings []store.Setting
	if err := m.db.WithContext(ctx).Order("key ASC").Find(&allSettings).Error; err != nil {
		fail(c, err)
		return
	}
	for _, s := range allSettings {
		if isExcludedPanelSettingKey(s.Key) {
			continue
		}
		bundle.Settings = append(bundle.Settings, s)
	}

	if err := m.db.WithContext(ctx).Order("id ASC").Find(&bundle.Websites).Error; err != nil {
		fail(c, err)
		return
	}
	if err := m.db.WithContext(ctx).Order("id ASC").Find(&bundle.Certificates).Error; err != nil {
		fail(c, err)
		return
	}
	if err := m.db.WithContext(ctx).Order("id ASC").Find(&bundle.CronJobs).Error; err != nil {
		fail(c, err)
		return
	}
	if err := m.db.WithContext(ctx).Order("id ASC").Find(&bundle.BackupChannels).Error; err != nil {
		fail(c, err)
		return
	}
	if err := m.db.WithContext(ctx).Order("id ASC").Find(&bundle.AlertChannels).Error; err != nil {
		fail(c, err)
		return
	}
	if err := m.db.WithContext(ctx).Order("id ASC").Find(&bundle.AlertRules).Error; err != nil {
		fail(c, err)
		return
	}

	for i := range bundle.Websites {
		item := &bundle.Websites[i]
		item.RuntimeEnv = ""
		item.ProxyRoutes = migrationProxyRoutes(item.ProxyRoutes)
	}
	for i := range bundle.Certificates {
		bundle.Certificates[i].KeyEnc = ""
	}
	for i := range bundle.BackupChannels {
		bundle.BackupChannels[i].Secret = ""
	}
	for i := range bundle.AlertChannels {
		bundle.AlertChannels[i].Secret = ""
	}
	for i, job := range bundle.CronJobs {
		if cfg, err := migrationJobConfig(job); err == nil {
			bundle.CronJobs[i].Config = cfg
		} else {
			bundle.CronJobs[i].Config = "{}"
		}
	}
	policies, err := waf.ExportMigrationPolicies(m.db.WithContext(ctx))
	if err != nil {
		fail(c, err)
		return
	}
	bundle.WAFPolicies = policies

	var ruleChannels []panelAlertRuleChannel
	if err := m.db.WithContext(ctx).Find(&ruleChannels).Error; err == nil && len(ruleChannels) > 0 {
		byRule := make(map[string][]string)
		for _, rc := range ruleChannels {
			byRule[rc.RuleID] = append(byRule[rc.RuleID], rc.ChannelID)
		}
		for i := range bundle.AlertRules {
			if ids := byRule[bundle.AlertRules[i].ID]; len(ids) > 0 {
				bundle.AlertRules[i].ChannelIDs = ids
			}
		}
	}

	payload, err := json.MarshalIndent(bundle, "", "  ")
	if err != nil {
		fail(c, err)
		return
	}
	filename := fmt.Sprintf("ezpanel-config-%s.json", time.Now().Format("20060102-150405"))
	c.Header("Cache-Control", "no-store")
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	c.Data(http.StatusOK, "application/json; charset=utf-8", payload)
}

func parseBoolFlag(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func (m *Module) importPanelConfig(c *gin.Context) {
	if !auth.RequireAdminSession(c) {
		return
	}
	preview := parseBoolFlag(c.Query("preview"))
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxPanelImportBytes+(64<<10))
	var bundle panelConfigBundle
	overwrite := parseBoolFlag(c.Query("overwrite"))
	selectedSections := map[string]bool{}

	contentType := c.GetHeader("Content-Type")
	if strings.HasPrefix(contentType, "multipart/form-data") {
		if rawOverwrite := c.PostForm("overwrite"); rawOverwrite != "" {
			overwrite = parseBoolFlag(rawOverwrite)
		}
		if rawSections := strings.TrimSpace(c.PostForm("sections")); rawSections != "" {
			for _, part := range strings.Split(rawSections, ",") {
				if s := strings.TrimSpace(part); s != "" {
					selectedSections[s] = true
				}
			}
		}
		fileHeader, err := c.FormFile("file")
		if err != nil {
			response.FailEvent(c, response.Invalid, "api.please_upload_the_json_profile")
			return
		}
		if fileHeader.Size > maxPanelImportBytes {
			response.FailEvent(c, response.Invalid, "api.profile_size_above_20_mb_limit")
			return
		}
		f, err := fileHeader.Open()
		if err != nil {
			response.FailEvent(c, response.Invalid, "api.failed_to_read_upload_file")
			return
		}
		defer f.Close()
		raw, err := io.ReadAll(io.LimitReader(f, maxPanelImportBytes+1))
		if err != nil || int64(len(raw)) > maxPanelImportBytes {
			response.FailEvent(c, response.Invalid, "api.configuration_file_too_large_or_reading_failed")
			return
		}
		if err := json.Unmarshal(raw, &bundle); err != nil {
			response.FailEvent(c, response.Invalid, "api.profile_is_not_a_valid_json_format")
			return
		}
	} else {
		raw, err := io.ReadAll(io.LimitReader(c.Request.Body, maxPanelImportBytes+1))
		if err != nil || int64(len(raw)) > maxPanelImportBytes {
			response.FailEvent(c, response.Invalid, "api.request_too_big_or_read_failed")
			return
		}
		var wrapper struct {
			Overwrite *bool              `json:"overwrite"`
			Sections  []string           `json:"sections"`
			Bundle    *panelConfigBundle `json:"bundle"`
		}
		if err := json.Unmarshal(raw, &wrapper); err != nil {
			response.FailEvent(c, response.Invalid, "api.requester_is_not_a_valid_json_format")
			return
		}
		if wrapper.Overwrite != nil {
			overwrite = *wrapper.Overwrite
		}
		for _, s := range wrapper.Sections {
			if s = strings.TrimSpace(s); s != "" {
				selectedSections[s] = true
			}
		}
		if wrapper.Bundle != nil {
			bundle = *wrapper.Bundle
		} else if err := json.Unmarshal(raw, &bundle); err != nil {
			response.FailEvent(c, response.Invalid, "api.profile_json_format_invalid")
			return
		}
	}

	if bundle.Version != panelConfigBackupVersion && bundle.Version != legacyConfigBackupVersion {
		response.FailEvent(c, response.Invalid, "api.package_version_not_supported")
		return
	}

	wantSection := func(name string) bool {
		return len(selectedSections) == 0 || selectedSections[name]
	}

	imported := map[string]int{
		"settings":       0,
		"websites":       0,
		"certificates":   0,
		"cronJobs":       0,
		"backupChannels": 0,
		"alertChannels":  0,
		"alertRules":     0,
		"wafPolicies":    0,
	}
	skipped := map[string]int{
		"settings":       0,
		"websites":       0,
		"certificates":   0,
		"cronJobs":       0,
		"backupChannels": 0,
		"alertChannels":  0,
		"alertRules":     0,
		"wafPolicies":    0,
	}

	locale := localize.FromRequest(c.Request)
	warnings := []string{
		locale.Render(localize.New("backup.migration.credentials")),
		locale.Render(localize.New("backup.migration.disabled")),
	}
	sites := []store.Website{}
	if wantSection("websites") {
		for _, item := range bundle.Websites {
			item.ProxyRoutes = migrationProxyRoutes(item.ProxyRoutes)
			if !migrationID.MatchString(item.ID) || m.migrationSite == nil {
				skipped["websites"]++
				continue
			}
			row, err := item.site()
			if err == nil {
				row, err = m.migrationSite(row)
			}
			if err != nil {
				warnings = append(warnings, locale.Render(localize.New("backup.migration.site_invalid", item.Name, err)))
				skipped["websites"]++
				continue
			}
			sites = append(sites, row)
		}
	}
	previewRollback := localize.Error("error.precheck_only")

	err := m.db.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		if wantSection("settings") {
			for _, item := range bundle.Settings {
				if strings.TrimSpace(item.Key) == "" || isExcludedPanelSettingKey(item.Key) {
					skipped["settings"]++
					continue
				}
				var res *gorm.DB
				if overwrite {
					res = tx.Clauses(clause.OnConflict{
						Columns:   []clause.Column{{Name: "key"}},
						DoUpdates: clause.AssignmentColumns([]string{"value"}),
					}).Create(&item)
				} else {
					res = tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&item)
				}
				if res.Error != nil {
					return res.Error
				}
				if res.RowsAffected > 0 {
					imported["settings"]++
				} else {
					skipped["settings"]++
				}
			}
		}

		if wantSection("certificates") {
			for _, item := range bundle.Certificates {
				key, keyErr := store.Decrypt(m.cfg.Current().AESKey, item.KeyEnc)
				_, pairErr := tls.X509KeyPair([]byte(item.Certificate), []byte(key))
				if bundle.Version != legacyConfigBackupVersion || !migrationID.MatchString(item.ID) || item.Fingerprint == "" || keyErr != nil || pairErr != nil {
					skipped["certificates"]++
					continue
				}
				// 已部署证书保留现有标识，避免站点与续签订单失去引用。
				result := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&item)
				if result.Error != nil {
					return result.Error
				}
				if result.RowsAffected == 1 {
					imported["certificates"]++
				} else {
					skipped["certificates"]++
				}
			}
		}

		for _, row := range sites {
			var count int64
			if err := tx.Model(&store.Website{}).Where("(id = ? AND enabled = ?) OR (name = ? AND id <> ?)", row.ID, true, row.Name, row.ID).Count(&count).Error; err != nil {
				return err
			}
			if count > 0 {
				warnings = append(warnings, locale.Render(localize.New("backup.migration.site_skipped", row.Name)))
				skipped["websites"]++
				continue
			}
			onConflict := clause.OnConflict{DoNothing: true}
			if overwrite {
				onConflict = clause.OnConflict{UpdateAll: true}
			}
			result := tx.Clauses(onConflict).Create(&row)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected == 1 {
				imported["websites"]++
			} else {
				skipped["websites"]++
			}
		}

		if wantSection("cronJobs") {
			for _, item := range bundle.CronJobs {
				cfg, err := migrationJobConfig(item)
				if !migrationID.MatchString(item.ID) || err != nil {
					skipped["cronJobs"]++
					continue
				}
				item.Config = cfg
				item.Enabled = false
				item.DisabledReason = store.MigratedCronNeedsReview
				item.LastRunAt, item.LastStatus = nil, nil
				var enabled int64
				if err := tx.Model(&store.CronJob{}).Where("id = ? AND enabled = ?", item.ID, true).Count(&enabled).Error; err != nil {
					return err
				}
				if enabled > 0 {
					skipped["cronJobs"]++
					continue
				}
				var res *gorm.DB
				if overwrite {
					res = tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&item)
				} else {
					res = tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&item)
				}
				if res.Error != nil {
					return res.Error
				}
				if res.RowsAffected > 0 {
					imported["cronJobs"]++
				} else {
					skipped["cronJobs"]++
				}
			}
		}

		if wantSection("backupChannels") {
			for _, item := range bundle.BackupChannels {
				if !migrationID.MatchString(item.ID) || strings.TrimSpace(item.Name) == "" {
					skipped["backupChannels"]++
					continue
				}
				var existing panelBackupChannelRecord
				err := tx.Where("id = ? OR name = ?", item.ID, item.Name).Take(&existing).Error
				if err == nil {
					if !overwrite {
						skipped["backupChannels"]++
						continue
					}
					// 同名记录保留目标机 ID；只有完全相同的连接才复用密码。
					if item.Protocol != existing.Protocol || item.Endpoint != existing.Endpoint || item.Username != existing.Username {
						skipped["backupChannels"]++
						continue
					}
					if err := tx.Model(&existing).Update("name", item.Name).Error; err != nil {
						return err
					}
					imported["backupChannels"]++
					continue
				}
				if !errors.Is(err, gorm.ErrRecordNotFound) {
					return err
				}
				if item.Protocol == "s3" {
					meta := parseS3Metadata(item.Fingerprint)
					bucket, err := normalizeS3Bucket(meta.Bucket)
					if err != nil {
						skipped["backupChannels"]++
						continue
					}
					region, err := normalizeS3Region(meta.Region)
					if err != nil {
						skipped["backupChannels"]++
						continue
					}
					prefix, err := normalizeS3Prefix(meta.Prefix)
					if err != nil {
						skipped["backupChannels"]++
						continue
					}
					item.Fingerprint = encodeS3Metadata(s3Metadata{Bucket: bucket, Region: region, Prefix: prefix, PathStyle: meta.PathStyle})
				} else if item.Protocol == "gdrive" {
					meta := parseGDriveMetadata(item.Fingerprint)
					folderID, err := normalizeGDriveFolderID(meta.FolderID)
					if err != nil {
						skipped["backupChannels"]++
						continue
					}
					prefix, err := normalizeGDrivePrefix(meta.Prefix)
					if err != nil {
						skipped["backupChannels"]++
						continue
					}
					item.Endpoint = gdriveDefaultEndpoint
					item.Fingerprint = encodeGDriveMetadata(gdriveMetadata{FolderID: folderID, Prefix: prefix, Email: meta.Email, RelayURL: gdriveRelayBaseURL()})
				} else {
					draft, err := m.channels.draft(channelInput{
						Name: item.Name, Protocol: item.Protocol, Endpoint: item.Endpoint, Username: item.Username,
					}, backupChannel{})
					if err != nil {
						skipped["backupChannels"]++
						continue
					}
					item.Endpoint, item.Fingerprint = draft.Endpoint, ""
				}
				item.Secret, err = store.Encrypt(m.cfg.Current().AESKey, "")
				if err != nil {
					return err
				}
				item.Enabled = false
				if err := tx.Create(&item).Error; err != nil {
					return err
				}
				imported["backupChannels"]++
			}
		}

		if wantSection("alertChannels") {
			for _, item := range bundle.AlertChannels {
				if !migrationID.MatchString(item.ID) || item.Name == "" || len([]rune(item.Name)) > 80 ||
					(item.Kind != "email" && item.Kind != "webhook" && !strings.HasPrefix(item.Kind, "plugin:")) {
					skipped["alertChannels"]++
					continue
				}
				var existing panelAlertChannelRecord
				err := tx.Where("id = ?", item.ID).Take(&existing).Error
				exists := err == nil
				if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
					return err
				}
				if exists {
					// 告警地址等配置也在密文中；保留已在目标机配置的连接。
					skipped["alertChannels"]++
					continue
				}
				item.Secret, err = store.Encrypt(m.cfg.Current().AESKey, `{"verifyTLS":true}`)
				if err != nil {
					return err
				}
				item.Enabled, item.IsDefault = false, false
				if err := tx.Create(&item).Error; err != nil {
					return err
				}
				imported["alertChannels"]++
			}
		}

		if wantSection("alertRules") {
			for _, item := range bundle.AlertRules {
				input := alerts.RuleInput{
					Title: item.Title, Kind: item.Kind, Target: item.Target, ChannelIDs: item.ChannelIDs,
					IntervalSeconds: item.IntervalSeconds, MaxDaily: item.MaxDaily, Days: item.Days,
				}
				if !migrationID.MatchString(item.ID) || input.Validate() != nil {
					skipped["alertRules"]++
					continue
				}
				item.Title, item.Days, item.ChannelIDs = input.Title, input.Days, input.ChannelIDs
				item.Enabled, item.State, item.LastCheckedAt = false, "", nil
				item.SentDate, item.SentToday = "", 0
				var res *gorm.DB
				if overwrite {
					res = tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&item)
				} else {
					res = tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&item)
				}
				if res.Error != nil {
					return res.Error
				}
				if res.RowsAffected > 0 {
					imported["alertRules"]++
					if overwrite {
						if err := tx.Where("rule_id = ?", item.ID).Delete(&panelAlertRuleChannel{}).Error; err != nil {
							return err
						}
					}
					for _, chID := range item.ChannelIDs {
						var cnt int64
						if err := tx.Table("alert_channels").Where("id = ?", chID).Count(&cnt).Error; err != nil {
							return err
						}
						if cnt > 0 {
							if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&panelAlertRuleChannel{
								RuleID:    item.ID,
								ChannelID: chID,
							}).Error; err != nil {
								return err
							}
						}
					}
				} else {
					skipped["alertRules"]++
				}
			}
		}

		if wantSection("wafPolicies") && bundle.WAFPolicies != nil {
			added, failed, err := bundle.WAFPolicies.Import(tx, overwrite)
			if err != nil {
				return err
			}
			imported["wafPolicies"], skipped["wafPolicies"] = added, failed
		}
		if preview {
			return previewRollback
		}

		return nil
	})
	if err != nil && !errors.Is(err, previewRollback) {
		fail(c, err)
		return
	}
	if !preview && imported["wafPolicies"] > 0 && m.migrationWAF != nil {
		if err := m.migrationWAF(c.Request.Context(), true); err != nil {
			warnings = append(warnings, locale.Render(localize.New("backup.migration.waf_apply")))
		}
	}
	if skipped["certificates"] > 0 {
		warnings = append(warnings, locale.Render(localize.New("backup.migration.certificates")))
	}

	total := 0
	for _, n := range imported {
		total += n
	}
	response.OK(c, panelImportSummary{
		Version:   bundle.Version,
		Preview:   preview,
		Warnings:  warnings,
		Overwrite: overwrite,
		Imported:  imported,
		Skipped:   skipped,
		Total:     total,
	})
}

func migrationJobConfig(job store.CronJob) (string, error) {
	cfg := map[string]json.RawMessage{}
	if job.Config != "" {
		if err := json.Unmarshal([]byte(job.Config), &cfg); err != nil || cfg == nil {
			return "", localize.Error("error.invalid_scheduled_task_configuration")
		}
	}
	delete(cfg, "scriptPath")
	if job.Type == "url" {
		// URL 和表单参数可能含有访问令牌，迁入后重新填写。
		delete(cfg, "url")
		delete(cfg, "urlParams")
	}
	data, err := json.Marshal(cfg)
	return string(data), err
}

func (item panelWebsiteRecord) site() (store.Website, error) {
	data, err := json.Marshal(item)
	if err != nil {
		return store.Website{}, err
	}
	var decoded struct {
		store.Website
		ProxyRoutes string `json:"proxyRoutes"`
		SSLBindings string `json:"sslBindings"`
	}
	if err := json.Unmarshal(data, &decoded); err != nil {
		return decoded.Website, err
	}
	row := decoded.Website
	if decoded.ProxyRoutes != "" && json.Unmarshal([]byte(decoded.ProxyRoutes), &row.ProxyRoutes) != nil {
		return row, localize.Error("error.the_reverse_agent_rule_is_invalid")
	}
	return row, nil
}

func migrationProxyRoutes(raw string) string {
	var routes []store.ProxyRoute
	if json.Unmarshal([]byte(raw), &routes) != nil {
		return raw
	}
	for i := range routes {
		headers := routes[i].Headers[:0]
		for _, header := range routes[i].Headers {
			if header.Direction == "response" && !strings.EqualFold(header.Name, "Set-Cookie") {
				headers = append(headers, header)
			}
		}
		routes[i].Headers = headers
	}
	data, _ := json.Marshal(routes)
	return string(data)
}
