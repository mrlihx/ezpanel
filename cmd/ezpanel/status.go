package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"ezpanel/internal/auth"
	"ezpanel/internal/config"
	"ezpanel/internal/localize"
)

func openPanelDatabase(cfg config.Config, mode string) (*sql.DB, error) {
	uri := url.URL{Scheme: "file", Path: filepath.Join(cfg.DataDir(), "panel.db")}
	query := url.Values{"mode": []string{mode}, "_pragma": []string{"busy_timeout(5000)"}}
	uri.RawQuery = query.Encode()
	return sql.Open("sqlite", uri.String())
}

func upgradeCheck(cfg config.Config) error {
	db, e := openPanelDatabase(cfg, "ro")
	if e != nil {
		return localize.Error("error.could_not_read_panel_task_state")
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	rows, e := db.QueryContext(ctx, "SELECT id,module,action FROM tasks WHERE status = ? ORDER BY started_at", "running")
	if e != nil {
		return localize.Error("error.could_not_read_sheet_deny_upgrade_in")
	}
	defer rows.Close()
	active := false
	for rows.Next() {
		var id, module, action string
		if e = rows.Scan(&id, &module, &action); e != nil {
			return e
		}
		fmt.Print(cliText("cli.status.active_task", id, module, action))
		active = true
	}
	if e = rows.Err(); e != nil {
		return e
	}
	if active {
		return localize.Error("error.please_wait_until_after_the_above_tasks")
	}
	fmt.Println(cliText("cli.status.no_active_tasks"))
	return nil
}

// readyCheck 验证真实入口和匿名会话拒绝，不创建登录会话、不执行数据库迁移。
func readyCheck(cfg config.Config) error {
	db, e := openPanelDatabase(cfg, "ro")
	if e != nil {
		return localize.Wrap("error.ready_check_cannot_open_panel_database", 0, e)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	policy, e := auth.ReadSecurityPolicy(ctx, db)
	if e != nil {
		return localize.Wrap("error.ready_check_cannot_read_security_access_strategy", 0, e)
	}
	userAgent := policy.ProbeUserAgent()
	host := cfg.LocalListenHost()
	scheme := "http"
	transport := &http.Transport{Proxy: nil}
	if cfg.TLSCert != "" {
		scheme = "https"
		b, e := os.ReadFile(cfg.TLSCert)
		if e != nil {
			return localize.Error("error.ready_check_not_to_read_configuration_certificate")
		}
		roots, e := x509.SystemCertPool()
		if e != nil {
			roots = x509.NewCertPool()
		}
		if !roots.AppendCertsFromPEM(b) {
			return localize.Error("error.invalid_certificate_for_the_readiness_check")
		}
		serverName := host
		if public, e := url.Parse(cfg.PublicURL); e == nil && public.Host != "" {
			serverName = public.Hostname()
		}
		transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots, ServerName: serverName}
	}
	defer transport.CloseIdleConnections()
	origin := scheme + "://" + net.JoinHostPort(host, strconv.Itoa(cfg.Port))
	client := &http.Client{Transport: transport, Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	entry, e := http.NewRequest(http.MethodGet, origin+"/"+cfg.Entry, nil)
	if e != nil {
		return e
	}
	entry.Header.Set("User-Agent", userAgent)
	res, e := client.Do(entry)
	if e != nil {
		return localize.Error("error.panel_entrance_not_ready")
	}
	cookies := res.Cookies()
	io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
	res.Body.Close()
	if res.StatusCode != http.StatusFound {
		return localize.Error("error.the_panel_entrance_response_did_not_meet")
	}
	req, e := http.NewRequest(http.MethodGet, origin+"/api/auth/me", nil)
	if e != nil {
		return e
	}
	req.Header.Set("User-Agent", userAgent)
	for _, cookie := range cookies {
		req.AddCookie(cookie)
	}
	res, e = client.Do(req)
	if e != nil {
		return localize.Error("error.panel_session_interface_not_ready")
	}
	defer res.Body.Close()
	var envelope struct {
		Code int `json:"code"`
	}
	if res.StatusCode != http.StatusUnauthorized || json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&envelope) != nil || envelope.Code != 1002 {
		return localize.Error("error.anonymity_session_check_denied_without_authentic_authentication")
	}
	fmt.Println(cliText("cli.status.ready"))
	return nil
}
