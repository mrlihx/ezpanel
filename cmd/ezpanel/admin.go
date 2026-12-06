package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"ezpanel/internal/auth"
	"ezpanel/internal/config"
	"ezpanel/internal/executor"
	"ezpanel/internal/localize"
	"ezpanel/internal/module/security"
	"ezpanel/internal/module/sysinfo"
	"ezpanel/internal/store"
	"ezpanel/internal/version"
	installscript "ezpanel/scripts"
	"golang.org/x/crypto/bcrypt"
)

const panelUnit = "ezpanel.service"

type adminOptions struct {
	port                int
	entry, username, ip string
	accessMode          string
	follow              bool
}

type panelCommand struct {
	name, options, description string
	usesConfig                 bool
}

var panelCommands = []panelCommand{
	{"help", "[command]", "cli.command.help.help", false},
	{"info", "[--listen-address]", "cli.command.info.help", true},
	{"start", "", "cli.command.start.help", false},
	{"stop", "", "cli.command.stop.help", false},
	{"restart", "", "cli.command.restart.help", false},
	{"status", "", "cli.command.status.help", false},
	{"logs", "[--follow]", "cli.command.logs.help", false},
	{"reset-port", "--port <port>", "cli.command.reset_port.help", true},
	{"external-access", "--mode <on|off>", "cli.command.external_access.help", true},
	{"reset-entry", "[--entry <entry>]", "cli.command.reset_entry.help", true},
	{"reset-username", "--username <name>", "cli.command.reset_username.help", true},
	{"reset-password", "", "cli.command.reset_password.help", true},
	{"unlock-login", "--ip <address>", "cli.command.unlock_login.help", true},
	{"clear-ua", "", "cli.command.clear_ua.help", true},
	{"disable-totp", "", "cli.command.disable_totp.help", true},
	{"clear-domain", "", "cli.command.clear_domain.help", true},
	{"disable-ssl", "", "cli.command.disable_ssl.help", true},
	{"upgrade", "", "cli.command.upgrade.help", false},
	{"uninstall", "", "cli.command.uninstall.help", false},
	{"purge", "[--preview]", "cli.command.purge.help", true},
	{"ready", "", "cli.command.ready.help", true},
	{"upgrade-check", "", "cli.command.upgrade_check.help", true},
	{"hardening-recover", "", "cli.command.hardening_recover.help", true},
	{"version", "[--tag]", "cli.command.version.help", false},
	{"server", "[--init]", "cli.command.server.help", true},
}

func printHelp() {
	fmt.Println(cliText("cli.help.usage"))
	fmt.Println()
	for _, command := range panelCommands {
		usage := strings.TrimSpace(command.name + " " + command.options)
		fmt.Printf("  %-35s %s\n", usage, cliText(command.description))
	}
	fmt.Println(cliText("cli.help.more"))
	fmt.Println(cliText("cli.help.menu"))
	fmt.Println(cliText("cli.help.install_dir_hint"))
}

func (command panelCommand) printHelp() {
	usage := strings.TrimSpace(command.name + " " + command.options)
	if command.usesConfig {
		usage += " [--install-dir <path>] [--dev]"
	}
	fmt.Print(cliText("cli.help.command_usage", usage, localize.New(command.description)))
	if command.usesConfig {
		fmt.Println(cliText("cli.help.install_dir"))
		fmt.Println(cliText("cli.help.dev"))
	}
}

func printPanelInfo(cfg config.Config) error {
	db, err := openPanelDatabase(cfg, "ro")
	if err != nil {
		return err
	}
	defer db.Close()
	var username string
	if err := db.QueryRow("SELECT username FROM users ORDER BY id LIMIT 1").Scan(&username); err != nil {
		return localize.Wrap("error.could_not_read_the_panel_administrator", 0, err)
	}
	if stdout, err := os.Stdout.Stat(); err == nil && stdout.Mode()&os.ModeCharDevice != 0 && terminal() {
		bold, accent, reset := "", "", ""
		if os.Getenv("TERM") != "dumb" && os.Getenv("NO_COLOR") == "" {
			bold, accent, reset = "\x1b[1m", "\x1b[36m", "\x1b[0m"
		}
		tls := cliText("cli.tls.disabled")
		if cfg.TLSCert != "" {
			tls = cliText("cli.tls.enabled")
		}
		fmt.Print(cliText("cli.info.title", bold, reset))
		lan, public, local := panelAccessAddresses(cfg, sysinfo.DetectLANIP, sysinfo.DetectPublicIP)
		if lan != "" {
			fmt.Print(cliText("cli.info.lan_address", accent, lan, reset))
		}
		if public != "" {
			fmt.Print(cliText("cli.info.public_address", public))
		}
		if local != "" {
			fmt.Print(cliText("cli.info.local_address", local))
		}
		fmt.Print(cliText("cli.info.details", net.JoinHostPort(cfg.ListenAddr, strconv.Itoa(cfg.Port)), tls, username, version.Version, cfg.InstallDir))
		return nil
	}
	printPanelAddress(cfg)
	fmt.Print(cliAccessText("cli.info.machine_details", username, version.Version, cfg.InstallDir))
	return nil
}

func printPanelAddress(cfg config.Config) {
	lan, public, local := panelAccessAddresses(cfg, sysinfo.DetectLANIP, sysinfo.DetectPublicIP)
	if lan != "" {
		fmt.Print(cliAccessText("cli.info.machine_lan", lan))
	}
	if public != "" {
		fmt.Print(cliAccessText("cli.info.machine_public", public))
	}
	if local != "" {
		fmt.Print(cliAccessText("cli.info.machine_local", local))
	}
	addr := net.JoinHostPort(cfg.ListenAddr, strconv.Itoa(cfg.Port))
	fmt.Print(cliAccessText("cli.info.machine_listener", addr, cfg.TLSCert != ""))
}

func panelAccessAddresses(cfg config.Config, detectLAN func(string) string, detectPublic func(context.Context) string) (lan, public, local string) {
	entryURL := func(ip string) string {
		origin := cfg.PanelOrigin(ip)
		origin.Path = "/" + cfg.Entry
		return origin.String()
	}
	if !cfg.DirectIPAccess() {
		host := cfg.PanelOrigin("").Hostname()
		ip := net.ParseIP(host)
		if ip.IsPrivate() {
			return entryURL(""), "", ""
		}
		if ip.IsLoopback() || host == "localhost" {
			return "", "", entryURL("")
		}
		return "", entryURL(""), ""
	}

	if ip := detectLAN(cfg.ListenAddr); ip != "" {
		lan = entryURL(ip)
	} else {
		lan = cliAccessText("cli.info.lan_ip_unavailable")
		local = entryURL("")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	public = cliAccessText("cli.info.public_ip_unavailable")
	if ip := detectPublic(ctx); ip != "" {
		public = entryURL(ip)
	}
	return lan, public, local
}

func panelServiceCommand(action string, follow bool) error {
	if runtime.GOOS != "linux" || os.Geteuid() != 0 {
		return localize.Error("error.panel_service_management_requires_linux_based_root")
	}
	name, args := "systemctl", []string{action, "--no-pager", panelUnit}
	if action == "logs" {
		name, args = "journalctl", []string{"-u", panelUnit, "-n", "100", "--no-pager"}
		if follow {
			args = append(args, "--follow")
		}
	}
	path, err := executor.LookPath(name)
	if err != nil {
		return localize.Wrap("error.not_found", 1, fmt.Sprintf("%s", name), err)
	}
	cmd := exec.Command(path, args...)
	cmd.Stderr = os.Stderr
	if action != "logs" {
		cmd.Stdout = os.Stdout
		return cmd.Run()
	}

	output, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	reader := bufio.NewReader(output)
	for {
		line, err := reader.ReadString('\n')
		if line != "" {
			fmt.Print(cliLocale.RuntimeLog(line))
		}
		if err != nil {
			waitErr := cmd.Wait()
			if err == io.EOF {
				return waitErr
			}
			return errors.Join(err, waitErr)
		}
	}
}

func resetPanelAccess(command string, old config.Config, options adminOptions) error {
	if runtime.GOOS != "linux" || os.Geteuid() != 0 {
		return localize.Error("error.change_panel_listening_or_access_requires_linux")
	}
	next := old
	switch command {
	case "external-access":
		switch options.accessMode {
		case "on":
			next.ListenAddr = "0.0.0.0"
			// 旧版面板设置可能保存过默认回环地址，切换直连时解除这一限制。
			if old.BoundDomain == "" && old.TLSCert == "" && len(old.TrustedProxies) == 0 {
				if u, err := url.Parse(old.PublicURL); err == nil && (u.Hostname() == "localhost" || net.ParseIP(u.Hostname()).IsLoopback()) {
					next.PublicURL = ""
				}
			}
		case "off":
			next.ListenAddr = "127.0.0.1"
		default:
			return localize.Error("error.use_mode_on_or_mode_off_to")
		}
	case "reset-port":
		next.Port = options.port
		if len(old.TrustedProxies) == 0 {
			next.PublicURL = replaceDirectPort(old.PublicURL, old.Port, next.Port)
			next.UnboundURL = replaceDirectPort(old.UnboundURL, old.Port, next.Port)
		}
	case "reset-entry":
		next.Entry = options.entry
		if next.Entry == "" {
			entry, err := config.NewEntry()
			if err != nil {
				return err
			}
			next.Entry = entry
		}
	case "clear-domain":
		next = applyClearDomain(old)
	case "disable-ssl":
		next = applyDisableSSL(old)
	}
	if err := config.Validate(next); err != nil {
		return err
	}
	portChanged := next.Port != old.Port
	if !portChanged &&
		next.Entry == old.Entry &&
		next.ListenAddr == old.ListenAddr &&
		next.PublicURL == old.PublicURL &&
		next.BoundDomain == old.BoundDomain &&
		next.UnboundURL == old.UnboundURL &&
		next.TLSCert == old.TLSCert &&
		next.TLSKey == old.TLSKey &&
		next.PanelCertificateID == old.PanelCertificateID {
		switch command {
		case "clear-domain":
			fmt.Println(cliText("cli.domain_not_bound"))
		case "disable-ssl":
			fmt.Println(cliText("cli.tls_not_enabled"))
		}
		printPanelAddress(old)
		return nil
	}
	if portChanged {
		listener, err := net.Listen("tcp", net.JoinHostPort(next.ListenAddr, strconv.Itoa(next.Port)))
		if err != nil {
			return localize.Wrap("error.new_port_cannot_listen", 0, err)
		}
		listener.Close()
	}

	path, err := executor.LookPath("systemctl")
	if err != nil {
		return err
	}
	output, err := exec.Command(path, "show", "-p", "WorkingDirectory", "-p", "ActiveState", panelUnit).Output()
	if err != nil {
		return localize.Wrap("error.could_not_query_the_panel_service", 0, err)
	}
	active := false
	for _, line := range strings.Split(string(output), "\n") {
		if dir, ok := strings.CutPrefix(line, "WorkingDirectory="); ok && dir != "" && filepath.Clean(dir) != filepath.Clean(old.InstallDir) {
			return localize.Error("error.panel_service_use_installer_directory_specify_by", fmt.Sprintf("%s", dir))
		}
		switch line {
		case "ActiveState=active":
			active = true
		case "ActiveState=activating", "ActiveState=deactivating", "ActiveState=reloading":
			return localize.Error("error.panel_service_is_switching_please_try_again")
		}
	}
	if active {
		if err = upgradeCheck(old); err != nil {
			return err
		}
		if err = panelServiceCommand("stop", false); err != nil {
			return err
		}
	}
	if err = config.Save(next); err != nil {
		if active {
			err = errors.Join(err, panelServiceCommand("start", false))
		}
		return err
	}

	refreshFirewall := func(cfg config.Config) error {
		return security.New(cfg, nil).RefreshPanelPort(context.Background())
	}
	if portChanged {
		err = refreshFirewall(next)
	}
	if err == nil && active {
		err = panelServiceCommand("start", false)
		if err == nil {
			for range 10 {
				err = readyCheck(next)
				if err == nil {
					break
				}
				time.Sleep(time.Second)
			}
		}
	}
	if err != nil {
		restoreErr := config.Save(old)
		if restoreErr != nil {
			return errors.Join(err, localize.Wrap("error.restore_original_panel_configuration_failed", 0, restoreErr))
		}
		if portChanged {
			restoreErr = refreshFirewall(old)
		}
		if active {
			restoreErr = errors.Join(restoreErr, panelServiceCommand("restart", false))
		}
		if restoreErr != nil {
			return errors.Join(err, localize.Wrap("error.failed_to_restore_original_panel_to_active", 0, restoreErr))
		}
		return localize.Wrap("error.change_failed_original_panel_configuration_restored", 0, err)
	}
	switch command {
	case "clear-domain":
		fmt.Println(cliText("cli.domain_unbound"))
	case "disable-ssl":
		fmt.Println(cliText("cli.tls_disabled"))
	}
	printPanelAddress(next)
	return nil
}

func applyClearDomain(old config.Config) config.Config {
	next := old
	next.BoundDomain = ""
	next.PublicURL = ""
	next.UnboundURL = ""
	return next
}

func applyDisableSSL(old config.Config) config.Config {
	next := old
	next.TLSCert = ""
	next.TLSKey = ""
	next.PanelCertificateID = ""
	if u, err := url.Parse(next.PublicURL); err == nil && u.Scheme == "https" {
		u.Scheme = "http"
		next.PublicURL = u.String()
	}
	if u, err := url.Parse(next.UnboundURL); err == nil && u.Scheme == "https" {
		u.Scheme = "http"
		next.UnboundURL = u.String()
	}
	return next
}

func replaceDirectPort(raw string, oldPort, newPort int) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return raw
	}
	port := u.Port()
	if port == "" {
		port = "80"
		if u.Scheme == "https" {
			port = "443"
		}
	}
	if port != strconv.Itoa(oldPort) {
		return raw
	}
	u.Host = net.JoinHostPort(u.Hostname(), strconv.Itoa(newPort))
	return u.String()
}

func resetPanelAccount(command string, cfg config.Config, options adminOptions) error {
	if os.Geteuid() != 0 {
		return localize.Error("error.manage_panel_accounts_requires_the_host_root")
	}
	var ip netip.Addr
	column, value := "username", options.username
	switch command {
	case "unlock-login":
		var err error
		ip, err = netip.ParseAddr(options.ip)
		if err != nil || ip.Zone() != "" {
			return localize.Error("error.please_specify_a_valid_source_by_ip")
		}
		ip = ip.Unmap()
	case "reset-username":
		if err := auth.ValidateUsername(value); err != nil {
			return err
		}
	case "reset-password":
		password, err := readPassword(cliText("cli.prompt.new_password"))
		if err != nil {
			return err
		}
		confirm, err := readPassword(cliText("cli.prompt.confirm_password"))
		if err != nil {
			return err
		}
		if password != confirm {
			return localize.Error("error.two_different_password")
		}
		if err = auth.ValidatePassword(password); err != nil {
			return err
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
		if err != nil {
			return err
		}
		column, value = "password_hash", string(hash)
	}

	db, err := openPanelDatabase(cfg, "rw")
	if err != nil {
		return err
	}
	defer db.Close()
	if command == "unlock-login" {
		if _, err = db.Exec("DELETE FROM login_attempts WHERE ip = ?", ip.String()); err != nil {
			return err
		}
		fmt.Print(cliText("cli.sign_in_unlocked", ip))
		return nil
	}

	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var id int64
	if err = tx.QueryRow("SELECT id FROM users ORDER BY id LIMIT 1").Scan(&id); err != nil {
		return localize.Wrap("error.could_not_read_the_panel_administrator", 0, err)
	}
	if _, err = tx.Exec("UPDATE users SET "+column+" = ?, auth_version = auth_version + 1 WHERE id = ?", value, id); err != nil {
		return err
	}
	if _, err = tx.Exec("DELETE FROM auth_sessions WHERE user_id = ?", id); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	fmt.Println(cliText("cli.credentials_updated"))
	return nil
}

func isPanelServiceActive() bool {
	if runtime.GOOS != "linux" {
		return false
	}
	res, err := executor.Run(context.Background(), 2*time.Second, "systemctl", "is-active", panelUnit)
	return err == nil && strings.TrimSpace(res.Stdout) == "active"
}

func resetPanelSecurity(command string, cfg config.Config) error {
	if !cfg.Dev && os.Geteuid() != 0 {
		return localize.Error("error.modifying_panel_security_policy_requires_your_own")
	}
	switch command {
	case "clear-ua":
		if err := clearUserAgentRestriction(cfg); err != nil {
			return err
		}
		fmt.Println(cliText("cli.ua_removed"))
		if !cfg.Dev && runtime.GOOS == "linux" && isPanelServiceActive() {
			if err := panelServiceCommand("restart", false); err != nil {
				return localize.Wrap("error.the_policy_was_saved_but_restarting_the", 0, err)
			}
			fmt.Println(cliText("cli.service_restarted"))
		}
		return nil
	case "disable-totp":
		if err := disablePanelTOTP(cfg); err != nil {
			return err
		}
		fmt.Println(cliText("cli.totp_disabled"))
		return nil
	default:
		return localize.Error("error.unknown_security_command", fmt.Sprintf("%q", command))
	}
}

func clearUserAgentRestriction(cfg config.Config) error {
	db, err := openPanelDatabase(cfg, "rw")
	if err != nil {
		return err
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	policy, err := auth.ReadSecurityPolicy(ctx, db)
	if err != nil {
		return localize.Wrap("error.could_not_read_the_security_access_policy", 0, err)
	}
	policy.UserAgentEnabled = false
	policy.UserAgentAllow = ""
	raw, err := json.Marshal(policy)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(
		ctx,
		`INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		"panel.security_policy",
		string(raw),
	)
	if err != nil {
		return localize.Wrap("error.could_not_update_the_security_access_policy", 0, err)
	}
	return nil
}

func disablePanelTOTP(cfg config.Config) error {
	db, err := openPanelDatabase(cfg, "rw")
	if err != nil {
		return err
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var id uint
	if err = tx.QueryRowContext(ctx, "SELECT id FROM users ORDER BY id LIMIT 1").Scan(&id); err != nil {
		return localize.Wrap("error.could_not_read_the_panel_administrator", 0, err)
	}
	const legacyKey = "auth.totp.config"
	var legacy string
	if tx.QueryRowContext(ctx, "SELECT value FROM settings WHERE key = ?", legacyKey).Scan(&legacy) == nil {
		raw, decryptErr := store.Decrypt(cfg.AESKey, legacy)
		var entry struct{ UserID uint }
		if decryptErr == nil && json.Unmarshal([]byte(raw), &entry) == nil && entry.UserID == id {
			if _, err = tx.ExecContext(ctx, "DELETE FROM settings WHERE key = ?", legacyKey); err != nil {
				return localize.Wrap("error.could_not_clear_the_one_time_password", 0, err)
			}
		}
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM settings WHERE key = ?", fmt.Sprintf("%s.%d", legacyKey, id)); err != nil {
		return localize.Wrap("error.could_not_clear_the_one_time_password", 0, err)
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM auth_totp_uses WHERE user_id = ?", id); err != nil {
		return localize.Wrap("error.could_not_clear_the_one_time_password_2", 0, err)
	}
	return tx.Commit()
}

func runPanelInstaller(installDir, action string) error {
	operation := localize.New("cli.upgrade")
	if action == "uninstall" {
		operation = localize.New("cli.uninstall")
		if !terminal() {
			return localize.Error("error.uninstall_panel_requires_interactive_terminal_confirmation")
		}
	}
	if runtime.GOOS != "linux" || os.Geteuid() != 0 {
		return localize.Error("error.panel_needs_linux_machine_root", operation)
	}
	bashPath, err := executor.LookPath("bash")
	if err != nil {
		return localize.Wrap("error.rash", 0, err)
	}
	work, err := os.MkdirTemp("", "ezpanel-installer-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	scriptPath := filepath.Join(work, "install.sh")
	args := []string{scriptPath, action, "--install-dir", installDir}
	if action == "uninstall" {
		// 安装脚本随面板二进制分发，卸载时可以离线使用。
		if err := os.WriteFile(scriptPath, installscript.Installer, 0600); err != nil {
			return err
		}
	} else {
		fmt.Println(cliText("cli.installer_download"))
		source, _ := os.ReadFile(filepath.Join(installDir, "data", "panel-release-source"))
		tag, err := sysinfo.DownloadVerifiedInstaller(context.Background(), strings.TrimSpace(string(source)), work)
		if err != nil {
			return localize.Wrap("error.could_not_download_the_official_installer", 0, err)
		}
		args = append(args, "--version", tag)
	}
	fmt.Print(cliText("cli.installer_running", operation))
	cmd := exec.Command(bashPath, args...)
	cmd.Env = append(os.Environ(), "EZPANEL_INSTALL_LANGUAGE="+string(cliLocale))
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}
