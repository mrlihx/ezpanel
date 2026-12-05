package waf

import (
	"encoding/json"
	"errors"
	"slices"
	"time"

	"ezpanel/internal/store"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func migrateInheritedCDN(db *gorm.DB) error {
	const key = "waf_inherited_cdn_migrated"
	var migration store.Setting
	err := db.First(&migration, "key = ?", key).Error
	if err == nil {
		return nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	var row wafConfigRow
	if err := db.First(&row, 1).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return err
	}
	global := DefaultGlobalConfig()
	if err := json.Unmarshal([]byte(row.Data), &global); err != nil || !global.RealIP.Enabled {
		return nil
	}
	const action = "修改站点防护 CDN 设置"
	logs, _, err := store.QueryOpLogs(db, store.OpLogFilter{Module: "website", Keyword: action})
	if err != nil {
		return err
	}
	configured := make(map[string]bool)
	for _, log := range logs {
		if log.Action == action && log.Success && log.ErrorCode == 0 {
			configured[log.ResourceID] = true
		}
	}
	return db.Transaction(func(tx *gorm.DB) error {
		// 只迁移已有站点的继承设置。旧版的信任任意代理选项不参与迁移。
		cdn := global.RealIP
		cdn.TrustAllProxies = false
		cdn.TrustedProxies = nonNilSlice(slices.DeleteFunc(cdn.TrustedProxies, unrestrictedProxy))
		raw, err := json.Marshal(cdn)
		if err != nil {
			return err
		}
		var ids []string
		if err := tx.Model(&store.Website{}).Pluck("id", &ids).Error; err != nil {
			return err
		}
		for _, id := range ids {
			if configured[id] {
				continue
			}
			policy := defaultSitePolicy(id, global)
			policy.CDNEnabled, policy.CDNConfigJSON = true, string(raw)
			policy.UpdatedAt = time.Now().UTC()
			if err := tx.Clauses(clause.OnConflict{
				DoUpdates: clause.AssignmentColumns([]string{"cdn_enabled", "cdn_config_json"}),
				Where: clause.Where{Exprs: []clause.Expression{
					clause.Expr{SQL: "waf_site_policies.inherit_global = 1 AND waf_site_policies.cdn_enabled = 0 AND waf_site_policies.cdn_config_json = ''"},
				}},
			}).Create(&policy).Error; err != nil {
				return err
			}
		}
		return tx.Create(&store.Setting{Key: key, Value: "1"}).Error
	})
}

type MigrationSitePolicy struct {
	SitePolicy
	Config    json.RawMessage `json:"config,omitempty"`
	CDNConfig json.RawMessage `json:"cdnConfig,omitempty"`
}

type MigrationPolicies struct {
	Global     *GlobalConfig         `json:"global,omitempty"`
	Builtin    []BuiltinOverride     `json:"builtin"`
	Custom     []CustomRule          `json:"custom"`
	Sites      []MigrationSitePolicy `json:"sites"`
	SiteCDN    []siteCDN             `json:"siteCdn,omitempty"`
	Exemptions []Exemption           `json:"exemptions"`
}

func ExportMigrationPolicies(db *gorm.DB) (*MigrationPolicies, error) {
	bundle := &MigrationPolicies{}
	var row wafConfigRow
	if err := db.First(&row, 1).Error; err == nil {
		bundle.Global = new(GlobalConfig)
		if err := json.Unmarshal([]byte(row.Data), bundle.Global); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	var sites []SitePolicy
	for _, rows := range []any{&bundle.Builtin, &bundle.Custom, &sites, &bundle.SiteCDN, &bundle.Exemptions} {
		if err := db.Find(rows).Error; err != nil {
			return nil, err
		}
	}
	for _, site := range sites {
		bundle.Sites = append(bundle.Sites, MigrationSitePolicy{SitePolicy: site, Config: json.RawMessage(site.ConfigJSON), CDNConfig: json.RawMessage(site.CDNConfigJSON)})
	}
	return bundle, nil
}

func (bundle *MigrationPolicies) Import(db *gorm.DB, overwrite bool) (int, int, error) {
	onConflict := clause.OnConflict{DoNothing: true}
	if overwrite {
		onConflict = clause.OnConflict{UpdateAll: true}
	}
	var added, skipped int
	save := func(row any) error {
		result := db.Clauses(onConflict).Create(row)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			skipped++
		} else {
			added++
		}
		return nil
	}
	validateConfig := func(cfg *GlobalConfig) (string, error) {
		if err := validateGlobalConfig(cfg); err != nil {
			return "", err
		}
		raw, err := json.Marshal(cfg)
		return string(raw), err
	}
	if bundle.Global != nil {
		cfg := *bundle.Global
		data, err := validateConfig(&cfg)
		if err != nil {
			return 0, 0, err
		}
		if err := save(&wafConfigRow{ID: 1, Data: data, UpdatedAt: time.Now().UTC()}); err != nil {
			return 0, 0, err
		}
	}
	for _, row := range bundle.Builtin {
		if row.RuleID == "" || !slices.Contains([]string{"block", "observe", "allow", "challenge"}, row.Action) {
			skipped++
			continue
		}
		if err := save(&row); err != nil {
			return 0, 0, err
		}
	}
	for _, row := range bundle.Custom {
		if row.ID == "" || validateCustomRule(&row) != nil {
			skipped++
			continue
		}
		if err := save(&row); err != nil {
			return 0, 0, err
		}
	}
	for _, item := range bundle.Sites {
		row := item.SitePolicy
		var count int64
		if err := db.Table("websites").Where("id = ?", row.SiteID).Count(&count).Error; err != nil {
			return 0, 0, err
		}
		if count == 0 || validateSitePolicy(&row) != nil {
			skipped++
			continue
		}
		if len(item.Config) > 0 {
			var cfg GlobalConfig
			if err := json.Unmarshal(item.Config, &cfg); err != nil {
				return 0, 0, err
			}
			data, err := validateConfig(&cfg)
			if err != nil {
				return 0, 0, err
			}
			row.ConfigJSON = data
		}
		if len(item.CDNConfig) > 0 {
			var cdn RealIPConfig
			if err := json.Unmarshal(item.CDNConfig, &cdn); err != nil {
				return 0, 0, err
			}
			if err := normalizeRealIP(&cdn); err != nil {
				return 0, 0, err
			}
			cdn.TrustAllProxies = false
			cdn.TrustedProxies = slices.DeleteFunc(cdn.TrustedProxies, unrestrictedProxy)
			raw, _ := json.Marshal(cdn)
			row.CDNConfigJSON = string(raw)
		}
		if err := save(&row); err != nil {
			return 0, 0, err
		}
	}
	for _, row := range bundle.Exemptions {
		if row.ID == "" || row.RuleID == "" || row.URI == "" {
			skipped++
			continue
		}
		if err := save(&row); err != nil {
			return 0, 0, err
		}
	}
	for _, row := range bundle.SiteCDN {
		var count int64
		if err := db.Table("websites").Where("id = ?", row.SiteID).Count(&count).Error; err != nil {
			return 0, 0, err
		}
		if count == 0 || row.validate() != nil {
			skipped++
			continue
		}
		if err := save(&row); err != nil {
			return 0, 0, err
		}
	}
	return added, skipped, nil
}
