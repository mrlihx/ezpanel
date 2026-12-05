package website

import (
	"crypto/x509"
	"encoding/pem"
	"ezpanel/internal/localize"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	certificates "ezpanel/internal/module/certificate"
	"ezpanel/internal/response"
	"ezpanel/internal/store"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type SSLBindingView struct {
	ID             string    `json:"id"`
	CertificateID  string    `json:"certificateId"`
	Domains        []string  `json:"domains"`
	CoveredDomains []string  `json:"coveredDomains"`
	SANs           []string  `json:"sans"`
	ForceHTTPS     bool      `json:"forceHttps"`
	AllowMismatch  bool      `json:"allowMismatch"`
	ExpireAt       time.Time `json:"expireAt"`
}

func (m *Module) bindingCertPaths(siteID, bindingID string) (string, string) {
	if bindingID == "" || bindingID == "legacy" {
		return m.certPaths(siteID)
	}
	dir := filepath.Join(m.cfg.DataDir(), "certs", siteID, bindingID)
	return filepath.Join(dir, "fullchain.pem"), filepath.Join(dir, "private.key")
}

func extractCertSANs(leaf *x509.Certificate) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(leaf.DNSNames)+len(leaf.IPAddresses))
	for _, name := range leaf.DNSNames {
		n := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(name), "."))
		if n != "" && !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	for _, ip := range leaf.IPAddresses {
		s := ip.String()
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	if len(out) == 0 && leaf.Subject.CommonName != "" {
		cn := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(leaf.Subject.CommonName), "."))
		if cn != "" {
			out = append(out, cn)
		}
	}
	return out
}

// certMatchesHost checks exact or RFC 6125 single-level wildcard match.
func certMatchesHost(sans []string, host string) bool {
	h := strings.ToLower(strings.TrimSuffix(strings.Trim(strings.TrimSpace(host), "[]"), "."))
	if h == "" {
		return false
	}
	for _, san := range sans {
		s := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(san), "."))
		if s == "" {
			continue
		}
		if s == h {
			return true
		}
		if strings.HasPrefix(s, "*.") && !strings.HasPrefix(h, "*.") {
			suffix := s[1:] // ".example.com"
			if strings.HasSuffix(h, suffix) {
				prefix := strings.TrimSuffix(h, suffix)
				if prefix != "" && !strings.Contains(prefix, ".") {
					return true
				}
			}
		}
	}
	return false
}

func effectiveSSLBindingsForRow(row store.Website) []store.SSLBinding {
	if len(row.SSLBindings) > 0 {
		return row.SSLBindings
	}
	if !row.SSLEnabled {
		return nil
	}
	return []store.SSLBinding{{
		ID:            "legacy",
		CertificateID: row.CertificateID,
		Domains:       uniqueSiteHosts(row),
		ForceHTTPS:    row.ForceHTTPS,
		AllowMismatch: row.SSLAllowMismatch,
	}}
}

func (m *Module) effectiveSSLBindings(row store.Website) []store.SSLBinding {
	if len(row.SSLBindings) > 0 {
		return row.SSLBindings
	}
	if !row.SSLEnabled {
		return nil
	}
	// Legacy single-cert site synthesized as a default binding
	certPath, _ := m.certPaths(row.ID)
	var sans []string
	var expireAt time.Time
	if data, err := os.ReadFile(certPath); err == nil {
		if block, _ := pem.Decode(data); block != nil {
			if leaf, err := x509.ParseCertificate(block.Bytes); err == nil {
				sans = extractCertSANs(leaf)
				expireAt = leaf.NotAfter
			}
		}
	}
	var hosts []string
	seen := map[string]bool{}
	for _, b := range websiteDomains(row) {
		h, _ := splitBinding(b)
		if !seen[h] && (row.SSLAllowMismatch || certMatchesHost(sans, h)) {
			seen[h] = true
			hosts = append(hosts, h)
		}
	}
	return []store.SSLBinding{{
		ID:            "legacy",
		CertificateID: row.CertificateID,
		Domains:       hosts,
		SANs:          sans,
		ForceHTTPS:    row.ForceHTTPS,
		AllowMismatch: row.SSLAllowMismatch,
		ExpireAt:      expireAt,
	}}
}

func uniqueSiteHosts(row store.Website) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, b := range websiteDomains(row) {
		h, _ := splitBinding(b)
		if !seen[h] {
			seen[h] = true
			out = append(out, h)
		}
	}
	return out
}

func resolveBindingCoverage(row store.Website, bindings []store.SSLBinding) ([]SSLBindingView, []string) {
	allHosts := uniqueSiteHosts(row)
	claimed := map[string]bool{}
	views := make([]SSLBindingView, 0, len(bindings))
	for _, b := range bindings {
		explicit := map[string]bool{}
		for _, d := range b.Domains {
			h, _ := splitBinding(d)
			explicit[strings.ToLower(h)] = true
		}
		covered := []string{}
		for _, host := range allHosts {
			lh := strings.ToLower(host)
			if claimed[lh] {
				continue
			}
			// Auto-cover if host matches cert SANs (e.g., new subdomain matching wildcard) OR was explicitly bound
			if certMatchesHost(b.SANs, host) || (explicit[lh] && (b.AllowMismatch || len(b.SANs) == 0)) {
				claimed[lh] = true
				covered = append(covered, host)
			}
		}
		views = append(views, SSLBindingView{
			ID:             b.ID,
			CertificateID:  b.CertificateID,
			Domains:        nonNilStrings(b.Domains),
			CoveredDomains: covered,
			SANs:           nonNilStrings(b.SANs),
			ForceHTTPS:     b.ForceHTTPS,
			AllowMismatch:  b.AllowMismatch,
			ExpireAt:       b.ExpireAt,
		})
	}
	uncovered := []string{}
	for _, host := range allHosts {
		if !claimed[strings.ToLower(host)] {
			uncovered = append(uncovered, host)
		}
	}
	return views, uncovered
}

func nonNilStrings(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}

func pruneRemovedDomainsFromBindings(row *store.Website) {
	if len(row.SSLBindings) == 0 {
		return
	}
	validHosts := map[string]bool{}
	for _, h := range uniqueSiteHosts(*row) {
		validHosts[strings.ToLower(h)] = true
	}
	for i := range row.SSLBindings {
		kept := make([]string, 0, len(row.SSLBindings[i].Domains))
		for _, d := range row.SSLBindings[i].Domains {
			h, _ := splitBinding(d)
			if validHosts[strings.ToLower(h)] {
				kept = append(kept, h)
			}
		}
		row.SSLBindings[i].Domains = kept
	}
}

func (m *Module) certificateDeployments(c *gin.Context) {
	db := m.db.WithContext(c.Request.Context())
	var candidate store.Certificate
	if err := db.Select("certificate").Take(&candidate, "id = ?", c.Query("certificateId")).Error; err != nil {
		failure(c, err)
		return
	}
	block, _ := pem.Decode([]byte(candidate.Certificate))
	if block == nil {
		failure(c, localize.Error("error.could_not_read_the_assigned_certificate"))
		return
	}
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		failure(c, err)
		return
	}

	q := db.Model(&store.Website{})
	if keyword := strings.TrimSpace(c.Query("keyword")); keyword != "" {
		escaped := strings.NewReplacer("\\", "\\\\", "%", "\\%", "_", "\\_").Replace(keyword)
		q = q.Where("name LIKE ? ESCAPE '\\' OR domains LIKE ? ESCAPE '\\'", "%"+escaped+"%", "%"+escaped+"%")
	}
	var sites []store.Website
	if err := q.Select("id", "name", "domains", "ssl_enabled", "ssl_bindings", "certificate_id", "force_https", "ssl_allow_mismatch").
		Order("name, id").Find(&sites).Error; err != nil {
		failure(c, err)
		return
	}
	type deployment struct {
		SiteID    string    `json:"siteId"`
		SiteName  string    `json:"siteName"`
		BindingID string    `json:"bindingId"`
		Domains   []string  `json:"domains"`
		Issuer    string    `json:"issuer"`
		ExpireAt  time.Time `json:"expireAt,omitempty"`
	}
	const limit = 30
	options := make([]deployment, 0, limit)
	for _, site := range sites {
		bindings, uncovered := resolveBindingCoverage(site, m.effectiveSSLBindings(site))
		for _, binding := range bindings {
			if len(binding.CoveredDomains) == 0 || len(uncoveredDomains(leaf, binding.CoveredDomains)) > 0 {
				continue
			}
			option := deployment{SiteID: site.ID, SiteName: site.Name, BindingID: binding.ID, Domains: binding.CoveredDomains, ExpireAt: binding.ExpireAt}
			certPath, _ := m.bindingCertPaths(site.ID, binding.ID)
			if cert, err := os.ReadFile(certPath); err == nil {
				if block, _ := pem.Decode(cert); block != nil {
					if current, err := x509.ParseCertificate(block.Bytes); err == nil {
						option.Issuer = strings.Join(current.Issuer.Organization, "、")
						if option.Issuer == "" {
							option.Issuer = current.Issuer.CommonName
						}
						option.ExpireAt = current.NotAfter
					}
				}
			}
			options = append(options, option)
			if len(options) == limit {
				break
			}
		}
		if len(options) == limit {
			break
		}
		matched := slices.DeleteFunc(uncovered, func(host string) bool { return leaf.VerifyHostname(strings.Trim(host, "[]")) != nil })
		if len(matched) > 0 {
			options = append(options, deployment{SiteID: site.ID, SiteName: site.Name, Domains: matched})
		}
		if len(options) == limit {
			break
		}
	}
	response.OK(c, gin.H{"list": options})
}

func (m *Module) saveSSLBinding(c *gin.Context) {
	var in struct {
		BindingID           string   `json:"bindingId"`
		CertificateID       string   `json:"certificateId"`
		Cert                string   `json:"cert"`
		Key                 string   `json:"key"`
		Domains             []string `json:"domains"`
		ForceHTTPS          bool     `json:"forceHttps"`
		PreserveForceHTTPS  bool     `json:"preserveForceHttps"`
		AllowDomainMismatch bool     `json:"allowDomainMismatch"`
	}
	if !response.Bind(c, &in) {
		return
	}
	release, e := m.tasks.Acquire("website:" + c.Param("id"))
	if e != nil {
		failure(c, e)
		return
	}
	defer release()
	m.mu.Lock()
	defer m.mu.Unlock()
	row, ok := m.row(c)
	if !ok {
		return
	}

	bindings := append([]store.SSLBinding{}, m.effectiveSSLBindings(row)...)
	editIdx := -1
	if in.BindingID != "" {
		for i, b := range bindings {
			if b.ID == in.BindingID {
				editIdx = i
				break
			}
		}
		if editIdx < 0 {
			response.FailEvent(c, response.NotFound, "api.certificate_binding_record_does_not_exist")
			return
		}
	}

	if in.CertificateID != "" {
		in.Cert, in.Key, e = certificates.ReadPEM(m.db, m.cfg, in.CertificateID)
		if e != nil {
			failure(c, e)
			return
		}
	} else if editIdx >= 0 && strings.TrimSpace(in.Cert) == "" && strings.TrimSpace(in.Key) == "" {
		certPath, keyPath := m.bindingCertPaths(row.ID, bindings[editIdx].ID)
		cb, e1 := os.ReadFile(certPath)
		kb, e2 := os.ReadFile(keyPath)
		if e1 != nil || e2 != nil {
			failure(c, os.ErrNotExist)
			return
		}
		in.Cert, in.Key = string(cb), string(kb)
		in.CertificateID = bindings[editIdx].CertificateID
	}

	if in.PreserveForceHTTPS && editIdx >= 0 {
		in.ForceHTTPS = bindings[editIdx].ForceHTTPS
	}

	leaf, err := certificate(in.Cert, in.Key, nil)
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	sans := extractCertSANs(leaf)

	// Determine target domains
	siteHosts := uniqueSiteHosts(row)
	targetDomains := []string{}
	if len(in.Domains) > 0 {
		for _, d := range in.Domains {
			h, _ := splitBinding(d)
			if slices.ContainsFunc(siteHosts, func(sh string) bool { return strings.EqualFold(sh, h) }) {
				targetDomains = append(targetDomains, h)
			}
		}
	} else {
		// Default to uncovered domains (or existing binding domains if editing)
		if editIdx >= 0 {
			targetDomains = append(targetDomains, bindings[editIdx].Domains...)
		} else {
			_, uncovered := resolveBindingCoverage(row, bindings)
			for _, h := range uncovered {
				if certMatchesHost(sans, h) {
					targetDomains = append(targetDomains, h)
				}
			}
			if len(targetDomains) == 0 {
				targetDomains = uncovered
			}
		}
	}
	if len(targetDomains) == 0 {
		response.FailEvent(c, response.Invalid, "api.please_select_at_least_one_domain_name")
		return
	}

	missing := uncoveredDomains(leaf, targetDomains)
	if len(missing) > 0 && !in.AllowDomainMismatch {
		response.FailEvent(c, response.Invalid, "api.the_certificate_does_not_cover_the_selected", strings.Join(missing, "、"))
		return
	}

	if in.CertificateID == "" {
		stored, e := certificates.Store(m.db, m.cfg, in.Cert, in.Key, "import", "", "", "")
		if e != nil {
			failure(c, e)
			return
		}
		in.CertificateID = stored.ID
	}

	bindingID := in.BindingID
	if bindingID == "" {
		bindingID = store.ID()
	}
	newBinding := store.SSLBinding{
		ID:            bindingID,
		CertificateID: in.CertificateID,
		Domains:       targetDomains,
		SANs:          sans,
		ForceHTTPS:    in.ForceHTTPS,
		AllowMismatch: len(missing) > 0,
		ExpireAt:      leaf.NotAfter,
	}

	if editIdx >= 0 {
		bindings[editIdx] = newBinding
	} else {
		bindings = append(bindings, newBinding)
	}

	row.SSLBindings = bindings
	row.SSLEnabled = true
	row.CertificateID = bindings[0].CertificateID
	row.ForceHTTPS = slices.ContainsFunc(bindings, func(b store.SSLBinding) bool { return b.ForceHTTPS })
	row.SSLAllowMismatch = slices.ContainsFunc(bindings, func(b store.SSLBinding) bool { return b.AllowMismatch })

	if err := m.changeWithCertificate(c.Request.Context(), row, false, bindingID, &in.Cert, &in.Key, func() error { return m.db.Save(&row).Error }); err != nil {
		failure(c, err)
		return
	}
	auditSite(c, "audit.website.configure_domain_ssl", localize.New("audit.website.domains", strings.Join(targetDomains, ", ")), localize.New("audit.website.certificate", in.CertificateID))
	response.OK(c, m.view(row, m.running(c.Request.Context()), localize.FromRequest(c.Request)))
}

func (m *Module) deleteSSLBinding(c *gin.Context) {
	bindingID := c.Param("bindingId")
	release, e := m.tasks.Acquire("website:" + c.Param("id"))
	if e != nil {
		failure(c, e)
		return
	}
	defer release()
	m.mu.Lock()
	defer m.mu.Unlock()
	row, ok := m.row(c)
	if !ok {
		return
	}

	bindings := append([]store.SSLBinding{}, m.effectiveSSLBindings(row)...)
	next := make([]store.SSLBinding, 0, len(bindings))
	found := false
	for _, b := range bindings {
		if b.ID == bindingID {
			found = true
			continue
		}
		next = append(next, b)
	}
	if !found {
		response.FailEvent(c, response.NotFound, "api.certificate_binding_record_does_not_exist")
		return
	}

	row.SSLBindings = next
	row.SSLEnabled = len(next) > 0
	if len(next) > 0 {
		row.CertificateID = next[0].CertificateID
		row.ForceHTTPS = slices.ContainsFunc(next, func(b store.SSLBinding) bool { return b.ForceHTTPS })
		row.SSLAllowMismatch = slices.ContainsFunc(next, func(b store.SSLBinding) bool { return b.AllowMismatch })
	} else {
		row.CertificateID = ""
		row.ForceHTTPS = false
		row.SSLAllowMismatch = false
	}

	if err := m.change(c.Request.Context(), row, false, nil, nil, func() error {
		return m.db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Save(&row).Error; err != nil {
				return err
			}
			return tx.Table("alert_rules").Where("kind = ? AND target = ?", "certificate", row.ID+"/"+bindingID).
				Update("enabled", false).Error
		})
	}); err != nil {
		failure(c, err)
		return
	}
	if bindingID != "legacy" {
		certPath, _ := m.bindingCertPaths(row.ID, bindingID)
		_ = os.RemoveAll(filepath.Dir(certPath))
	} else {
		certPath, keyPath := m.certPaths(row.ID)
		_ = os.Remove(certPath)
		_ = os.Remove(keyPath)
	}
	auditSite(c, "audit.website.remove_domain_ssl", localize.New("audit.website.binding", bindingID))
	response.OK(c, m.view(row, m.running(c.Request.Context()), localize.FromRequest(c.Request)))
}

func sortStringsCopy(in []string) []string {
	out := append([]string(nil), in...)
	sort.Strings(out)
	return out
}
