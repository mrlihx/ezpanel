package main

import (
	"context"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"ezpanel/internal/auth"
	"ezpanel/internal/config"
	"ezpanel/internal/server"
	"ezpanel/internal/store"
)

func TestUninitializedDoesNotCreateConfig(t *testing.T) {
	dir := t.TempDir()
	if run([]string{"server", "--dev", "--install-dir", dir}) == nil {
		t.Fatal("uninitialized started")
	}
	if _, e := os.Stat(filepath.Join(dir, "data")); !os.IsNotExist(e) {
		t.Fatal("created data without initialization")
	}
}
func TestInitRequiresInteractiveTerminal(t *testing.T) {
	if terminal() {
		t.Skip("test requires redirected stdin")
	}
	dir := t.TempDir()
	if initialize(dir, true) == nil {
		t.Fatal("noninteractive init")
	}
	if _, e := os.Stat(filepath.Join(dir, "data")); !os.IsNotExist(e) {
		t.Fatal("init wrote config")
	}
}
func TestCLIRejectsUnknownCommand(t *testing.T) {
	if run([]string{"delete-system", "--dev"}) == nil {
		t.Fatal("unknown command")
	}
}

func TestReadyCheckWithUserAgentRestriction(t *testing.T) {
	cfg, err := config.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cfg.DataDir(), 0700); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(filepath.Join(cfg.DataDir(), "panel.db"))
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()
	probe := httptest.NewUnstartedServer(nil)
	defer probe.Close()
	_, port, err := net.SplitHostPort(probe.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	cfg.Port, _ = strconv.Atoi(port)
	a, err := auth.New(db, cfg)
	if err != nil {
		t.Fatal(err)
	}
	policy := auth.SecurityPolicy{UserAgentEnabled: true, UserAgentAllow: "PanelBrowser", UnauthStatus: 404}
	if err := a.SaveSecurityPolicy(t.Context(), "Example PanelBrowser/1.0", policy); err != nil {
		t.Fatal(err)
	}
	router, err := server.New(server.Options{Auth: a})
	if err != nil {
		t.Fatal(err)
	}
	probe.Config.Handler = router
	probe.Start()
	if err := readyCheck(cfg); err != nil {
		t.Fatal(err)
	}
}

func TestRandomUsername(t *testing.T) {
	u1, err := randomUsername()
	if err != nil {
		t.Fatal(err)
	}
	u2, err := randomUsername()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(u1, "ez") || len(u1) != 8 {
		t.Fatalf("unexpected random username %q", u1)
	}
	if err := auth.ValidateUsername(u1); err != nil {
		t.Fatalf("random username %q failed validation: %v", u1, err)
	}
	if u1 == u2 {
		t.Fatalf("expected distinct random usernames, both %q", u1)
	}
}

func TestClearDomainAndDisableSSL(t *testing.T) {
	cfg, err := config.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg.BoundDomain = "panel.example.com"
	cfg.PublicURL = "https://panel.example.com:18080"
	cfg.UnboundURL = "https://192.0.2.10:18080"
	cfg.TLSCert = "/opt/ezpanel/data/panel-ssl/fullchain.pem"
	cfg.TLSKey = "/opt/ezpanel/data/panel-ssl/private.key"
	cfg.PanelCertificateID = "cert-1"

	cleared := applyClearDomain(cfg)
	if cleared.BoundDomain != "" || cleared.PublicURL != "" || cleared.UnboundURL != "" {
		t.Fatalf("clear-domain did not clear domain fields: %+v", cleared)
	}
	if err := config.Validate(cleared); err != nil {
		t.Fatalf("clear-domain produced invalid config: %v", err)
	}

	noSSL := applyDisableSSL(cfg)
	if noSSL.TLSCert != "" || noSSL.TLSKey != "" || noSSL.PanelCertificateID != "" {
		t.Fatalf("disable-ssl did not clear TLS fields: %+v", noSSL)
	}
	if noSSL.PublicURL != "http://panel.example.com:18080" {
		t.Fatalf("disable-ssl PublicURL = %q, want http scheme", noSSL.PublicURL)
	}
	if noSSL.UnboundURL != "http://192.0.2.10:18080" {
		t.Fatalf("disable-ssl UnboundURL = %q, want http scheme", noSSL.UnboundURL)
	}
	if err := config.Validate(noSSL); err != nil {
		t.Fatalf("disable-ssl produced invalid config: %v", err)
	}
}

func TestPanelAccessAddresses(t *testing.T) {
	cfg := config.Config{
		BoundDomain: "panel.example",
		PublicURL:   "http://panel.example:8512",
		ListenAddr:  "0.0.0.0",
		Port:        8512,
		Entry:       "example",
	}
	lanIP := func(string) string { return "192.168.1.5" }
	publicIP := func(context.Context) string { return "203.0.113.5" }
	lan, public, local := panelAccessAddresses(cfg, lanIP, publicIP)
	if lan != "" || public != "http://panel.example:8512/example" || local != "" {
		t.Fatalf("unexpected bound addresses: %q, %q, %q", lan, public, local)
	}
	cfg = applyClearDomain(cfg)
	lan, public, local = panelAccessAddresses(cfg, lanIP, publicIP)
	if lan != "http://192.168.1.5:8512/example" || public != "http://203.0.113.5:8512/example" || local != "" {
		t.Fatalf("unexpected direct addresses: %q, %q, %q", lan, public, local)
	}
	lan, public, local = panelAccessAddresses(cfg, func(string) string { return "" }, func(context.Context) string { return "" })
	if lan != cliAccessText("cli.info.lan_ip_unavailable") || public != cliAccessText("cli.info.public_ip_unavailable") ||
		local != "http://127.0.0.1:8512/example" {
		t.Fatalf("unexpected fallback addresses: %q, %q, %q", lan, public, local)
	}
}

func TestClearUAAndDisableTOTP(t *testing.T) {
	cfg, err := config.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cfg.DataDir(), 0700); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(filepath.Join(cfg.DataDir(), "panel.db"))
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()

	a, err := auth.New(db, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SaveSecurityPolicy(t.Context(), "PanelBrowser/1.0", auth.SecurityPolicy{
		UserAgentEnabled: true,
		UserAgentAllow:   "PanelBrowser",
		UnauthStatus:     403,
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&store.User{Username: "eztest01", PasswordHash: "hash", AuthVersion: 1, Role: "admin", Permissions: "*", IsSystem: true}).Error; err != nil {
		t.Fatal(err)
	}
	secret, err := store.Encrypt(cfg.AESKey, `{"enabled":true,"userId":1,"secret":"TEST"}`)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&store.User{Username: "eztest02", PasswordHash: "hash", Role: "admin", Permissions: "*"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&[]store.Setting{
		{Key: "auth.totp.config", Value: secret},
		{Key: "auth.totp.config.1", Value: secret},
		{Key: "auth.totp.config.2", Value: "other"},
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO auth_totp_uses (user_id, secret_hash, time_step) VALUES (1, 'hash', 100)").Error; err != nil {
		t.Fatal(err)
	}

	if err := clearUserAgentRestriction(cfg); err != nil {
		t.Fatal(err)
	}
	policy, err := auth.ReadSecurityPolicy(context.Background(), sqlDB)
	if err != nil {
		t.Fatal(err)
	}
	if policy.UserAgentEnabled || policy.UserAgentAllow != "" {
		t.Fatalf("UA restriction not cleared: %+v", policy)
	}
	if policy.UnauthStatus != 403 {
		t.Fatalf("UnauthStatus unexpectedly changed to %d", policy.UnauthStatus)
	}

	if err := disablePanelTOTP(cfg); err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := db.Model(&store.Setting{}).Where("key IN ?", []string{"auth.totp.config", "auth.totp.config.1"}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("auth.totp.config not deleted: count=%d err=%v", count, err)
	}
	if err := db.Model(&store.Setting{}).Where("key = ?", "auth.totp.config.2").Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("other user TOTP lost: count=%d err=%v", count, err)
	}
	if err := db.Raw("SELECT COUNT(*) FROM auth_totp_uses").Scan(&count).Error; err != nil || count != 0 {
		t.Fatalf("auth_totp_uses not cleared: count=%d err=%v", count, err)
	}
}

func TestRenderMenuAlignmentAndCommands(t *testing.T) {
	if got := displayWidth("EzPanel 运维管理菜单"); got != 20 {
		t.Fatalf("displayWidth = %d, want 20", got)
	}
	if got := displayWidth("\x1b[32m● 运行中\x1b[0m"); got != 8 {
		t.Fatalf("displayWidth with ANSI = %d, want 8", got)
	}

	for _, useColor := range []bool{false, true} {
		rendered := renderMenu(menuStatus{version: "v0.1.0", running: true, port: 18080}, useColor)
		lines := strings.Split(strings.TrimRight(rendered, "\n"), "\n")
		if len(lines) < 15 {
			t.Fatalf("unexpected menu line count: %d", len(lines))
		}
		wantWidth := displayWidth(lines[0])
		for i, line := range lines {
			if got := displayWidth(line); got != wantWidth {
				t.Fatalf("useColor=%v line %d width = %d, want %d: %q", useColor, i, got, wantWidth, line)
			}
		}
		if !useColor && strings.Contains(rendered, "\x1b[") {
			t.Fatal("NO_COLOR mode emitted ANSI escape codes")
		}
	}

	for _, id := range []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 19, 98, 99} {
		action, ok := findMenuAction(id)
		if !ok {
			t.Fatalf("menu action %d missing", id)
		}
		idx := slices.IndexFunc(panelCommands, func(c panelCommand) bool { return c.name == action.command })
		if idx < 0 {
			t.Fatalf("menu action %d command %q not registered in panelCommands", id, action.command)
		}
	}
}
