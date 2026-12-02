package file

import (
	"archive/zip"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"ezpanel/internal/auth"
	"ezpanel/internal/response"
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
)

type FileShare struct {
	Token         string     `gorm:"primaryKey;size:64" json:"token"`
	Name          string     `gorm:"size:255" json:"name"`
	FilePath      string     `gorm:"not null" json:"filePath"`
	FileName      string     `gorm:"not null" json:"fileName"`
	IsDir         bool       `json:"isDir"`
	Code          string     `gorm:"size:32" json:"-"`
	CodeHash      string     `json:"-"`
	HasCode       bool       `gorm:"-" json:"hasCode"`
	ExpiresAt     *time.Time `json:"expiresAt"`
	MaxDownloads  int        `json:"maxDownloads"`
	DownloadCount int        `json:"downloadCount"`
	CreatedAt     time.Time  `json:"createdAt"`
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
		return errors.New("数据库未初始化")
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
		response.Fail(c, response.System, err.Error())
		return
	}
	shares := []FileShare{}
	query := m.db.Order("created_at desc")
	if input := c.Query("path"); input != "" {
		path, err := m.policy.Check(input, false)
		if err != nil {
			fail(c, err)
			return
		}
		query = query.Where("file_path = ?", path)
	}
	if err := query.Find(&shares).Error; err != nil {
		response.Fail(c, response.System, "获取分享列表失败")
		return
	}
	for i := range shares {
		shares[i].HasCode = shares[i].CodeHash != ""
		if shares[i].Name == "" {
			shares[i].Name = shares[i].FileName
		}
	}
	response.OK(c, gin.H{"list": shares})
}

func (m *Module) createShare(c *gin.Context) {
	if err := m.ensureShareTable(); err != nil {
		response.Fail(c, response.System, err.Error())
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
	info, err := os.Stat(path)
	if err != nil {
		fail(c, err)
		return
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		response.Fail(c, response.Invalid, "仅支持分享普通文件或目录")
		return
	}
	fileName := filepath.Base(path)
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = fileName
	}
	if len([]rune(name)) > 255 {
		response.Fail(c, response.Invalid, "分享名称不能超过255个字符")
		return
	}
	code := strings.TrimSpace(req.Code)
	if len(code) > 32 {
		response.Fail(c, response.Invalid, "提取码不能超过32位")
		return
	}
	if req.MaxDownloads < 0 {
		req.MaxDownloads = 0
	}
	token, err := generateShareToken()
	if err != nil {
		response.Fail(c, response.System, "生成分享链接失败")
		return
	}
	var expiresAt *time.Time
	if req.ExpireDays != nil {
		if *req.ExpireDays < 0 {
			response.Fail(c, response.Invalid, "有效期参数无效")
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
		ExpiresAt:    expiresAt,
		MaxDownloads: req.MaxDownloads,
		CreatedAt:    time.Now(),
	}
	if code != "" {
		share.CodeHash = m.shareMAC("code", token, code)
		share.HasCode = true
	}
	if err := m.db.Create(&share).Error; err != nil {
		response.Fail(c, response.System, "保存分享链接失败")
		return
	}
	setAudit(c, "share-create", fmt.Sprintf("创建分享 %s (%s)", path, share.displayName()))
	response.OK(c, struct {
		FileShare
		Code string `json:"code,omitempty"`
	}{share, code})
}

func (m *Module) deleteShare(c *gin.Context) {
	if err := m.ensureShareTable(); err != nil {
		response.Fail(c, response.System, err.Error())
		return
	}
	token := strings.TrimSpace(c.Param("token"))
	if token == "" {
		response.Fail(c, response.Invalid, "无效的分享标识")
		return
	}
	res := m.db.Delete(&FileShare{}, "token = ?", token)
	if res.Error != nil {
		response.Fail(c, response.System, "撤销分享失败")
		return
	}
	if res.RowsAffected == 0 {
		response.Fail(c, response.NotFound, "分享链接不存在")
		return
	}
	setAudit(c, "share-delete", fmt.Sprintf("关闭分享 %s", token))
	response.OK(c, nil)
}

func (m *Module) findPublicShare(c *gin.Context) (*FileShare, bool) {
	c.Header("Cache-Control", "no-store")
	c.Header("Referrer-Policy", "no-referrer")
	if m.db == nil {
		renderShareMessage(c, http.StatusServiceUnavailable, "服务暂不可用", "数据库未初始化")
		return nil, false
	}
	token := strings.TrimSpace(c.Param("token"))
	if token == "" {
		renderShareMessage(c, http.StatusNotFound, "链接无效", "未找到对应的文件分享。")
		return nil, false
	}
	var share FileShare
	if err := m.db.First(&share, "token = ?", token).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			renderShareMessage(c, http.StatusNotFound, "分享不存在", "该分享链接不存在或已被撤销。")
			return nil, false
		}
		renderShareMessage(c, http.StatusInternalServerError, "查询失败", "无法读取分享记录。")
		return nil, false
	}

	if share.ExpiresAt != nil && time.Now().After(*share.ExpiresAt) {
		renderShareMessage(c, http.StatusGone, "分享已过期", "该文件分享链接已超过有效期。")
		return nil, false
	}
	if share.MaxDownloads > 0 && share.DownloadCount >= share.MaxDownloads {
		renderShareMessage(c, http.StatusGone, "下载次数已满", "该文件分享链接已达到最大下载次数限制。")
		return nil, false
	}

	return &share, true
}

func (m *Module) loadPublicShare(c *gin.Context, showCodeForm bool) (*FileShare, string, os.FileInfo, bool) {
	share, ok := m.findPublicShare(c)
	if !ok {
		return nil, "", nil, false
	}
	if share.CodeHash != "" && !m.shareUnlocked(c, share) {
		if showCodeForm {
			renderShareCodeForm(c, share.displayName(), share.Token, share.IsDir, "")
		} else {
			renderShareMessage(c, http.StatusForbidden, "分享尚未解锁", "请先打开分享首页并输入提取码。")
		}
		return nil, "", nil, false
	}

	checkedPath, err := m.policy.Check(share.FilePath, false)
	if err != nil {
		renderShareMessage(c, http.StatusForbidden, "无法访问文件", "目标文件受保护或路径无效。")
		return nil, "", nil, false
	}
	info, err := os.Stat(checkedPath)
	if err != nil || (!info.IsDir() && !info.Mode().IsRegular()) {
		renderShareMessage(c, http.StatusNotFound, "文件不存在", "原文件或目录已被移动或删除。")
		return nil, "", nil, false
	}
	return share, checkedPath, info, true
}

func (m *Module) PublicShareHandler(c *gin.Context) {
	share, checkedPath, info, ok := m.loadPublicShare(c, true)
	if !ok {
		return
	}

	if !info.IsDir() {
		if !m.consumeShareDownload(c, share.Token) {
			return
		}
		c.FileAttachment(checkedPath, share.FileName)
		return
	}

	files, err := m.collectSharedDirFiles(c.Request.Context(), checkedPath, false)
	if err != nil {
		renderShareMessage(c, http.StatusInternalServerError, "读取目录失败", "无法读取分享目录内容。")
		return
	}
	renderShareDirPage(c, *share, files)
}

func (m *Module) PublicShareDownloadHandler(c *gin.Context) {
	share, checkedPath, info, ok := m.loadPublicShare(c, false)
	if !ok {
		return
	}
	if !info.IsDir() {
		if !m.consumeShareDownload(c, share.Token) {
			return
		}
		c.FileAttachment(checkedPath, share.FileName)
		return
	}

	rel := c.Query("file")
	targetPath, err := resolveSharedSubfile(checkedPath, rel)
	if err != nil {
		renderShareMessage(c, http.StatusForbidden, "无效文件路径", "不允许访问分享目录之外的路径。")
		return
	}
	if _, err := m.policy.Check(targetPath, false); err != nil {
		renderShareMessage(c, http.StatusForbidden, "无法访问文件", "目标文件受保护或路径无效。")
		return
	}
	finfo, err := os.Stat(targetPath)
	if err != nil || !finfo.Mode().IsRegular() {
		renderShareMessage(c, http.StatusNotFound, "文件不存在", "请求的文件不存在。")
		return
	}

	if !m.consumeShareDownload(c, share.Token) {
		return
	}
	c.FileAttachment(targetPath, filepath.Base(targetPath))
}

func (m *Module) PublicShareArchiveHandler(c *gin.Context) {
	share, checkedPath, info, ok := m.loadPublicShare(c, false)
	if !ok {
		return
	}
	if !info.IsDir() {
		renderShareMessage(c, http.StatusBadRequest, "不支持打包下载", "仅目录分享支持一键打包下载。")
		return
	}

	release := m.shareControl.beginArchive(share.Token)
	if release == nil {
		c.Header("Retry-After", "5")
		renderShareMessage(c, http.StatusTooManyRequests, "打包繁忙", "请稍后再试，或单独下载文件。")
		return
	}
	defer release()

	items, err := m.collectSharedDirFiles(c.Request.Context(), checkedPath, true)
	if errors.Is(err, errShareArchiveLimit) {
		renderShareMessage(c, http.StatusRequestEntityTooLarge, "目录超出打包限制", "一键打包最多支持 1000 个文件、压缩前合计 500 MiB。请单独下载文件或拆分目录。")
		return
	}
	if err != nil {
		renderShareMessage(c, http.StatusInternalServerError, "读取目录失败", "无法读取分享目录内容。")
		return
	}

	root, err := os.OpenRoot(checkedPath)
	if err != nil {
		renderShareMessage(c, http.StatusNotFound, "目录不可访问", "分享目录已移动或不可读取。")
		return
	}
	defer root.Close()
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

var errShareArchiveLimit = errors.New("分享目录超出打包限制")

type sharedFileItem struct {
	RelPath string
	Size    int64
	ModTime time.Time
}

func (m *Module) collectSharedDirFiles(ctx context.Context, root string, archive bool) ([]sharedFileItem, error) {
	items := make([]sharedFileItem, 0)
	var total int64
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if _, checkErr := m.policy.Check(p, false); checkErr != nil {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		fi, infoErr := d.Info()
		if infoErr != nil || !fi.Mode().IsRegular() {
			return nil
		}
		rel, relErr := filepath.Rel(root, p)
		if relErr != nil {
			return nil
		}
		if archive && (len(items) >= shareMaxFiles || fi.Size() > shareArchiveMaxBytes-total) {
			return errShareArchiveLimit
		}
		total += fi.Size()
		items = append(items, sharedFileItem{
			RelPath: filepath.ToSlash(rel),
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

func resolveSharedSubfile(root, rel string) (string, error) {
	if rel == "" || strings.ContainsRune(rel, 0) {
		return "", errors.New("无效的文件路径")
	}
	if strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, "\\") {
		return "", errors.New("无效的文件路径")
	}
	cleaned := filepath.Clean(filepath.FromSlash(rel))
	if cleaned == "." || cleaned == ".." || filepath.IsAbs(cleaned) || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
		return "", errors.New("无效的文件路径")
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	joined := filepath.Join(realRoot, cleaned)
	realTarget, err := filepath.EvalSymlinks(joined)
	if err != nil {
		return "", err
	}
	relCheck, err := filepath.Rel(realRoot, realTarget)
	if err != nil || relCheck == "." || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) {
		return "", errors.New("路径越界")
	}
	return realTarget, nil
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
	expiryText := "永久有效"
	if share.ExpiresAt != nil {
		expiryText = "有效期至 " + share.ExpiresAt.Local().Format("2006-01-02 15:04")
	}
	archiveHref := fmt.Sprintf("/share/%s/archive", url.PathEscape(share.Token))

	var rows strings.Builder
	if len(files) == 0 {
		rows.WriteString(`<tr><td colspan="4" class="empty">该目录暂无可下载的文件</td></tr>`)
	} else {
		for _, item := range files {
			dlHref := fmt.Sprintf("/share/%s/download?file=%s", url.PathEscape(share.Token), url.QueryEscape(item.RelPath))
			rows.WriteString(fmt.Sprintf(
				`<tr><td class="name" title="%s">%s</td><td class="size">%s</td><td class="time">%s</td><td class="op"><a class="btn-dl" href="%s">下载</a></td></tr>`,
				html.EscapeString(item.RelPath),
				html.EscapeString(item.RelPath),
				html.EscapeString(formatShareSize(item.Size)),
				html.EscapeString(item.ModTime.Local().Format("2006-01-02 15:04")),
				html.EscapeString(dlHref),
			))
		}
	}

	body := fmt.Sprintf(`<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width,initial-scale=1" />
<title>%s - 文件分享</title>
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
<div class="meta">%s · 共 %d 个文件</div>
</div>
<a class="btn-primary" href="%s">一键打包下载</a>
</div>
<div class="table-wrap">
<table>
<thead><tr><th>文件名</th><th class="size">大小</th><th class="time">修改时间</th><th class="op">操作</th></tr></thead>
<tbody>%s</tbody>
</table>
</div>
</div>
</body>
</html>`,
		html.EscapeString(displayName),
		html.EscapeString(displayName),
		html.EscapeString(expiryText),
		len(files),
		html.EscapeString(archiveHref),
		rows.String(),
	)
	c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(body))
}

func renderShareMessage(c *gin.Context, status int, title, desc string) {
	body := fmt.Sprintf(`<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width,initial-scale=1" />
<title>%s - 文件分享</title>
<style>
body{margin:0;min-height:100vh;display:flex;align-items:center;justify-content:center;background:#f5f7fa;font-family:-apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,sans-serif;color:#1f2937}
.card{background:#fff;border-radius:12px;padding:32px;max-width:400px;width:90%%;box-shadow:0 8px 24px rgba(15,23,42,.08);text-align:center}
h1{margin:0 0 12px;font-size:20px}
p{margin:0;color:#6b7280;font-size:14px;line-height:1.6}
</style>
</head>
<body><div class="card"><h1>%s</h1><p>%s</p></div></body>
</html>`, html.EscapeString(title), html.EscapeString(title), html.EscapeString(desc))
	c.Data(status, "text/html; charset=utf-8", []byte(body))
}

func renderShareCodeForm(c *gin.Context, displayName, token string, isDir bool, errMsg string) {
	errBlock := ""
	if errMsg != "" {
		errBlock = fmt.Sprintf(`<div class="err">%s</div>`, html.EscapeString(errMsg))
	}
	btnText := "下载文件"
	if isDir {
		btnText = "查看文件"
	}
	body := fmt.Sprintf(`<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width,initial-scale=1" />
<title>提取文件 - %s</title>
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
<h1>请输入提取码</h1>
<p class="file">分享：%s</p>
<form method="POST" action="/share/%s/unlock">
<input type="text" name="code" placeholder="输入提取码" autofocus required />
<button type="submit">%s</button>
</form>
%s
</div>
</body>
</html>`, html.EscapeString(displayName), html.EscapeString(displayName), html.EscapeString(url.PathEscape(token)), btnText, errBlock)
	c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(body))
}
