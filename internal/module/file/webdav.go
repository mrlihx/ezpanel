package file

import (
	"errors"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"ezpanel/internal/auth"
	"ezpanel/internal/pathsafe"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

type webDAVShare struct {
	PasswordEnc  string    `json:"-"`
	Remark       string    `json:"remark"`
	PasswordHash string    `json:"-"`
	DirectoryID  string    `json:"-"`
	ID           string    `json:"id" gorm:"primaryKey"`
	UserID       uint      `json:"-" gorm:"index"`
	Directory    string    `json:"directory"`
	Origin       string    `json:"origin"`
	URL          string    `json:"url"`
	Auth         bool      `json:"auth"`
	Username     string    `json:"username"`
	UploadMiB    int64     `json:"uploadMiB"`
	CreatedAt    time.Time `json:"createdAt"`
}

func (webDAVShare) TableName() string { return "panel_webdav_shares" }

func (m *Module) webDAVRoutes(r *gin.RouterGroup) {
	r.GET("/webdav", m.listWebDAV)
	r.POST("/webdav", m.saveWebDAV)
	r.GET("/webdav/:id", m.webDAVDetails)
	r.PUT("/webdav/:id", m.saveWebDAV)
	r.DELETE("/webdav/:id", m.deleteWebDAV)
}

func (m *Module) webDAVForUser(c *gin.Context) *gorm.DB {
	q := m.db.WithContext(c.Request.Context()).Model(&webDAVShare{})
	session := auth.Current(c)
	if !session.IsAdminSession() {
		q = q.Where("user_id = ?", session.User.ID)
	}
	return q
}

func (m *Module) listWebDAV(c *gin.Context) {
	page, size, ok := response.Page(c, 100, 10)
	if !ok {
		return
	}
	q := m.webDAVForUser(c)
	var total int64
	var rows []webDAVShare
	if err := q.Count(&total).Error; err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	if err := q.Order("created_at DESC, id DESC").Offset((page - 1) * size).Limit(size).Find(&rows).Error; err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	response.OK(c, gin.H{"list": rows, "total": total})
}

func webDAVOrigin(raw, scheme string) (string, bool) {
	value := strings.TrimSpace(raw)
	if !strings.Contains(value, "://") {
		value = scheme + "://" + value
	}
	u, err := url.Parse(value)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" ||
		u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" ||
		strings.HasSuffix(u.Host, ":") || strings.Contains(u.Host, "%") {
		return "", false
	}
	if port := u.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return "", false
		}
		u.Host = net.JoinHostPort(u.Hostname(), strconv.Itoa(n))
	}
	u.Host = strings.ToLower(u.Host)
	if u.Scheme == "https" && u.Port() == "443" || u.Scheme == "http" && u.Port() == "80" {
		u.Host = strings.TrimSuffix(u.Host, ":"+u.Port())
	}
	u.Path = ""
	return u.String(), true
}

func (m *Module) webDAVDirectory(directory string) (string, error) {
	real, err := m.policy.Check(directory, false)
	if err != nil {
		return "", err
	}
	if err := m.policy.CheckTree(real); err != nil {
		return "", err
	}
	install, err := filepath.EvalSymlinks(m.cfg.InstallDir)
	if err != nil {
		return "", err
	}
	if pathsafe.Contains(install, real) || pathsafe.Contains(real, install) {
		return "", pathsafe.ErrProtected
	}
	return real, nil
}

func (m *Module) webDAVDetails(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	row, ok := m.editableWebDAV(c)
	if !ok {
		return
	}
	var password string
	if row.Auth && row.PasswordEnc != "" {
		var err error
		password, err = store.Decrypt(m.cfg.Current().AESKey, row.PasswordEnc)
		if err != nil {
			response.Fail(c, response.Internal, "")
			return
		}
	}
	response.OK(c, gin.H{"share": row, "password": password})
}

func (m *Module) editableWebDAV(c *gin.Context) (webDAVShare, bool) {
	var row webDAVShare
	err := m.webDAVForUser(c).First(&row, "id = ?", c.Param("id")).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		response.FailEvent(c, response.NotFound, "api.webdav_share_not_found")
		return row, false
	}
	if err != nil {
		response.Fail(c, response.Internal, "")
		return row, false
	}
	if row.Auth && !auth.RequireAdminSession(c) {
		return row, false
	}
	return row, true
}

func (m *Module) saveWebDAV(c *gin.Context) {
	var in struct {
		Directory  string `json:"directory"`
		Remark     string `json:"remark" binding:"max=255"`
		Domain     string `json:"domain"`
		Auth       bool   `json:"auth"`
		Username   string `json:"username"`
		Password   string `json:"password"`
		UploadMiB  int64  `json:"uploadMiB"`
		SSLEnabled *bool  `json:"sslEnabled"`
	}
	if !response.Bind(c, &in) {
		return
	}
	editing := c.Param("id") != ""
	session := auth.Current(c)
	row := webDAVShare{ID: store.ID(), UserID: session.User.ID}
	if editing {
		existing, ok := m.editableWebDAV(c)
		if !ok {
			return
		}
		row = existing
		in.Auth = row.Auth
		if in.UploadMiB == 0 {
			in.UploadMiB = row.UploadMiB
		}
		if in.SSLEnabled != nil && !auth.RequireAdminSession(c) {
			return
		}
	} else {
		scheme := "http"
		if in.Auth {
			scheme = "https"
		}
		origin, ok := webDAVOrigin(in.Domain, scheme)
		if !ok || len(origin) > 512 {
			response.FailEvent(c, response.Invalid, "api.webdav_invalid_domain")
			return
		}
		row.Origin = origin
		row.URL = origin + "/webdav/" + row.ID + "/"
	}
	real, err := m.webDAVDirectory(in.Directory)
	if err != nil {
		response.FailEvent(c, response.Invalid, "api.webdav_invalid_directory")
		return
	}
	if in.Auth && !auth.RequireAdminSession(c) {
		return
	}
	if !in.Auth && m.checkSharePath(real) != nil {
		response.FailEvent(c, response.Invalid, "api.webdav_invalid_public_directory")
		return
	}
	info, err := os.Stat(real)
	if err != nil || !info.IsDir() {
		response.FailEvent(c, response.Invalid, "api.webdav_invalid_directory")
		return
	}
	if in.UploadMiB == 0 {
		in.UploadMiB = 100
	}
	if in.UploadMiB < 1 || in.UploadMiB > 10240 {
		response.FailEvent(c, response.Invalid, "api.webdav_invalid_upload_limit")
		return
	}
	row.Directory, row.DirectoryID = real, shareIdentity(info)
	row.Auth, row.UploadMiB, row.Remark = in.Auth, in.UploadMiB, strings.TrimSpace(in.Remark)
	if in.Auth {
		if in.Username == "" || len(in.Username) > 128 || strings.ContainsAny(in.Username, ":\r\n\x00") ||
			((in.Password != "" || !editing) && (len(in.Password) < 8 || len(in.Password) > 72)) {
			response.FailEvent(c, response.Invalid, "api.webdav_invalid_credentials")
			return
		}
		if in.Password != "" {
			hash, err := bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.DefaultCost)
			if err != nil {
				response.Fail(c, response.Internal, "")
				return
			}
			row.PasswordHash = string(hash)
			row.PasswordEnc, err = store.Encrypt(m.cfg.Current().AESKey, in.Password)
			if err != nil {
				response.Fail(c, response.Internal, "")
				return
			}
		}
		row.Username = in.Username
	}
	if m.webDAV == nil {
		response.FailEvent(c, response.System, "api.webdav_openresty_required")
		return
	}
	if editing {
		fields := []string{"Directory", "DirectoryID", "Username", "Remark", "UploadMiB"}
		if in.Password != "" && row.Auth {
			fields = append(fields, "PasswordHash", "PasswordEnc")
		}
		update := func(db *gorm.DB, address string) error {
			result := db.Model(&row).Select(fields).Updates(&row)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected == 0 {
				return gorm.ErrRecordNotFound
			}
			if address != "" {
				row.Origin = address
				row.URL = address + "/webdav/" + row.ID + "/"
			}
			return nil
		}
		var err error
		if in.SSLEnabled != nil {
			err = m.webDAV.setSSL(c.Request.Context(), row.ID, *in.SSLEnabled, update)
		} else {
			err = update(m.db.WithContext(c.Request.Context()), "")
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			response.FailEvent(c, response.NotFound, "api.webdav_share_not_found")
			return
		}
		if err != nil {
			response.FailError(c, response.System, err)
			return
		}
		m.webDAV.locks.Delete(row.ID)
		c.Set("panel.auditResource", row.ID)
		response.OK(c, row)
		return
	}
	err = m.webDAV.create(c.Request.Context(), row, func() error {
		return m.db.WithContext(c.Request.Context()).Create(&row).Error
	})
	if err != nil {
		response.FailError(c, response.System, err)
		return
	}
	c.Set("panel.auditResource", row.ID)
	response.OK(c, row)
}

func (m *Module) deleteWebDAV(c *gin.Context) {
	id := c.Param("id")
	var share webDAVShare
	err := m.webDAVForUser(c).First(&share, "id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		response.FailEvent(c, response.NotFound, "api.webdav_share_not_found")
		return
	}
	if err != nil || m.webDAV == nil {
		response.Fail(c, response.Internal, "")
		return
	}
	err = m.webDAV.remove(c.Request.Context(), share.Origin, func() error {
		return m.db.WithContext(c.Request.Context()).Delete(&share).Error
	})
	if err != nil {
		response.FailError(c, response.System, err)
		return
	}
	m.webDAV.locks.Delete(id)
	c.Set("panel.auditResource", id)
	response.OK(c, nil)
}
