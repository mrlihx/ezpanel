package file

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"ezpanel/internal/executor"
	"ezpanel/internal/localize"
	"ezpanel/internal/pathsafe"
	"ezpanel/internal/response"
	"github.com/gin-gonic/gin"
)

var gitSSHURLPattern = regexp.MustCompile(`^[a-zA-Z0-9._-]+@[a-zA-Z0-9.-]+:.+$`)

func (m *Module) remote(c *gin.Context) {
	var in struct {
		Type   string `json:"type"`
		URL    string `json:"url"`
		Dir    string `json:"dir"`
		Name   string `json:"name"`
		Branch string `json:"branch"`
	}
	if !response.Bind(c, &in) {
		return
	}
	in.URL = strings.TrimSpace(in.URL)
	if (in.Type != "download" && in.Type != "git") || len(in.URL) > 8192 || len(in.Branch) > 255 || strings.ContainsAny(in.URL+in.Branch, "\x00\r\n") {
		response.FailEvent(c, response.Invalid, "api.invalid_download_or_clone_parameter")
		return
	}
	sourcePath, auditSource := "", in.URL
	if in.Type == "git" && gitSSHURLPattern.MatchString(in.URL) {
		_, sourcePath, _ = strings.Cut(in.URL, ":")
	} else {
		parsed, err := url.Parse(in.URL)
		if err != nil || parsed.Hostname() == "" || (parsed.Scheme != "http" && parsed.Scheme != "https" && (in.Type != "git" || parsed.Scheme != "ssh")) {
			response.FailEvent(c, response.Invalid, "api.please_enter_a_link_to_http_s")
			return
		}
		sourcePath = parsed.Path
		parsed.User, parsed.RawQuery, parsed.Fragment, parsed.ForceQuery = nil, "", "", false
		auditSource = parsed.String()
	}
	if in.Name == "" {
		in.Name = filepath.Base(strings.TrimRight(sourcePath, "/"))
		if in.Type == "git" {
			in.Name = strings.TrimSuffix(in.Name, ".git")
		}
		if in.Name == "." || in.Name == "" {
			in.Name = "download"
		}
	}
	if !nameValid(in.Name) {
		response.FailEvent(c, response.Invalid, "api.save_name_must_be_a_single_file")
		return
	}
	if !filepath.IsAbs(in.Dir) {
		response.FailEvent(c, response.Invalid, "api.save_directory_must_be_absolute_path")
		return
	}
	dest, err := m.policy.CheckLink(filepath.Join(in.Dir, in.Name), true)
	if err != nil {
		fail(c, err)
		return
	}
	if _, err = os.Lstat(dest); !os.IsNotExist(err) {
		fail(c, errConflict)
		return
	}
	git := ""
	if in.Type == "git" {
		git, err = executor.LookPath("git")
		if err != nil {
			response.FailEvent(c, response.System, "api.git_is_not_installed_please_install_git")
			return
		}
	}
	if in.Type == "git" {
		setAudit(c, "git", "audit.file.cloned_repo", auditSource, dest)
	} else {
		setAudit(c, "download", "audit.file.downloaded_remote", auditSource, dest)
	}
	m.submit(c, in.Type, []string{dest}, func(ctx context.Context, target string) error {
		if in.Type == "download" {
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, in.URL, nil)
			if err != nil {
				return err
			}
			transport := m.safeDownloadTransport()
			defer transport.CloseIdleConnections()
			client := &http.Client{
				Transport: transport,
				Timeout:   time.Hour,
				CheckRedirect: func(r *http.Request, via []*http.Request) error {
					if len(via) > 5 {
						return localize.Error("error.redirecting_more_than_five_times")
					}
					if r.URL.Scheme != "http" && r.URL.Scheme != "https" {
						return localize.Error("error.allow_downloads_only_via_http_https")
					}
					return nil
				},
			}
			res, err := client.Do(req)
			if err != nil {
				return err
			}
			defer res.Body.Close()
			if res.StatusCode != http.StatusOK {
				return localize.Error("error.download_back_to_http", fmt.Sprintf("%d", res.StatusCode))
			}
			return m.atomic(ctx, target, res.Body, false, 2<<30, 0755)
		}
		if err := m.validateGitTarget(ctx, in.URL); err != nil {
			return err
		}
		if _, err := m.policy.CheckLink(target, true); err != nil {
			return err
		}
		if err := os.Mkdir(target, 0755); err != nil {
			return err
		}
		cleanupDir := true
		defer func() {
			if cleanupDir {
				_ = os.RemoveAll(target)
			}
		}()
		if err := os.Chmod(target, 0755); err != nil {
			return err
		}
		args := []string{"-c", "umask 022; exec \"$@\"", "ezpanel-git", git, "-c", "protocol.file.allow=never", "-c", "protocol.ext.allow=never", "-c", "http.followRedirects=false", "clone"}
		if in.Branch != "" {
			args = append(args, "--branch", in.Branch)
		}
		args = append(args, "--", in.URL, target)
		env := append(executor.DefaultEnv(), "GIT_TERMINAL_PROMPT=0", "GIT_SSH_COMMAND=ssh -o BatchMode=yes")
		_, err := executor.RunFixed(ctx, time.Hour, filepath.Dir(target), env, "/bin/sh", args...)
		if err == nil {
			cleanupDir = false
		}
		return err
	})
}

func (m *Module) ssrfOptions() pathsafe.SSRFOptions {
	cfg := m.cfg.Current()
	var extraPorts []int
	if m.mcpPort != nil {
		if mcpPort := m.mcpPort(); mcpPort > 0 {
			extraPorts = append(extraPorts, mcpPort)
		}
	}
	return pathsafe.SSRFOptions{
		DialTimeout:       10 * time.Second,
		PanelPort:         cfg.Port,
		PanelOrigin:       cfg.PanelOrigin(""),
		PublicURL:         cfg.PublicURL,
		ExtraBlockedPorts: extraPorts,
	}
}

func (m *Module) validateGitTarget(ctx context.Context, raw string) error {
	var host, port string
	if strings.Contains(raw, "://") {
		u, err := url.Parse(raw)
		if err != nil || u.Hostname() == "" {
			return localize.Error("error.invalid_download_address")
		}
		host = u.Hostname()
		port = u.Port()
		if port == "" {
			switch strings.ToLower(u.Scheme) {
			case "http":
				port = "80"
			case "https":
				port = "443"
			case "ssh":
				port = "22"
			case "git":
				port = "9418"
			default:
				return localize.Error("error.invalid_download_address")
			}
		}
	} else if at := strings.IndexByte(raw, '@'); at >= 0 {
		rest := raw[at+1:]
		if colon := strings.IndexByte(rest, ':'); colon > 0 {
			host = strings.Trim(rest[:colon], "[]")
			port = "22"
		}
	}
	if host == "" || port == "" {
		return localize.Error("error.invalid_download_address")
	}
	_, err := pathsafe.ValidateSSRFAddress(ctx, net.JoinHostPort(host, port), m.ssrfOptions())
	return err
}

func (m *Module) safeDownloadTransport() *http.Transport {
	return &http.Transport{
		ResponseHeaderTimeout: 30 * time.Second,
		DialContext:           pathsafe.NewSSRFDialContext(m.ssrfOptions()),
	}
}
