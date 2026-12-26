package alerts

import (
	"errors"
	"ezpanel/internal/localize"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type RuleInput struct {
	Title           string   `json:"title"`
	Enabled         bool     `json:"enabled"`
	Kind            string   `json:"kind"`
	Target          string   `json:"target"`
	ChannelIDs      []string `json:"channelIds" gorm:"-"`
	IntervalSeconds int      `json:"intervalSeconds"`
	MaxDaily        int      `json:"maxDaily"`
	Days            int      `json:"days"`
	Threshold       float64  `json:"threshold"`
}

type rule struct {
	RuleInput     `gorm:"embedded"`
	ID            string     `json:"id" gorm:"primaryKey"`
	TargetName    string     `json:"targetName"`
	State         string     `json:"state"`
	LastCheckedAt *time.Time `json:"lastCheckedAt,omitempty"`
	NextCheckAt   time.Time  `json:"-"`
	SentDate      string     `json:"-"`
	SentToday     int        `json:"-"`
	CreatedAt     time.Time  `json:"-"`
	UpdatedAt     time.Time  `json:"-"`
}

func (rule) TableName() string { return "alert_rules" }

type ruleChannel struct {
	RuleID    string `gorm:"primaryKey"`
	ChannelID string `gorm:"primaryKey"`
}

func (ruleChannel) TableName() string { return "alert_rule_channels" }

func (in *RuleInput) Validate() error {
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" || utf8.RuneCountInString(in.Title) > 64 || strings.IndexFunc(in.Title, unicode.IsControl) >= 0 {
		return localize.Error("error.please_enter_a_single_line_title_for")
	}
	if !slices.Contains([]string{"service", "project", "certificate", "plugin", "resource", "docker", "port", "bandwidth", "ssh_bruteforce"}, in.Kind) || in.Target == "" || len(in.Target) > 128 {
		return localize.Error("error.please_select_a_valid_informant")
	}
	if in.IntervalSeconds < 60 || in.IntervalSeconds > 86400 {
		return localize.Error("error.the_detection_interval_must_be_between_60")
	}
	if in.MaxDaily < 1 || in.MaxDaily > 100 {
		return localize.Error("error.number_of_daily_notifications_must_be_between")
	}
	if in.Kind == "certificate" {
		if in.Days < 1 || in.Days > 365 {
			return localize.Error("error.certificate_alert_must_be_between_1_and")
		}
	} else {
		in.Days = 0
	}
	switch in.Kind {
	case "resource":
		if in.Target == "load" {
			if in.Threshold <= 0 || in.Threshold > 1000 {
				return localize.Error("error.please_select_a_valid_informant")
			}
		} else if in.Threshold <= 0 || in.Threshold > 100 {
			return localize.Error("error.please_select_a_valid_informant")
		}
	case "bandwidth":
		if in.Threshold <= 0 || in.Threshold > 100000 {
			return localize.Error("error.please_select_a_valid_informant")
		}
	case "ssh_bruteforce":
		if in.Threshold < 1 || in.Threshold > 1000 {
			return localize.Error("error.please_select_a_valid_informant")
		}
	default:
		in.Threshold = 0
	}
	if len(in.ChannelIDs) == 0 {
		return localize.Error("error.at_least_choose_a_channel_for_the")
	}
	slices.Sort(in.ChannelIDs)
	in.ChannelIDs = slices.Compact(in.ChannelIDs)
	return nil
}

func (m *Module) listRules(c *gin.Context) {
	rows := []rule{}
	var links []ruleChannel
	db := m.db.WithContext(c.Request.Context())
	query := db.Model(&rule{})
	if id := c.Query("id"); id != "" {
		query = query.Where("id = ?", id)
	}
	if target := c.Query("target"); target != "" {
		query = query.Where("target = ?", target)
	}
	if kind := c.Query("kind"); kind != "" {
		query = query.Where("kind = ?", kind)
	}
	if excludeKind := c.Query("excludeKind"); excludeKind != "" {
		query = query.Where("kind <> ?", excludeKind)
	}
	if state := c.Query("state"); state == "disabled" {
		query = query.Where("enabled = ?", false)
	} else if state != "" {
		query = query.Where("enabled = ? AND state = ?", true, state)
	}
	if word := strings.ToLower(strings.TrimSpace(c.Query("keyword"))); word != "" {
		query = query.Where("(instr(lower(title), ?) > 0 OR instr(lower(target_name), ?) > 0)", word, word)
	}
	var total int64
	if response.PageRequested(c) {
		page, size, ok := response.Page(c, 100, 10)
		if !ok {
			return
		}
		if query.Count(&total).Error != nil {
			response.Fail(c, response.Internal, "")
			return
		}
		query = query.Offset((page - 1) * size).Limit(size)
	}
	if err := query.Order("created_at DESC, id DESC").Find(&rows).Error; err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	ids := make([]string, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	if len(ids) > 0 && db.Where("rule_id IN ?", ids).Order("channel_id").Find(&links).Error != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	channels := make(map[string][]string)
	for _, link := range links {
		channels[link.RuleID] = append(channels[link.RuleID], link.ChannelID)
	}
	for i := range rows {
		rows[i].TargetName = localize.FromRequest(c.Request).Record(rows[i].TargetName)
		rows[i].ChannelIDs = channels[rows[i].ID]
	}
	response.OK(c, gin.H{"list": rows, "total": max(total, int64(len(rows)))})
}

var errRuleChannel = localize.Error("error.there_s_no_way_out_of_this")

func (m *Module) saveRule(c *gin.Context) {
	ctx := c.Request.Context()
	var in RuleInput
	if !response.Bind(c, &in) {
		return
	}
	if err := in.Validate(); err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	c.Set("panel.auditName", in.Title)
	name, _, err := m.checkTarget(ctx, in, time.Now())
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	row := rule{RuleInput: in, ID: c.Param("id"), TargetName: name, State: "pending", NextCheckAt: time.Now().UTC()}
	err = m.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var count int64
		if err := tx.Model(&channel{}).Where("id IN ?", in.ChannelIDs).Count(&count).Error; err != nil {
			return err
		}
		if count != int64(len(in.ChannelIDs)) {
			return errRuleChannel
		}
		if row.ID == "" {
			row.ID = store.ID()
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
		} else {
			changed := tx.Model(&rule{}).Where("id = ?", row.ID).Updates(map[string]any{
				"title": in.Title, "enabled": in.Enabled, "kind": in.Kind, "target": in.Target, "target_name": name,
				"interval_seconds": in.IntervalSeconds, "max_daily": in.MaxDaily, "days": in.Days, "threshold": in.Threshold,
				"state": row.State, "last_checked_at": nil, "next_check_at": row.NextCheckAt,
			})
			if changed.Error != nil {
				return changed.Error
			}
			if changed.RowsAffected == 0 {
				return gorm.ErrRecordNotFound
			}
			if err := tx.Where("rule_id = ?", row.ID).Delete(&ruleChannel{}).Error; err != nil {
				return err
			}
		}
		links := make([]ruleChannel, 0, len(in.ChannelIDs))
		for _, id := range in.ChannelIDs {
			links = append(links, ruleChannel{RuleID: row.ID, ChannelID: id})
		}
		return tx.Create(&links).Error
	})
	switch {
	case errors.Is(err, errRuleChannel):
		response.FailError(c, response.Invalid, err)
	case errors.Is(err, gorm.ErrRecordNotFound):
		response.FailEvent(c, response.NotFound, "api.the_alarm_mission_doesn_t_exist")
	case err != nil:
		response.Fail(c, response.Internal, "")
	default:
		row.TargetName = localize.FromRequest(c.Request).Record(row.TargetName)
		response.OK(c, row)
	}
}

func (m *Module) setRuleEnabled(c *gin.Context) {
	var in struct {
		Enabled *bool `json:"enabled"`
	}
	if !response.Bind(c, &in) {
		return
	}
	if in.Enabled == nil {
		response.FailEvent(c, response.Invalid, "api.please_select_the_active_status")
		return
	}
	changed := m.db.WithContext(c.Request.Context()).Model(&rule{}).Where("id = ?", c.Param("id")).Updates(map[string]any{
		"enabled": *in.Enabled, "state": "pending", "last_checked_at": nil, "next_check_at": time.Now().UTC(),
	})
	if changed.Error != nil {
		response.Fail(c, response.Internal, "")
	} else if changed.RowsAffected == 0 {
		response.FailEvent(c, response.NotFound, "api.the_alarm_mission_doesn_t_exist")
	} else {
		response.OK(c, nil)
	}
}

func (m *Module) removeRule(c *gin.Context) {
	result := m.db.WithContext(c.Request.Context()).Where("id = ?", c.Param("id")).Delete(&rule{})
	if result.Error != nil {
		response.Fail(c, response.Internal, "")
	} else if result.RowsAffected == 0 {
		response.FailEvent(c, response.NotFound, "api.the_alarm_mission_doesn_t_exist")
	} else {
		response.OK(c, nil)
	}
}

// RemoveCertificateAlerts 清理证书夹告警、渠道关联及未投递的通知。
func (m *Module) RemoveCertificateAlerts(tx *gorm.DB, certificateID string) error {
	rules := tx.Model(&rule{}).Where("kind = ? AND target = ?", "certificate", "folder:"+certificateID)
	ids := rules.Session(&gorm.Session{}).Select("id")
	if err := tx.Where("rule_id IN (?)", ids).Delete(&pendingDelivery{}).Error; err != nil {
		return err
	}
	if err := tx.Where("rule_id IN (?)", ids).Delete(&ruleChannel{}).Error; err != nil {
		return err
	}
	return rules.Delete(&rule{}).Error
}
