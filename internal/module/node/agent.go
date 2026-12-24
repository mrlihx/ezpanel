package node

import (
	"context"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"os"
	"runtime"
	"slices"
	"strings"
	"time"

	"ezpanel/internal/auth"
	"ezpanel/internal/localize"
	"ezpanel/internal/response"
	"ezpanel/internal/version"
	"github.com/gin-gonic/gin"
	"github.com/shirou/gopsutil/v3/cpu"
	"github.com/shirou/gopsutil/v3/disk"
	"github.com/shirou/gopsutil/v3/host"
	"github.com/shirou/gopsutil/v3/load"
	"github.com/shirou/gopsutil/v3/mem"
)

const JoinStringPrefix = "ezpanel-node://"

type JoinPayload struct {
	Version         int    `json:"v"`
	Endpoint        string `json:"endpoint"`
	Token           string `json:"token"`
	CertFingerprint string `json:"certFingerprint,omitempty"`
	Name            string `json:"name,omitempty"`
}

type SummarySnapshot struct {
	PanelVersion string   `json:"panelVersion"`
	CurrentTag   string   `json:"currentTag,omitempty"`
	Capabilities []string `json:"capabilities"`
	Hostname     string   `json:"hostname"`
	OS           string   `json:"os"`
	Arch         string   `json:"arch"`
	Uptime       uint64   `json:"uptime"`
	CPUPercent   float64  `json:"cpuPercent"`
	CPUCores     int      `json:"cpuCores,omitempty"`
	MemUsed      uint64   `json:"memUsed"`
	MemTotal     uint64   `json:"memTotal"`
	MemPercent   float64  `json:"memPercent"`
	DiskUsed     uint64   `json:"diskUsed"`
	DiskTotal    uint64   `json:"diskTotal"`
	DiskPercent  float64  `json:"diskPercent"`
	Load1        float64  `json:"load1"`
	Load5        float64  `json:"load5"`
	Load15       float64  `json:"load15"`
	NetUpBps     float64  `json:"netUpBps"`
	NetDownBps   float64  `json:"netDownBps"`
	NetSent      uint64   `json:"netSent,omitempty"`
	NetRecv      uint64   `json:"netRecv,omitempty"`
}

func EncodeJoinString(payload JoinPayload) (string, error) {
	if payload.Version == 0 {
		payload.Version = 1
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	return JoinStringPrefix + base64.RawURLEncoding.EncodeToString(raw), nil
}

func DecodeJoinString(raw string) (JoinPayload, error) {
	trimmed := strings.TrimSpace(raw)
	if !strings.HasPrefix(trimmed, JoinStringPrefix) {
		return JoinPayload{}, localize.Error("error.node_join_string_invalid")
	}
	encoded := strings.TrimSpace(strings.TrimPrefix(trimmed, JoinStringPrefix))
	if encoded == "" {
		return JoinPayload{}, localize.Error("error.node_join_string_invalid")
	}
	decoded, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		decoded, err = base64.URLEncoding.DecodeString(encoded)
	}
	if err != nil {
		return JoinPayload{}, localize.Error("error.node_join_string_invalid")
	}
	var payload JoinPayload
	if err := json.Unmarshal(decoded, &payload); err != nil || payload.Version != 1 || strings.TrimSpace(payload.Endpoint) == "" {
		return JoinPayload{}, localize.Error("error.node_join_string_invalid")
	}
	return payload, nil
}

func (m *Module) panelCertFingerprint() string {
	cfg := m.cfg.Current()
	if cfg.TLSCert == "" {
		return ""
	}
	raw, err := os.ReadFile(cfg.TLSCert)
	if err != nil {
		return ""
	}
	block, _ := pem.Decode(raw)
	if block == nil {
		return ""
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return ""
	}
	return FormatCertFingerprint(cert)
}

func (m *Module) suggestedNodeName() string {
	if alias := strings.TrimSpace(m.cfg.Current().Alias); alias != "" && !strings.EqualFold(alias, "ezpanel") {
		return alias
	}
	if hostName, err := os.Hostname(); err == nil && strings.TrimSpace(hostName) != "" {
		return strings.TrimSpace(hostName)
	}
	return "ezpanel-node"
}

func requireLocalAdmin(c *gin.Context) bool {
	if auth.Current(c).IsNodeProxy {
		response.FailEvent(c, response.Forbidden, "api.node_agent_remote_forbidden")
		return false
	}
	return auth.RequireAdminSession(c)
}

func (m *Module) agentConfigDTO(c *gin.Context, cfg auth.NodeAgentConfig) gin.H {
	endpoint := ""
	if origin := m.auth.RequestOrigin(c); origin != nil {
		endpoint = origin.String()
	}
	return gin.H{
		"enabled":         cfg.Enabled,
		"tokenConfigured": cfg.TokenHash != "",
		"tokenPrefix":     cfg.TokenPrefix,
		"createdAt":       cfg.CreatedAt,
		"lastUsedAt":      cfg.LastUsedAt,
		"allowedIPs":      cfg.AllowedIPs,
		"endpoint":        endpoint,
		"certFingerprint": m.panelCertFingerprint(),
		"suggestedName":   m.suggestedNodeName(),
		"panelVersion":    version.Version,
	}
}

func (m *Module) getAgentConfig(c *gin.Context) {
	if !requireLocalAdmin(c) {
		return
	}
	c.Header("Cache-Control", "no-store")
	cfg, err := m.auth.LoadNodeAgentConfig()
	if err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	response.OK(c, m.agentConfigDTO(c, cfg))
}

func (m *Module) updateAgentConfig(c *gin.Context) {
	if !requireLocalAdmin(c) {
		return
	}
	var in struct {
		Enabled    *bool   `json:"enabled"`
		AllowedIPs *string `json:"allowedIPs"`
	}
	if !response.Bind(c, &in) {
		return
	}
	m.agentMu.Lock()
	defer m.agentMu.Unlock()

	cfg, err := m.auth.LoadNodeAgentConfig()
	if err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	if in.AllowedIPs != nil {
		normalized, err := auth.NormalizeAllowedIPs(*in.AllowedIPs)
		if err != nil {
			response.FailError(c, response.Invalid, err)
			return
		}
		cfg.AllowedIPs = normalized
	}
	var newPlainToken string
	var joinString string
	if in.Enabled != nil {
		cfg.Enabled = *in.Enabled
	}
	if cfg.Enabled && cfg.TokenHash == "" {
		token, err := auth.GenerateNodeToken()
		if err != nil {
			response.Fail(c, response.Internal, "")
			return
		}
		now := time.Now().UTC()
		cfg.TokenPrefix = token[:len(auth.NodeTokenPrefix)+6]
		cfg.TokenHash = auth.HashToken(token)
		cfg.CreatedAt = &now
		cfg.LastUsedAt = nil
		newPlainToken = token
	}
	if err := m.auth.SaveNodeAgentConfig(cfg); err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	c.Set("panel.auditName", "node-agent")
	res := m.agentConfigDTO(c, cfg)
	if newPlainToken != "" {
		endpoint, _ := res["endpoint"].(string)
		fp, _ := res["certFingerprint"].(string)
		joinString, _ = EncodeJoinString(JoinPayload{
			Version:         1,
			Endpoint:        endpoint,
			Token:           newPlainToken,
			CertFingerprint: fp,
			Name:            m.suggestedNodeName(),
		})
		res["token"] = newPlainToken
		res["joinString"] = joinString
	}
	response.OK(c, res)
}

func (m *Module) rotateAgentToken(c *gin.Context) {
	if !requireLocalAdmin(c) {
		return
	}
	var in struct {
		Endpoint   string  `json:"endpoint"`
		Name       string  `json:"name"`
		Enable     *bool   `json:"enable"`
		AllowedIPs *string `json:"allowedIPs"`
	}
	if c.Request.ContentLength > 0 && !response.Bind(c, &in) {
		return
	}
	m.agentMu.Lock()
	defer m.agentMu.Unlock()

	cfg, err := m.auth.LoadNodeAgentConfig()
	if err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	if in.AllowedIPs != nil {
		normalized, err := auth.NormalizeAllowedIPs(*in.AllowedIPs)
		if err != nil {
			response.FailError(c, response.Invalid, err)
			return
		}
		cfg.AllowedIPs = normalized
	}
	token, err := auth.GenerateNodeToken()
	if err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	now := time.Now().UTC()
	if in.Enable == nil || *in.Enable {
		cfg.Enabled = true
	}
	cfg.TokenPrefix = token[:len(auth.NodeTokenPrefix)+6]
	cfg.TokenHash = auth.HashToken(token)
	cfg.CreatedAt = &now
	cfg.LastUsedAt = nil
	if err := m.auth.SaveNodeAgentConfig(cfg); err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	endpoint := strings.TrimRight(strings.TrimSpace(in.Endpoint), "/")
	if endpoint == "" {
		if origin := m.auth.RequestOrigin(c); origin != nil {
			endpoint = origin.String()
		}
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = m.suggestedNodeName()
	}
	fp := m.panelCertFingerprint()
	joinString, err := EncodeJoinString(JoinPayload{
		Version:         1,
		Endpoint:        endpoint,
		Token:           token,
		CertFingerprint: fp,
		Name:            name,
	})
	if err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	c.Header("Cache-Control", "no-store")
	c.Set("panel.auditName", "node-agent-token")
	res := m.agentConfigDTO(c, cfg)
	res["token"] = token
	res["joinString"] = joinString
	response.OK(c, res)
}

func (m *Module) agentSummary(c *gin.Context) {
	session := auth.Current(c)
	if !session.IsNodeProxy && !session.IsAdminSession() {
		response.FailEvent(c, response.Forbidden, "api.please_use_the_administrator_account_login_panel")
		return
	}
	snap := m.collectLocalSummary(c.Request.Context())
	capabilities := slices.Clone(snap.Capabilities)
	snap.Capabilities = append(capabilities, nodeCapabilityFileTransfer, nodeCapabilityRedisReplication, nodeCapabilityRedisJoinPreflight, nodeCapabilityRedisPublicTLS, nodeCapabilityRedisTLSMigration, nodeCapabilityMySQLScopedControl, nodeCapabilityMySQLExactControl)
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"code": 0, "msg": "ok", "data": snap})
}

func (m *Module) collectLocalSummary(ctx context.Context) SummarySnapshot {
	if m.localSummary != nil {
		snap := m.localSummary(ctx)
		if snap.PanelVersion == "" {
			snap.PanelVersion = version.Version
		}
		if snap.CurrentTag == "" {
			snap.CurrentTag = version.ReleaseTag
		}
		if len(snap.Capabilities) == 0 {
			snap.Capabilities = []string{"node-proxy-v1"}
		}
		if snap.Arch == "" {
			snap.Arch = runtime.GOARCH
		}
		if snap.OS == "" {
			snap.OS = runtime.GOOS
		}
		return snap
	}
	subCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	snap := SummarySnapshot{
		PanelVersion: version.Version,
		CurrentTag:   version.ReleaseTag,
		Capabilities: []string{"node-proxy-v1"},
		OS:           runtime.GOOS,
		Arch:         runtime.GOARCH,
	}
	if h, err := host.InfoWithContext(subCtx); err == nil {
		snap.Hostname = h.Hostname
		if h.Platform != "" {
			if h.PlatformVersion != "" {
				snap.OS = h.Platform + " " + h.PlatformVersion
			} else {
				snap.OS = h.Platform
			}
		} else if h.OS != "" {
			snap.OS = h.OS
		}
		snap.Uptime = h.Uptime
	} else if name, err := os.Hostname(); err == nil {
		snap.Hostname = name
	}
	if pcts, err := cpu.PercentWithContext(subCtx, 0, false); err == nil && len(pcts) > 0 {
		snap.CPUPercent = pcts[0]
	}
	if cores, err := cpu.CountsWithContext(subCtx, true); err == nil {
		snap.CPUCores = cores
	}
	if vm, err := mem.VirtualMemoryWithContext(subCtx); err == nil && vm != nil {
		snap.MemUsed = vm.Used
		snap.MemTotal = vm.Total
		snap.MemPercent = vm.UsedPercent
	}
	if du, err := disk.UsageWithContext(subCtx, "/"); err == nil && du != nil {
		snap.DiskUsed = du.Used
		snap.DiskTotal = du.Total
		snap.DiskPercent = du.UsedPercent
	}
	if avg, err := load.AvgWithContext(subCtx); err == nil && avg != nil {
		snap.Load1 = avg.Load1
		snap.Load5 = avg.Load5
		snap.Load15 = avg.Load15
	}
	return snap
}
