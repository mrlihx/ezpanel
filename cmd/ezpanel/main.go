package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"ezpanel/internal/auth"
	"ezpanel/internal/catalog"
	"ezpanel/internal/config"
	"ezpanel/internal/geoip"
	"ezpanel/internal/localize"
	"ezpanel/internal/logview"
	"ezpanel/internal/module/alerts"
	backupmodule "ezpanel/internal/module/backup"
	certificatemodule "ezpanel/internal/module/certificate"
	cronmodule "ezpanel/internal/module/cron"
	"ezpanel/internal/module/database"
	deploymodule "ezpanel/internal/module/deploy"
	dockermodule "ezpanel/internal/module/docker"
	domainmodule "ezpanel/internal/module/domain"
	filemodule "ezpanel/internal/module/file"
	mcpmodule "ezpanel/internal/module/mcp"
	nodemodule "ezpanel/internal/module/node"
	"ezpanel/internal/module/oplog"
	"ezpanel/internal/module/phpmyadmin"
	securitymodule "ezpanel/internal/module/security"
	settingsmodule "ezpanel/internal/module/settings"
	"ezpanel/internal/module/sitemonitor"
	"ezpanel/internal/module/software"
	"ezpanel/internal/module/sysinfo"
	terminalmodule "ezpanel/internal/module/terminal"
	"ezpanel/internal/module/toolbox"
	wafmodule "ezpanel/internal/module/waf"
	"ezpanel/internal/module/website"
	"ezpanel/internal/pkgmgr"
	"ezpanel/internal/plugin"
	"ezpanel/internal/server"
	"ezpanel/internal/store"
	"ezpanel/internal/task"
	"ezpanel/internal/version"
	"flag"
	"fmt"
	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
	"log/slog"
	"math/big"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func main() {
	args := os.Args[1:]
	cliLocale = loadCLILanguage(args)
	var err error
	if len(args) == 0 {
		err = runMenu()
	} else {
		err = run(args)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, cliLocale.RenderError(err))
		os.Exit(1)
	}
}
func run(args []string) error {
	if len(args) == 1 && (args[0] == "help" || args[0] == "--help" || args[0] == "-h") {
		printHelp()
		return nil
	}
	command := "server"
	if len(args) > 0 && len(args[0]) > 0 && args[0][0] != '-' {
		command, args = args[0], args[1:]
	}
	showHelp := command == "help"
	if showHelp {
		if len(args) != 1 {
			return localize.Error("error.usage_ezpanel_help_command")
		}
		if args[0] != "--help" && args[0] != "-h" {
			command = args[0]
		}
	}
	index := slices.IndexFunc(panelCommands, func(item panelCommand) bool { return item.name == command })
	if index < 0 {
		return localize.Error("error.unknown_command_please_run_ezpanel_help", fmt.Sprintf("%q", command))
	}
	if showHelp {
		panelCommands[index].printHelp()
		return nil
	}
	flags := flag.NewFlagSet("ezpanel "+command, flag.ContinueOnError)
	flags.Usage = panelCommands[index].printHelp
	install := flags.String("install-dir", "/opt/ezpanel", cliText("cli.flag.install_dir"))
	dev := flags.Bool("dev", false, cliText("cli.flag.dev"))
	init := flags.Bool("init", false, cliText("cli.flag.init"))
	releaseTag := false
	purgePreview := false
	listenAddress := false
	options := adminOptions{}
	switch command {
	case "version":
		flags.BoolVar(&releaseTag, "tag", false, cliText("cli.flag.tag"))
	case "purge":
		flags.BoolVar(&purgePreview, "preview", false, cliText("cli.flag.preview"))
	case "reset-port":
		flags.IntVar(&options.port, "port", 0, cliText("cli.flag.port"))
	case "external-access":
		flags.StringVar(&options.accessMode, "mode", "", cliText("cli.flag.access_mode"))
	case "reset-entry":
		flags.StringVar(&options.entry, "entry", "", cliText("cli.flag.entry"))
	case "reset-username":
		flags.StringVar(&options.username, "username", "", cliText("cli.flag.username"))
	case "info":
		flags.BoolVar(&listenAddress, "listen-address", false, cliText("cli.flag.listen_address"))
	case "unlock-login":
		flags.StringVar(&options.ip, "ip", "", cliText("cli.flag.source_ip"))
	case "logs":
		flags.BoolVar(&options.follow, "follow", false, cliText("cli.flag.follow"))
	}
	if e := flags.Parse(args); e != nil {
		if errors.Is(e, flag.ErrHelp) {
			return nil
		}
		return e
	}
	if flags.NArg() != 0 {
		return localize.Error("error.there_are_unrecognized_parameters_run_ezpanel_help")
	}
	if command == "version" {
		if releaseTag {
			fmt.Println(version.ReleaseTag)
		} else {
			fmt.Println(version.Version)
		}
		return nil
	}
	if !*dev && (runtime.GOOS != "linux" || os.Geteuid() != 0) {
		return localize.Error("error.the_official_mode_supports_linux_only_root")
	}
	syscall.Umask(0077)
	if *init {
		if command != "server" {
			return localize.Error("error.only_server_supports_initialization")
		}
		return initialize(*install, *dev)
	}
	switch command {
	case "start", "stop", "restart", "status", "logs":
		return panelServiceCommand(command, options.follow)
	}
	if command == "hardening-recover" {
		return recoverHardening(*install)
	}
	if command == "purge" {
		return runPanelPurge(*install, purgePreview, bufio.NewReader(os.Stdin))
	}
	if command == "upgrade" || command == "uninstall" {
		return runPanelInstaller(*install, command)
	}
	cfg, e := config.Load(*install)
	if e != nil {
		return localize.Error("error.not_initialized_or_configured_invalid_please_interoperable")
	}
	cfg.Dev = *dev
	if command == "ready" {
		return readyCheck(cfg)
	}
	if command == "upgrade-check" {
		return upgradeCheck(cfg)
	}
	addr := net.JoinHostPort(cfg.ListenAddr, strconv.Itoa(cfg.Port))
	switch command {
	case "info":
		if listenAddress {
			fmt.Println(addr)
			return nil
		}
		return printPanelInfo(cfg)
	case "reset-port", "reset-entry", "external-access", "clear-domain", "disable-ssl":
		return resetPanelAccess(command, cfg, options)
	case "reset-username", "reset-password", "unlock-login":
		return resetPanelAccount(command, cfg, options)
	case "clear-ua", "disable-totp":
		return resetPanelSecurity(command, cfg)
	}
	db, e := store.Open(filepath.Join(cfg.DataDir(), "panel.db"))
	if e != nil {
		return e
	}
	store.SetOpLogPath(db, filepath.Join(cfg.Layout().LogDir(), "panel", "op_logs.jsonl"))
	sqlDB, _ := db.DB()
	defer sqlDB.Close()
	defer store.CloseOpLogs(db)
	var count int64
	if db.Model(&store.User{}).Count(&count).Error != nil || count == 0 {
		return localize.Error("error.administrator_is_not_initialised_no_startup")
	}
	runtimeLog, e := logview.StartRuntime(cfg.DataDir())
	if e != nil {
		return e
	}
	defer runtimeLog.Close()
	cfg = config.Shared(cfg)
	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(50)
	}
	if os.Getenv("GOMEMLIMIT") == "" {
		debug.SetMemoryLimit(32 << 20)
	}
	a, e := auth.New(db, cfg)
	if e != nil {
		return e
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	defer geoip.Open(ctx, filepath.Join(cfg.DataDir(), "geoip"), func() bool {
		return cfg.Current().GeoIPSource == config.GeoIPSourceQQWry
	})()
	tasks, e := task.New(ctx, db, cfg)
	if e != nil {
		return e
	}
	defer tasks.Close()
	gin.SetMode(gin.ReleaseMode)
	nodes, e := nodemodule.New(db, cfg, a)
	if e != nil {
		return e
	}
	defer nodes.Close()
	router, e := server.New(server.Options{Auth: a, Tasks: tasks, NodeProxy: nodes.Middleware(), Dev: *dev})
	if e != nil {
		return e
	}
	nodes.SetTasks(tasks)
	nodes.SetLocalHandler(router)
	metrics := sysinfo.New(ctx, a)
	metrics.SetMonitorStorage(filepath.Join(cfg.DataDir(), "system-monitor"))
	geoip.SetServerPublicIP(metrics.PublicIP)
	defer metrics.Close()
	nodes.SetLocalSummary(func(context.Context) nodemodule.SummarySnapshot {
		overview := metrics.Snapshot()
		point := metrics.SnapshotPoint()
		snap := nodemodule.SummarySnapshot{
			PanelVersion: version.Version,
			CurrentTag:   version.ReleaseTag,
			Capabilities: []string{"node-proxy-v1"},
			Hostname:     overview.Hostname,
			OS:           overview.PlatformName,
			Arch:         overview.Arch,
		}
		if snap.OS == "" {
			if overview.Platform != "" {
				snap.OS = strings.TrimSpace(overview.Platform + " " + overview.PlatformVersion)
			} else {
				snap.OS = overview.OS
			}
		}
		if overview.Uptime != nil {
			snap.Uptime = *overview.Uptime
		}
		if overview.CPU.Usage != nil {
			snap.CPUPercent = *overview.CPU.Usage
		}
		if overview.CPU.Cores != nil {
			snap.CPUCores = *overview.CPU.Cores
		}
		if overview.Mem != nil {
			snap.MemUsed = overview.Mem.Used
			snap.MemTotal = overview.Mem.Total
			snap.MemPercent = overview.Mem.UsedPercent
		}
		for _, d := range overview.Disks {
			if d.Mount == "/" {
				snap.DiskUsed = d.Used
				snap.DiskTotal = d.Total
				snap.DiskPercent = d.UsedPercent
				break
			}
		}
		if overview.Load != nil {
			snap.Load1 = overview.Load.L1
			snap.Load5 = overview.Load.L5
			snap.Load15 = overview.Load.L15
		}
		if point.NetUp != nil {
			snap.NetUpBps = *point.NetUp
		}
		if point.NetDown != nil {
			snap.NetDownBps = *point.NetDown
		}
		if point.NetSent != nil {
			snap.NetSent = *point.NetSent
		}
		if point.NetRecv != nil {
			snap.NetRecv = *point.NetRecv
		}
		return snap
	})
	router.RegisterModule(metrics)
	router.RegisterModule(nodes)
	files, e := filemodule.New(db, cfg, tasks, a)
	if e != nil {
		return e
	}
	router.RegisterModule(files)
	terminals := terminalmodule.New(ctx, db, a, cfg.AESKey)
	defer terminals.Close()
	router.RegisterModule(terminals)
	packages := pkgmgr.New()
	packages.Configure(cfg)
	catalogSource, e := catalog.ParseSource(cfg.CatalogURL, cfg.CatalogPublicKey)
	if e != nil {
		return e
	}
	appCatalog := catalog.Open(catalogSource, filepath.Join(cfg.DataDir(), "catalog", "catalog.json"), filepath.Join(cfg.DataDir(), "panel-release-source"))
	appCatalog.SetPreferGitee(geoip.IsServerMainland)
	packages.SetCatalog(appCatalog)
	go appCatalog.Run(ctx)
	packages.EnsureDefaultDockerMirrors(ctx)
	packages.EnsureManagedHosts()
	go func() { _, _ = packages.PHPCLIStatus(ctx) }()
	go packages.Cleanup(ctx)
	security := securitymodule.New(cfg, a)
	if err := security.ReconcilePanelPort(ctx); err != nil {
		slog.Warn("runtime.failed_to_sync_panel_firewall_port", "error", err)
	}
	if e = security.ConfigureHardening(ctx); e != nil {
		return e
	}
	websites, e := website.New(db, cfg, tasks, packages, a, security)
	if e != nil {
		return e
	}
	router.RegisterModule(websites)
	domains, e := domainmodule.New(db, cfg, a)
	if e != nil {
		return e
	}
	router.RegisterModule(domains)
	certificates := certificatemodule.New(db, cfg, tasks, a, websites.PrepareACME)
	router.RegisterModule(certificates)
	applications := software.New(db, cfg, tasks, packages, a, websites.CheckEnvironment)
	packages.SetDatabasePortSync(security.SyncDatabasePort)
	packages.SetDatabaseReplicationPeerRemoval(security.RemoveRedisReplicationPeers)
	security.SetFail2banSSHPortSync(packages.SyncFail2banSSHPort)
	router.RegisterModule(applications)
	go applications.RunClamSchedule(ctx)
	go applications.RunRsyncSchedule(ctx)
	databases := database.New(db, cfg, tasks, packages, a)
	databases.SetPublicIP(metrics.PublicIP)
	databases.SetRedisReplicationAllowlist(security.RedisReplicationAllowlist)
	go databases.WatchMySQLReplicaRestarts(ctx)
	metrics.SetSummarySources(db, databases.CountDatabases)
	router.RegisterModule(databases)
	router.RegisterModule(phpmyadmin.New(db, cfg, packages, a))
	docker := dockermodule.New(db, cfg, tasks, packages, a)
	docker.SetCatalog(appCatalog)
	docker.SetAppDatabaseCreator(databases.CreateMySQLAppDatabase)
	docker.SetPublicIP(metrics.PublicIP)
	router.RegisterModule(docker)
	backups := backupmodule.New(db, cfg, tasks, a, nil)
	router.RegisterModule(backups)
	plugins, e := plugin.New(db, cfg, tasks, a, metrics)
	if e != nil {
		return e
	}
	backups.SetPluginStorage(plugins)
	a.SetSSOPlugin(plugins.SSOProvider)
	a.SetPublicIP(metrics.PublicIP)
	certificates.SetDNSProviders(domains.CompositeDNSProviders(plugins))
	domains.SetPluginDNS(plugins)
	docker.SetDeploymentHooks(plugins.ComposeDeploymentHook)
	tasks.SetCompletionHook(plugins.PublishTaskEvent)
	backups.SetSiteBackupFinished(func(siteID, backupID, taskID string, err error) {
		status := "success"
		if err != nil {
			status = "failed"
		}
		plugins.PublishEvent(plugin.Event{Name: "site.backup.finished", SiteID: siteID, ResourceID: backupID, TaskID: taskID, Status: status})
	})
	crons, e := cronmodule.New(db, cfg, tasks, databases, a, backups)
	if e != nil {
		plugins.Close()
		return e
	}
	defer crons.Close()
	defer plugins.Close()
	router.RegisterModule(crons)
	router.RegisterModule(oplog.New(db, a, cfg, packages, runtimeLog))
	toolboxMod := toolbox.New(db, tasks, a, cfg.InstallDir)
	router.RegisterModule(toolboxMod)
	router.RegisterModule(security)
	wafMod, e := wafmodule.New(db, cfg, packages, security)
	if e != nil {
		return e
	}
	defer wafMod.Close()
	if _, err := os.Stat(filepath.Join(cfg.Layout().WAFDir(), "core.lua")); err == nil {
		if err := wafMod.SyncEngine(ctx, false); err != nil {
			slog.Warn("runtime.waf_sync_failed", "error", err)
		}
	}
	if err := files.SetWebDAVRuntime(ctx, packages, security.SyncWebDAVPort, websites.OpenRestyWorker, websites.CheckWebDAVPort); err != nil {
		slog.Warn("runtime.webdav_start_failed", "error", err)
	}
	router.RegisterModule(wafMod)
	backups.SetMigrationHooks(websites.ValidateMigratedSite, wafMod.SyncEngine)
	siteMonitorMod, e := sitemonitor.New(db, cfg, wafMod.SyncEngine)
	if e != nil {
		return e
	}
	defer siteMonitorMod.Close()
	siteMonitorMod.SetAuth(a)
	go siteMonitorMod.Run(ctx)
	router.RegisterModule(siteMonitorMod)
	mcpMod := mcpmodule.New(db, cfg)
	mcpMod.SetWAFReader(wafMod)
	mcpMod.SetFirewallPortSync(security.SyncMCPPort)
	files.SetMCPPort(mcpMod.ManagementPort)
	managementPorts := func() []int {
		ports := plugins.ManagementPorts()
		if port := mcpMod.ManagementPort(); port != 0 {
			ports = append(ports, port)
		}
		return ports
	}
	backups.SetManagementPorts(managementPorts)
	websites.SetBlockedPorts(managementPorts)
	crons.SetBlockedPorts(func() []int { return append(managementPorts(), cfg.Current().Port) })
	alertModule := alerts.New(db, cfg, packages, managementPorts)
	defer alertModule.StopUptime()
	alertModule.SetPublicIP(metrics.PublicIP)
	metrics.SetMonitorReporter(func() string { return pkgmgr.HostTimezone("") }, alertModule.SendSelectedSystemNotice)
	alertModule.SetNotificationProviders(plugins)
	alertModule.SetPluginChecks(plugins)
	certificates.SetAlertCleanup(alertModule.RemoveCertificateAlerts)
	certificates.SetRenewalFinished(func(certID, siteID, taskID, status string) {
		plugins.PublishEvent(plugin.Event{Name: "certificate.renewal.finished", SiteID: siteID, ResourceID: certID, TaskID: taskID, Status: status})
		if status != "failed" {
			return
		}
		go func() {
			notifyCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
			defer cancel()
			domainLabel := certID
			var cert store.Certificate
			if err := db.WithContext(notifyCtx).Select("domains").First(&cert, "id = ?", certID).Error; err == nil && cert.Domains != "" {
				var domains []string
				if json.Unmarshal([]byte(cert.Domains), &domains) == nil && len(domains) > 0 {
					domainLabel = strings.Join(domains, ", ")
				}
			}
			title := localize.Encode(localize.New("certificate.alert.renew_failed_title", domainLabel))
			body := localize.Encode(localize.New("certificate.alert.renew_failed_body", domainLabel, taskID))
			_ = alertModule.SendSystemNotice(notifyCtx, "cert-renew-failed:"+certID, nil, title, body)
		}()
	})
	wafMod.SetAlertSender(alertModule)
	a.SetAlertSender(alertModule)
	security.SetAlertSender(alertModule)
	go security.RunSSHLoginAlertMonitor(ctx)
	nodes.SetAlertSender(alertModule)
	go nodes.RunAlertMonitor(ctx)
	domains.SetAlertSender(alertModule.SendSystemNotice)
	go domains.RunExpiryAlertLoop(ctx)
	go certificates.RunDNSCleanup(ctx)
	crons.SetAlertSender(cronAlertAdapter{alerts: alertModule})
	nodes.SetFiles(files)
	files.RegisterPublicRoutes(router.Engine)
	toolboxMod.SetWAFCleanup(wafMod.CleanupHistory)
	toolboxMod.SetMonitorCompact(siteMonitorMod.CompactLogs)
	toolboxMod.SetDockerUsage(docker.CleanupUsage)
	router.RegisterModule(mcpMod)
	router.RegisterModule(alertModule)
	deployMod, e := deploymodule.New(db, cfg, tasks, a)
	if e != nil {
		return e
	}
	deployMod.SetAlertSender(alertModule.SendSystemNotice)
	deployMod.SetComposeTargets(func(ctx context.Context) ([]deploymodule.ComposeTarget, error) {
		rows, err := docker.ComposeDeployTargets(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]deploymodule.ComposeTarget, 0, len(rows))
		for _, r := range rows {
			out = append(out, deploymodule.ComposeTarget{ID: r.Name, Name: r.Name, Path: r.WorkDir})
		}
		return out, nil
	})
	router.RegisterModule(deployMod)
	router.RegisterModule(plugins)
	plugins.WebhookRoutes(router.Engine)
	plugins.FrameRoutes(router.Engine)
	if e = plugins.Start(plugin.Services{
		Alerts: alertModule, Backups: backups, Cron: crons, Docker: docker, Database: databases,
		Websites: websites, Packages: packages, Security: security, WAF: wafMod, Certificates: certificates, Files: files,
	}); e != nil {
		return e
	}
	entrance := server.NewListener(router)
	applyListeners := func(next config.Config) error {
		if err := entrance.Apply(next); err != nil {
			return err
		}
		if err := mcpMod.SyncPanelListener(ctx, next); err != nil {
			slog.Warn("runtime.mcp_listening_not_started", "error", err)
		}
		return nil
	}
	settings, e := settingsmodule.New(db, cfg, a, applyListeners, security.RefreshPanelPort)
	if e != nil {
		return e
	}
	router.RegisterModule(settings)
	certificates.SetRenewalDeployer(func(ctx context.Context, id string) error {
		return errors.Join(websites.ApplyRenewedCertificate(ctx, id), settings.ApplyRenewedCertificate(ctx, id), files.ApplyRenewedWebDAVCertificate(ctx, id))
	})
	crons.SetCertificateRenewer(certificates.RenewDue)
	crons.SetProjectRestarter(websites.RestartProject)
	if e = applyListeners(cfg); e != nil {
		return e
	}
	go packages.StartDailyUpdateCheck(ctx)
	if err := websites.UpgradeManagedSiteConfigs(ctx); err != nil {
		slog.Warn("runtime.upgrading_of_website_configuration_failed", "error", err)
	}
	go websites.StartProjectsOnBoot(ctx)
	go websites.RunSiteLogRotation(ctx)
	go backups.RunTransferRecovery(ctx)
	go files.RunTransferCleanup(ctx)
	go packages.RunDatabaseLogRotation(ctx)
	go alertModule.Run(ctx)
	go wafMod.Run(ctx)
	go toolboxMod.RunCleanupScheduler(ctx)
	go metrics.RunMonitorReports(ctx)
	signals, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	slog.Info("runtime.panel_started", "listen", addr, "dev", *dev)
	var serveErr error
	select {
	case serveErr = <-entrance.Errors:
	case <-signals.Done():
	}
	cancel()
	shutdown, finish := context.WithTimeout(context.Background(), 10*time.Second)
	defer finish()
	_ = entrance.Close(shutdown)
	if err := mcpMod.Close(shutdown); err != nil {
		slog.Warn("runtime.failed_to_close_mcp_listening_or_cleaning", "error", err)
	}
	return serveErr
}
func randomUsername() (string, error) {
	const alphabet = "abcdefghijklmnopqrstuvwxyz0123456789"
	var buf [6]byte
	for i := range buf {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		if err != nil {
			return "", err
		}
		buf[i] = alphabet[n.Int64()]
	}
	return "ez" + string(buf[:]), nil
}

func initialize(install string, dev bool) error {
	if !terminal() {
		return localize.Error("error.initialization_requires_interactive_terminals")
	}
	if _, e := os.Stat(filepath.Join(install, "data", "config.yaml")); !os.IsNotExist(e) {
		return localize.Error("error.configure_exists_denied_overwrite")
	}
	if _, e := os.Stat(filepath.Join(install, "data", "panel.db")); !os.IsNotExist(e) {
		return localize.Error("error.database_exists_denied_overwrite")
	}
	var cfg config.Config
	var listener net.Listener
	var e error
	for range 20 {
		cfg, e = config.New(install)
		if e != nil {
			return e
		}
		if dev {
			cfg.ListenAddr = "127.0.0.1"
		}
		listener, e = net.Listen("tcp", net.JoinHostPort(cfg.ListenAddr, strconv.Itoa(cfg.Port)))
		if e == nil {
			break
		}
	}
	if listener == nil {
		return localize.Error("error.could_not_bind_initialize_port")
	}
	defer listener.Close()
	if !dev {
		packages := pkgmgr.New()
		packages.Configure(cfg)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		err := packages.EnsureDockerCompose(ctx, func(line string) { fmt.Println(line) })
		cancel()
		if err != nil {
			return localize.Wrap("error.failed_to_prepare_docker_compose", 0, err)
		}
	}
	username, e := randomUsername()
	if e != nil {
		return e
	}
	password := ""
	alphabet := "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	for {
		password = ""
		for range 16 {
			n, e := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
			if e != nil {
				return e
			}
			password += string(alphabet[n.Int64()])
		}
		if auth.ValidatePassword(password) == nil {
			break
		}
	}
	h, e := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if e != nil {
		return e
	}
	if e = config.Save(cfg); e != nil {
		return e
	}
	db, e := store.Open(filepath.Join(cfg.DataDir(), "panel.db"))
	if e != nil {
		return e
	}
	store.SetOpLogPath(db, filepath.Join(cfg.Layout().LogDir(), "panel", "op_logs.jsonl"))
	sqlDB, _ := db.DB()
	defer sqlDB.Close()
	if e = db.Create(&store.User{Username: username, PasswordHash: string(h), AuthVersion: 1, Role: "admin", Permissions: "*", IsSystem: true}).Error; e != nil {
		return e
	}
	if !dev {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if err := securitymodule.New(cfg, nil).EnableInitialFirewall(ctx); err != nil {
			closeErr := sqlDB.Close()
			return errors.Join(localize.Wrap("error.failed_to_enable_the_default_system_firewall", 0, err), closeErr,
				os.Remove(filepath.Join(cfg.DataDir(), "config.yaml")),
				os.Remove(filepath.Join(cfg.DataDir(), "panel.db")))
		}
	}
	fmt.Println(cliText("cli.init.complete"))
	printPanelAddress(cfg)
	fmt.Print(cliAccessText("cli.init.credentials", username, password))
	return nil
}

type cronAlertAdapter struct {
	alerts *alerts.Module
}

func (c cronAlertAdapter) SendAlert(ctx context.Context, channelIDs []string, title, message string) error {
	if c.alerts == nil {
		return nil
	}
	return c.alerts.SendSystemNotice(ctx, "cron-failure", channelIDs, title, message)
}
