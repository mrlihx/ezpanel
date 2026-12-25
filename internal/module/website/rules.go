package website

import (
	"crypto/x509"
	"encoding/pem"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"ezpanel/internal/auth"
	"ezpanel/internal/localize"
	certificates "ezpanel/internal/module/certificate"
	"ezpanel/internal/pkgmgr"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
)

func rewriteTokens(rule string) []string {
	tokens := configToken.FindAllString(rule, -1)
	out := tokens[:0]
	for _, token := range tokens {
		if !strings.HasPrefix(token, "#") {
			out = append(out, token)
		}
	}
	return out
}

func writeIndentedRewrite(b *strings.Builder, rule string, base int) {
	tokens := configToken.FindAllStringIndex(rule, -1)
	offset, token, depth := 0, 0, base
	for line := range strings.SplitSeq(rule, "\n") {
		end := offset + len(line)
		text := strings.TrimSpace(line)
		switch {
		case token > 0 && tokens[token-1][1] > offset:
			// 跨行引号内的空白属于字面值。
			b.WriteString(line)
		case text != "":
			indent := depth
			for strings.HasPrefix(text, "}") {
				indent--
				text = strings.TrimSpace(text[1:])
			}
			b.WriteString(strings.Repeat("    ", max(base, indent)))
			b.WriteString(strings.TrimSpace(line))
		}
		b.WriteByte('\n')
		for token < len(tokens) && tokens[token][0] < end {
			span := tokens[token]
			switch rule[span[0]:span[1]] {
			case "{":
				depth++
			case "}":
				depth = max(base, depth-1)
			}
			token++
		}
		offset = end + 1
	}
}
func hasRootLocation(rule string) bool {
	tokens := rewriteTokens(rule)
	depth := 0
	for i := 0; i < len(tokens); i++ {
		if depth == 0 && tokens[i] == "location" {
			if i+2 < len(tokens) && tokens[i+1] == "/" && tokens[i+2] == "{" {
				return true
			}
			if i+3 < len(tokens) && tokens[i+1] == "^~" && tokens[i+2] == "/" && tokens[i+3] == "{" {
				return true
			}
		}
		switch tokens[i] {
		case "{":
			depth++
		case "}":
			if depth > 0 {
				depth--
			}
		}
	}
	return false
}

func hasAnyLocation(rule string) bool {
	tokens := rewriteTokens(rule)
	depth := 0
	for i := 0; i < len(tokens); i++ {
		if depth == 0 && tokens[i] == "location" {
			return true
		}
		switch tokens[i] {
		case "{":
			depth++
		case "}":
			if depth > 0 {
				depth--
			}
		}
	}
	return false
}

// 兼容宝塔风格伪静态：允许多个 location 块及各类 server/location 级指令，
// 仅禁止闭合外层 server 块、声明顶层块或 include 外部文件，最终由 openresty -t 校验语法。
func validateRewrite(rule string) error {
	if len(rule) > 64<<10 || strings.ContainsRune(rule, 0) {
		return localize.Error("error.the_pseudostatic_rule_cannot_exceed_64_kib")
	}
	tokens := rewriteTokens(rule)
	depth := 0
	directive := true
	currentDir := ""
	for _, token := range tokens {
		if directive && token != "}" {
			lower := strings.ToLower(token)
			switch lower {
			case "server", "http", "events", "stream", "upstream", "mail":
				return localize.Error("error.rewrite_outer_block", token)
			case "include", "load_module",
				"alias", "root", "proxy_pass", "fastcgi_pass", "uwsgi_pass", "scgi_pass", "grpc_pass", "memcached_pass",
				"perl", "perl_set", "js_content", "js_header_filter", "js_body_filter", "js_set", "js_import", "js_include":
				return localize.Error("error.rewrite_directive", token)
			}
			if strings.Contains(lower, "_by_lua") || strings.HasPrefix(lower, "lua_") {
				return localize.Error("error.rewrite_directive", token)
			}
			currentDir = lower
			directive = false
		} else if !directive && currentDir == "set" {
			// 禁止通过 set 篡改 WAF 内部变量（如 $ezwaf_site_id）。
			if strings.HasPrefix(strings.ToLower(strings.Trim(token, `"'`)), "$ezwaf_") {
				return localize.Error("error.rewrite_directive", token)
			}
			currentDir = ""
		}
		switch token {
		case "{":
			depth++
			directive = true
			currentDir = ""
		case "}":
			depth--
			if depth < 0 {
				return localize.Error("error.hypocratic_static_parenthesis_does_not_match")
			}
			directive = true
			currentDir = ""
		case ";":
			directive = true
			currentDir = ""
		}
	}
	if depth != 0 || (!directive && len(tokens) > 0) {
		return localize.Error("error.the_pseudostatic_rule_lacks_semicolons_or_matches")
	}
	return nil
}
func (m *Module) saveRewrite(c *gin.Context) {
	if !auth.RequireAdminSession(c) {
		return
	}
	var in struct {
		Rule string `json:"rule"`
	}
	if !response.Bind(c, &in) {
		return
	}
	in.Rule = strings.TrimSpace(in.Rule)
	if err := validateRewrite(in.Rule); err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	release, err := m.tasks.Acquire("website:" + c.Param("id"))
	if err != nil {
		failure(c, err)
		return
	}
	defer release()
	m.mu.Lock()
	defer m.mu.Unlock()
	row, ok := m.row(c)
	if !ok {
		return
	}
	if row.Type != "static" && (!pkgmgr.IsProjectRuntime(row.ProjectType) || row.ProjectType == "python" || row.RuntimeEnvironment == "") {
		response.FailEvent(c, response.Invalid, "api.inverse_proxy_does_not_use_local_pseudostat")
		return
	}
	if row.Type != "static" && hasAnyLocation(in.Rule) {
		response.FailEvent(c, response.Invalid, "api.please_fill_in_the_rewrite_rules_for")
		return
	}
	if in.Rule == "" {
		auditSite(c, "audit.website.clear_rewrites")
	} else {
		auditSite(c, "", localize.New("audit.website.saved_rewrites", strings.Count(in.Rule, "\n")+1))
	}
	row.RewriteRule = in.Rule
	row.LegacyPHPFallback = false
	if err := m.change(c.Request.Context(), row, false, nil, nil, func() error { return m.db.Save(&row).Error }); err != nil {
		failure(c, err)
		return
	}
	response.OK(c, m.view(row, m.running(c.Request.Context()), localize.FromRequest(c.Request)))
}
func validateRedirect(row store.Website) error {
	if !row.RedirectEnabled {
		return nil
	}
	if row.RedirectCode != 301 && row.RedirectCode != 302 {
		return localize.Error("error.redirecting_type_only_supports_301_or_302")
	}
	if strings.IndexFunc(row.RedirectTarget, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r) || strings.ContainsRune(`"'\{};$`, r)
	}) >= 0 {
		return localize.Error("error.redirecting_addresses_contain_unsupported_characters_use_url")
	}
	target, err := url.Parse(row.RedirectTarget)
	if err != nil || (target.Scheme != "http" && target.Scheme != "https") || target.Hostname() == "" || target.User != nil || target.Fragment != "" {
		return localize.Error("error.redirection_requires_a_full_http_or_https")
	}
	if row.RedirectKeepURI && target.RawQuery != "" {
		return localize.Error("error.when_retaining_the_requested_path_the_target")
	}
	port := 80
	if target.Scheme == "https" {
		port = 443
	}
	if target.Port() != "" {
		port, err = strconv.Atoi(target.Port())
		if err != nil || port < 1 || port > 65535 {
			return localize.Error("error.target_port_requires_1_to_65535")
		}
	}
	host := strings.ToLower(target.Hostname())
	for _, server := range siteServers(row) {
		if server.Port != port || server.SSL != (target.Scheme == "https") {
			continue
		}
		for _, name := range server.Hosts {
			name = strings.Trim(name, "[]")
			if name == host || (strings.HasPrefix(name, "*.") && strings.HasSuffix(host, name[1:])) {
				return localize.Error("error.redirection_targets_remain_at_the_station_and")
			}
		}
	}
	return nil
}
func (m *Module) saveRedirect(c *gin.Context) {
	var in struct {
		Enabled bool   `json:"enabled"`
		Target  string `json:"target"`
		Code    int    `json:"code"`
		KeepURI bool   `json:"keepUri"`
	}
	if !response.Bind(c, &in) {
		return
	}
	release, err := m.tasks.Acquire("website:" + c.Param("id"))
	if err != nil {
		failure(c, err)
		return
	}
	defer release()
	m.mu.Lock()
	defer m.mu.Unlock()
	row, ok := m.row(c)
	if !ok {
		return
	}
	old := row
	row.RedirectEnabled, row.RedirectTarget, row.RedirectCode, row.RedirectKeepURI = in.Enabled, strings.TrimSpace(in.Target), in.Code, in.KeepURI
	if err := validateRedirect(row); err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	auditSite(c, "", localize.New("audit.website.redirect_changed", auditSwitch(old.RedirectEnabled), auditSwitch(row.RedirectEnabled)),
		localize.New("audit.website.redirect_target", auditURL(old.RedirectTarget), auditURL(row.RedirectTarget)),
		localize.New("audit.website.redirect_status", old.RedirectCode, row.RedirectCode),
		localize.New("audit.website.redirect_keep_uri", auditSwitch(old.RedirectKeepURI), auditSwitch(row.RedirectKeepURI)))
	if err := m.change(c.Request.Context(), row, false, nil, nil, func() error { return m.db.Save(&row).Error }); err != nil {
		failure(c, err)
		return
	}
	response.OK(c, m.view(row, m.running(c.Request.Context()), localize.FromRequest(c.Request)))
}
func (m *Module) sslCertificate(c *gin.Context) {
	m.mu.Lock()
	defer m.mu.Unlock()
	row, ok := m.row(c)
	if !ok {
		return
	}
	certificate, privateKey := "", ""
	if row.SSLEnabled {
		bindingID := ""
		if len(row.SSLBindings) > 0 {
			bindingID = row.SSLBindings[0].ID
			for _, binding := range row.SSLBindings {
				if row.CertificateID != "" && binding.CertificateID == row.CertificateID {
					bindingID = binding.ID
					break
				}
			}
		}
		certPath, keyPath := m.bindingCertPaths(row.ID, bindingID)
		data, err := os.ReadFile(certPath)
		if err != nil {
			failure(c, err)
			return
		}
		certificate = certificates.PublicPEM(data)
		if auth.Current(c).IsAdminSession() {
			if keyData, err := os.ReadFile(keyPath); err == nil {
				privateKey = string(keyData)
			}
		}
	}
	c.Header("Cache-Control", "no-store")
	response.OK(c, gin.H{"certificate": certificate, "privateKey": privateKey})
}

func (m *Module) sslBindingCertificate(c *gin.Context) {
	m.mu.Lock()
	defer m.mu.Unlock()
	row, ok := m.row(c)
	if !ok {
		return
	}
	bindingID := c.Param("bindingId")
	if !slices.ContainsFunc(m.effectiveSSLBindings(row), func(binding store.SSLBinding) bool {
		return binding.ID == bindingID
	}) {
		response.FailEvent(c, response.NotFound, "api.certificate_binding_record_does_not_exist")
		return
	}
	certPath, keyPath := m.bindingCertPaths(row.ID, bindingID)
	cert, err := os.ReadFile(certPath)
	if err != nil {
		failure(c, err)
		return
	}
	var key []byte
	if auth.Current(c).IsAdminSession() {
		key, err = os.ReadFile(keyPath)
		if err != nil {
			failure(c, err)
			return
		}
	}
	block, _ := pem.Decode(cert)
	if block == nil {
		failure(c, localize.Error("error.could_not_read_the_assigned_certificate"))
		return
	}
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		failure(c, localize.Error("error.could_not_parse_the_assigned_certificate"))
		return
	}
	issuer := strings.Join(leaf.Issuer.Organization, "、")
	if issuer == "" {
		issuer = leaf.Issuer.CommonName
	}
	c.Header("Cache-Control", "no-store")
	response.OK(c, gin.H{
		"certificate": certificates.PublicPEM(cert), "privateKey": string(key), "issuer": issuer,
		"domains": extractCertSANs(leaf), "expireAt": leaf.NotAfter,
	})
}
