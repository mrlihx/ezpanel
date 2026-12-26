package deploy

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"ezpanel/internal/auth"
	"ezpanel/internal/config"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"ezpanel/internal/task"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	WebhookPath       = auth.DeployWebhookPath
	maxWebhookBytes   = 1 << 20 // 1 MiB
	defaultKeepCount  = 5
	maxKeepCount      = 20
	defaultBuildSecs  = 600
	defaultDeployRoot = "deploy-releases"
)

type AlertSender func(ctx context.Context, ruleID string, channelIDs []string, title, message string) error

type ComposeTarget struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Path string `json:"path"`
}

type Pipeline struct {
	ID               string     `json:"id" gorm:"primaryKey"`
	Name             string     `json:"name" gorm:"not null"`
	TargetType       string     `json:"targetType" gorm:"not null"` // "website" | "compose"
	TargetID         string     `json:"targetId" gorm:"not null"`
	TargetName       string     `json:"targetName" gorm:"not null"`
	TargetPath       string     `json:"targetPath" gorm:"not null"`
	RepoURL          string     `json:"repoUrl" gorm:"not null"`
	Branch           string     `json:"branch" gorm:"not null"`
	AuthType         string     `json:"authType" gorm:"not null"` // "none" | "token" | "ssh_key"
	SecretEnc        string     `json:"-" gorm:"column:secret_enc"`
	OutputDir        string     `json:"outputDir"`
	BuildCommand     string     `json:"buildCommand"`
	KeepReleases     int        `json:"keepReleases"`
	WebhookTokenEnc  string     `json:"-" gorm:"column:webhook_token_enc"`
	Enabled          bool       `json:"enabled"`
	AlertOnFailure   bool       `json:"alertOnFailure"`
	AlertChannelIDs  string     `json:"-" gorm:"column:alert_channel_ids"`
	CurrentReleaseID string     `json:"currentReleaseId"`
	LastStatus       string     `json:"lastStatus"`
	LastDeployAt     *time.Time `json:"lastDeployAt,omitempty"`
	CreatedAt        time.Time  `json:"createdAt"`
	UpdatedAt        time.Time  `json:"updatedAt"`
}

func (Pipeline) TableName() string { return "deploy_pipelines" }

type Release struct {
	ID            string    `json:"id" gorm:"primaryKey"`
	PipelineID    string    `json:"pipelineId" gorm:"index;not null"`
	TaskID        string    `json:"taskId"`
	Trigger       string    `json:"trigger"` // "manual" | "webhook" | "rollback"
	Branch        string    `json:"branch"`
	CommitSHA     string    `json:"commitSha"`
	CommitMessage string    `json:"commitMessage"`
	SnapshotDir   string    `json:"-"`
	Status        string    `json:"status"` // "running" | "success" | "failed"
	DurationMs    int64     `json:"durationMs"`
	ErrorMsg      string    `json:"errorMsg"`
	CreatedAt     time.Time `json:"createdAt"`
}

func (Release) TableName() string { return "deploy_releases" }

type pipelineView struct {
	Pipeline
	HasSecret       bool     `json:"hasSecret"`
	WebhookURL      string   `json:"webhookUrl"`
	WebhookToken    string   `json:"webhookToken,omitempty"`
	AlertChannelIDs []string `json:"alertChannelIds"`
}

type pipelineInput struct {
	Name            string   `json:"name"`
	TargetType      string   `json:"targetType"`
	TargetID        string   `json:"targetId"`
	RepoURL         string   `json:"repoUrl"`
	Branch          string   `json:"branch"`
	AuthType        string   `json:"authType"`
	Secret          string   `json:"secret"`
	OutputDir       string   `json:"outputDir"`
	BuildCommand    string   `json:"buildCommand"`
	KeepReleases    int      `json:"keepReleases"`
	Enabled         bool     `json:"enabled"`
	AlertOnFailure  bool     `json:"alertOnFailure"`
	AlertChannelIDs []string `json:"alertChannelIds"`
}

type Module struct {
	db             *gorm.DB
	cfg            config.Config
	tasks          *task.Manager
	auth           *auth.Service
	alertSender    AlertSender
	composeTargets func(ctx context.Context) ([]ComposeTarget, error)
}

func New(db *gorm.DB, cfg config.Config, tasks *task.Manager, a *auth.Service) (*Module, error) {
	if err := db.AutoMigrate(&Pipeline{}, &Release{}); err != nil {
		return nil, err
	}
	return &Module{db: db, cfg: cfg, tasks: tasks, auth: a}, nil
}

func (m *Module) Name() string { return "deploy" }

func (m *Module) SetAlertSender(fn AlertSender) {
	m.alertSender = fn
}

func (m *Module) SetComposeTargets(fn func(ctx context.Context) ([]ComposeTarget, error)) {
	m.composeTargets = fn
}

func (m *Module) Routes(g *gin.RouterGroup) {
	r := g.Group("/api/deploy")
	r.POST("/webhooks/:id", m.handleWebhook)

	admin := r.Group("", func(c *gin.Context) {
		if !auth.RequireAdminSession(c) {
			c.Abort()
			return
		}
		c.Next()
	})
	admin.GET("/targets", m.listTargets)
	admin.GET("/pipelines", m.listPipelines)
	admin.POST("/pipelines", m.savePipeline)
	admin.PUT("/pipelines/:id", m.savePipeline)
	admin.DELETE("/pipelines/:id", m.deletePipeline)
	admin.POST("/pipelines/:id/rotate-token", m.rotateToken)
	admin.POST("/pipelines/:id/trigger", m.triggerDeploy)
	admin.GET("/pipelines/:id/releases", m.listReleases)
	admin.POST("/pipelines/:id/releases/:releaseId/rollback", m.rollbackRelease)
}

func randomHex(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (m *Module) requestOrigin(c *gin.Context) string {
	if m.auth != nil {
		return strings.TrimRight(m.auth.RequestOrigin(c).String(), "/")
	}
	scheme := "http"
	if c.Request.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + c.Request.Host
}

func (m *Module) toView(c *gin.Context, p Pipeline, includeToken bool) pipelineView {
	var channels []string
	if p.AlertChannelIDs != "" {
		_ = json.Unmarshal([]byte(p.AlertChannelIDs), &channels)
	}
	if channels == nil {
		channels = []string{}
	}
	view := pipelineView{
		Pipeline:        p,
		HasSecret:       p.SecretEnc != "",
		WebhookURL:      m.requestOrigin(c) + "/api/deploy/webhooks/" + p.ID,
		AlertChannelIDs: channels,
	}
	if includeToken && p.WebhookTokenEnc != "" {
		if plain, err := store.Decrypt(m.cfg.Current().AESKey, p.WebhookTokenEnc); err == nil {
			view.WebhookToken = plain
		}
	}
	return view
}

func (m *Module) listTargets(c *gin.Context) {
	ctx := c.Request.Context()
	type targetItem struct {
		Type string `json:"type"`
		ID   string `json:"id"`
		Name string `json:"name"`
		Path string `json:"path"`
	}
	out := []targetItem{}
	var sites []store.Website
	if err := m.db.WithContext(ctx).Select("id, name, root").Order("name ASC").Find(&sites).Error; err == nil {
		for _, s := range sites {
			if strings.TrimSpace(s.Root) == "" {
				continue
			}
			out = append(out, targetItem{Type: "website", ID: s.ID, Name: s.Name, Path: s.Root})
		}
	}
	if m.composeTargets != nil {
		if rows, err := m.composeTargets(ctx); err == nil {
			for _, r := range rows {
				if strings.TrimSpace(r.Path) == "" {
					continue
				}
				out = append(out, targetItem{Type: "compose", ID: r.ID, Name: r.Name, Path: r.Path})
			}
		}
	}
	response.OK(c, gin.H{"list": out})
}

func (m *Module) listPipelines(c *gin.Context) {
	var rows []Pipeline
	if err := m.db.WithContext(c.Request.Context()).Order("created_at DESC").Find(&rows).Error; err != nil {
		response.Fail(c, response.Internal, err.Error())
		return
	}
	list := make([]pipelineView, 0, len(rows))
	for _, row := range rows {
		list = append(list, m.toView(c, row, true))
	}
	response.OK(c, gin.H{"list": list})
}

func isSafeTargetPath(p string) bool {
	clean := filepath.Clean(strings.TrimSpace(p))
	if !filepath.IsAbs(clean) || clean == "/" {
		return false
	}
	blocked := []string{"/bin", "/boot", "/dev", "/etc", "/lib", "/lib64", "/proc", "/root", "/run", "/sbin", "/sys", "/usr", "/opt/ezpanel"}
	for _, b := range blocked {
		if clean == b || strings.HasPrefix(clean, b+"/") {
			return false
		}
	}
	return true
}

func validRepoURL(raw string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 1024 || strings.IndexFunc(raw, unicode.IsControl) >= 0 || strings.HasPrefix(raw, "-") {
		return false
	}
	if strings.HasPrefix(raw, "git@") && strings.Contains(raw, ":") {
		return true
	}
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	return (u.Scheme == "https" || u.Scheme == "http" || u.Scheme == "ssh") && u.Hostname() != ""
}

func validOutputDir(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", true
	}
	if filepath.IsAbs(raw) || strings.Contains(raw, "\\") || strings.IndexFunc(raw, unicode.IsControl) >= 0 {
		return "", false
	}
	clean := filepath.Clean(raw)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", false
	}
	return clean, true
}

func (m *Module) resolveTarget(ctx context.Context, targetType, targetID string) (name, path string, err error) {
	switch targetType {
	case "website":
		var site store.Website
		if err := m.db.WithContext(ctx).Select("id, name, root").First(&site, "id = ?", targetID).Error; err != nil {
			return "", "", errors.New("website target not found")
		}
		if !isSafeTargetPath(site.Root) {
			return "", "", errors.New("website root directory is not eligible for deployment")
		}
		return site.Name, filepath.Clean(site.Root), nil
	case "compose":
		if m.composeTargets == nil {
			return "", "", errors.New("compose targets unavailable")
		}
		rows, err := m.composeTargets(ctx)
		if err != nil {
			return "", "", err
		}
		for _, r := range rows {
			if r.ID == targetID {
				if !isSafeTargetPath(r.Path) {
					return "", "", errors.New("compose directory is not eligible for deployment")
				}
				return r.Name, filepath.Clean(r.Path), nil
			}
		}
		return "", "", errors.New("compose project not found")
	default:
		return "", "", errors.New("invalid targetType")
	}
}

func (m *Module) savePipeline(c *gin.Context) {
	var in pipelineInput
	if !response.Bind(c, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	in.RepoURL = strings.TrimSpace(in.RepoURL)
	in.Branch = strings.TrimSpace(in.Branch)
	if in.Branch == "" {
		in.Branch = "main"
	}
	if in.AuthType == "" {
		in.AuthType = "none"
	}
	if in.KeepReleases <= 0 {
		in.KeepReleases = defaultKeepCount
	}
	if in.KeepReleases > maxKeepCount {
		in.KeepReleases = maxKeepCount
	}
	if in.Name == "" || len(in.Name) > 80 {
		response.Fail(c, response.Invalid, "请填写有效的发布任务名称")
		return
	}
	if !validRepoURL(in.RepoURL) {
		response.Fail(c, response.Invalid, "Git 仓库地址格式无效")
		return
	}
	if len(in.Branch) > 128 || strings.HasPrefix(in.Branch, "-") || strings.ContainsAny(in.Branch, " \t\r\n") {
		response.Fail(c, response.Invalid, "分支名称无效")
		return
	}
	if in.AuthType != "none" && in.AuthType != "token" && in.AuthType != "ssh_key" {
		response.Fail(c, response.Invalid, "无效的 Git 认证方式")
		return
	}
	outputDir, ok := validOutputDir(in.OutputDir)
	if !ok {
		response.Fail(c, response.Invalid, "构建产物子目录格式无效")
		return
	}
	targetName, targetPath, err := m.resolveTarget(c.Request.Context(), in.TargetType, in.TargetID)
	if err != nil {
		response.Fail(c, response.Invalid, err.Error())
		return
	}

	aesKey := m.cfg.Current().AESKey
	var row Pipeline
	id := c.Param("id")
	if id != "" {
		if err := m.db.WithContext(c.Request.Context()).First(&row, "id = ?", id).Error; err != nil {
			response.Fail(c, response.NotFound, "发布任务不存在")
			return
		}
	} else {
		row.ID = store.ID()
		tokEnc, err := store.Encrypt(aesKey, randomHex(32))
		if err != nil {
			response.Fail(c, response.Internal, err.Error())
			return
		}
		row.WebhookTokenEnc = tokEnc
	}

	row.Name = in.Name
	row.TargetType = in.TargetType
	row.TargetID = in.TargetID
	row.TargetName = targetName
	row.TargetPath = targetPath
	row.RepoURL = in.RepoURL
	row.Branch = in.Branch
	row.AuthType = in.AuthType
	row.OutputDir = outputDir
	row.BuildCommand = strings.TrimSpace(in.BuildCommand)
	row.KeepReleases = in.KeepReleases
	row.Enabled = in.Enabled
	row.AlertOnFailure = in.AlertOnFailure
	if len(in.AlertChannelIDs) > 0 {
		rawCh, _ := json.Marshal(in.AlertChannelIDs)
		row.AlertChannelIDs = string(rawCh)
	} else {
		row.AlertChannelIDs = "[]"
	}
	if in.AuthType == "none" {
		row.SecretEnc = ""
	} else if strings.TrimSpace(in.Secret) != "" {
		enc, err := store.Encrypt(aesKey, strings.TrimSpace(in.Secret))
		if err != nil {
			response.Fail(c, response.Internal, err.Error())
			return
		}
		row.SecretEnc = enc
	} else if row.SecretEnc == "" {
		response.Fail(c, response.Invalid, "请填写 Git 访问令牌或 SSH 私钥")
		return
	}

	if id == "" {
		err = m.db.WithContext(c.Request.Context()).Create(&row).Error
	} else {
		err = m.db.WithContext(c.Request.Context()).Save(&row).Error
	}
	if err != nil {
		response.Fail(c, response.Internal, err.Error())
		return
	}
	response.OK(c, m.toView(c, row, true))
}

func (m *Module) deletePipeline(c *gin.Context) {
	id := c.Param("id")
	var row Pipeline
	if err := m.db.WithContext(c.Request.Context()).First(&row, "id = ?", id).Error; err != nil {
		response.Fail(c, response.NotFound, "发布任务不存在")
		return
	}
	if err := m.db.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		if err := tx.Delete(&Release{}, "pipeline_id = ?", id).Error; err != nil {
			return err
		}
		return tx.Delete(&Pipeline{}, "id = ?", id).Error
	}); err != nil {
		response.Fail(c, response.Internal, err.Error())
		return
	}
	_ = os.RemoveAll(m.pipelineReleaseRoot(id))
	response.OK(c, nil)
}

func (m *Module) rotateToken(c *gin.Context) {
	id := c.Param("id")
	var row Pipeline
	if err := m.db.WithContext(c.Request.Context()).First(&row, "id = ?", id).Error; err != nil {
		response.Fail(c, response.NotFound, "发布任务不存在")
		return
	}
	tokEnc, err := store.Encrypt(m.cfg.Current().AESKey, randomHex(32))
	if err != nil {
		response.Fail(c, response.Internal, err.Error())
		return
	}
	if err := m.db.WithContext(c.Request.Context()).Model(&row).Update("webhook_token_enc", tokEnc).Error; err != nil {
		response.Fail(c, response.Internal, err.Error())
		return
	}
	row.WebhookTokenEnc = tokEnc
	response.OK(c, m.toView(c, row, true))
}

func (m *Module) listReleases(c *gin.Context) {
	id := c.Param("id")
	var rows []Release
	if err := m.db.WithContext(c.Request.Context()).
		Where("pipeline_id = ?", id).
		Order("created_at DESC").
		Limit(50).
		Find(&rows).Error; err != nil {
		response.Fail(c, response.Internal, err.Error())
		return
	}
	response.OK(c, gin.H{"list": rows})
}

func (m *Module) triggerDeploy(c *gin.Context) {
	id := c.Param("id")
	var row Pipeline
	if err := m.db.WithContext(c.Request.Context()).First(&row, "id = ?", id).Error; err != nil {
		response.Fail(c, response.NotFound, "发布任务不存在")
		return
	}
	taskID, releaseID, err := m.startDeploy(row, "manual", auth.Current(c).User.Username, c.ClientIP())
	if err != nil {
		if errors.Is(err, task.ErrBusy) {
			response.Fail(c, response.Conflict, "当前发布任务正在执行中，请稍候")
			return
		}
		response.Fail(c, response.Internal, err.Error())
		return
	}
	response.OK(c, gin.H{"taskId": taskID, "releaseId": releaseID})
}

func (m *Module) rollbackRelease(c *gin.Context) {
	id, relID := c.Param("id"), c.Param("releaseId")
	var row Pipeline
	if err := m.db.WithContext(c.Request.Context()).First(&row, "id = ?", id).Error; err != nil {
		response.Fail(c, response.NotFound, "发布任务不存在")
		return
	}
	var rel Release
	if err := m.db.WithContext(c.Request.Context()).First(&rel, "id = ? AND pipeline_id = ?", relID, id).Error; err != nil {
		response.Fail(c, response.NotFound, "历史版本不存在")
		return
	}
	if rel.Status != "success" || rel.SnapshotDir == "" {
		response.Fail(c, response.Invalid, "该历史版本不可回滚")
		return
	}
	if info, err := os.Stat(rel.SnapshotDir); err != nil || !info.IsDir() {
		response.Fail(c, response.Invalid, "该历史版本快照已被清理，无法回滚")
		return
	}
	taskID, newRelID, err := m.startRollback(row, rel, auth.Current(c).User.Username, c.ClientIP())
	if err != nil {
		if errors.Is(err, task.ErrBusy) {
			response.Fail(c, response.Conflict, "当前发布任务正在执行中，请稍候")
			return
		}
		response.Fail(c, response.Internal, err.Error())
		return
	}
	response.OK(c, gin.H{"taskId": taskID, "releaseId": newRelID})
}

func verifyWebhookSignature(header http.Header, body []byte, secret string) bool {
	if secret == "" {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	expectedHex := hex.EncodeToString(mac.Sum(nil))

	// GitHub: X-Hub-Signature-256: sha256=<hex>
	// Generic: X-Deploy-Signature: sha256=<hex>
	for _, hName := range []string{"X-Hub-Signature-256", "X-Deploy-Signature"} {
		if sig := strings.TrimSpace(header.Get(hName)); sig != "" {
			sig = strings.TrimPrefix(sig, "sha256=")
			return subtle.ConstantTimeCompare([]byte(strings.ToLower(sig)), []byte(expectedHex)) == 1
		}
	}
	// GitLab: X-Gitlab-Token: <secret>
	// Gitee: X-Gitee-Token: <secret>
	for _, hName := range []string{"X-Gitlab-Token", "X-Gitee-Token"} {
		if tok := strings.TrimSpace(header.Get(hName)); tok != "" {
			return subtle.ConstantTimeCompare([]byte(tok), []byte(secret)) == 1
		}
	}
	// Generic Bearer: Authorization: Bearer <secret>
	if authz := strings.TrimSpace(header.Get("Authorization")); strings.HasPrefix(authz, "Bearer ") {
		tok := strings.TrimSpace(strings.TrimPrefix(authz, "Bearer "))
		return subtle.ConstantTimeCompare([]byte(tok), []byte(secret)) == 1
	}
	return false
}

func (m *Module) handleWebhook(c *gin.Context) {
	id := c.Param("id")
	var row Pipeline
	if err := m.db.WithContext(c.Request.Context()).First(&row, "id = ?", id).Error; err != nil || !row.Enabled {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "msg": "webhook not found or disabled"})
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxWebhookBytes)
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{"code": 413, "msg": "payload too large"})
		return
	}
	secret, err := store.Decrypt(m.cfg.Current().AESKey, row.WebhookTokenEnc)
	if err != nil || !verifyWebhookSignature(c.Request.Header, body, secret) {
		c.JSON(http.StatusUnauthorized, gin.H{"code": 401, "msg": "invalid webhook signature"})
		return
	}
	// 如果推送事件携带 ref（GitHub / Gitee / GitLab），仅当分支匹配时触发。
	if len(body) > 0 {
		var payload struct {
			Ref string `json:"ref"`
		}
		if json.Unmarshal(body, &payload) == nil && payload.Ref != "" {
			wantRef := "refs/heads/" + row.Branch
			if payload.Ref != wantRef {
				response.OK(c, gin.H{"ignored": true, "reason": "branch_mismatch", "ref": payload.Ref})
				return
			}
		}
	}
	taskID, releaseID, err := m.startDeploy(row, "webhook", "webhook", c.ClientIP())
	if err != nil {
		if errors.Is(err, task.ErrBusy) {
			c.JSON(http.StatusConflict, gin.H{"code": 409, "msg": "deploy already running"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "msg": err.Error()})
		return
	}
	response.OK(c, gin.H{"taskId": taskID, "releaseId": releaseID})
}
