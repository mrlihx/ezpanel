package security

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"ezpanel/internal/localize"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
)

const sshMain = "/etc/ssh/sshd_config"
const sshManaged = "/etc/ssh/ezpanel.conf"

// systemd停止SSH后会清理RuntimeDirectory，独立配置检查也需要该目录。
func sshdCommand(ctx context.Context, args ...string) (string, error) {
	if err := os.Mkdir("/run/sshd", 0755); err == nil {
		if err = os.Chmod("/run/sshd", 0755); err != nil {
			return "", err
		}
		if err = os.Chown("/run/sshd", 0, 0); err != nil {
			return "", err
		}
	} else if !os.IsExist(err) {
		return "", err
	}
	return run(ctx, "sshd", args...)
}
func sshValues(ctx context.Context) (map[string]string, error) {
	text, err := sshdCommand(ctx, "-T")
	if err != nil {
		return nil, err
	}
	values := map[string]string{}
	for _, line := range strings.Split(text, "\n") {
		key, value, ok := strings.Cut(line, " ")
		if ok {
			if key == "port" && values[key] != "" {
				values[key] += "," + value
			} else {
				if key == "permitrootlogin" && value == "without-password" {
					value = "prohibit-password"
				}
				values[key] = value
			}
		}
	}
	return values, nil
}
func sshPorts(ctx context.Context) ([]int, error) {
	values, err := sshValues(ctx)
	if err != nil {
		return nil, err
	}
	ports := []int{}
	for _, value := range strings.Split(values["port"], ",") {
		port, err := strconv.Atoi(value)
		if err != nil {
			return nil, err
		}
		ports = append(ports, port)
	}
	return ports, nil
}
func sshUnit(ctx context.Context) (string, error) {
	for _, unit := range []string{"ssh.service", "sshd.service"} {
		text, _ := run(ctx, "systemctl", "show", unit, "--property=LoadState", "--value")
		if strings.TrimSpace(text) == "loaded" {
			return unit, nil
		}
	}
	return "", localize.Error("error.openssh_service_not_installed_in_the_system")
}
func sshSocketDropIn(port int) string {
	var b strings.Builder
	b.WriteString("[Socket]\nListenStream=\n")
	fmt.Fprintf(&b, "ListenStream=0.0.0.0:%d\n", port)
	if _, err := os.Stat("/proc/net/if_inet6"); err == nil {
		fmt.Fprintf(&b, "ListenStream=[::]:%d\n", port)
	}
	return b.String()
}

func syncSSHFirewallRules(state *firewallState, oldPort, newPort int) {
	oldStr := strconv.Itoa(oldPort)
	newStr := strconv.Itoa(newPort)
	updated := false
	for i := range state.Rules {
		row := &state.Rules[i]
		if row.Kind != "port" || row.Direction != "in" || row.Policy != "allow" {
			continue
		}
		if row.Protocol != "tcp" && row.Protocol != "both" {
			continue
		}
		if row.Ports == oldStr && row.Origin != panelPortOrigin && row.Remark != panelPortRemark &&
			(row.Origin == "system" || row.Remark == "SSH管理端口") {
			row.Ports = newStr
			row.Enabled = true
			if row.Remark == "" {
				row.Remark = "SSH管理端口"
			}
			updated = true
		}
	}
	covered := false
	for _, row := range state.Rules {
		if row.Enabled && row.Kind == "port" && row.Direction == "in" && row.Policy == "allow" && (row.Protocol == "tcp" || row.Protocol == "both") && ruleCoversPort(row.Ports, newPort) {
			covered = true
			break
		}
	}
	if !updated && !covered {
		state.Rules = append(state.Rules, Rule{
			ID:        store.ID(),
			Kind:      "port",
			Protocol:  "tcp",
			Ports:     newStr,
			Peer:      "any",
			Policy:    "allow",
			Direction: "in",
			Remark:    "SSH管理端口",
			Origin:    "system",
			Enabled:   true,
			CreatedAt: time.Now().UTC(),
		})
	}
}

func sshRevision() string {
	main, _ := os.ReadFile(sshMain)
	managed, _ := os.ReadFile(sshManaged)
	sum := sha256.Sum256(append(append(main, 0), managed...))
	return hex.EncodeToString(sum[:])
}
func (m *Module) ssh(c *gin.Context) {
	values, err := sshValues(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	unit, err := sshUnit(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	active, _ := run(c.Request.Context(), "systemctl", "is-active", unit)
	socket, _ := run(c.Request.Context(), "systemctl", "is-active", "ssh.socket")
	response.OK(c, gin.H{"values": values, "revision": sshRevision(), "unit": unit, "running": strings.TrimSpace(active) == "active" || strings.TrimSpace(socket) == "active", "socketActivated": strings.TrimSpace(socket) == "active", "timezone": m.cfg.Current().Timezone})
}
func (m *Module) saveSSH(c *gin.Context) {
	var in struct {
		Password  bool   `json:"password"`
		Pubkey    bool   `json:"pubkey"`
		Port      int    `json:"port"`
		RootLogin string `json:"rootLogin"`
		Revision  string `json:"revision"`
	}
	if !response.Bind(c, &in) {
		return
	}
	if in.Port < 1 || in.Port > 65535 || len(in.Revision) != 64 || (!in.Password && !in.Pubkey) || (in.RootLogin != "yes" && in.RootLogin != "no" && in.RootLogin != "prohibit-password" && in.RootLogin != "forced-commands-only") {
		response.FailEvent(c, response.Invalid, "api.ssh_configuration_is_invalid_at_least_one")
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if in.Revision != sshRevision() {
		response.FailEvent(c, response.Conflict, "api.ssh_configuration_changed_please_refresh_and_save")
		return
	}
	ctx := c.Request.Context()
	oldValues, err := sshValues(ctx)
	if err != nil {
		fail(c, err)
		return
	}
	keyGenerated := false
	if in.Pubkey {
		_, keyGenerated, err = m.ensureSSHKey("root", false)
		if err != nil {
			fail(c, err)
			return
		}
	}
	// 关闭密码前至少确认root已有公钥，避免最常见的自锁。
	if !in.Password {
		keys, err := readUserKeys("root")
		if err != nil || strings.TrimSpace(keys) == "" {
			response.FailEvent(c, response.Invalid, "api.please_configure_and_verify_the_ssh_public")
			return
		}
	}
	main, err := os.ReadFile(sshMain)
	if err != nil {
		fail(c, err)
		return
	}
	oldManaged, managedErr := os.ReadFile(sshManaged)
	yesNo := func(value bool) string {
		if value {
			return "yes"
		}
		return "no"
	}
	content := fmt.Sprintf("# ezpanel managed SSH settings\nPasswordAuthentication %s\nKbdInteractiveAuthentication %s\nPubkeyAuthentication %s\nPort %d\nPermitRootLogin %s\n", yesNo(in.Password), yesNo(in.Password), yesNo(in.Pubkey), in.Port, in.RootLogin)
	include := "Include " + sshManaged + "\n"
	newMain := string(main)
	if !strings.HasPrefix(newMain, include) {
		newMain = include + newMain
	}
	// Port允许多次出现。仅替换主文件全局段的Port，其余Include由sshd -T核对。
	lines := strings.Split(newMain, "\n")
	matched := false
	for i, line := range lines {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if strings.EqualFold(fields[0], "Match") {
			matched = true
		}
		if !matched && strings.EqualFold(fields[0], "Port") {
			lines[i] = "# ezpanel: " + line
		}
	}
	restore := func() {
		_ = write(sshMain, main, 0600)
		if managedErr == nil {
			_ = write(sshManaged, oldManaged, 0600)
		} else {
			_ = os.Remove(sshManaged)
		}
	}
	if err = write(sshManaged, []byte(content), 0600); err == nil {
		err = write(sshMain, []byte(strings.Join(lines, "\n")), 0600)
	}
	if err == nil {
		_, err = sshdCommand(ctx, "-t")
	}
	if err == nil {
		values, e := sshValues(ctx)
		err = e
		if err == nil && (values["port"] != strconv.Itoa(in.Port) || values["passwordauthentication"] != yesNo(in.Password) || values["pubkeyauthentication"] != yesNo(in.Pubkey) || values["permitrootlogin"] != in.RootLogin) {
			err = localize.Error("error.other_ssh_include_overwrites_or_adds_configurations")
		}
	}
	if err != nil {
		restore()
		fail(c, err)
		return
	}
	unit, err := sshUnit(ctx)
	if err != nil {
		restore()
		fail(c, err)
		return
	}
	socket, _ := run(ctx, "systemctl", "is-active", "ssh.socket")
	serviceStatus, _ := run(ctx, "systemctl", "is-active", unit)
	socketEnabled, _ := run(ctx, "systemctl", "is-enabled", "ssh.socket")
	socketManaged := strings.TrimSpace(socket) == "active" || strings.TrimSpace(socketEnabled) == "enabled"
	running := strings.TrimSpace(serviceStatus) == "active" || strings.TrimSpace(socket) == "active"
	firewallChanged := false
	var oldFirewallState firewallState
	changed := oldValues["port"] != strconv.Itoa(in.Port)
	if changed {
		oldPort, _ := strconv.Atoi(strings.Split(oldValues["port"], ",")[0])
		state, e := m.readFirewall()
		if e != nil {
			restore()
			fail(c, e)
			return
		}
		oldFirewallState = state
		oldFirewallState.Rules = append([]Rule(nil), state.Rules...)
		if !state.Seeded {
			m.seedManagementRules(&state, []int{in.Port})
		} else {
			syncSSHFirewallRules(&state, oldPort, in.Port)
		}
		// 受管防火墙在SSH重启前同步把原SSH端口规则更新为新端口，未启用时也落盘保持规则一致。
		if state.Enabled {
			if e = m.applyFirewall(ctx, state, m.auth.ClientIP(c)); e != nil {
				restore()
				fail(c, e)
				return
			}
			firewallChanged = true
		} else if data, me := json.MarshalIndent(state, "", "  "); me == nil {
			if we := write(m.firewallPath(), data, 0600); we != nil {
				restore()
				fail(c, we)
				return
			}
			firewallChanged = true
		}
	}
	socketPath := "/etc/systemd/system/ssh.socket.d/ezpanel.conf"
	oldSocket, socketErr := os.ReadFile(socketPath)
	desiredSocket := sshSocketDropIn(in.Port)
	needSocketUpdate := socketManaged && (changed || socketErr != nil || string(oldSocket) != desiredSocket)
	if needSocketUpdate {
		err = write(socketPath, []byte(desiredSocket), 0644)
		if err == nil {
			_, err = run(ctx, "systemctl", "daemon-reload")
		}
		if err == nil && running {
			_, err = run(ctx, "systemctl", "stop", unit)
		}
		if err == nil && running {
			_, err = run(ctx, "systemctl", "restart", "ssh.socket")
		}
		if err == nil && running {
			_, err = run(ctx, "systemctl", "start", unit)
		}
	} else if running {
		if changed {
			_, err = run(ctx, "systemctl", "restart", unit)
		} else {
			_, err = run(ctx, "systemctl", "reload-or-restart", unit)
		}
	}
	if err != nil {
		restore()
		var recoveryErr error
		if socketErr == nil {
			recoveryErr = write(socketPath, oldSocket, 0644)
		} else if e := os.Remove(socketPath); !os.IsNotExist(e) {
			recoveryErr = e
		}
		recovery, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_, e := run(recovery, "systemctl", "daemon-reload")
		recoveryErr = errors.Join(recoveryErr, e)
		if running {
			if strings.TrimSpace(socket) == "active" {
				_, e = run(recovery, "systemctl", "stop", unit)
				recoveryErr = errors.Join(recoveryErr, e)
				_, e = run(recovery, "systemctl", "restart", "ssh.socket")
				recoveryErr = errors.Join(recoveryErr, e)
			}
			_, e = run(recovery, "systemctl", "restart", unit)
			recoveryErr = errors.Join(recoveryErr, e)
		}
		if firewallChanged {
			if oldFirewallState.Enabled {
				recoveryErr = errors.Join(recoveryErr, m.applyFirewall(recovery, oldFirewallState, m.auth.ClientIP(c)))
			} else if data, me := json.MarshalIndent(oldFirewallState, "", "  "); me == nil {
				recoveryErr = errors.Join(recoveryErr, write(m.firewallPath(), data, 0600))
			}
		}
		fail(c, errors.Join(err, recoveryErr))
		return
	}

	if changed && m.syncFail2banSSHPort != nil {
		if syncErr := m.syncFail2banSSHPort(ctx, in.Port); syncErr != nil {
			slog.Warn("runtime.failed_to_sync_fail2ban_ssh_port", "port", in.Port, "error", syncErr)
		}
	}

	response.OK(c, gin.H{"saved": true, "port": in.Port, "keyGenerated": keyGenerated})
}
func (m *Module) sshService(c *gin.Context) {
	var in struct {
		Enabled bool `json:"enabled"`
	}
	if !response.Bind(c, &in) {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	ctx := c.Request.Context()
	unit, err := sshUnit(ctx)
	if err != nil {
		fail(c, err)
		return
	}
	if in.Enabled {
		if _, err = sshdCommand(ctx, "-t"); err == nil {
			_, err = run(ctx, "systemctl", "enable", "--now", unit)
		}
	} else {
		state, _ := run(ctx, "systemctl", "is-active", "ssh.socket")
		if strings.TrimSpace(state) == "active" {
			_, err = run(ctx, "systemctl", "disable", "--now", "ssh.socket")
		}
		if err == nil {
			_, err = run(ctx, "systemctl", "disable", "--now", unit)
		}
	}
	if err != nil {
		fail(c, err)
		return
	}
	response.OK(c, gin.H{"saved": true})
}
func userHome(name string) (string, error) {
	text, err := os.ReadFile("/etc/passwd")
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(text), "\n") {
		fields := strings.Split(line, ":")
		if len(fields) >= 7 && fields[0] == name && filepath.IsAbs(fields[5]) {
			return fields[5], nil
		}
	}
	return "", localize.Error("error.system_account_does_not_exist")
}
