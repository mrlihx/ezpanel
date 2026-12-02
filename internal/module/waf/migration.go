package waf

import (
	"encoding/json"
	"errors"
	"slices"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type MigrationSitePolicy struct {
	SitePolicy
	Config json.RawMessage `json:"config,omitempty"`
}

type MigrationPolicies struct {
	Global     *GlobalConfig         `json:"global,omitempty"`
	Builtin    []BuiltinOverride     `json:"builtin"`
	Custom     []CustomRule          `json:"custom"`
	Sites      []MigrationSitePolicy `json:"sites"`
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
	for _, rows := range []any{&bundle.Builtin, &bundle.Custom, &sites, &bundle.Exemptions} {
		if err := db.Find(rows).Error; err != nil {
			return nil, err
		}
	}
	for _, site := range sites {
		bundle.Sites = append(bundle.Sites, MigrationSitePolicy{SitePolicy: site, Config: json.RawMessage(site.ConfigJSON)})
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
	return added, skipped, nil
}
