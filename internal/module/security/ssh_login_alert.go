package security

import (
	"bytes"
	"context"
	"encoding/json"
	"ezpanel/internal/localize"
	"fmt"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"ezpanel/internal/executor"
	"ezpanel/internal/geoip"
	"ezpanel/internal/response"
	"ezpanel/internal/store"

	"github.com/gin-gonic/gin"
)

type AlertSender interface {
	SendSystemNotice(ctx context.Context, ruleID string, channelIDs []string, title, message string) error
}

type SSHLoginAlertConfig struct {
	Enabled    bool     `json:"enabled"`
	ChannelIDs []string `json:"channelIds"`
	Whitelist  []string `json:"whitelist"`
}

type SSHLoginAlertLog struct {
	ID          string    `json:"id"`
	Time        time.Time `json:"time"`
	User        string    `json:"user"`
	IP          string    `json:"ip"`
	Location    string    `json:"location,omitempty"`
	Method      string    `json:"method,omitempty"`
	Detail      string    `json:"detail"`
	Notified    bool      `json:"notified"`
	Whitelisted bool      `json:"whitelisted"`
}

var sshAcceptedPattern = regexp.MustCompile(`Accepted\s+(\S+)\s+for\s+(\S+)\s+from\s+(\S+)\s+port\s+(\d+)`)

func (m *Module) SetAlertSender(sender AlertSender) {
	m.alertSender = sender
}

func (m *Module) sshLoginAlertConfigPath() string {
	return filepath.Join(m.cfg.DataDir(), "security", "ssh_login_alert.json")
}

func (m *Module) sshLoginAlertLogsPath() string {
	return filepath.Join(m.cfg.DataDir(), "security", "ssh_login_alert_logs.json")
}

func cloneSSHLoginAlertConfig(cfg SSHLoginAlertConfig) SSHLoginAlertConfig {
	out := SSHLoginAlertConfig{
		Enabled:    cfg.Enabled,
		ChannelIDs: append([]string{}, cfg.ChannelIDs...),
		Whitelist:  append([]string{}, cfg.Whitelist...),
	}
	if out.ChannelIDs == nil {
		out.ChannelIDs = []string{}
	}
	if out.Whitelist == nil {
		out.Whitelist = []string{}
	}
	return out
}

func (m *Module) readSSHLoginAlertConfig() SSHLoginAlertConfig {
	if m.sshAlertCfg != nil {
		return cloneSSHLoginAlertConfig(*m.sshAlertCfg)
	}
	cfg := SSHLoginAlertConfig{ChannelIDs: []string{}, Whitelist: []string{}}
	raw, err := os.ReadFile(m.sshLoginAlertConfigPath())
	if err == nil {
		_ = json.Unmarshal(raw, &cfg)
	}
	cfg = cloneSSHLoginAlertConfig(cfg)
	cached := cloneSSHLoginAlertConfig(cfg)
	m.sshAlertCfg = &cached
	return cfg
}

func (m *Module) writeSSHLoginAlertConfig(cfg SSHLoginAlertConfig) error {
	cfg = cloneSSHLoginAlertConfig(cfg)
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	if err := write(m.sshLoginAlertConfigPath(), data, 0600); err != nil {
		return err
	}
	cached := cloneSSHLoginAlertConfig(cfg)
	m.sshAlertCfg = &cached
	return nil
}

func (m *Module) readSSHLoginAlertLogs() []SSHLoginAlertLog {
	rows := []SSHLoginAlertLog{}
	raw, err := os.ReadFile(m.sshLoginAlertLogsPath())
	if err != nil {
		return rows
	}
	_ = json.Unmarshal(raw, &rows)
	return rows
}

func (m *Module) appendSSHLoginAlertLog(entry SSHLoginAlertLog) {
	m.sshAlertMu.Lock()
	defer m.sshAlertMu.Unlock()
	rows := m.readSSHLoginAlertLogs()
	rows = append([]SSHLoginAlertLog{entry}, rows...)
	if len(rows) > 200 {
		rows = rows[:200]
	}
	if data, err := json.Marshal(rows); err == nil {
		_ = write(m.sshLoginAlertLogsPath(), data, 0600)
	}
}

func normalizeSSHWhitelist(items []string) ([]string, error) {
	seen := make(map[string]struct{}, len(items))
	out := make([]string, 0, len(items))
	for _, raw := range items {
		val := strings.TrimSpace(raw)
		if val == "" {
			continue
		}
		if strings.Contains(val, "/") {
			p, err := netip.ParsePrefix(val)
			if err != nil {
				return nil, localize.Error("alert.ssh_allowlist_network_invalid", val)
			}
			val = p.Masked().String()
		} else {
			addr, err := netip.ParseAddr(val)
			if err != nil {
				return nil, localize.Error("alert.ssh_allowlist_ip_invalid", val)
			}
			val = addr.Unmap().String()
		}
		if _, ok := seen[val]; ok {
			continue
		}
		seen[val] = struct{}{}
		out = append(out, val)
	}
	return out, nil
}

func isIPInSSHWhitelist(ipStr string, whitelist []string) bool {
	addr, err := netip.ParseAddr(strings.TrimSpace(ipStr))
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	for _, entry := range whitelist {
		if strings.Contains(entry, "/") {
			if p, err := netip.ParsePrefix(entry); err == nil && p.Contains(addr) {
				return true
			}
		} else if w, err := netip.ParseAddr(entry); err == nil && w.Unmap() == addr {
			return true
		}
	}
	return false
}

func (m *Module) getSSHLoginAlert(c *gin.Context) {
	m.sshAlertMu.Lock()
	cfg := m.readSSHLoginAlertConfig()
	logs := m.readSSHLoginAlertLogs()
	m.sshAlertMu.Unlock()
	locale := localize.FromRequest(c.Request)
	for i := range logs {
		logs[i].Detail = locale.Record(logs[i].Detail)
		if logs[i].Location != "" {
			logs[i].Location = geoip.LocationFor(logs[i].IP, locale)
		}
	}
	response.OK(c, gin.H{"config": cfg, "logs": logs})
}

func (m *Module) saveSSHLoginAlert(c *gin.Context) {
	var in SSHLoginAlertConfig
	if !response.Bind(c, &in) {
		return
	}
	whitelist, err := normalizeSSHWhitelist(in.Whitelist)
	if err != nil {
		response.Fail(c, response.Invalid, err.Error())
		return
	}
	channels := make([]string, 0, len(in.ChannelIDs))
	seen := make(map[string]struct{}, len(in.ChannelIDs))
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
		response.FailEvent(c, response.Invalid, "alert.ssh_login_channel_required")
		return
	}
	cfg := SSHLoginAlertConfig{
		Enabled:    in.Enabled,
		ChannelIDs: channels,
		Whitelist:  whitelist,
	}
	m.sshAlertMu.Lock()
	err = m.writeSSHLoginAlertConfig(cfg)
	m.sshAlertMu.Unlock()
	if err != nil {
		fail(c, err)
		return
	}
	response.OK(c, gin.H{"config": cfg})
}

func (m *Module) clearSSHLoginAlertLogs(c *gin.Context) {
	m.sshAlertMu.Lock()
	_ = write(m.sshLoginAlertLogsPath(), []byte("[]"), 0600)
	m.sshAlertMu.Unlock()
	response.OK(c, gin.H{"cleared": true})
}

func findSSHLogFile() string {
	for _, candidate := range []string{"/var/log/auth.log", "/var/log/secure"} {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate
		}
	}
	return ""
}

// RunSSHLoginAlertMonitor 监听 SSH 成功登录日志，对非白名单 IP 发送告警通知。
func (m *Module) RunSSHLoginAlertMonitor(ctx context.Context) {
	var (
		trackedFile string
		trackedIno  uint64
		offset      int64
		initialized bool
		seenJournal = make(map[string]time.Time)
	)
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		m.sshAlertMu.Lock()
		cfg := m.readSSHLoginAlertConfig()
		m.sshAlertMu.Unlock()
		if !cfg.Enabled {
			initialized = false
			continue
		}

		if logPath := findSSHLogFile(); logPath != "" {
			lines, nextIno, nextOff, ok := readNewSSHLogLines(logPath, trackedFile, trackedIno, offset, initialized)
			trackedFile, trackedIno, offset = logPath, nextIno, nextOff
			if !initialized {
				initialized = ok
				continue
			}
			for _, line := range lines {
				m.handleSSHLoginLine(ctx, cfg, line)
			}
			continue
		}

		// 回退使用 journalctl 读取最近 SSH 登录记录
		if !initialized {
			initialized = true
			continue
		}
		bin, err := executor.LookPath("journalctl")
		if err != nil {
			continue
		}
		res, err := executor.Run(ctx, 5*time.Second, bin, "-u", "ssh", "-u", "sshd", "--since", "-10s", "-o", "short-iso", "--no-pager")
		if err != nil {
			continue
		}
		now := time.Now()
		for k, ts := range seenJournal {
			if now.Sub(ts) > 2*time.Minute {
				delete(seenJournal, k)
			}
		}
		for line := range strings.SplitSeq(res.Stdout, "\n") {
			line = strings.TrimSpace(line)
			if line == "" || !strings.Contains(line, "Accepted ") {
				continue
			}
			if _, dup := seenJournal[line]; dup {
				continue
			}
			seenJournal[line] = now
			m.handleSSHLoginLine(ctx, cfg, line)
		}
	}
}

func readNewSSHLogLines(path, prevPath string, prevIno uint64, prevOff int64, initialized bool) (lines []string, ino uint64, nextOff int64, ok bool) {
	f, err := os.Open(path)
	if err != nil {
		return nil, prevIno, prevOff, false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, prevIno, prevOff, false
	}
	if st, valid := info.Sys().(*syscall.Stat_t); valid {
		ino = st.Ino
	}
	size := info.Size()
	if !initialized {
		return nil, ino, size, true
	}
	start := prevOff
	if path != prevPath || (prevIno != 0 && ino != prevIno) || size < prevOff {
		start = 0
	}
	if start >= size {
		return nil, ino, size, true
	}
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		return nil, ino, size, true
	}
	chunk, err := io.ReadAll(io.LimitReader(f, 512<<10))
	if err != nil && err != io.EOF {
		return nil, ino, start, true
	}
	// 只消费到最后一个完整换行符，避免半行日志被截断漏检。
	lastNL := bytes.LastIndexByte(chunk, '\n')
	if lastNL < 0 {
		return nil, ino, start, true
	}
	complete := chunk[:lastNL]
	for _, rawLine := range bytes.Split(complete, []byte{'\n'}) {
		line := strings.TrimRight(string(rawLine), "\r")
		if strings.Contains(line, "Accepted ") {
			lines = append(lines, line)
		}
	}
	return lines, ino, start + int64(lastNL+1), true
}

func (m *Module) handleSSHLoginLine(ctx context.Context, cfg SSHLoginAlertConfig, line string) {
	matches := sshAcceptedPattern.FindStringSubmatch(line)
	if len(matches) < 5 {
		return
	}
	method, user, ip, port := matches[1], matches[2], matches[3], matches[4]
	location := strings.TrimSpace(geoip.Location(ip))
	whitelisted := isIPInSSHWhitelist(ip, cfg.Whitelist)

	ipDisplay := ip
	if location != "" {
		ipDisplay = fmt.Sprintf("%s (%s)", ip, location)
	}
	detail := localize.Encode(localize.New("alert.ssh_login.body", user, method, ipDisplay, port))

	entry := SSHLoginAlertLog{
		ID:          store.ID(),
		Time:        time.Now().UTC(),
		User:        user,
		IP:          ip,
		Location:    location,
		Method:      method,
		Detail:      detail,
		Notified:    false,
		Whitelisted: whitelisted,
	}
	if !whitelisted && m.alertSender != nil && len(cfg.ChannelIDs) > 0 {
		title := localize.Encode(localize.New("alert.ssh_login.title", user, ip))
		channels := append([]string(nil), cfg.ChannelIDs...)
		go func() {
			sendCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
			defer cancel()
			if err := m.alertSender.SendSystemNotice(sendCtx, "ssh-login-alert", channels, title, detail); err == nil {
				entry.Notified = true
			}
			m.appendSSHLoginAlertLog(entry)
		}()
		return
	}
	m.appendSSHLoginAlertLog(entry)
}
