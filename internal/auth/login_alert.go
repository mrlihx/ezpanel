package auth

import (
	"encoding/json"
	"strings"

	"ezpanel/internal/response"
	"ezpanel/internal/store"

	"github.com/gin-gonic/gin"
)

const settingLoginAlertConfig = "auth_login_alert_config"

type LoginAlertConfig struct {
	Enabled    bool     `json:"enabled"`
	ChannelIDs []string `json:"channelIds"`
}

func (s *Service) readLoginAlertConfig() (LoginAlertConfig, bool) {
	cfg := LoginAlertConfig{ChannelIDs: []string{}}
	if s.db == nil {
		return cfg, false
	}
	var row store.Setting
	if err := s.db.Take(&row, "key = ?", settingLoginAlertConfig).Error; err != nil {
		return cfg, false
	}
	_ = json.Unmarshal([]byte(row.Value), &cfg)
	if cfg.ChannelIDs == nil {
		cfg.ChannelIDs = []string{}
	}
	return cfg, true
}

func (s *Service) getLoginAlertConfig(c *gin.Context) {
	cfg, _ := s.readLoginAlertConfig()
	response.OK(c, cfg)
}

func (s *Service) saveLoginAlertConfig(c *gin.Context) {
	var in LoginAlertConfig
	if !response.Bind(c, &in) {
		return
	}
	seen := make(map[string]struct{}, len(in.ChannelIDs))
	channels := make([]string, 0, len(in.ChannelIDs))
	for _, id := range in.ChannelIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		channels = append(channels, id)
	}
	if in.Enabled && len(channels) == 0 {
		response.FailEvent(c, response.Invalid, "alert.panel_login_channel_required")
		return
	}
	cfg := LoginAlertConfig{
		Enabled:    in.Enabled,
		ChannelIDs: channels,
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	if err := s.db.Save(&store.Setting{Key: settingLoginAlertConfig, Value: string(raw)}).Error; err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	response.OK(c, cfg)
}
