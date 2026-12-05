package plugin

import (
	"context"
	"time"

	"ezpanel/internal/localize"
	"ezpanel/internal/response"
	"ezpanel/internal/task"
	"github.com/gin-gonic/gin"
)

func (m *Module) restoreSiteBackup(c *gin.Context) {
	site, backup := c.Param("site"), c.Param("id")
	if !m.authorizeResource(c, "sites", site) {
		return
	}
	var in struct{ ConfirmName string }
	if !response.Bind(c, &in) {
		return
	}
	if in.ConfirmName == "" {
		response.FailEvent(c, response.Invalid, "api.please_confirm_exactly_the_location_name")
		return
	}
	m.submitManagedAction(c, "site-backup-restore", backup, site, "website:"+site, func(ctx context.Context, log *task.Log) (any, error) {
		ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
		defer cancel()
		src, size, err := m.services.Backups.OpenSiteArchive(ctx, site, backup)
		if err != nil {
			log.Event(localize.New("task.could_not_read_site_archive"))
			return nil, err
		}
		defer src.Close()
		previous, err := m.services.Websites.RestoreSiteFiles(ctx, site, in.ConfirmName, src, size, m.services.Files.ExtractSiteBackup)
		if previous != "" {
			log.Event(localize.New("task.original_site_directory_reserved_in", previous))
		}
		if err != nil {
			log.Error(err)
			return nil, err
		}
		return gin.H{"backupId": backup, "siteId": site}, nil
	})
}

func (m *Module) bindSiteCertificate(c *gin.Context) {
	site := c.Param("site")
	if !m.authorizeResource(c, "sites", site) {
		return
	}
	var in struct {
		CertificateID string
		ForceHTTPS    bool
	}
	if !response.Bind(c, &in) {
		return
	}
	if in.CertificateID == "" {
		response.FailEvent(c, response.Invalid, "api.please_select_an_existing_certificate")
		return
	}
	if !m.authorizeResource(c, "certificates", in.CertificateID) {
		return
	}
	m.submitManagedAction(c, "site-certificate-bind", in.CertificateID, site, "website:"+site, func(ctx context.Context, log *task.Log) (any, error) {
		err := m.services.Websites.BindStoredCertificate(ctx, site, in.CertificateID, in.ForceHTTPS)
		if err != nil {
			log.Error(err)
		}
		return nil, err
	})
}

func (m *Module) renewCertificate(c *gin.Context) {
	id := c.Param("id")
	if !m.authorizeResource(c, "certificates", id) {
		return
	}
	m.submitManagedAction(c, "certificate-renew", id, id, "certificate:"+id, func(ctx context.Context, log *task.Log) (any, error) {
		message, err := m.services.Certificates.RenewPluginCertificate(ctx, id, log)
		if err != nil {
			log.Error(err)
		} else {
			log.Line(message)
		}
		return nil, err
	})
}
