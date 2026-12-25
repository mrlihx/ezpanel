package website

import (
	"crypto/sha256"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"net"
	"net/url"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"ezpanel/internal/localize"
	"ezpanel/internal/store"
)

var proxyDirectory = regexp.MustCompile(`^/[A-Za-z0-9._~/-]*$`)
var proxyHeaderName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)
var quoteProxyHeader = strings.NewReplacer(`\`, `\\`, `"`, `\"`)

func validateProxyURL(value string) (*url.URL, error) {
	if strings.IndexFunc(value, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r) || strings.ContainsRune(";{}#$\\\"'", r)
	}) >= 0 {
		return nil, localize.Error("error.destination_url_contains_an_impermissible_character")
	}
	u, err := url.Parse(value)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return nil, localize.Error("error.target_url_should_be_a_http_or")
	}
	if u.Port() != "" {
		port, err := strconv.Atoi(u.Port())
		if err != nil || port < 1 || port > 65535 {
			return nil, localize.Error("error.proxy_port_must_be_1_to_65535")
		}
	}
	if ip := net.ParseIP(u.Hostname()); ip != nil {
		if ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
			ip.Equal(net.ParseIP("100.100.100.200")) || ip.Equal(net.ParseIP("fd00:ec2::254")) {
			return nil, localize.Error("error.invalid_upstream_hostname")
		}
	} else {
		if _, err := domain(u.Hostname()); err != nil || strings.HasPrefix(u.Hostname(), "*.") {
			return nil, localize.Error("error.invalid_upstream_hostname")
		}
	}
	return u, nil
}

func isLoopbackProxyHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback() || ip.IsUnspecified()
	}
	return false
}

func proxyTargetPort(u *url.URL) int {
	if p := u.Port(); p != "" {
		if n, err := strconv.Atoi(p); err == nil {
			return n
		}
	}
	if strings.EqualFold(u.Scheme, "https") {
		return 443
	}
	return 80
}

func validateProxyRoutes(input []store.ProxyRoute, saved ...[]store.ProxyRoute) ([]store.ProxyRoute, error) {
	if len(input) > 50 {
		return nil, localize.Error("error.add_a_maximum_of_50_reverse_proxy")
	}
	routes := make([]store.ProxyRoute, 0, len(input))
	seen := map[string]bool{}
	previous := map[string]store.ProxyRoute{}
	if len(saved) != 0 {
		for _, route := range saved[0] {
			previous[route.Path] = route
		}
	}
	for _, route := range input {
		route.Name = strings.TrimSpace(route.Name)
		if route.Name == "" || len(route.Name) > 150 || strings.IndexFunc(route.Name, unicode.IsControl) >= 0 {
			return nil, localize.Error("error.please_fill_in_a_valid_proxy_name")
		}
		route.Path = strings.TrimSpace(route.Path)
		if !proxyDirectory.MatchString(route.Path) || len(route.Path) > 255 {
			return nil, localize.Error("error.the_proxy_directory_must_start_with_allowing")
		}
		route.Path = path.Clean(route.Path)
		if route.Path != "/" {
			route.Path += "/"
		}
		if strings.HasPrefix(route.Path, "/.well-known/acme-challenge/") || seen[route.Path] {
			return nil, localize.Error("error.proxy_path_is_already_in_use", fmt.Sprintf("%s", route.Path))
		}
		seen[route.Path] = true
		target, err := validateProxyURL(strings.TrimSpace(route.Target))
		if err != nil {
			return nil, fmt.Errorf("%s：%w", route.Name, err)
		}
		route.Target = target.String()
		if target.Scheme == "https" {
			if route.TLSVerify == nil {
				if old, ok := previous[route.Path]; ok && old.Target == route.Target {
					route.TLSVerify = old.TLSVerify
				} else {
					enabled := true
					route.TLSVerify = &enabled
				}
			}
			route.TLSCAPEM = strings.TrimSpace(route.TLSCAPEM)
			if route.TLSCAPEM != "" {
				if route.TLSVerify == nil || !*route.TLSVerify {
					return nil, localize.Error("error.upstream_certificates_must_be_enabled_when_using", fmt.Sprintf("%s", route.Name))
				}
				if err := validateProxyCA(route.TLSCAPEM); err != nil {
					return nil, fmt.Errorf("%s：%w", route.Name, err)
				}
			}
		} else {
			route.TLSVerify, route.TLSCAPEM = nil, ""
		}
		route.Host = strings.TrimSpace(route.Host)
		if route.Host != "" && route.Host != "$host" {
			host, err := validateProxyURL("http://" + route.Host)
			if err != nil || host.Path != "" {
				return nil, localize.Error("error.send_domain_name_to_host_name_or", fmt.Sprintf("%s", route.Name))
			}
		}
		if err := validateProxyAdvanced(route); err != nil {
			return nil, fmt.Errorf("%s：%w", route.Name, err)
		}
		routes = append(routes, route)
	}
	return routes, nil
}

func validateProxyCA(value string) error {
	if len(value) > 64<<10 {
		return localize.Error("error.private_ca_certificate_chain_maximum_64_kib")
	}
	for raw := []byte(value); len(raw) > 0; {
		if !strings.HasPrefix(string(raw), "-----BEGIN CERTIFICATE-----") {
			return localize.Error("error.paste_ca_certificates_in_pem_format")
		}
		block, rest := pem.Decode(raw)
		if block == nil || block.Type != "CERTIFICATE" {
			return localize.Error("error.paste_ca_certificates_in_pem_format")
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil || !cert.IsCA {
			return localize.Error("error.private_ca_must_contain_valid_ca_certificates")
		}
		raw = []byte(strings.TrimSpace(string(rest)))
	}
	return nil
}

func validateProxyAdvanced(route store.ProxyRoute) error {
	if route.CacheTTL < 0 || route.CacheTTL > 86400 {
		return localize.Error("error.cache_time_must_be_0_to_86400")
	}
	if limit := route.RateLimit; limit != nil && (limit.RequestsPerSecond < 1 || limit.RequestsPerSecond > 10000 || limit.Burst < 0 || limit.Burst > 10000) {
		return localize.Error("error.the_speed_limit_must_be_1_to")
	}
	if len(route.Headers) > 20 {
		return localize.Error("error.set_up_a_maximum_of_20_custom")
	}
	type headerKey struct{ direction, name string }
	seen := make(map[headerKey]bool, len(route.Headers))
	for _, header := range route.Headers {
		if (header.Direction != "request" && header.Direction != "response") || !proxyHeaderName.MatchString(header.Name) {
			return localize.Error("error.please_fill_in_a_valid_header_type")
		}
		if len(header.Value) > 2048 || strings.IndexFunc(header.Value, unicode.IsControl) >= 0 || strings.ContainsRune(header.Value, '$') {
			return localize.Error("error.header_values_of_up_to_2048_bytes")
		}
		name := strings.ToLower(header.Name)
		switch name {
		case "connection", "content-length", "keep-alive", "proxy-connection", "te", "trailer", "transfer-encoding", "upgrade":
			return localize.Error("error.administered_by_proxy_agreement", fmt.Sprintf("%s", header.Name))
		case "host", "x-real-ip", "x-forwarded-for", "x-forwarded-proto":
			if header.Direction == "request" {
				return localize.Error("error.managed_by_panel", fmt.Sprintf("%s", header.Name))
			}
		}
		key := headerKey{header.Direction, name}
		if seen[key] {
			return localize.Error("error.repeat_in_the_same_direction", fmt.Sprintf("%s", header.Name))
		}
		seen[key] = true
	}
	return nil
}

func proxyZone(prefix, siteID, routePath string) string {
	hash := sha256.Sum256([]byte(siteID + "\x00" + routePath))
	return fmt.Sprintf("panel_proxy_%s_%x", prefix, hash[:8])
}

// 缓存路径和共享限速区必须位于 http 块，不能随每个监听端口重复生成。
func writeProxyZones(b *strings.Builder, row store.Website) {
	if row.RedirectEnabled {
		return
	}
	cache := false
	for _, route := range row.ProxyRoutes {
		if !route.Enabled {
			continue
		}
		cache = cache || route.CacheTTL > 0
		if limit := route.RateLimit; limit != nil {
			fmt.Fprintf(b, "limit_req_zone $binary_remote_addr zone=%s:1m rate=%dr/s;\n", proxyZone("rate", row.ID, route.Path), limit.RequestsPerSecond)
		}
	}
	if cache {
		zone := proxyZone("cache", row.ID, "")
		// OpenResty 的配置挂载为只读，缓存属于容器内可丢弃的数据。
		fmt.Fprintf(b, "proxy_cache_path /tmp/%s levels=1:2 keys_zone=%s:1m max_size=256m inactive=1d use_temp_path=off;\n", zone, zone)
	}
}

func (m *Module) proxyCAPath(siteID, path string) string {
	return filepath.Join(m.siteExtrasDir(siteID), proxyZone("ca", siteID, path)+".pem")
}

func (m *Module) writeProxyRoute(b *strings.Builder, siteID string, route store.ProxyRoute, rewrite string) {
	host := route.Host
	if host == "" {
		host = "$proxy_host"
	}
	fmt.Fprintf(b, "    location ^~ %s {\n", route.Path)
	if rewrite != "" {
		writeIndentedRewrite(b, rewrite, 2)
	}
	fmt.Fprintf(b, "        proxy_pass %s;\n        proxy_http_version 1.1;\n        proxy_set_header Host %s;\n", route.Target, host)
	tlsPolicy := ""
	if strings.HasPrefix(route.Target, "https://") {
		b.WriteString("        proxy_ssl_server_name on;\n")
		if route.TLSVerify != nil {
			if *route.TLSVerify {
				tlsPolicy = "verify"
				ca := "/etc/ssl/certs/ca-certificates.crt"
				if route.TLSCAPEM != "" {
					ca = m.proxyCAPath(siteID, route.Path)
				}
				fmt.Fprintf(b, "        proxy_ssl_verify on;\n        proxy_ssl_trusted_certificate %q;\n        proxy_ssl_verify_depth 4;\n", ca)
			} else {
				tlsPolicy = "off"
				b.WriteString("        proxy_ssl_verify off;\n")
			}
		}
	}
	b.WriteString("        proxy_set_header X-Real-IP $remote_addr;\n        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;\n        proxy_set_header X-Forwarded-Proto $scheme;\n")
	if route.WebSocket == nil || *route.WebSocket {
		b.WriteString("        proxy_set_header Upgrade $http_upgrade;\n        proxy_set_header Connection $panel_connection_upgrade;\n")
	} else {
		b.WriteString("        proxy_set_header Upgrade \"\";\n        proxy_set_header Connection \"\";\n")
	}
	if route.CacheTTL > 0 {
		key := sha256.Sum256(fmt.Appendf(nil, "%q %q %q %q %d %q %q", route.Path, route.Target, route.Host, route.Headers, route.CacheTTL, tlsPolicy, route.TLSCAPEM))
		fmt.Fprintf(b, "        proxy_buffering on;\n        proxy_cache %s;\n        proxy_cache_key \"%x|$scheme|$host|$server_port|$request_uri\";\n        proxy_cache_valid 200 %ds;\n        proxy_cache_bypass $panel_proxy_cache_skip;\n        proxy_no_cache $panel_proxy_cache_skip;\n", proxyZone("cache", siteID, ""), key[:8], route.CacheTTL)
	}
	if limit := route.RateLimit; limit != nil {
		fmt.Fprintf(b, "        limit_req zone=%s", proxyZone("rate", siteID, route.Path))
		if limit.Burst > 0 {
			fmt.Fprintf(b, " burst=%d nodelay", limit.Burst)
		}
		b.WriteString(";\n        limit_req_status 429;\n")
	}
	for _, header := range route.Headers {
		value := quoteProxyHeader.Replace(header.Value)
		if header.Direction == "request" {
			fmt.Fprintf(b, "        proxy_set_header %s \"%s\";\n", header.Name, value)
		} else {
			fmt.Fprintf(b, "        proxy_hide_header %s;\n        add_header %s \"%s\" always;\n", header.Name, header.Name, value)
		}
	}
	b.WriteString("    }\n")
}
