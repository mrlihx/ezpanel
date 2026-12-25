package website

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"ezpanel/internal/auth"
	"ezpanel/internal/localize"
	"ezpanel/internal/pathsafe"
	"ezpanel/internal/pkgmgr"
	"ezpanel/internal/store"

	"github.com/gin-gonic/gin"
)

type input struct {
	RuntimeEnvironment    string `json:"runtimeEnvironment"`
	RuntimeVersion        string `json:"runtimeVersion"`
	RuntimeLaunch         string `json:"runtimeLaunch"`
	RuntimeEntry          string `json:"runtimeEntry"`
	RuntimeCommand        string `json:"runtimeCommand"`
	RuntimePort           int    `json:"runtimePort"`
	RuntimeHostPort       *int   `json:"runtimeHostPort"`
	RuntimeExposePort     *bool  `json:"runtimeExposePort"`
	ApplyRuntimePort      bool   `json:"applyRuntimePort"`
	RuntimeWorkers        int    `json:"runtimeWorkers"`
	RuntimeThreads        int    `json:"runtimeThreads"`
	RuntimeTimeout        int    `json:"runtimeTimeout"`
	RuntimeFile           string `json:"runtimeFile"`
	RuntimeAutoStart      bool   `json:"runtimeAutoStart"`
	RuntimePackageManager string `json:"runtimePackageManager"`
	RuntimeScript         string `json:"runtimeScript"`
	RuntimeEnv            string `json:"runtimeEnv"`

	ProjectType string             `json:"projectType"`
	PHPVersion  string             `json:"phpVersion"`
	Name        string             `json:"name"`
	Domains     []string           `json:"domains"`
	Type        string             `json:"type"`
	Root        string             `json:"root"`
	ProxyRoutes []store.ProxyRoute `json:"proxyRoutes"`
	Remark      string             `json:"remark"`
}

var hostname = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)
var rootChars = regexp.MustCompile(`^/[a-zA-Z0-9/._-]*$`)
var executableChars = regexp.MustCompile(`^[a-zA-Z0-9/._-]+$`)
var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
var bindingPort = regexp.MustCompile(`^[0-9]{1,5}$`)

func domain(value string) (string, error) {
	value = strings.ToLower(strings.TrimSuffix(value, "."))
	host := strings.TrimPrefix(value, "*.")
	if host == "" || len(host) > 253 || net.ParseIP(host) != nil {
		return "", localize.Error("error.domain_name_must_be_a_valid_ascii")
	}
	for _, label := range strings.Split(host, ".") {
		if !hostname.MatchString(label) {
			return "", localize.Error("error.invalid_domain_name_format")
		}
	}
	return value, nil
}
func binding(value string) (string, error) {
	value = strings.TrimSpace(value)
	host, rawPort, explicit := value, "", false
	if strings.HasPrefix(value, "[") {
		end := strings.Index(value, "]")
		if end < 0 {
			return "", localize.Error("error.ipv6_addresses_must_be_in_ipv6_port")
		}
		host = value[1:end]
		if tail := value[end+1:]; tail != "" {
			if !strings.HasPrefix(tail, ":") {
				return "", localize.Error("error.invalid_ip_binding_format")
			}
			rawPort, explicit = tail[1:], true
		}
	} else if addr, e := netip.ParseAddr(value); e == nil && addr.Is6() {
		host = addr.String()
	} else {
		host, rawPort, explicit = strings.Cut(value, ":")
	}
	port := 80
	if explicit {
		var e error
		port, e = strconv.Atoi(rawPort)
		if !bindingPort.MatchString(rawPort) || e != nil || port < 1 || port > 65535 {
			return "", localize.Error("error.the_binding_of_ports_requires_1_to")
		}
	}
	if addr, e := netip.ParseAddr(host); e == nil {
		if addr.Zone() != "" {
			return "", localize.Error("error.site_ipv6_does_not_support_the_webcast")
		}
		host = addr.Unmap().String()
		if addr.Unmap().Is6() {
			host = "[" + host + "]"
		}
	} else {
		var e error
		host, e = domain(host)
		if e != nil {
			return "", e
		}
	}
	if port == 80 {
		return host, nil
	}
	return host + ":" + strconv.Itoa(port), nil
}

// 内部只接收已规范化绑定，IPv6保留方括号供Nginx匹配Host。
func splitBinding(value string) (string, int) {
	host, raw, explicit := value, "", false
	if strings.HasPrefix(value, "[") {
		end := strings.Index(value, "]")
		host = value[:end+1]
		if len(value) > end+1 {
			raw, explicit = value[end+2:], true
		}
	} else {
		host, raw, explicit = strings.Cut(value, ":")
	}
	port := 80
	if explicit {
		port, _ = strconv.Atoi(raw)
	}
	return host, port
}
func (m *Module) validate(in input, old store.Website) (store.Website, error) {
	creating := old.Name == ""
	if in.ProjectType == "" {
		if old.Type == in.Type {
			in.ProjectType = old.ProjectType
		}
		if in.ProjectType == "" {
			in.ProjectType = "php"
			if in.Type == "proxy" {
				in.ProjectType = "proxy"
			}
		}
	}
	if (in.ProjectType != "php" && in.ProjectType != "proxy" && !pkgmgr.IsProjectRuntime(in.ProjectType)) || (in.ProjectType == "php" && in.Type != "static") || (in.ProjectType != "php" && in.Type != "proxy") {
		return old, localize.Error("error.project_classification_does_not_match_site_type")
	}
	if old.ProjectType != "" && old.ProjectType != in.ProjectType {
		return old, localize.Error("error.the_existing_site_classification_of_items_cannot")
	}
	old.ProjectType = in.ProjectType
	if in.RuntimeEnvironment == "" {
		in.RuntimeEnvironment = in.RuntimeVersion
	}
	managed := pkgmgr.IsProjectRuntime(in.ProjectType) && (in.ProjectType != "go" || in.RuntimeEnvironment != "" || old.RuntimeEnvironment != "")
	previousEntry := old.RuntimeEntry
	previousFile := old.RuntimeFile
	if managed {
		if in.RuntimeEnvironment == "" {
			return old, localize.Error("error.select_a_runtime")
		}
		if err := in.validateRuntime(old); err != nil {
			return old, err
		}
		if in.RuntimeExposePort != nil {
			old.RuntimeExposePort = *in.RuntimeExposePort
		}
		if in.RuntimeHostPort != nil {
			old.RuntimeHostPort = *in.RuntimeHostPort
		}
		if old.RuntimeHostPort < 0 || old.RuntimeHostPort > 65535 {
			return old, localize.Error("error.project_host_port_range")
		}
		if old.RuntimeExposePort && in.RuntimePort == 0 {
			return old, localize.Error("error.project_port_needs_to_be_1_to")
		}
		old.RuntimeFile, old.RuntimeAutoStart = in.RuntimeFile, in.RuntimeAutoStart
		old.RuntimePackageManager, old.RuntimeScript = in.RuntimePackageManager, in.RuntimeScript
		in.RuntimeEnv = strings.TrimSpace(strings.ReplaceAll(in.RuntimeEnv, "\r\n", "\n"))
		if len(in.RuntimeEnv) > 32768 || strings.ContainsAny(in.RuntimeEnv, "\r\x00") {
			return old, localize.Error("error.the_content_of_the_environment_variable_is")
		}
		if in.RuntimeEnv != "" {
			for line := range strings.SplitSeq(in.RuntimeEnv, "\n") {
				name, _, ok := strings.Cut(line, "=")
				if line != "" && (!ok || !envName.MatchString(name)) {
					return old, localize.Error("error.environmental_variable_fills_in_name_value")
				}
				if name == "PORT" && in.RuntimePort > 0 {
					return old, localize.Error("error.port_from_the_project_port_setting_remove")
				}
				if name == "PROJECT_FILE" && in.RuntimeFile != "" {
					return old, localize.Error("error.project_file_by_project_execution_file_settings")
				}
				if in.RuntimeLaunch == "tomcat" && (name == "CATALINA_HOME" || name == "CATALINA_BASE" || name == "EZPANEL_TOMCAT_WAR" || name == "EZPANEL_TOMCAT_PROBE") {
					return old, localize.Error("error.configuration_set_by_tomcat_deployment", fmt.Sprintf("%s", name))
				}
			}
		}
		old.RuntimeEnvironment, old.RuntimeCommand, old.RuntimePort = in.RuntimeEnvironment, in.RuntimeCommand, in.RuntimePort
		old.RuntimeLaunch, old.RuntimeEntry = in.RuntimeLaunch, in.RuntimeEntry
		old.RuntimeWorkers, old.RuntimeThreads, old.RuntimeTimeout = in.RuntimeWorkers, in.RuntimeThreads, in.RuntimeTimeout
		if in.RuntimeEnv != "" {
			var err error
			old.RuntimeEnv, err = store.Encrypt(m.cfg.AESKey, in.RuntimeEnv)
			if err != nil {
				return old, err
			}
		} else {
			old.RuntimeEnv = ""
		}
	}
	if !utf8.ValidString(in.Remark) || utf8.RuneCountInString(in.Remark) > 512 {
		return old, localize.Error("error.remarks_maximum_512_words")
	}
	if len(in.Domains) > 100 || (!managed && len(in.Domains) == 0) {
		return old, localize.Error("error.1_to_100_domain_names_required")
	}
	domains := make([]string, 0, len(in.Domains))
	seen := map[string]bool{}
	for _, value := range in.Domains {
		d, e := binding(value)
		if e != nil {
			return old, e
		}
		if !seen[d] {
			domains = append(domains, d)
			seen[d] = true
		}
	}
	in.Name = strings.TrimSpace(in.Name)
	if old.Name == "" && in.Name == "" {
		if len(domains) == 0 {
			return old, localize.Error("error.please_enter_the_name_of_the_item")
		}
		host, port := splitBinding(domains[0])
		host = strings.Trim(strings.TrimPrefix(host, "*."), "[]")
		suffix := ""
		if port != 80 {
			suffix = "_" + strconv.Itoa(port)
		}
		in.Name = host[:min(len(host), 255-len(suffix))] + suffix
	}
	if !utf8.ValidString(in.Name) || len(in.Name) > 255 || strings.IndexFunc(in.Name, unicode.IsControl) >= 0 {
		return old, localize.Error("error.site_name_cannot_exceed_255_bytes_or")
	}
	if !validLogName(in.Name) {
		return old, localize.Error("error.please_fill_in_a_valid_site_name")
	}
	root, target := "", ""
	if in.Type == "proxy" {
		in.PHPVersion = ""
	}
	if in.PHPVersion != "" {
		if !pkgmgr.IsPHP("php-" + in.PHPVersion) {
			return old, localize.Error("error.php_version_invalid")
		}
		state, e := m.packages.Status(context.Background(), "php-"+in.PHPVersion)
		if e != nil || !state.Installed {
			return old, localize.Error("error.please_install_the_selected_php_version_at")
		}
	}
	switch {
	case in.Type == "static" || managed:
		if !rootChars.MatchString(in.Root) {
			return old, localize.Error("error.root_directory_must_have_absolute_paths_allowing")
		}
		var e error
		root, e = m.policy.Check(filepath.Clean(in.Root), true)
		if e != nil || m.policy.CheckTree(root) != nil || !rootChars.MatchString(root) {
			return old, localize.Error("error.root_directory_protected_with_invalid_links_or")
		}
		if info, e := os.Stat(root); e == nil && !info.IsDir() {
			return old, localize.Error("error.root_directory_is_not_a_directory")
		} else if e != nil && !os.IsNotExist(e) {
			return old, localize.Error("error.root_directory_cannot_be_accessed")
		}
		if pathsafe.Contains(m.cfg.Layout().AppsDir(), root) || pathsafe.Contains(root, m.cfg.Layout().AppsDir()) {
			return old, localize.Error("error.the_project_directory_cannot_overlap_with_the")
		}
		if in.Type == "static" && !pathsafe.Contains(m.cfg.Current().SiteRoot, root) {
			return old, localize.Error("error.the_website_root_directory_must_be_in")
		}
		if managed {
			for _, forbidden := range []string{"/etc", "/root", "/proc", "/sys", "/dev", "/boot", "/run", "/var/run", "/var/lib/docker", "/var/lib/containerd", "/usr", "/bin", "/sbin", "/lib", "/private/etc", "/private/var/run"} {
				if pathsafe.Contains(forbidden, root) || pathsafe.Contains(root, forbidden) {
					return old, localize.Error("error.root_directory_protected_with_invalid_links_or")
				}
			}
		}
		if managed {
			target = old.ProxyTarget
			file, label := "", ""
			if in.ProjectType == "python" && in.RuntimeEntry != "" && (in.RuntimeEntry != previousEntry || root != old.Root) {
				module, _, _ := strings.Cut(in.RuntimeEntry, ":")
				file, label = strings.ReplaceAll(module, ".", "/")+".py", "入口文件"
			} else if in.RuntimeFile != "" && (in.RuntimeFile != previousFile || root != old.Root) {
				file, label = in.RuntimeFile, "项目执行文件"
			}
			if file != "" {
				resolved, err := filepath.EvalSymlinks(filepath.Join(root, file))
				if err != nil || !pathsafe.Contains(root, resolved) {
					return old, localize.Error("error.path_outside_project", label)
				}
				if info, err := os.Stat(resolved); err != nil || !info.Mode().IsRegular() ||
					(in.ProjectType == "go" && filepath.Ext(file) != ".go" && info.Mode().Perm()&0111 == 0) {
					return old, localize.Error("error.invalid_project_file", label)
				}
			}
		}
	case in.Type == "proxy":
		if len(in.ProxyRoutes) == 0 && old.Name == "" {
			return old, localize.Error("error.please_fill_in_at_least_one_rule")
		}
	default:
		return old, localize.Error("error.site_types_must_be_status_or_proxy")
	}
	if !managed {
		routes, err := validateProxyRoutes(in.ProxyRoutes, old.ProxyRoutes)
		if err != nil {
			return old, err
		}
		for _, route := range routes {
			if err := m.validateProxyTargetSafety(route.Target); err != nil {
				return old, err
			}
		}
		old.ProxyRoutes = routes
	}

	encoded, _ := json.Marshal(domains)
	old.PHPVersion = in.PHPVersion
	old.LogDirectory = in.Name
	old.Name, old.Domains, old.Type, old.Root, old.ProxyTarget, old.Remark = in.Name, string(encoded), in.Type, root, target, in.Remark
	if err := m.validateSites(old); err != nil {
		return old, err
	}
	autoPort := old.ProjectType == "python" && old.RuntimeLaunch == "command" && old.RuntimePort == 0
	if creating && managed && old.RuntimeHostPort == 0 && !autoPort {
		port, err := pkgmgr.AllocateProjectHostPort()
		if err != nil {
			return old, err
		}
		old.RuntimeHostPort = port
	}
	return old, nil
}

func (m *Module) enforceNonAdminSiteRoot(c *gin.Context, root string) error {
	if root == "" {
		return nil
	}
	if _, hasSession := c.Get("panel.session"); hasSession && !auth.Current(c).IsAdminSession() {
		if !pathsafe.Contains(m.cfg.Current().SiteRoot, root) {
			return localize.Error("error.the_website_root_directory_must_be_in")
		}
	}
	return nil
}

func (m *Module) validateProxyTargetSafety(rawTarget string) error {
	u, err := url.Parse(rawTarget)
	if err != nil || u.Hostname() == "" {
		return nil
	}
	host := u.Hostname()
	port := proxyTargetPort(u)
	cfg := m.cfg.Current()

	blockedPorts := make([]int, 0, 4)
	if cfg.Port > 0 {
		blockedPorts = append(blockedPorts, cfg.Port)
	}
	if m.blockedPorts != nil {
		blockedPorts = append(blockedPorts, m.blockedPorts()...)
	}
	var publicHost string
	if cfg.PublicURL != "" {
		if pub, perr := url.Parse(cfg.PublicURL); perr == nil && pub.Host != "" {
			publicHost = pub.Hostname()
			blockedPorts = append(blockedPorts, proxyTargetPort(pub))
		}
	}

	var localIPs []net.IP
	if addrs, aerr := net.InterfaceAddrs(); aerr == nil {
		for _, a := range addrs {
			if ip, _, cerr := net.ParseCIDR(a.String()); cerr == nil {
				localIPs = append(localIPs, ip)
			}
		}
	}
	isOwnIP := func(ip net.IP) bool {
		if ip == nil {
			return false
		}
		if ip.IsLoopback() {
			return true
		}
		for _, own := range localIPs {
			if ip.Equal(own) {
				return true
			}
		}
		return false
	}
	isForbiddenSpecialIP := func(ip net.IP) bool {
		return ip != nil && (ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
			ip.Equal(net.ParseIP("100.100.100.200")) || ip.Equal(net.ParseIP("fd00:ec2::254")))
	}

	isLocalHost := isLoopbackProxyHost(host) ||
		(cfg.BoundDomain != "" && strings.EqualFold(host, cfg.BoundDomain)) ||
		(publicHost != "" && strings.EqualFold(host, publicHost))

	if ip := net.ParseIP(host); ip != nil {
		if isForbiddenSpecialIP(ip) {
			return localize.Error("error.invalid_upstream_hostname")
		}
		if isOwnIP(ip) {
			isLocalHost = true
		}
	} else if !isLocalHost {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		resolved, rerr := net.DefaultResolver.LookupIPAddr(ctx, host)
		cancel()
		if rerr == nil {
			for _, addr := range resolved {
				if isForbiddenSpecialIP(addr.IP) {
					return localize.Error("error.invalid_upstream_hostname")
				}
				if isOwnIP(addr.IP) {
					isLocalHost = true
				}
			}
		}
	}

	if isLocalHost && slices.Contains(blockedPorts, port) {
		return localize.Error("error.target_url_should_be_a_http_or")
	}
	return nil
}

// 比较实际监听的域名与端口，包括SSL派生的443绑定。
func (m *Module) validateSites(site store.Website) error {
	if err := validateRedirect(site); err != nil {
		return err
	}
	servers := siteServers(site)
	if site.SSLEnabled && len(servers) == 0 {
		return localize.Error("error.please_bind_a_domain_name_or_ip")
	}
	portTLS := make(map[int]bool, len(servers))
	for _, server := range servers {
		if server.Port == m.cfg.Current().Port {
			return localize.Error("error.sites_cannot_bind_panel_listening_ports")
		}
		if tls, ok := portTLS[server.Port]; ok && tls != server.SSL {
			return localize.Error("error.port_could_not_bind_http_and_https", fmt.Sprintf("%d", server.Port))
		}
		portTLS[server.Port] = server.SSL
	}
	var rows []store.Website
	if e := m.db.Select("id, name, root, enabled, domains, ssl_enabled, ssl_bindings").Find(&rows).Error; e != nil {
		return errStorage
	}
	for _, row := range rows {
		if row.ID == site.ID {
			continue
		}
		if row.Name == site.Name {
			return localize.Error("error.the_website_name_already_exists_please_use")
		}
		if site.Root != "" && row.Root != "" && site.Root != row.Root &&
			(pathsafe.Contains(site.Root, row.Root) || pathsafe.Contains(row.Root, site.Root)) {
			return localize.Error("error.site_root_directory_cannot_be_the_same")
		}
		for _, existing := range siteServers(row) {
			for _, requested := range servers {
				if existing.Port != requested.Port {
					continue
				}
				if site.Enabled && row.Enabled && existing.SSL != requested.SSL {
					return localize.Error("error.port_used_in_other_sites_not_able", fmt.Sprintf("%d", requested.Port))
				}
				for _, host := range requested.Hosts {
					if slices.Contains(existing.Hosts, host) {
						return localize.Error("error.domain_name_and_port_already_used_by", fmt.Sprintf("%s", host), fmt.Sprintf("%d", requested.Port))
					}
				}
			}
		}
	}
	return nil
}
func websiteDomains(row store.Website) []string {
	var ds []string
	_ = json.Unmarshal([]byte(row.Domains), &ds)
	return ds
}
func certificate(cert, key string, domains []string) (*x509.Certificate, error) {
	pair, e := tls.X509KeyPair([]byte(cert), []byte(key))
	if e != nil || len(pair.Certificate) == 0 {
		return nil, localize.Error("error.certificate_chain_or_private_key_is_invalid")
	}
	chain := make([]*x509.Certificate, 0, len(pair.Certificate))
	now := time.Now()
	for _, der := range pair.Certificate {
		item, e := x509.ParseCertificate(der)
		if e != nil {
			return nil, localize.Error("error.certificate_chain_resolution_failed")
		}
		if now.Before(item.NotBefore) || !now.Before(item.NotAfter) {
			return nil, localize.Error("error.certificate_chain_contains_certificates_that_are_not")
		}
		chain = append(chain, item)
	}
	leaf := chain[0]
	if leaf.IsCA {
		return nil, localize.Error("error.the_first_certificate_must_be_a_site")
	}
	for i := 0; i+1 < len(chain); i++ {
		if e = chain[i].CheckSignatureFrom(chain[i+1]); e != nil {
			return nil, localize.Error("error.invalid_certificate_chain_order_or_signature")
		}
	}
	if len(uncoveredDomains(leaf, domains)) > 0 {
		return nil, localize.Error("error.the_certificate_does_not_cover_every_domain")
	}
	return leaf, nil
}
func uncoveredDomains(leaf *x509.Certificate, domains []string) []string {
	missing := []string{}
	for _, binding := range domains {
		d := binding
		d, _ = splitBinding(d)
		d = strings.Trim(d, "[]")
		if strings.HasPrefix(d, "*.") {
			found := false
			for _, name := range leaf.DNSNames {
				if strings.EqualFold(strings.TrimSuffix(name, "."), d) {
					found = true
					break
				}
			}
			if !found {
				missing = append(missing, binding)
			}
		} else if leaf.VerifyHostname(d) != nil {
			missing = append(missing, binding)
		}
	}
	return missing
}
func (m *Module) canDelete(row store.Website) (bool, string) {
	return m.canDeleteWithRoots(row, nil)
}

func (m *Module) canDeleteWithRoots(row store.Website, preloaded []store.Website) (bool, string) {
	if row.Type != "static" && row.RuntimeEnvironment == "" {
		return false, "website.delete_files.proxy_has_no_directory"
	}
	if !row.RootCreatedByPanel {
		return false, "website.delete_files.directory_not_created_for_site"
	}
	siteRoot := m.cfg.Current().SiteRoot
	if row.Root == "" || row.Root == siteRoot || !pathsafe.Contains(siteRoot, row.Root) {
		return false, "website.delete_files.directory_outside_site_root"
	}
	base, e := filepath.EvalSymlinks(siteRoot)
	if e != nil || row.Root == base || !pathsafe.Contains(base, row.Root) {
		return false, "website.delete_files.directory_outside_site_root"
	}
	real, e := m.policy.Check(row.Root, true)
	info, statErr := os.Lstat(row.Root)
	if e != nil || real != row.Root || statErr != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || m.policy.CheckTree(real) != nil {
		return false, "website.delete_files.directory_changed"
	}
	rows := preloaded
	if rows == nil {
		if m.db.Select("id, root").Where("id <> ? AND root <> ?", row.ID, "").Find(&rows).Error != nil {
			return false, "website.delete_files.directory_reference_unknown"
		}
	}
	for _, other := range rows {
		if other.ID == row.ID || other.Root == "" {
			continue
		}
		if pathsafe.Contains(other.Root, real) || pathsafe.Contains(real, other.Root) {
			return false, "website.delete_files.directory_referenced"
		}
	}
	return true, ""
}
