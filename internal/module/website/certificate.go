package website

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"ezpanel/internal/localize"
	certificates "ezpanel/internal/module/certificate"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
)

// BindStoredCertificate 只绑定证书夹中覆盖站点全部域名的证书，调用方持有网站任务锁。
func (m *Module) BindStoredCertificate(ctx context.Context, siteID, certificateID string, forceHTTPS bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	var row store.Website
	if err := m.db.WithContext(ctx).Take(&row, "id = ?", siteID).Error; err != nil {
		return err
	}
	cert, key, err := certificates.ReadPEM(m.db, m.cfg, certificateID)
	if err != nil {
		return err
	}
	if _, err := certificate(cert, key, websiteDomains(row)); err != nil {
		return err
	}
	row.CertificateID, row.SSLEnabled, row.ForceHTTPS, row.SSLAllowMismatch = certificateID, true, forceHTTPS, false
	if err := m.validateSites(row); err != nil {
		return err
	}
	return m.change(ctx, row, false, &cert, &key, func() error { return m.db.Save(&row).Error })
}

func (m *Module) checkSSL(c *gin.Context) {
	var in struct {
		CertificateID string `json:"certificateId"`
	}
	if !response.Bind(c, &in) {
		return
	}
	row, ok := m.row(c)
	if !ok {
		return
	}
	cert, key, err := certificates.ReadPEM(m.db, m.cfg, in.CertificateID)
	if err != nil {
		failure(c, err)
		return
	}
	leaf, err := certificate(cert, key, nil)
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	response.OK(c, gin.H{"uncoveredDomains": uncoveredDomains(leaf, websiteDomains(row))})
}

// 仅替换当前仍绑定此证书的站点，沿用站点配置检查与失败回滚。
func (m *Module) ApplyRenewedCertificate(ctx context.Context, id string) error {
	var sites []store.Website
	if err := m.db.Where("ssl_enabled = ?", true).Order("id").Find(&sites).Error; err != nil {
		return err
	}
	cert, key, err := certificates.ReadPEM(m.db, m.cfg, id)
	if err != nil {
		return err
	}
	block, _ := pem.Decode([]byte(cert))
	if block == nil {
		return localize.Error("error.certificate_chain_or_private_key_is_invalid")
	}
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return err
	}
	var failures []error
	for _, site := range sites {
		if site.CertificateID != id && !slices.ContainsFunc(site.SSLBindings, func(binding store.SSLBinding) bool {
			return binding.CertificateID == id
		}) {
			continue
		}
		err := func() error {
			release, err := m.tasks.Acquire("website:" + site.ID)
			if err != nil {
				return err
			}
			defer release()
			m.mu.Lock()
			defer m.mu.Unlock()
			if err = m.db.First(&site, "id = ?", site.ID).Error; err != nil {
				return err
			}
			if !site.SSLEnabled {
				return nil
			}
			var bindings []string
			if len(site.SSLBindings) == 0 && site.CertificateID == id {
				bindings = append(bindings, "")
			}
			for i := range site.SSLBindings {
				if site.SSLBindings[i].CertificateID == id {
					bindings = append(bindings, site.SSLBindings[i].ID)
					site.SSLBindings[i].ExpireAt = leaf.NotAfter.UTC()
				}
			}
			if len(bindings) == 0 {
				return nil
			}
			err = m.changeWithCertificates(ctx, site, false, bindings, &cert, &key, func() error {
				return m.db.Select("ssl_bindings").Save(&site).Error
			})
			entry := store.OpLog{
				Module: "website", Action: "audit.website.deployed_renewed_certificate", ResourceID: site.ID, Phase: "completed",
				Target:  localize.AppendDetails(localize.EncodeAudit("audit.website.deployed_renewed_certificate", site.Name), []localize.Event{localize.New("audit.website.domains", strings.Join(websiteDomains(site), ", ")), localize.New("audit.website.certificate", id)}),
				Success: err == nil, CreatedAt: time.Now().UTC(),
			}
			if err != nil {
				entry.ErrorCode = response.System
			}
			if auditErr := m.db.Create(&entry).Error; auditErr != nil {
				slog.Warn("runtime.failed_to_renew_visa_book_operation_log", "site", site.ID, "error", auditErr)
			}
			return err
		}()
		if err != nil {
			failures = append(failures, localize.Wrap("error.site", 1, fmt.Sprintf("%s", site.Name), err))
		}
	}
	return errors.Join(failures...)
}
