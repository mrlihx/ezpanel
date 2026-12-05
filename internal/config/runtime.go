package config

import (
	"net"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"
	"unicode/utf8"

	"ezpanel/internal/localize"
)

type runtimeConfig struct {
	mu    sync.Mutex
	value atomic.Pointer[Config]
}

// Shared 让模块已有的 Config 副本共享明确的运行时快照，无全局配置变量。
func Shared(c Config) Config { c.runtime = &runtimeConfig{}; c.runtime.value.Store(&c); return c }
func (c Config) Current() Config {
	if c.runtime != nil {
		return *c.runtime.value.Load()
	}
	return c
}
func (c Config) Apply(change func(*Config) error) (Config, error) {
	if c.runtime == nil {
		return c, localize.Error("error.run_time_configuration_not_initialized")
	}
	c.runtime.mu.Lock()
	defer c.runtime.mu.Unlock()
	next := c.Current()
	next.ShareRoots = slices.Clone(next.ShareRoots)
	if next.TrustedProxies != nil {
		next.TrustedProxies = append([]string(nil), next.TrustedProxies...)
	}
	if next.SoftwareSources != nil {
		cloned := make(map[string]string, len(next.SoftwareSources))
		for k, v := range next.SoftwareSources {
			cloned[k] = v
		}
		next.SoftwareSources = cloned
	}
	if next.SoftwareMirrors != nil {
		cloned := make(map[string]string, len(next.SoftwareMirrors))
		for k, v := range next.SoftwareMirrors {
			cloned[k] = v
		}
		next.SoftwareMirrors = cloned
	}
	if e := change(&next); e != nil {
		return next, e
	}
	if e := Save(next); e != nil {
		return next, e
	}
	c.runtime.value.Store(&next)
	return next, nil
}

var (
	runtimePathPattern        = regexp.MustCompile(`^/[a-zA-Z0-9/._-]+$`)
	runtimeDomainLabelPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)
)

func validatePanel(c Config) error {
	switch c.GeoIPSource {
	case "", GeoIPSourceIP2Region, GeoIPSourceQQWry:
	default:
		return localize.Error("error.ip_attribution_base_source_invalid")
	}
	switch c.PHPMyAdminPHPVersion {
	case "", "7.4", "8.0", "8.1", "8.2", "8.3", "8.4", "8.5":
	default:
		return localize.Error("error.phpmyadmin_please_select_compatible_versions_of_php")
	}
	if c.TerminalFontSize < 12 || c.TerminalFontSize > 20 {
		return localize.Error("error.the_terminal_number_must_be_12_to")
	}
	if !utf8.ValidString(c.Alias) || utf8.RuneCountInString(c.Alias) > 32 || strings.IndexFunc(c.Alias, unicode.IsControl) >= 0 {
		return localize.Error("error.panel_alias_up_to_32_words_not")
	}
	if c.IdleMinutes < 60 || c.IdleMinutes > 168*60 || c.IdleMinutes%60 != 0 {
		return localize.Error("error.free_time_overtime_must_be_1_to")
	}
	for _, path := range []string{c.SiteRoot, c.BackupRoot} {
		if !filepath.IsAbs(path) || filepath.Clean(path) != path || path == "/" || !runtimePathPattern.MatchString(path) {
			return localize.Error("error.the_default_directory_must_be_the_norm")
		}
	}
	if c.BoundDomain != "" {
		if len(c.BoundDomain) > 253 || net.ParseIP(c.BoundDomain) != nil {
			return localize.Error("error.bind_domain_name_to_be_valid_ascii")
		}
		for _, part := range strings.Split(c.BoundDomain, ".") {
			if !runtimeDomainLabelPattern.MatchString(part) {
				return localize.Error("error.the_binding_domain_name_format_is_invalid")
			}
		}
	}
	if c.GitHubProxy != "" {
		u, e := url.Parse(c.GitHubProxy)
		if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
			return localize.Error("error.the_github_acceleration_address_is_a_https")
		}
	}

	return nil
}
