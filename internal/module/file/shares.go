package file

import (
	"archive/zip"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"ezpanel/internal/auth"
	"ezpanel/internal/localize"
	"ezpanel/internal/pathsafe"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"fmt"
	"html"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type FileShare struct {
	Token         string     `gorm:"primaryKey;size:64" json:"token"`
	Name          string     `gorm:"size:255" json:"name"`
	FilePath      string     `gorm:"not null" json:"filePath"`
	FileName      string     `gorm:"not null" json:"fileName"`
	IsDir         bool       `json:"isDir"`
	Identity      string     `json:"-"`
	Code          string     `gorm:"size:32" json:"-"`
	CodeHash      string     `json:"-"`
	CodeEnc       string     `json:"-"`
	HasCode       bool       `gorm:"-" json:"hasCode"`
	NeedsRecreate bool       `gorm:"-" json:"needsRecreate,omitempty"`
	ExpiresAt     *time.Time `json:"expiresAt"`
	MaxDownloads  int        `json:"maxDownloads"`
	DownloadCount int        `json:"downloadCount"`
	CreatedAt     time.Time  `json:"createdAt"`
}

type fileShareDetail struct {
	FileShare
	Code string `json:"code,omitempty"`
}

func (s FileShare) displayName() string {
	if strings.TrimSpace(s.Name) != "" {
		return s.Name
	}
	return s.FileName
}

func (m *Module) RegisterPublicRoutes(r *gin.Engine) {
	r.GET("/share/:token", m.PublicShareHandler)
	r.POST(auth.ShareUnlockPath, m.unlockShare)
	r.GET("/share/:token/download", m.PublicShareDownloadHandler)
	r.GET("/share/:token/archive", m.PublicShareArchiveHandler)
}

func (m *Module) ensureShareTable() error {
	if m.db == nil {
		return localize.Error("error.database_not_initialized")
	}
	return m.db.AutoMigrate(&FileShare{})
}

func generateShareToken() (string, error) {
	var buf [12]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf[:]), nil
}

func (m *Module) listShares(c *gin.Context) {
	if err := m.ensureShareTable(); err != nil {
		response.FailError(c, response.System, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	shares := []FileShare{}
	query := m.db.WithContext(c.Request.Context()).Model(&FileShare{})
	if input := c.Query("path"); input != "" {
		path, err := m.policy.Check(input, false)
		if err != nil {
			fail(c, err)
			return
		}
		query = query.Where("file_path = ?", path)
	}
	if c.Query("active") == "true" {
		query = query.Where("expires_at IS NULL OR expires_at > ?", time.Now().UTC())
	}
	var total int64
	if response.PageRequested(c) {
		page, size, ok := response.Page(c, 100, 8)
		if !ok {
			return
		}
		if query.Count(&total).Error != nil {
			response.FailEvent(c, response.System, "api.failed_to_get_share_list")
			return
		}
		query = query.Offset((page - 1) * size).Limit(size)
	}
	if err := query.Order("created_at DESC, token DESC").Find(&shares).Error; err != nil {
		response.FailEvent(c, response.System, "api.failed_to_get_share_list")
		return
	}
	for i := range shares {
		shares[i].HasCode = shares[i].CodeHash != ""
		shares[i].NeedsRecreate = shares[i].Identity == "" || shares[i].Identity == "-"
		if shares[i].Name == "" {
			shares[i].Name = shares[i].FileName
		}
	}
	response.OK(c, gin.H{"list": shares, "total": max(total, int64(len(shares)))})
}

func (m *Module) shareDetail(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	var share FileShare
	err := m.db.WithContext(c.Request.Context()).First(&share, "token = ?", c.Param("token")).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		response.FailEvent(c, response.NotFound, "api.share_link_does_not_exist")
		return
	}
	if err != nil {
		response.FailEvent(c, response.System, "api.failed_to_get_share_list")
		return
	}
	share.HasCode = share.CodeHash != ""
	share.NeedsRecreate = share.Identity == "" || share.Identity == "-"
	share.Name = share.displayName()
	detail := fileShareDetail{FileShare: share}
	if share.CodeEnc != "" {
		detail.Code, err = store.Decrypt(m.cfg.Current().AESKey, share.CodeEnc)
		if err != nil {
			response.FailEvent(c, response.System, "api.failed_to_get_share_list")
			return
		}
	}
	response.OK(c, detail)
}

func (m *Module) markSharedEntries(ctx context.Context, rows []Entry) {
	if len(rows) == 0 || m.db == nil {
		return
	}
	paths := make([]string, len(rows))
	for i := range rows {
		paths[i] = rows[i].Path
	}
	var shared []string
	if err := m.db.WithContext(ctx).Model(&FileShare{}).
		Where("file_path IN ? AND (expires_at IS NULL OR expires_at > ?)", paths, time.Now().UTC()).
		Distinct().Pluck("file_path", &shared).Error; err != nil {
		return
	}
	set := make(map[string]bool, len(shared))
	for _, path := range shared {
		set[path] = true
	}
	for i := range rows {
		rows[i].Shared = set[rows[i].Path]
	}
}

func (m *Module) createShare(c *gin.Context) {
	if err := m.ensureShareTable(); err != nil {
		response.FailError(c, response.System, err)
		return
	}
	var req struct {
		Path         string `json:"path"`
		Name         string `json:"name"`
		Code         string `json:"code"`
		ExpireDays   *int   `json:"expireDays"`
		ExpireHours  int    `json:"expireHours"`
		MaxDownloads int    `json:"maxDownloads"`
	}
	if !response.Bind(c, &req) {
		return
	}
	path, err := m.policy.Check(req.Path, false)
	if err != nil {
		fail(c, err)
		return
	}
	file, info, err := m.openShareObject(path)
	if errors.Is(err, errShareOutsideRoots) {
		response.FailError(c, response.Invalid, err)
		return
	}
	if err != nil {
		fail(c, err)
		return
	}
	defer file.Close()
	fileName := filepath.Base(path)
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = fileName
	}
	if len([]rune(name)) > 255 {
		response.FailEvent(c, response.Invalid, "api.share_name_cannot_exceed_255_characters")
		return
	}
	code := strings.TrimSpace(req.Code)
	if len(code) > 32 {
		response.FailEvent(c, response.Invalid, "api.the_extraction_code_cannot_exceed_32_bits")
		return
	}
	if req.MaxDownloads < 0 {
		req.MaxDownloads = 0
	}
	token, err := generateShareToken()
	if err != nil {
		response.FailEvent(c, response.System, "api.failed_to_generate_shared_links")
		return
	}
	var expiresAt *time.Time
	if req.ExpireDays != nil {
		if *req.ExpireDays < 0 {
			response.FailEvent(c, response.Invalid, "api.valid_period_parameter_invalid")
			return
		}
		if *req.ExpireDays > 0 {
			t := time.Now().Add(time.Duration(*req.ExpireDays) * 24 * time.Hour)
			expiresAt = &t
		}
	} else if req.ExpireHours > 0 {
		t := time.Now().Add(time.Duration(req.ExpireHours) * time.Hour)
		expiresAt = &t
	}
	share := FileShare{
		Token:        token,
		Name:         name,
		FilePath:     path,
		FileName:     fileName,
		IsDir:        info.IsDir(),
		Identity:     shareIdentity(info),
		ExpiresAt:    expiresAt,
		MaxDownloads: req.MaxDownloads,
		CreatedAt:    time.Now(),
	}
	if code != "" {
		share.CodeHash = m.shareMAC("code", token, code)
		share.HasCode = true
		share.CodeEnc, err = store.Encrypt(m.cfg.Current().AESKey, code)
		if err != nil {
			response.FailEvent(c, response.System, "api.failed_to_save_shared_link")
			return
		}
	}
	if err := m.db.Create(&share).Error; err != nil {
		response.FailEvent(c, response.System, "api.failed_to_save_shared_link")
		return
	}
	setAudit(c, "share-create", "audit.file.created_share", path, share.displayName())
	c.Header("Cache-Control", "no-store")
	response.OK(c, fileShareDetail{FileShare: share, Code: code})
}

func (m *Module) deleteShare(c *gin.Context) {
	if err := m.ensureShareTable(); err != nil {
		response.FailError(c, response.System, err)
		return
	}
	token := strings.TrimSpace(c.Param("token"))
	if token == "" {
		response.FailEvent(c, response.Invalid, "api.invalid_share_identifier")
		return
	}
	var share FileShare
	var remaining int64
	err := m.db.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		result := tx.Clauses(clause.Returning{Columns: []clause.Column{{Name: "file_path"}}}).
			Delete(&share, "token = ?", token)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		return tx.Model(&FileShare{}).
			Where("file_path = ? AND (expires_at IS NULL OR expires_at > ?)", share.FilePath, time.Now().UTC()).
			Count(&remaining).Error
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		response.FailEvent(c, response.NotFound, "api.share_link_does_not_exist")
		return
	}
	if err != nil {
		response.FailEvent(c, response.System, "api.unshare_sharing_failed")
		return
	}
	setAudit(c, "share-delete", "audit.file.removed_share", token)
	response.OK(c, gin.H{"filePath": share.FilePath, "shared": remaining > 0})
}

func (m *Module) findPublicShare(c *gin.Context) (*FileShare, bool) {
	c.Header("Cache-Control", "no-store")
	c.Header("Referrer-Policy", "no-referrer")
	if m.db == nil {
		renderShareMessage(c, http.StatusServiceUnavailable, "share.service_not_available_for_the_time_being", "share.database_not_initialized")
		return nil, false
	}
	token := strings.TrimSpace(c.Param("token"))
	if token == "" {
		renderShareMessage(c, http.StatusNotFound, "share.link_invalid", "share.no_corresponding_document_sharing_found")
		return nil, false
	}
	var share FileShare
	if err := m.db.First(&share, "token = ?", token).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			renderShareMessage(c, http.StatusNotFound, "share.sharing_does_not_exist", "share.the_shared_link_does_not_exist_or")
			return nil, false
		}
		renderShareMessage(c, http.StatusInternalServerError, "share.query_failed", "share.could_not_read_the_share_record")
		return nil, false
	}

	if share.ExpiresAt != nil && time.Now().After(*share.ExpiresAt) {
		renderShareMessage(c, http.StatusGone, "share.sharing_expired", "share.this_document_shares_links_that_have_exceeded")
		return nil, false
	}
	if share.MaxDownloads > 0 && share.DownloadCount >= share.MaxDownloads {
		renderShareMessage(c, http.StatusGone, "share.full_downloads", "share.this_document_has_reached_the_maximum_number")
		return nil, false
	}

	return &share, true
}

func (m *Module) loadPublicShare(c *gin.Context, showCodeForm bool) (*FileShare, *os.File, os.FileInfo, bool) {
	share, ok := m.findPublicShare(c)
	if !ok {
		return nil, nil, nil, false
	}
	// 旧记录只有路径，升级时无法验证它仍指向原分享对象。
	if share.Identity == "" || share.Identity == "-" {
		renderShareMessage(c, http.StatusGone, "share.sharing_needs_to_be_recreated", "share.please_contact_the_sharer_for_a_new")
		return nil, nil, nil, false
	}
	if share.CodeHash != "" && !m.shareUnlocked(c, share) {
		if showCodeForm {
			renderShareCodeForm(c, share.displayName(), share.Token, share.IsDir, "")
		} else {
			renderShareMessage(c, http.StatusForbidden, "share.sharing_is_not_unlocked", "share.please_open_the_shared_front_page_and")
		}
		return nil, nil, nil, false
	}
	file, info, err := m.openShareObject(share.FilePath)
	if err != nil {
		renderShareMessage(c, http.StatusNotFound, "share.file_is_not_accessible", "share.the_original_file_or_directory_has_been")
		return nil, nil, nil, false
	}
	if share.Identity != shareIdentity(info) || share.IsDir != info.IsDir() {
		file.Close()
		renderShareMessage(c, http.StatusGone, "share.sharing_objectives_changed", "share.ask_the_person_who_shared_this_item")
		return nil, nil, nil, false
	}
	return share, file, info, true
}

func serveShareFile(c *gin.Context, file *os.File, info os.FileInfo, name string) {
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`, sanitizeASCIIFilename(name), url.PathEscape(name)))
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Security-Policy", "sandbox; default-src 'none'")
	http.ServeContent(c.Writer, c.Request, name, info.ModTime(), file)
}

func (m *Module) PublicShareHandler(c *gin.Context) {
	share, target, info, ok := m.loadPublicShare(c, true)
	if !ok {
		return
	}
	defer target.Close()
	if !info.IsDir() {
		if m.consumeShareDownload(c, share.Token) {
			serveShareFile(c, target, info, share.FileName)
		}
		return
	}
	files, err := m.collectSharedDirFiles(c.Request.Context(), share.FilePath, pathsafe.DirectoryTree{Root: target}, false)
	if err != nil {
		renderShareMessage(c, http.StatusInternalServerError, "share.reading_directory_failed", "share.could_not_read_the_shared_directory")
		return
	}
	renderShareDirPage(c, *share, files)
}

func (m *Module) PublicShareDownloadHandler(c *gin.Context) {
	share, target, info, ok := m.loadPublicShare(c, false)
	if !ok {
		return
	}
	defer target.Close()
	if !info.IsDir() {
		if m.consumeShareDownload(c, share.Token) {
			serveShareFile(c, target, info, share.FileName)
		}
		return
	}
	rel := c.Query("file")
	if !fs.ValidPath(rel) || rel == "." || m.checkSharePath(filepath.Join(share.FilePath, rel)) != nil {
		renderShareMessage(c, http.StatusForbidden, "share.invalid_file_path", "share.target_file_is_either_protected_or_path")
		return
	}
	file, err := (pathsafe.DirectoryTree{Root: target}).Open(rel)
	if err != nil {
		renderShareMessage(c, http.StatusNotFound, "share.file_does_not_exist", "share.the_requested_document_does_not_exist")
		return
	}
	defer file.Close()
	finfo, err := file.Stat()
	if err != nil || !finfo.Mode().IsRegular() {
		renderShareMessage(c, http.StatusNotFound, "share.file_does_not_exist", "share.the_requested_document_does_not_exist")
		return
	}
	if m.consumeShareDownload(c, share.Token) {
		serveShareFile(c, file.(*os.File), finfo, filepath.Base(rel))
	}
}

func (m *Module) PublicShareArchiveHandler(c *gin.Context) {
	share, target, info, ok := m.loadPublicShare(c, false)
	if !ok {
		return
	}
	defer target.Close()
	if !info.IsDir() {
		renderShareMessage(c, http.StatusBadRequest, "share.unsupported_package_downloads", "share.only_directory_sharing_supports_one_type_of")
		return
	}

	release := m.shareControl.beginArchive(share.Token)
	if release == nil {
		c.Header("Retry-After", "5")
		renderShareMessage(c, http.StatusTooManyRequests, "share.packing_up", "share.please_try_again_at_a_later_stage")
		return
	}
	defer release()

	root := pathsafe.DirectoryTree{Root: target}
	items, err := m.collectSharedDirFiles(c.Request.Context(), share.FilePath, root, true)
	if errors.Is(err, errShareArchiveLimit) {
		renderShareMessage(c, http.StatusRequestEntityTooLarge, "share.the_directory_exceeded_the_packing_limit", "share.a_single_click_package_supports_up_to")
		return
	}
	if err != nil {
		renderShareMessage(c, http.StatusInternalServerError, "share.reading_directory_failed", "share.could_not_read_the_shared_directory")
		return
	}

	if !m.consumeShareDownload(c, share.Token) {
		return
	}

	displayName := share.displayName()
	safeASCII := sanitizeASCIIFilename(displayName)
	c.Header("Content-Type", "application/zip")
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.zip"; filename*=UTF-8''%s`, safeASCII, url.PathEscape(displayName+".zip")))
	c.Status(http.StatusOK)

	zw := zip.NewWriter(c.Writer)
	for _, item := range items {
		if c.Request.Context().Err() != nil {
			return
		}
		f, err := root.Open(item.RelPath)
		if err != nil {
			continue
		}
		fi, err := f.Stat()
		if err != nil || !fi.Mode().IsRegular() || fi.Size() != item.Size {
			_ = f.Close()
			continue
		}
		hdr, err := zip.FileInfoHeader(fi)
		if err != nil {
			_ = f.Close()
			continue
		}
		hdr.Name = item.RelPath
		hdr.Method = zip.Deflate
		w, err := zw.CreateHeader(hdr)
		if err == nil {
			_, err = io.CopyN(w, f, item.Size)
		}
		_ = f.Close()
		if err != nil {
			panic(http.ErrAbortHandler)
		}
	}
	if err := zw.Close(); err != nil {
		panic(http.ErrAbortHandler)
	}
}

const (
	shareArchiveMaxBytes = 500 << 20
	shareMaxFiles        = 1000
)

var errShareArchiveLimit = localize.Error("error.share_directory_exceeding_packing_limit")

type sharedFileItem struct {
	RelPath string
	Size    int64
	ModTime time.Time
}

func (m *Module) collectSharedDirFiles(ctx context.Context, root string, tree pathsafe.DirectoryTree, archive bool) ([]sharedFileItem, error) {
	items := make([]sharedFileItem, 0)
	var total int64
	err := fs.WalkDir(tree, ".", func(p string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			if p == "." {
				return err
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if checkErr := m.checkSharePath(filepath.Join(root, p)); checkErr != nil {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		fi, infoErr := fs.Stat(tree, p)
		if infoErr != nil || !fi.Mode().IsRegular() {
			return nil
		}
		if archive && (len(items) >= shareMaxFiles || fi.Size() > shareArchiveMaxBytes-total) {
			return errShareArchiveLimit
		}
		total += fi.Size()
		items = append(items, sharedFileItem{
			RelPath: p,
			Size:    fi.Size(),
			ModTime: fi.ModTime(),
		})
		if !archive && len(items) >= shareMaxFiles {
			return filepath.SkipAll
		}
		return nil
	})
	sort.Slice(items, func(i, j int) bool {
		return items[i].RelPath < items[j].RelPath
	})
	return items, err
}

func sanitizeASCIIFilename(name string) string {
	var b strings.Builder
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			b.WriteRune(r)
		}
	}
	out := strings.Trim(b.String(), ".")
	if out == "" {
		return "share"
	}
	return out
}

func formatShareSize(size int64) string {
	const unit = 1024
	if size < unit {
		return fmt.Sprintf("%d B", size)
	}
	div, exp := int64(unit), 0
	for n := size / unit; n >= unit && exp < 4; n /= unit {
		div *= unit
		exp++
	}
	units := []string{"KB", "MB", "GB", "TB", "PB"}
	return fmt.Sprintf("%.2f %s", float64(size)/float64(div), units[exp])
}

func renderShareDirPage(c *gin.Context, share FileShare, files []sharedFileItem) {
	displayName := share.displayName()
	locale := localize.FromRequest(c.Request)
	expiryText := locale.Render(localize.New("panel.never_expires"))
	if share.ExpiresAt != nil {
		expiryText = locale.Render(localize.New("panel.expires_on", fmt.Sprintf("%s", share.ExpiresAt.Local().Format("2006-01-02 15:04"))))
	}
	archiveHref := fmt.Sprintf("/share/%s/archive", url.PathEscape(share.Token))

	var rows strings.Builder
	if len(files) == 0 {
		rows.WriteString(`<tr><td colspan="4" class="empty">` + html.EscapeString(locale.Render(localize.New("panel.this_directory_has_no_files_available_for"))) + `</td></tr>`)
	} else {
		for _, item := range files {
			dlHref := fmt.Sprintf("/share/%s/download?file=%s", url.PathEscape(share.Token), url.QueryEscape(item.RelPath))
			rows.WriteString(fmt.Sprintf(
				`<tr><td class="name" title="%s">%s</td><td class="size">%s</td><td class="time">%s</td><td class="op"><a class="btn-dl" href="%s">%s</a></td></tr>`,
				html.EscapeString(item.RelPath),
				html.EscapeString(item.RelPath),
				html.EscapeString(formatShareSize(item.Size)),
				html.EscapeString(item.ModTime.Local().Format("2006-01-02 15:04")),
				html.EscapeString(dlHref),
				html.EscapeString(locale.Render(localize.New("panel.download"))),
			))
		}
	}

	body := fmt.Sprintf(`<!DOCTYPE html>
<html lang="%s">
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width,initial-scale=1" />
<title>%s - %s</title>
<style>
*{box-sizing:border-box}
body{margin:0;min-height:100vh;padding:24px 16px;background:#f5f7fa;font-family:-apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,sans-serif;color:#1f2937}
.wrap{max-width:860px;margin:0 auto;background:#fff;border-radius:12px;box-shadow:0 8px 24px rgba(15,23,42,.08);overflow:hidden}
.header{display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:12px;padding:20px 24px;border-bottom:1px solid #eef0f4}
.title{margin:0;font-size:18px;font-weight:600;word-break:break-all}
.meta{margin-top:4px;font-size:13px;color:#6b7280}
.btn-primary{display:inline-flex;align-items:center;gap:6px;padding:9px 16px;border-radius:8px;background:#1677ff;color:#fff;text-decoration:none;font-size:14px;font-weight:500;white-space:nowrap}
.btn-primary:hover{background:#4096ff}
.table-wrap{overflow-x:auto}
table{width:100%%;border-collapse:collapse;font-size:14px}
th,td{padding:12px 16px;text-align:left;border-bottom:1px solid #f0f2f5}
th{background:#fafbfc;color:#4b5563;font-weight:500;font-size:13px}
td.name{word-break:break-all}
td.size,th.size{white-space:nowrap;width:110px;text-align:right;color:#4b5563}
td.time,th.time{white-space:nowrap;width:160px;color:#6b7280}
td.op,th.op{white-space:nowrap;width:90px;text-align:right}
.btn-dl{display:inline-block;padding:4px 12px;border-radius:6px;border:1px solid #d1d5db;color:#1677ff;text-decoration:none;font-size:13px}
.btn-dl:hover{border-color:#1677ff;background:#f0f7ff}
.empty{text-align:center;color:#9ca3af;padding:32px 16px}
@media (max-width:640px){.header{padding:16px}th,td{padding:10px 12px}th.time,td.time{display:none}}
</style>
</head>
<body>
<div class="wrap">
<div class="header">
<div>
<h1 class="title">%s</h1>
<div class="meta">%s · %s</div>
</div>
<a class="btn-primary" href="%s">%s</a>
</div>
<div class="table-wrap">
<table>
<thead><tr><th>%s</th><th class="size">%s</th><th class="time">%s</th><th class="op">%s</th></tr></thead>
<tbody>%s</tbody>
</table>
</div>
</div>
</body>
</html>`,
		string(locale),
		html.EscapeString(displayName),
		html.EscapeString(locale.Render(localize.New("panel.file_share"))),
		html.EscapeString(displayName),
		html.EscapeString(expiryText),
		html.EscapeString(locale.Render(localize.New("panel.files", fmt.Sprintf("%d", len(files))))),
		html.EscapeString(archiveHref),
		html.EscapeString(locale.Render(localize.New("panel.download_zip"))),
		html.EscapeString(locale.Render(localize.New("panel.file_name"))),
		html.EscapeString(locale.Render(localize.New("panel.size"))),
		html.EscapeString(locale.Render(localize.New("panel.modified"))),
		html.EscapeString(locale.Render(localize.New("panel.actions"))),
		rows.String(),
	)
	c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(body))
}

func renderShareMessage(c *gin.Context, status int, title, desc string) {
	locale := localize.FromRequest(c.Request)
	title, desc = locale.Render(localize.New(title)), locale.Render(localize.New(desc))
	body := fmt.Sprintf(`<!DOCTYPE html>
<html lang="%s">
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width,initial-scale=1" />
<title>%s - %s</title>
<style>
body{margin:0;min-height:100vh;display:flex;align-items:center;justify-content:center;background:#f5f7fa;font-family:-apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,sans-serif;color:#1f2937}
.card{background:#fff;border-radius:12px;padding:32px;max-width:400px;width:90%%;box-shadow:0 8px 24px rgba(15,23,42,.08);text-align:center}
h1{margin:0 0 12px;font-size:20px}
p{margin:0;color:#6b7280;font-size:14px;line-height:1.6}
</style>
</head>
<body><div class="card"><h1>%s</h1><p>%s</p></div></body>
</html>`, string(locale), html.EscapeString(title), html.EscapeString(locale.Render(localize.New("panel.file_share"))), html.EscapeString(title), html.EscapeString(desc))
	c.Data(status, "text/html; charset=utf-8", []byte(body))
}

func renderShareCodeForm(c *gin.Context, displayName, token string, isDir bool, errMsg string) {
	// 允许浏览器为同源 POST 表单发送真实 Origin，跨站仍不发送 Referer。
	c.Header("Referrer-Policy", "same-origin")
	locale := localize.FromRequest(c.Request)
	errBlock := ""
	if errMsg != "" {
		errBlock = fmt.Sprintf(`<div class="err">%s</div>`, html.EscapeString(locale.Render(localize.New(errMsg))))
	}
	btnText := "share.download_file"
	if isDir {
		btnText = "share.view_files"
	}
	body := fmt.Sprintf(`<!DOCTYPE html>
<html lang="%s">
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width,initial-scale=1" />
<title>%s - %s</title>
<style>
body{margin:0;min-height:100vh;display:flex;align-items:center;justify-content:center;background:#f5f7fa;font-family:-apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,sans-serif;color:#1f2937}
.card{background:#fff;border-radius:12px;padding:32px;max-width:420px;width:90%%;box-shadow:0 8px 24px rgba(15,23,42,.08)}
h1{margin:0 0 8px;font-size:18px}
.file{margin:0 0 20px;color:#4b5563;font-size:14px;word-break:break-all}
form{display:flex;gap:8px}
input{flex:1;padding:10px 12px;border:1px solid #d1d5db;border-radius:8px;font-size:14px;outline:none}
input:focus{border-color:#1677ff;box-shadow:0 0 0 2px rgba(22,119,255,.15)}
button{padding:10px 18px;border:none;border-radius:8px;background:#1677ff;color:#fff;font-size:14px;cursor:pointer}
button:hover{background:#4096ff}
.err{margin-top:12px;color:#dc2626;font-size:13px}
</style>
</head>
<body>
<div class="card">
<h1>%s</h1>
<p class="file">%s: %s</p>
<form method="POST" action="/share/%s/unlock">
<input type="text" name="code" placeholder="%s" autofocus required />
<button type="submit">%s</button>
</form>
%s
</div>
</body>
</html>`, string(locale), html.EscapeString(locale.Render(localize.New("panel.access_shared_files"))), html.EscapeString(displayName),
		html.EscapeString(locale.Render(localize.New("panel.enter_the_access_code"))), html.EscapeString(locale.Render(localize.New("panel.shared_file"))),
		html.EscapeString(displayName), html.EscapeString(url.PathEscape(token)),
		html.EscapeString(locale.Render(localize.New("panel.access_code"))), html.EscapeString(locale.Render(localize.New(btnText))), errBlock)
	c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(body))
}
