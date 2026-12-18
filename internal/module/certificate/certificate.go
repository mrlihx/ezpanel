package certificate

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"mime"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"ezpanel/internal/auth"
	"ezpanel/internal/config"
	"ezpanel/internal/localize"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"ezpanel/internal/task"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type Module struct {
	db              *gorm.DB
	cfg             config.Config
	tasks           *task.Manager
	auth            *auth.Service
	accountMu       sync.Mutex
	prepareHTTP     func(context.Context, string, []string) (string, func(), error)
	deployRenewal   func(context.Context, string) error
	renewalFinished func(certID, siteID, taskID, status string)
	removeAlerts    func(*gorm.DB, string) error
	dnsProviders    DNSProviders
}

func New(db *gorm.DB, cfg config.Config, tasks *task.Manager, a *auth.Service, prepareHTTP func(context.Context, string, []string) (string, func(), error)) *Module {
	m := &Module{db: db, cfg: cfg, tasks: tasks, auth: a, prepareHTTP: prepareHTTP}
	m.ensureBrandTables()
	return m
}
func (m *Module) Name() string { return "certificate" }
func (m *Module) SetRenewalDeployer(deploy func(context.Context, string) error) {
	m.deployRenewal = deploy
}
func (m *Module) SetRenewalFinished(fn func(certID, siteID, taskID, status string)) {
	m.renewalFinished = fn
}
func (m *Module) SetAlertCleanup(remove func(*gorm.DB, string) error) {
	m.removeAlerts = remove
}
func (m *Module) Routes(g *gin.RouterGroup) {
	r := g.Group("/api/certificates")
	r.GET("", m.list)
	r.POST("", m.importCertificate)
	r.GET("/brands", m.listBrands)
	r.PUT("/brands/:brand", m.saveBrand)
	r.GET("/orders", m.orders)
	r.POST("/orders", m.createOrder)
	r.GET("/orders/:id", m.order)
	r.POST("/orders/:id/complete", m.completeOrder)
	r.POST("/orders/:id/cancel", m.cancelOrder)
	r.POST("/orders/:id/deploy", m.retryDeployment)
	r.GET("/:id", m.detail)
	r.DELETE("/:id", m.delete)
	r.GET("/:id/download", m.download)
}

var errInvalidCertificate = errors.New("invalid certificate")

func fail(c *gin.Context, err error) {
	code := response.System
	if errors.Is(err, errInvalidCertificate) {
		code = response.Invalid
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		code = response.NotFound
	}
	if errors.Is(err, task.ErrBusy) {
		code = response.Conflict
	}
	response.FailError(c, code, err)
}
func view(row store.Certificate) gin.H {
	var domains []string
	_ = json.Unmarshal([]byte(row.Domains), &domains)
	return gin.H{"id": row.ID, "domains": domains, "issuer": row.Issuer, "notBefore": row.NotBefore, "notAfter": row.NotAfter, "source": row.Source, "canRenew": certificateCanRenew(row), "algorithm": certificateAlgorithm(row), "validationMethod": row.ValidationMethod, "email": row.Email, "createdAt": row.CreatedAt}
}

func keyAlgorithm(key any) string {
	switch key := key.(type) {
	case *rsa.PublicKey:
		return fmt.Sprintf("rsa%d", key.N.BitLen())
	case *ecdsa.PublicKey:
		return fmt.Sprintf("ecdsa%d", key.Curve.Params().BitSize)
	default:
		return ""
	}
}

// PublicPEM 只保留证书块，兼容把证书和私钥放在同一文件的旧配置。
func PublicPEM(data []byte) string {
	var public strings.Builder
	for {
		block, rest := pem.Decode(data)
		if block == nil {
			break
		}
		if block.Type == "CERTIFICATE" {
			public.Write(pem.EncodeToMemory(block))
		}
		data = rest
	}
	return public.String()
}
func certificateAlgorithm(row store.Certificate) string {
	if row.Algorithm != "" {
		return row.Algorithm
	}
	// 旧证书在升级前没有算法字段，从已有公开证书读取，无需接触私钥。
	block, _ := pem.Decode([]byte(row.Certificate))
	if block != nil {
		if leaf, err := x509.ParseCertificate(block.Bytes); err == nil {
			return keyAlgorithm(leaf.PublicKey)
		}
	}
	return ""
}

// Store校验证书输入后加密保存私钥；面板与站点共用此证书夹。
func Store(db *gorm.DB, cfg config.Config, cert, key, source, method, email, replaceID string) (store.Certificate, error) {
	var row store.Certificate
	if len(cert) > 1<<20 || len(key) > 64<<10 {
		return row, localize.Wrap("error.certificate_or_private_key_too_large", 0, errInvalidCertificate)
	}
	pair, err := tls.X509KeyPair([]byte(cert), []byte(key))
	if err != nil || len(pair.Certificate) == 0 {
		return row, localize.Wrap("error.certificate_does_not_match_the_private_key", 0, errInvalidCertificate)
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return row, fmt.Errorf("%w: %v", errInvalidCertificate, err)
	}
	now := time.Now().UTC()
	if now.Before(leaf.NotBefore) || !now.Before(leaf.NotAfter) {
		return row, localize.Wrap("error.certificate_not_yet_in_force_or_expired", 0, errInvalidCertificate)
	}
	fingerprint := sha256.Sum256(leaf.Raw)
	digest := hex.EncodeToString(fingerprint[:])
	existingErr := db.First(&row, "fingerprint = ?", digest).Error
	if existingErr != nil && !errors.Is(existingErr, gorm.ErrRecordNotFound) {
		return row, existingErr
	}
	if existingErr == nil && replaceID == "" {
		return row, nil
	}
	if replaceID != "" {
		if existingErr == nil && row.ID != replaceID {
			return row, localize.Error("error.certificates_issued_are_registered_in_other_records")
		}
		if err = db.First(&row, "id = ?", replaceID).Error; err != nil {
			return row, err
		}
	} else {
		row.ID = store.ID()
		row.CreatedAt = now
	}
	names := append([]string{}, leaf.DNSNames...)
	for _, ip := range leaf.IPAddresses {
		names = append(names, ip.String())
	}
	data, _ := json.Marshal(names)
	encrypted, err := store.Encrypt(cfg.AESKey, key)
	if err != nil {
		return row, err
	}
	row.Domains = string(data)
	row.Certificate = PublicPEM([]byte(cert))
	row.KeyEnc = encrypted
	row.Fingerprint = digest
	row.Issuer = leaf.Issuer.CommonName
	row.NotBefore = leaf.NotBefore
	row.NotAfter = leaf.NotAfter
	row.Source = source
	row.Algorithm = keyAlgorithm(leaf.PublicKey)
	row.ValidationMethod = method
	row.Email = email
	row.UpdatedAt = now
	err = db.Save(&row).Error
	return row, err
}
func ReadPEM(db *gorm.DB, cfg config.Config, id string) (cert, key string, err error) {
	var row store.Certificate
	if err = db.First(&row, "id = ?", id).Error; err != nil {
		return "", "", err
	}
	key, err = store.Decrypt(cfg.AESKey, row.KeyEnc)
	return row.Certificate, key, err
}
func (m *Module) list(c *gin.Context) {
	page, size, ok := response.Page(c, 100, 20)
	if !ok {
		return
	}
	q := m.db.Model(&store.Certificate{})
	if keyword := c.Query("keyword"); keyword != "" {
		escaped := strings.NewReplacer("\\", "\\\\", "%", "\\%", "_", "\\_").Replace(keyword)
		q = q.Where("domains LIKE ? ESCAPE '\\'", "%"+escaped+"%")
	}
	if source := c.Query("source"); source != "" {
		if source != "import" && source != "letsencrypt" {
			response.FailEvent(c, response.Invalid, "api.invalid_certificate_source")
			return
		}
		q = q.Where("source = ?", source)
	}
	var total int64
	var rows []store.Certificate
	if err := q.Count(&total).Error; err != nil {
		fail(c, err)
		return
	}
	if err := q.Order("updated_at DESC, created_at DESC, id DESC").Offset((page - 1) * size).Limit(size).Find(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	out := make([]gin.H, 0, len(rows))
	management := c.Query("view") == "management"
	var orders []store.CertificateOrder
	var sites []store.Website
	if management && len(rows) > 0 {
		db := m.db.WithContext(c.Request.Context())
		ids := make([]string, 0, len(rows))
		for _, row := range rows {
			ids = append(ids, row.ID)
		}
		if err := db.Select("id", "certificate_id", "renewal_id", "status").Where("certificate_id IN ? OR renewal_id IN ?", ids, ids).
			Order("created_at DESC, id DESC").Find(&orders).Error; err != nil {
			fail(c, err)
			return
		}
		if err := db.Select("id", "name", "certificate_id", "ssl_bindings").Where("ssl_enabled = ?", true).
			Order("name, id").Find(&sites).Error; err != nil {
			fail(c, err)
			return
		}
	}
	for _, row := range rows {
		item := view(row)
		if row.Source == "letsencrypt" {
			item["brand"] = m.latestOrderBrand(c.Request.Context(), row.ID)
		}
		if management {
			deployed := []string{}
			for _, site := range sites {
				if websiteUsesCertificate(site, row.ID) {
					deployed = append(deployed, site.Name)
				}
			}
			item["deployedSites"] = deployed
			for _, order := range orders {
				if order.CertificateID == row.ID || order.RenewalID == row.ID {
					item["orderStatus"] = order.Status
					break
				}
			}
		}
		out = append(out, item)
	}
	response.OK(c, gin.H{"list": out, "total": total})
}
func (m *Module) importCertificate(c *gin.Context) {
	var in struct {
		Certificate string `json:"certificate"`
		PrivateKey  string `json:"privateKey"`
	}
	if !response.Bind(c, &in) {
		return
	}
	row, err := Store(m.db, m.cfg, in.Certificate, in.PrivateKey, "import", "", "", "")
	if err != nil {
		fail(c, err)
		return
	}
	response.OK(c, view(row))
}
func (m *Module) row(c *gin.Context) (store.Certificate, bool) {
	var row store.Certificate
	if err := m.db.First(&row, "id = ?", c.Param("id")).Error; err != nil {
		fail(c, err)
		return row, false
	}
	return row, true
}
func (m *Module) detail(c *gin.Context) {
	row, ok := m.row(c)
	if !ok {
		return
	}
	out := view(row)
	if row.Source == "letsencrypt" {
		out["brand"] = m.latestOrderBrand(c.Request.Context(), row.ID)
	}
	out["certificate"] = PublicPEM([]byte(row.Certificate))
	out["keyConfigured"] = row.KeyEnc != ""
	if row.KeyEnc != "" && auth.Current(c).IsAdminSession() {
		if key, err := store.Decrypt(m.cfg.AESKey, row.KeyEnc); err == nil {
			out["privateKey"] = key
		}
	}
	c.Header("Cache-Control", "no-store")
	response.OK(c, out)
}
func websiteUsesCertificate(site store.Website, id string) bool {
	if site.CertificateID == id {
		return true
	}
	for _, binding := range site.SSLBindings {
		if binding.CertificateID == id {
			return true
		}
	}
	return false
}

func (m *Module) delete(c *gin.Context) {
	row, ok := m.row(c)
	if !ok {
		return
	}
	var domains []string
	_ = json.Unmarshal([]byte(row.Domains), &domains)
	if len(domains) > 0 {
		c.Set("panel.auditName", strings.Join(domains, ", "))
	}
	release, err := m.tasks.Acquire("certificate:" + row.ID)
	if err != nil {
		fail(c, err)
		return
	}
	defer release()
	var sites []store.Website
	if err = m.db.Select("certificate_id", "ssl_bindings").
		Where("certificate_id = ? OR (ssl_bindings IS NOT NULL AND ssl_bindings <> '[]')", row.ID).
		Find(&sites).Error; err != nil {
		fail(c, err)
		return
	}
	if m.cfg.Current().PanelCertificateID == row.ID || slices.ContainsFunc(sites, func(site store.Website) bool {
		return websiteUsesCertificate(site, row.ID)
	}) {
		response.FailEvent(c, response.Conflict, "api.certificate_deployed_please_replace_or_close_the")
		return
	}
	var pending int64
	if err = m.db.Model(&store.CertificateOrder{}).Where("renewal_id = ? AND status IN ?", row.ID, []string{"creating", "pending", "issuing"}).Count(&pending).Error; err != nil {
		fail(c, err)
		return
	}
	if pending > 0 {
		response.FailEvent(c, response.Conflict, "api.the_certificate_is_being_renewed_please_complete")
		return
	}
	if err = m.db.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		if m.removeAlerts != nil {
			if err := m.removeAlerts(tx, row.ID); err != nil {
				return err
			}
		}
		return tx.Delete(&row).Error
	}); err != nil {
		fail(c, err)
		return
	}
	response.OK(c, nil)
}
func (m *Module) download(c *gin.Context) {
	if !auth.RequireAdminSession(c) {
		return
	}
	row, ok := m.row(c)
	if !ok {
		return
	}
	name := "certificate"
	var site store.Website
	query := m.db.Where(`certificate_id = ? OR EXISTS (
		SELECT 1 FROM json_each(ssl_bindings) AS binding
		WHERE json_extract(binding.value, '$.certificateId') = ?
	)`, row.ID, row.ID).Order("id")
	if id := c.Query("siteId"); id != "" {
		query = query.Where("id = ?", id)
	}
	err := query.First(&site).Error
	if err == nil {
		name = site.Name
	} else if !errors.Is(err, gorm.ErrRecordNotFound) || c.Query("siteId") != "" {
		fail(c, err)
		return
	} else {
		var domains []string
		_ = json.Unmarshal([]byte(row.Domains), &domains)
		if len(domains) > 0 {
			name = domains[0]
		}
	}
	name = strings.NewReplacer("/", "_", "\\", "_", "\r", "_", "\n", "_").Replace(name)
	key, err := store.Decrypt(m.cfg.AESKey, row.KeyEnc)
	if err != nil {
		fail(c, err)
		return
	}
	var data bytes.Buffer
	archive := zip.NewWriter(&data)
	for _, file := range []struct{ name, content string }{{"fullchain.pem", PublicPEM([]byte(row.Certificate))}, {"private.key", key}} {
		header := &zip.FileHeader{Name: file.name, Method: zip.Deflate}
		header.SetMode(0600)
		writer, e := archive.CreateHeader(header)
		if e != nil {
			fail(c, e)
			return
		}
		if _, e = io.WriteString(writer, file.content); e != nil {
			fail(c, e)
			return
		}
	}
	if err = archive.Close(); err != nil {
		fail(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": fmt.Sprintf("%s_ssl_%06d.zip", name, 100000+rand.IntN(900000))}))
	c.Data(http.StatusOK, "application/zip", data.Bytes())
}
