package file

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"ezpanel/internal/auth"
	"ezpanel/internal/config"
	"ezpanel/internal/localize"
	"ezpanel/internal/pathsafe"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"ezpanel/internal/task"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"
)

type Module struct {
	transferMu   sync.Mutex
	maintenance  *maintenanceWindow
	db           *gorm.DB
	cfg          config.Config
	policy       *pathsafe.Policy
	tasks        *task.Manager
	auth         *auth.Service
	rename       func(string, string) error
	remove       func(context.Context, string) error
	shareControl publicShareControl
	mcpPort      func() int
	webDAV       *webDAVRuntime
}

func (m *Module) SetMCPPort(port func() int) { m.mcpPort = port }

func New(db *gorm.DB, cfg config.Config, tasks *task.Manager, a *auth.Service) (*Module, error) {
	p, e := pathsafe.New(cfg.InstallDir)
	if e != nil {
		return nil, e
	}
	if e = os.MkdirAll(filepath.Join(cfg.Layout().TrashDir(), "files"), 0700); e != nil {
		return nil, e
	}
	if db != nil {
		if e = db.AutoMigrate(&FileShare{}, &webDAVShare{}); e != nil {
			return nil, e
		}
	}
	m := &Module{
		maintenance: &maintenanceWindow{}, db: db, cfg: cfg,
		policy: p, tasks: tasks, auth: a, rename: os.Rename, remove: removeTree,
	}
	if db != nil {
		if err := m.migrateShareCodes(); err != nil {
			return nil, err
		}
	}
	return m, nil
}
func isNonAdminRestrictedPath(raw string) bool {
	if !filepath.IsAbs(raw) {
		return false
	}
	clean := filepath.Clean(raw)
	resolved, err := filepath.EvalSymlinks(clean)
	if err != nil {
		// 若目标尚不存在，尝试解析最近的已存在父目录。
		cur := clean
		for {
			parent := filepath.Dir(cur)
			if parent == cur {
				resolved = clean
				break
			}
			if r, perr := filepath.EvalSymlinks(parent); perr == nil {
				rel, rerr := filepath.Rel(parent, clean)
				if rerr == nil {
					resolved = filepath.Join(r, rel)
				} else {
					resolved = clean
				}
				break
			}
			cur = parent
		}
	}
	for _, root := range []string{"/etc", "/root", "/proc", "/sys", "/dev", "/boot", "/run", "/var/run", "/var/lib/docker", "/var/lib/containerd", "/private/etc", "/private/var/run"} {
		if pathsafe.Contains(root, resolved) || pathsafe.Contains(root, clean) {
			return true
		}
	}
	return false
}

func checkJSONPaths(v any) bool {
	switch x := v.(type) {
	case string:
		return isNonAdminRestrictedPath(x)
	case []any:
		for _, item := range x {
			if checkJSONPaths(item) {
				return true
			}
		}
	case map[string]any:
		for _, val := range x {
			if checkJSONPaths(val) {
				return true
			}
		}
	}
	return false
}

func (m *Module) guardNonAdminSystemPaths(c *gin.Context) {
	if auth.Current(c).IsAdminSession() {
		c.Next()
		return
	}
	for _, vals := range c.Request.URL.Query() {
		for _, v := range vals {
			if isNonAdminRestrictedPath(v) {
				fail(c, pathsafe.ErrProtected)
				c.Abort()
				return
			}
		}
	}
	ct := strings.ToLower(c.GetHeader("Content-Type"))
	if strings.Contains(ct, "application/json") && c.Request.Body != nil {
		raw, err := io.ReadAll(io.LimitReader(c.Request.Body, 4<<20))
		c.Request.Body = io.NopCloser(bytes.NewReader(raw))
		if err == nil && len(raw) > 0 {
			var payload any
			if json.Unmarshal(raw, &payload) == nil && checkJSONPaths(payload) {
				fail(c, pathsafe.ErrProtected)
				c.Abort()
				return
			}
		}
	}
	c.Next()
}

func (m *Module) Name() string { return "file" }
func (m *Module) Routes(g *gin.RouterGroup) {
	r := g.Group("/api/files", func(c *gin.Context) { auth.RequireFileSession(c) }, m.guardNonAdminSystemPaths)
	m.webDAVRoutes(r)
	r.Use(m.streamSession)
	r.GET("/protection", m.fileProtection)
	r.PUT("/protection", m.setFileProtection)
	r.GET("/list", m.interactive((*Module).list, false))
	r.GET("/directories", m.interactive((*Module).list, false))
	r.GET("/properties", m.interactive((*Module).properties, false))
	r.GET("/size", m.directorySize)
	r.POST("/size", m.directorySize)
	r.PUT("/remark", m.interactive((*Module).saveRemark, true))
	r.GET("/content", m.interactive((*Module).content, false))
	r.PUT("/content", m.interactive((*Module).save, true))
	r.POST("/create", m.interactive((*Module).create, true))
	r.POST("/rename", m.interactive((*Module).renameFile, true))
	r.POST("/transfer/preview", m.interactive((*Module).transfer, true))
	m.nodeTransferRoutes(r)
	r.POST("/copy", m.interactive((*Module).transfer, true))
	r.POST("/move", m.interactive((*Module).transfer, true))
	r.POST("/delete", m.interactive((*Module).delete, true))
	r.POST("/chmod", m.interactive((*Module).permissions, true))
	r.POST("/chown", m.interactive((*Module).permissions, true))
	r.POST("/upload", m.interactive((*Module).upload, true))
	r.POST("/uploads", m.interactive((*Module).beginUpload, true))
	r.PATCH("/uploads/:id", m.interactive((*Module).appendUpload, true))
	r.POST("/uploads/:id/finish", m.interactive((*Module).finishUpload, true))
	r.POST("/remote", m.interactive((*Module).remote, true))
	r.GET("/download", m.interactive((*Module).download, false))
	r.HEAD("/download", m.interactive((*Module).download, false))
	r.GET("/preview", m.interactive((*Module).previewFile, false))
	r.HEAD("/preview", m.interactive((*Module).previewFile, false))
	r.GET("/sqlite/tables", m.interactive((*Module).sqliteTables, false))
	r.GET("/sqlite/rows", m.interactive((*Module).sqliteRows, false))
	r.POST("/compress", m.interactive((*Module).compress, true))
	r.POST("/extract", m.interactive((*Module).extract, true))
	r.GET("/search", m.interactive((*Module).search, false))
	r.GET("/content-search", m.interactive((*Module).searchContent, false))
	r.GET("/workspace", m.workspace)
	r.PUT("/workspace", m.saveWorkspace)
	r.GET("/identities", m.identities)
	r.GET("/trash/config", m.trashConfig)
	r.PUT("/trash/config", m.setTrashConfig)
	r.GET("/trash", m.trashList)
	r.POST("/trash/restore", m.interactive((*Module).restore, true))
	r.DELETE("/trash", m.purge)
	r.POST("/trash/empty", m.empty)
	r.GET("/disk-usage", m.diskUsage)
	r.POST("/diff", m.interactive((*Module).diffFiles, false))
	r.GET("/shares", m.listShares)
	r.GET("/shares/:token", m.shareDetail)
	r.POST("/shares", m.createShare)
	r.DELETE("/shares/:token", m.deleteShare)
	r.GET("/oplogs", m.listOpLogs)
}
func fail(c *gin.Context, e error) {
	code, event := errorResult(e)
	response.FailMessage(c, code, event)
}
func errorResult(e error) (int, localize.Event) {
	if event, ok := localize.ErrorEvent(e); ok {
		switch event.Code {
		case "error.the_path_must_be_absolute", "error.1_to_100_items_per_batch", "error.you_can_t_select_a_parent_and":
			return response.Invalid, event
		case "error.could_not_write_metadata_the_data_is", "error.could_not_delete_the_original_check_both":
			return response.System, event
		}
	}
	switch {
	case e == nil:
		return 0, localize.New("file.success")
	case errors.Is(e, pathsafe.ErrProtected):
		return response.Forbidden, localize.New("file.protected_path")
	case errors.Is(e, errArchivePassword),
		errors.Is(e, errArchiveAlgorithm),
		errors.Is(e, errArchiveFormat),
		errors.Is(e, errArchiveChecksum),
		errors.Is(e, errArchiveEncoding),
		errors.Is(e, errArchivePath),
		errors.Is(e, errArchiveEscape),
		errors.Is(e, errArchiveSpecial),
		errors.Is(e, errArchiveToolMissing):
		return response.Invalid, localize.New("file.error_detail", e)
	case errors.Is(e, errConflict), os.IsExist(e):
		return response.Conflict, localize.New("file.already_exists")
	case os.IsNotExist(e):
		return response.NotFound, localize.New("file.not_found")
	case errors.Is(e, errLimit):
		return response.TooLarge, localize.New("file.limit_exceeded")
	case os.IsPermission(e):
		return response.Forbidden, localize.New("file.permission_denied")
	case errors.Is(e, context.Canceled), errors.Is(e, context.DeadlineExceeded):
		return response.System, localize.New("file.interrupted")
	default:
		return response.System, localize.New("file.operation_failed")
	}
}
func (m *Module) submit(c *gin.Context, action string, targets []string, op func(context.Context, string) error) {
	session := auth.Current(c)
	ip := ""
	if m.auth != nil {
		ip = m.auth.ClientIP(c)
	}
	auditEvent, _ := c.Get("panel.auditEvent")
	targetEvent, _ := auditEvent.(localize.Event)
	id, e := m.tasks.Submit(task.Meta{Module: "file", Action: action, Target: strings.Join(targets, ", "), TargetEvent: targetEvent, Username: session.User.Username, IP: ip}, func(parent context.Context, log *task.Log) (any, error) {
		ctx, cancel := context.WithTimeout(parent, time.Hour)
		defer cancel()
		result := task.BatchResult{Results: make([]task.ItemResult, 0, len(targets))}
		for _, target := range targets {
			e := ctx.Err()
			if e == nil {
				e = op(ctx, target)
			}
			code, event := errorResult(e)
			item := task.ItemResult{Target: target, Code: code, Msg: localize.Encode(event)}
			switch {
			case errors.Is(e, ErrTransferSkipped):
				event = localize.New("file.transfer_skipped")
				item.Code, item.Msg, item.Skipped = 0, localize.Encode(event), true
				result.SkippedCount++
			case e != nil:
				result.FailedCount++
			default:
				result.SuccessCount++
			}
			result.Results = append(result.Results, item)
			log.Event(localize.New("file.task_result", target, event))
		}
		return result, nil
	})
	if e != nil {
		fail(c, e)
		return
	}
	c.Set("panel.taskSubmitted", true)
	response.OK(c, gin.H{"taskId": id})
}
func (m *Module) list(c *gin.Context) {
	page, size, ok := response.Page(c, 500, 100)
	if !ok {
		return
	}
	key, order := c.DefaultQuery("sort", "name"), c.DefaultQuery("order", "asc")
	if key != "name" && key != "size" && key != "mtime" || order != "asc" && order != "desc" {
		response.FailEvent(c, response.Invalid, "api.sorting_parameter_invalid")
		return
	}
	path, e := m.policy.List(c.Query("path"))
	if e != nil {
		fail(c, e)
		return
	}
	entries, e := os.ReadDir(path)
	if e != nil {
		fail(c, e)
		return
	}
	infos := make([]os.FileInfo, 0, len(entries))
	directoriesOnly := strings.HasSuffix(c.FullPath(), "/directories")
	keyword := strings.ToLower(c.Query("keyword"))
	extension := c.Query("extension")
	for _, v := range entries {
		if directoriesOnly && (!v.IsDir() || !strings.Contains(strings.ToLower(v.Name()), keyword)) {
			continue
		}
		if !directoriesOnly && extension != "" && !v.IsDir() && filepath.Ext(v.Name()) != extension {
			continue
		}
		info, e := v.Info()
		if e != nil {
			if os.IsNotExist(e) {
				continue
			}
			fail(c, e)
			return
		}
		infos = append(infos, info)
	}
	sort.Slice(infos, func(i, j int) bool {
		a, b := infos[i], infos[j]
		if a.IsDir() != b.IsDir() {
			return a.IsDir()
		}
		cmp := strings.Compare(a.Name(), b.Name())
		if key == "size" && !a.IsDir() && a.Size() != b.Size() {
			if a.Size() < b.Size() {
				cmp = -1
			} else {
				cmp = 1
			}
		}
		if key == "mtime" && !a.ModTime().Equal(b.ModTime()) {
			cmp = a.ModTime().Compare(b.ModTime())
		}
		if order == "desc" {
			return cmp > 0
		}
		return cmp < 0
	})
	// 定位时复用列表排序和分页，确保返回页包含目标文件。
	if focus := c.Query("focus"); focus != "" && !directoriesOnly {
		for i, info := range infos {
			if info.Name() == focus {
				page = i/size + 1
				break
			}
		}
	}
	total := len(infos)
	start := total
	if page-1 <= total/size {
		start = min((page-1)*size, total)
	}
	end := min(start+size, total)
	rows := make([]Entry, 0, end-start)
	for _, info := range infos[start:end] {
		rows = append(rows, m.entry(filepath.Join(path, info.Name()), info))
	}
	if e := m.loadRemarks(rows, localize.FromRequest(c.Request)); e != nil {
		fail(c, e)
		return
	}
	if c.Query("include_shares") == "true" {
		m.markSharedEntries(c.Request.Context(), rows)
	}
	response.OK(c, gin.H{"list": rows, "total": total, "path": path, "page": page, "readOnly": m.readOnly(path), "maintenanceUntil": c.GetInt64("panel.fileMaintenanceUntil")})
}
func (m *Module) content(c *gin.Context) {
	path, e := m.policy.Check(c.Query("path"), false)
	if e != nil {
		fail(c, e)
		return
	}
	info, e := os.Stat(path)
	if e != nil {
		fail(c, e)
		return
	}
	if !info.Mode().IsRegular() || info.Size() > textLimit {
		response.FailEvent(c, response.Forbidden, "api.this_file_cannot_be_edited_please_download")
		return
	}
	f, e := os.Open(path)
	if e != nil {
		fail(c, e)
		return
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, textLimit+1))
	if e != nil {
		fail(c, e)
		return
	}
	if len(b) > textLimit || !utf8.Valid(b) || strings.ContainsRune(string(b), 0) {
		response.FailEvent(c, response.Forbidden, "api.for_non_utf_8_text_or_more")
		return
	}
	response.OK(c, gin.H{"content": string(b), "readOnly": m.readOnly(path)})
}

func (m *Module) readOnly(path string) bool {
	if !m.policy.InInstall(path) {
		return false
	}
	_, err := m.policy.Check(path, true)
	return errors.Is(err, pathsafe.ErrProtected)
}
func (m *Module) save(c *gin.Context) {
	var r struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if !response.Bind(c, &r) {
		return
	}
	c.Set("panel.auditName", r.Path)
	if len(r.Content) > textLimit {
		response.FailEvent(c, response.TooLarge, "api.text_cannot_exceed_2mib")
		return
	}
	if !utf8.ValidString(r.Content) || strings.ContainsRune(r.Content, 0) {
		response.FailEvent(c, response.Invalid, "api.only_utf_8_text_is_supported")
		return
	}
	if _, e := m.policy.CheckLink(r.Path, true); e != nil {
		fail(c, e)
		return
	}
	if _, e := os.Lstat(r.Path); e != nil {
		fail(c, e)
		return
	}
	if e := m.atomic(c.Request.Context(), r.Path, strings.NewReader(r.Content), true, textLimit, 0755); e != nil {
		fail(c, e)
		return
	}
	setAudit(c, "save", "audit.file.saved", r.Path)
	response.OK(c, nil)
}
func (m *Module) create(c *gin.Context) {
	var r struct {
		Path string `json:"path"`
		Type string `json:"type"`
	}
	if !response.Bind(c, &r) {
		return
	}
	c.Set("panel.auditName", r.Path)
	if r.Type != "file" && r.Type != "dir" {
		response.FailEvent(c, response.Invalid, "api.invalid_type")
		return
	}
	p, e := m.policy.CheckLink(r.Path, true)
	if e != nil {
		fail(c, e)
		return
	}
	if r.Type == "dir" {
		e = os.Mkdir(p, 0755)
		if e == nil {
			_ = os.Chmod(p, 0755)
			inheritParentOwner(p)
		}
		if e == nil {
			e = os.Chmod(p, 0755)
		}
	} else {
		var f *os.File
		f, e = os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0755)
		if e == nil {
			// 显式设置，避免面板进程的 umask 改变新建项权限。
			e = f.Chmod(0755)
			e = errors.Join(e, f.Close())
		}
	}
	if e != nil {
		fail(c, e)
		return
	}
	if r.Type == "dir" {
		setAudit(c, "create-dir", "audit.file.created_directory", p)
	} else {
		setAudit(c, "create-file", "audit.file.created_file", p)
	}
	response.OK(c, nil)
}
func (m *Module) renameFile(c *gin.Context) {
	var r struct {
		Path    string `json:"path"`
		NewName string `json:"newName"`
	}
	if !response.Bind(c, &r) {
		return
	}
	c.Set("panel.auditName", r.Path)
	if !nameValid(r.NewName) {
		response.FailEvent(c, response.Invalid, "api.the_name_must_be_a_single_file")
		return
	}
	p, e := m.policy.CheckLink(r.Path, true)
	if e != nil {
		fail(c, e)
		return
	}
	if m.policy.InInstall(p) {
		if e = m.policy.CheckTree(p); e != nil {
			fail(c, e)
			return
		}
	}
	dst, e := m.policy.CheckLink(filepath.Join(filepath.Dir(p), r.NewName), true)
	if e != nil {
		fail(c, e)
		return
	}
	if _, e = os.Lstat(dst); !os.IsNotExist(e) {
		fail(c, errConflict)
		return
	}
	if e = os.Rename(p, dst); e != nil {
		fail(c, e)
		return
	}
	if e = m.moveRemarks(p, dst); e != nil {
		response.FailEvent(c, response.System, "api.the_file_has_been_renamed_but_the")
		return
	}
	setAudit(c, "rename", "audit.file.renamed", p, dst)
	response.OK(c, nil)
}
func (m *Module) search(c *gin.Context) {
	p, e := m.policy.Check(c.Query("path"), false)
	if e != nil {
		fail(c, e)
		return
	}
	keyword := c.Query("keyword")
	if keyword == "" {
		response.FailEvent(c, response.Invalid, "api.please_enter_a_filename")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()
	rows := []Entry{}
	truncated := false
	e = filepath.Walk(p, func(path string, info os.FileInfo, e error) error {
		if e != nil {
			return e
		}
		if ctx.Err() != nil || len(rows) >= 500 {
			truncated = true
			return filepath.SkipAll
		}
		if _, e := m.policy.Check(path, false); e != nil {
			if info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		for _, v := range []string{"/proc", "/sys", "/dev"} {
			if pathsafe.Contains(v, path) {
				if info.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
		}
		if path != p && strings.Contains(strings.ToLower(info.Name()), strings.ToLower(keyword)) {
			rows = append(rows, m.entry(path, info))
		}
		return nil
	})
	if e != nil {
		fail(c, e)
		return
	}
	if e := m.loadRemarks(rows, localize.FromRequest(c.Request)); e != nil {
		fail(c, e)
		return
	}
	if c.Query("include_shares") == "true" {
		m.markSharedEntries(c.Request.Context(), rows)
	}
	response.OK(c, gin.H{"list": rows, "truncated": truncated, "readOnly": m.readOnly(p), "maintenanceUntil": c.GetInt64("panel.fileMaintenanceUntil")})
}
func (m *Module) permissions(c *gin.Context) {
	var r struct {
		Paths     []string `json:"paths"`
		Mode      string   `json:"mode"`
		Owner     string   `json:"owner"`
		Group     string   `json:"group"`
		Recursive bool     `json:"recursive"`
	}
	if !response.Bind(c, &r) {
		return
	}
	paths, e := m.sources(r.Paths, true)
	if e != nil {
		fail(c, e)
		return
	}
	uid, gid := -1, -1
	var mode uint64
	chmod := strings.HasSuffix(c.FullPath(), "chmod")
	if chmod {
		if len(r.Mode) != 4 || r.Mode[0] != '0' {
			response.FailEvent(c, response.Invalid, "api.permissions_must_range_from_10_000_to")
			return
		}
		mode, e = strconv.ParseUint(r.Mode, 8, 9)
	} else {
		var u *user.User
		var g *user.Group
		u, e = user.Lookup(r.Owner)
		if e == nil {
			uid, e = strconv.Atoi(u.Uid)
		}
		if e == nil {
			g, e = user.LookupGroup(r.Group)
		}
		if e == nil {
			gid, e = strconv.Atoi(g.Gid)
		}
	}
	if e != nil {
		response.FailEvent(c, response.Invalid, "api.invalid_permission_or_user_group")
		return
	}
	if r.Recursive {
		for _, p := range paths {
			if e = m.policy.CheckTree(p); e != nil {
				fail(c, e)
				return
			}
		}
	}
	locale := localize.FromRequest(c.Request)
	result := task.BatchResult{Results: []task.ItemResult{}}
	for _, p := range paths {
		e = filepath.Walk(p, func(path string, info os.FileInfo, e error) error {
			if e != nil {
				return e
			}
			if e = c.Request.Context().Err(); e != nil {
				return e
			}
			if info.Mode()&os.ModeSymlink != 0 {
				return nil
			}
			if chmod {
				e = os.Chmod(path, os.FileMode(mode))
			} else {
				e = os.Chown(path, uid, gid)
			}
			if e == nil && info.IsDir() && !r.Recursive {
				return filepath.SkipDir
			}
			return e
		})
		code, event := errorResult(e)
		result.Results = append(result.Results, task.ItemResult{Target: p, Code: code, Msg: locale.Render(event)})
		if e == nil {
			result.SuccessCount++
		} else {
			result.FailedCount++
		}
	}
	if chmod {
		setAudit(c, "chmod", "audit.file.changed_permissions", summarizePaths(paths), r.Mode)
	} else {
		setAudit(c, "chown", "audit.file.changed_owner", summarizePaths(paths), r.Owner, r.Group)
	}
	response.OK(c, result)
}
func (m *Module) transfer(c *gin.Context) {
	var r struct {
		Paths      []string          `json:"paths"`
		Dest       string            `json:"dest"`
		Overwrite  bool              `json:"overwrite"`
		Names      map[string]string `json:"names"`
		Overwrites map[string]bool   `json:"overwrites"`
	}
	if !response.Bind(c, &r) {
		return
	}
	paths, e := m.sources(r.Paths, true)
	if e != nil {
		fail(c, e)
		return
	}
	dest, e := m.policy.Check(r.Dest, true)
	if e != nil {
		fail(c, e)
		return
	}
	info, e := os.Stat(dest)
	if e != nil {
		fail(c, e)
		return
	}
	if !info.IsDir() {
		response.FailEvent(c, response.Invalid, "api.target_must_be_catalogued")
		return
	}
	preview := strings.HasSuffix(c.FullPath(), "/preview")
	targets := make(map[string]string, len(paths))
	overwrites := make(map[string]bool, len(paths))
	reserved := map[string]bool{}
	for p, name := range r.Names {
		selected := false
		for _, source := range paths {
			if source == p {
				selected = true
				break
			}
		}
		if !selected || !nameValid(name) {
			response.FailEvent(c, response.Invalid, "api.rename_must_use_the_selected_file_and")
			return
		}
	}
	executable := false
	for _, p := range paths {
		if !preview {
			if e = m.policy.CheckTree(p); e != nil {
				fail(c, e)
				return
			}
		}
		name := filepath.Base(p)
		if renamed, ok := r.Names[p]; ok {
			name = renamed
		}
		dst := filepath.Join(dest, name)
		if reserved[dst] {
			response.FailEvent(c, response.Invalid, "api.multiple_files_have_duplicated_the_target_name")
			return
		}
		reserved[dst] = true
		targets[p] = dst
		overwrites[p] = r.Overwrite || r.Overwrites[p]

		for _, source := range paths {
			if pathsafe.Contains(source, dst) && !(preview && source == p && p == dst) {
				response.FailEvent(c, response.Invalid, "api.the_target_cannot_be_the_chosen_document")
				return
			}
		}
		if _, e = m.policy.CheckLink(dst, true); e != nil {
			fail(c, e)
			return
		}
	}
	if preview {
		conflicts := []gin.H{}
		for _, p := range paths {
			dst := targets[p]
			old, err := os.Lstat(dst)
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				fail(c, err)
				return
			}
			src, err := os.Lstat(p)
			if err != nil {
				fail(c, err)
				return
			}
			canOverwrite := p != dst && src.Mode().IsRegular() && old.Mode().IsRegular()
			if overwrites[p] && canOverwrite {
				continue
			}
			name := filepath.Base(dst)
			extension := ""
			if !src.IsDir() {
				extension = filepath.Ext(name)
				if strings.HasSuffix(strings.ToLower(name), ".tar.gz") {
					extension = name[len(name)-7:]
				}
			}
			base := strings.TrimSuffix(name, extension)
			suggested := ""
			for n := 1; suggested == ""; n++ {
				suffix := "-副本"
				if n > 1 {
					suffix += "(" + strconv.Itoa(n) + ")"
				}
				candidate := base + suffix + extension
				target := filepath.Join(dest, candidate)
				if reserved[target] {
					continue
				}
				if _, err = os.Lstat(target); os.IsNotExist(err) {
					suggested = candidate
					reserved[target] = true
				} else if err != nil {
					fail(c, err)
					return
				}
			}
			conflicts = append(conflicts, gin.H{"source": p, "entry": m.entry(dst, old), "canOverwrite": canOverwrite, "suggestedName": suggested})
		}
		response.OK(c, gin.H{"conflicts": conflicts})
		return
	}
	for _, p := range paths {
		src, err := os.Lstat(p)
		if err != nil {
			fail(c, err)
			return
		}
		old, e := os.Lstat(targets[p])
		if os.IsNotExist(e) || e == nil && overwrites[p] && src.Mode().IsRegular() && old.Mode().IsRegular() {
			executable = true
		}
	}
	if !executable {
		fail(c, errConflict)
		return
	}
	move := strings.HasSuffix(c.FullPath(), "move")
	action := "copy"
	if move {
		action = "move"
		setAudit(c, action, "audit.file.moved", summarizePaths(paths), dest)
	} else {
		setAudit(c, action, "audit.file.copied", summarizePaths(paths), dest)
	}
	m.submit(c, action, paths, func(ctx context.Context, p string) error {
		if e := m.policy.CheckTree(p); e != nil {
			return e
		}
		dst := targets[p]
		if _, e := m.policy.CheckLink(dst, true); e != nil {
			return e
		}
		srcInfo, e := os.Lstat(p)
		if e != nil {
			return e
		}
		old, e := os.Lstat(dst)
		if e == nil && (!overwrites[p] || !srcInfo.Mode().IsRegular() || !old.Mode().IsRegular()) {
			return errConflict
		}
		if e != nil && !os.IsNotExist(e) {
			return e
		}
		if move {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := m.checkInstallWrite(p, dst); err != nil {
				return err
			}
			err := renameTransfer(p, dst, overwrites[p])
			switch {
			case err == nil:
				return m.moveRemarks(p, dst)
			case errors.Is(err, os.ErrExist):
				return errConflict
			case !errors.Is(err, syscall.EXDEV):
				return err
			}
		}
		if srcInfo.Mode().IsRegular() {
			in, e := os.Open(p)
			if e != nil {
				return e
			}
			e = m.atomic(ctx, dst, in, overwrites[p], 1<<63-2, 0755, p)
			in.Close()
			if e != nil {
				return e
			}
			if e = metadata(dst, srcInfo); e != nil {
				return e
			}
			if move {
				if e := m.checkInstallWrite(p); e != nil {
					return e
				}
				if e := os.Remove(p); e != nil {
					return e
				}
				return m.moveRemarks(p, dst)
			}
			return nil
		}
		tmp := filepath.Join(dest, ".panel-"+store.ID()+".part")
		defer os.RemoveAll(tmp)
		if e = copyTree(ctx, p, tmp); e != nil {
			return e
		}
		if e = m.checkInstallWrite(p, dst); e != nil {
			return e
		}
		if e = renameTransfer(tmp, dst, false); e != nil {
			return e
		}
		if move {
			if e := removeTree(ctx, p); e != nil {
				return e
			}
			return m.moveRemarks(p, dst)
		}
		return nil
	})
}
