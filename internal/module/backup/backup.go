package backup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"ezpanel/internal/auth"
	"ezpanel/internal/config"
	"ezpanel/internal/localize"
	"ezpanel/internal/module/database"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"ezpanel/internal/task"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// RemoteStorage 由内置渠道或备份插件适配。storageID 定位配置，key 为归档对象名。
// 上传接入计划任务，手动备份接口始终创建本地文件。
type RemoteStorage interface {
	// Upload 接收相对于渠道根目录的归档路径。
	Upload(context.Context, string, string, io.Reader) (key string, err error)
	Open(context.Context, string, string) (io.ReadCloser, error)
	Delete(context.Context, string, string) error
}

type StorageTarget struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// StorageTargetProvider 由存储插件列出已配置且可用的目标。
type StorageTargetProvider interface {
	StorageTargets() []StorageTarget
}
type Module struct {
	db                 *gorm.DB
	cfg                config.Config
	tasks              *task.Manager
	auth               *auth.Service
	remote             RemoteStorage
	channels           *channelStorage
	migrationSite      func(store.Website) (store.Website, error)
	migrationWAF       func(context.Context, bool) error
	siteBackupFinished func(siteID, backupID, taskID string, err error)
}

func New(db *gorm.DB, cfg config.Config, tasks *task.Manager, a *auth.Service, remote RemoteStorage) *Module {
	channels := &channelStorage{db: db, key: cfg.AESKey, webDAVClient: newWebDAVClient(cfg.Current, nil), oauth: newGDriveOAuthStore()}
	if remote == nil {
		remote = channels
	}
	return &Module{db: db, cfg: cfg, tasks: tasks, auth: a, remote: remote, channels: channels}
}

// SetManagementPorts 保护运行时绑定的面板管理服务。
func (m *Module) SetManagementPorts(ports func() []int) {
	m.channels.webDAVClient = newWebDAVClient(m.cfg.Current, ports)
}

func (m *Module) SetMigrationHooks(site func(store.Website) (store.Website, error), waf func(context.Context, bool) error) {
	m.migrationSite, m.migrationWAF = site, waf
}

func (m *Module) Name() string { return "backup" }
func (m *Module) Routes(g *gin.RouterGroup) {
	r := g.Group("/api/backups")
	r.GET("/storages", func(c *gin.Context) {
		targets := m.StorageTargets()
		targets[0].Name = localize.FromRequest(c.Request).Render(localize.New("backup.storage.local"))
		response.OK(c, targets)
	})
	r.GET("/channels", m.listChannels)
	r.GET("/channels/providers", m.listProviders)
	r.POST("/channels/gdrive/oauth/start", m.startGDriveOAuth)
	r.GET("/channels/gdrive/oauth/callback", m.gdriveOAuthCallback)
	r.POST("/channels", m.saveChannel)
	r.POST("/channels/test", m.testChannel)
	r.PUT("/channels/:id", m.saveChannel)
	r.PATCH("/channels/:id", m.toggleChannel)
	r.DELETE("/channels/:id", m.deleteChannel)
	r.GET("/:kind", m.list)
	r.GET("/:kind/:id/download", m.download)
	r.DELETE("/:kind/:id", m.delete)
	r.POST("/:kind/delete", m.batchDelete)
	r.POST("/site/:id/create", m.manualSite)

	p := g.Group("/api/backup/panel")
	p.GET("/export", m.exportPanelConfig)
	p.POST("/import", m.importPanelConfig)
}

func (m *Module) StorageTargets() []StorageTarget {
	targets := []StorageTarget{{ID: "local", Name: localize.Chinese.Render(localize.New("backup.storage.local"))}}
	if provider, ok := m.remote.(StorageTargetProvider); ok {
		targets = append(targets, provider.StorageTargets()...)
	}
	return targets
}

func (m *Module) StorageName(id string) string {
	var channel backupChannel
	if m.db.Select("name").First(&channel, "id = ?", id).Error == nil {
		return channel.Name
	}
	for _, target := range m.StorageTargets() {
		if target.ID == id {
			return target.Name
		}
	}
	return id
}

func (m *Module) CheckStorage(id string) error {
	for _, target := range m.StorageTargets() {
		if target.ID == id {
			return nil
		}
	}
	return localize.Error("error.backup_storage_target_not_available")
}

// MoveToStorage 将中转归档上传并更新备份记录。
func (m *Module) MoveToStorage(ctx context.Context, kind, id, storageID, backupRoot string, keepLocal bool, log *task.Log) error {
	if storageID == "local" || storageID == "" {
		return nil
	}
	table := "site_backups"
	if kind == "database" {
		table = "db_backups"
	}
	var row record
	if err := m.db.Table(table).First(&row, "id = ?", id).Error; err != nil {
		return err
	}
	if m.remote == nil {
		return localize.Error("error.remote_backup_storage_not_available")
	}
	if backupRoot == "" {
		backupRoot = m.cfg.Current().BackupRoot
	}
	relative, err := filepath.Rel(backupRoot, row.FilePath)
	if err != nil {
		return err
	}
	relative = filepath.ToSlash(relative)
	file, err := os.Open(row.FilePath)
	if err != nil {
		return err
	}
	defer file.Close()
	name := m.StorageName(storageID)
	var channel backupChannel
	if err := m.db.WithContext(ctx).First(&channel, "id = ?", storageID).Error; err != nil {
		return err
	}
	protocol := strings.ToUpper(channel.Protocol)
	switch {
	case channel.Protocol == "webdav":
		protocol = "WebDAV"
	case channel.Protocol == "s3":
		protocol = "S3"
	case strings.HasPrefix(channel.Protocol, PluginProtocolPrefix):
		protocol = "插件"
	}
	name = protocol + " 存储「" + name + "」"
	log.Event(localize.New("task.zilong_uploading_present", fmt.Sprintf("%s", relative), fmt.Sprintf("%s", name)))
	started := time.Now()
	pending := backupTransfer{Kind: kind, ID: id, StorageID: storageID, Key: relative,
		FilePath: row.FilePath, Size: row.Size, KeepLocal: keepLocal, CreatedAt: started}
	if err := m.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var current backupChannel
		if err := tx.First(&current, "id = ?", storageID).Error; err != nil {
			return err
		}
		pending.Location = current.backupLocation()
		raw, err := json.Marshal(pending)
		if err != nil {
			return err
		}
		return tx.Save(&store.Setting{Key: pending.settingKey(), Value: string(raw)}).Error
	}); err != nil {
		return err
	}
	ctx = context.WithValue(ctx, multipartJournalKey{}, func(uploadID string) error {
		pending.UploadID = uploadID
		return m.saveBackupTransfer(ctx, pending)
	})
	key, err := m.remote.Upload(ctx, storageID, relative, file)
	if err != nil {
		log.Event(localize.New("task.local_backup_retained", row.FilePath))
		if !errors.Is(err, errS3CompleteUnknown) && !errors.Is(err, errS3AbortPending) {
			err = errors.Join(err, m.db.Delete(&store.Setting{}, "key = ?", pending.settingKey()).Error)
		}
		return err
	}
	pending.Key, pending.Confirmed = key, true
	if err := m.saveBackupTransfer(context.WithoutCancel(ctx), pending); err != nil {
		log.Event(localize.New("task.local_backup_retained", row.FilePath))
		return err
	}
	// 关闭本地文件后再发布和清理，便于失败时保留可下载的本地记录。
	if err := file.Close(); err != nil {
		return err
	}
	if err := m.commitBackupTransfer(context.WithoutCancel(ctx), pending); err != nil {
		return err
	}
	elapsed := time.Since(started)
	speed := float64(row.Size) / max(elapsed.Seconds(), 0.001) / (1 << 20)
	destination := key
	if channel.Protocol == "s3" {
		meta := parseS3Metadata(channel.Fingerprint)
		destination = "s3://" + meta.Bucket + "/" + s3ObjectKey(meta.Prefix, key)
	} else if endpoint, err := url.Parse(channel.Endpoint); err == nil && endpoint.Host != "" {
		destination = path.Join("/", endpoint.Path, key)
	}
	log.Event(localize.New("task.uploaded_to_in_seconds_mib_s_average", fmt.Sprintf("%s", name), fmt.Sprintf("%s", destination), fmt.Sprintf("%.2f", elapsed.Seconds()), fmt.Sprintf("%.2f", speed)))

	if keepLocal {
		log.Event(localize.New("task.local_backup_retained", row.FilePath))
	}
	return nil
}

type record struct {
	store.BackupFile
	ID           string    `json:"id"`
	FilePath     string    `json:"-"`
	ServerID     *string   `json:"-"`
	WebsiteID    *string   `json:"-"`
	ConnectionID string    `json:"-"`
	Size         int64     `json:"size"`
	CreatedAt    time.Time `json:"createdAt"`
	LocalCopy    bool      `json:"localCopy,omitempty" gorm:"-"`
}

func fail(c *gin.Context, err error) {
	code := response.System
	if errors.Is(err, gorm.ErrRecordNotFound) || errors.Is(err, os.ErrNotExist) {
		code = response.NotFound
	}
	if errors.Is(err, task.ErrBusy) {
		code = response.Conflict
	}
	response.FailError(c, code, err)
}
func (m *Module) query(c *gin.Context) (*gorm.DB, string, bool) {
	switch c.Param("kind") {
	case "site":
		return m.db.Table("site_backups"), "site_backups", true
	case "mongodb":
		return m.db.Table("mongo_backups"), "mongo_backups", true
	case "database":
		return m.db.Table("db_backups").Where("id NOT IN (SELECT backup_id FROM database_trash)"), "db_backups", true
	default:
		response.FailEvent(c, response.Invalid, "api.backup_type_invalid")
		return nil, "", false
	}
}
func (m *Module) list(c *gin.Context) {
	page, size, ok := response.Page(c, 100, 20)
	if !ok {
		return
	}
	q, _, ok := m.query(c)
	if !ok {
		return
	}
	kind := c.Param("kind")
	if kind == "site" {
		if id := c.Query("websiteId"); id != "" {
			q = q.Where("website_id = ?", id)
		}
	} else {
		if kind == "mongodb" {
			if id := c.Query("connectionId"); id != "" {
				q = q.Where("connection_id = ?", id)
			}
		} else if id := c.Query("serverId"); id != "" {
			q = q.Where("server_id = ?", id)
		}
		if name := c.Query("database"); name != "" {
			q = q.Where("database = ?", name)
		}
	}
	var total int64
	rows := make([]record, 0)
	if err := q.Count(&total).Error; err != nil {
		fail(c, err)
		return
	}
	if err := q.Order("created_at DESC,id DESC").Offset((page - 1) * size).Limit(size).Find(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	for i := range rows {
		rows[i].LocalCopy = rows[i].StorageType == "remote" && rows[i].FilePath != ""
		if rows[i].FileName == "" {
			rows[i].FileName = filepath.Base(rows[i].FilePath)
		}
	}
	response.OK(c, gin.H{"list": rows, "total": total})
}
func (m *Module) row(c *gin.Context) (record, string, bool) {
	var row record
	q, table, ok := m.query(c)
	if !ok {
		return row, table, false
	}
	if err := q.First(&row, "id = ?", c.Param("id")).Error; err != nil {
		fail(c, err)
		return row, table, false
	}
	if row.FileName == "" {
		row.FileName = filepath.Base(row.FilePath)
	}
	return row, table, true
}
func (m *Module) download(c *gin.Context) {
	row, _, ok := m.row(c)
	if !ok {
		return
	}
	reader, size, err := m.openBackup(c.Request.Context(), row)
	if err != nil {
		if errors.Is(err, errRemoteUnavailable) {
			response.FailError(c, response.Forbidden, err)
		} else {
			fail(c, err)
		}
		return
	}
	defer reader.Close()
	c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": row.FileName}))
	c.DataFromReader(http.StatusOK, size, "application/octet-stream", reader, nil)
}

var errRemoteUnavailable = localize.Error("error.remote_backup_storage_plugin_not_available_backup")

func (m *Module) openBackup(ctx context.Context, row record) (io.ReadCloser, int64, error) {
	var err error
	if row.FilePath != "" || row.StorageType != "remote" {
		var f *os.File
		f, err = os.Open(row.FilePath)
		if err == nil {
			var info os.FileInfo
			info, err = f.Stat()
			if err == nil && !info.Mode().IsRegular() {
				err = localize.Error("error.backup_file_is_not_a_normal_file")
			}
			if err != nil {
				f.Close()
			} else {
				return f, info.Size(), nil
			}
		}
	}
	if row.StorageType == "remote" {
		if m.remote == nil {
			return nil, 0, errRemoteUnavailable
		}
		reader, err := m.remote.Open(ctx, row.StorageID, row.RemoteKey)
		return reader, row.Size, err
	}
	return nil, 0, err
}

func (m *Module) OpenSiteArchive(ctx context.Context, siteID, backupID string) (io.ReadCloser, int64, error) {
	var row record
	if err := m.db.WithContext(ctx).Table("site_backups").Where("id = ? AND website_id = ?", backupID, siteID).Take(&row).Error; err != nil {
		return nil, 0, err
	}
	return m.openBackup(ctx, row)
}

// 保留数量清理与列表删除共用存储适配；插件失败时不删除备份记录。
func (m *Module) RemoveFile(ctx context.Context, meta store.BackupFile, path string) error {
	var err error
	if meta.StorageType == "remote" {
		if m.remote == nil {
			return localize.Error("error.remote_backup_storage_plugin_not_available_backup")
		}
		err = m.remote.Delete(ctx, meta.StorageID, meta.RemoteKey)
		if err != nil && !errors.Is(err, os.ErrNotExist) && !errors.Is(err, errChannelMissing) {
			return err
		}
	}
	if path == "" {
		return nil
	}
	err = os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
func (m *Module) remove(ctx context.Context, table string, row record) error {
	key := "backup:" + row.ID
	if row.ConnectionID != "" {
		key = database.LockKey("mongodb:" + row.ConnectionID)
	}
	if row.ServerID != nil {
		key = database.LockKey(*row.ServerID)
	}
	if row.WebsiteID != nil {
		key = "website:" + *row.WebsiteID
	}
	release, err := m.tasks.Acquire(key)
	if err != nil {
		return err
	}
	defer release()
	if err = m.RemoveFile(ctx, row.BackupFile, row.FilePath); err != nil {
		return err
	}
	return m.db.Table(table).Delete(&record{}, "id = ?", row.ID).Error
}
func (m *Module) delete(c *gin.Context) {
	row, table, ok := m.row(c)
	if !ok {
		return
	}
	if err := m.remove(c.Request.Context(), table, row); err != nil {
		fail(c, err)
		return
	}
	response.OK(c, nil)
}
func (m *Module) batchDelete(c *gin.Context) {
	var in struct {
		IDs []string `json:"ids"`
	}
	if !response.Bind(c, &in) {
		return
	}
	if len(in.IDs) < 1 || len(in.IDs) > 100 {
		response.FailEvent(c, response.Invalid, "api.1_to_100_backups_can_be_deleted")
		return
	}
	q, table, ok := m.query(c)
	if !ok {
		return
	}
	var rows []record
	if err := q.Where("id IN ?", in.IDs).Find(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	indexed := map[string]record{}
	for _, row := range rows {
		indexed[row.ID] = row
	}
	deleted := []string{}
	failures := []gin.H{}
	locale := localize.FromRequest(c.Request)
	for _, id := range in.IDs {
		row, found := indexed[id]
		if !found {
			failures = append(failures, gin.H{"id": id, "message": locale.Render(localize.New("panel.the_backup_was_not_found_or_has"))})
			continue
		}
		if err := m.remove(c.Request.Context(), table, row); err != nil {
			failures = append(failures, gin.H{"id": id, "message": response.Summary(locale.RenderError(err))})
			continue
		}
		deleted = append(deleted, id)
		delete(indexed, id)
	}
	response.OK(c, gin.H{"deletedIds": deleted, "failed": failures})
}
func (m *Module) manualSite(c *gin.Context) {
	var site store.Website
	if err := m.db.First(&site, "id = ? AND root <> ?", c.Param("id"), "").Error; err != nil {
		fail(c, err)
		return
	}
	id, err := m.SubmitSiteBackup(site.ID, site.Name, "website", auth.Current(c).User.Username, m.auth.ClientIP(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.Set("panel.taskSubmitted", true)
	response.OK(c, gin.H{"taskId": id})
}
