package backup

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ezpanel/internal/auth"
	"ezpanel/internal/config"
	"ezpanel/internal/module/waf"
	"ezpanel/internal/store"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func TestPanelMigrationPreviewAndRedaction(t *testing.T) {
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	cfg, err := config.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m := New(db, cfg, nil, nil, nil)
	if err := db.Create(&store.Setting{Key: "mcp.config", Value: `{"token":"private-mcp-value"}`}).Error; err != nil {
		t.Fatal(err)
	}
	rule := waf.CustomRule{
		ID: "custom-rule", Name: "规则", Action: "block",
		MatchField: "uri", MatchOperator: "exact", MatchValue: "/restricted",
	}
	bundle := panelConfigBundle{
		Version: panelConfigBackupVersion,
		Settings: []store.Setting{
			{Key: "trash.enabled", Value: "true"},
			{Key: "mcp.config", Value: "{}"},
		},
		CronJobs: []store.CronJob{{
			ID: "job-id", Name: "清理任务", Type: "shell", Schedule: "0 0 * * *",
			Enabled: true, Config: `{"scriptPath":"old-job.sh","timeoutSec":30}`,
		}},
		WAFPolicies: &waf.MigrationPolicies{Custom: []waf.CustomRule{rule}},
	}
	data, err := json.Marshal(bundle)
	if err != nil {
		t.Fatal(err)
	}

	router := gin.New()
	router.Use(func(c *gin.Context) {
		role := "admin"
		if c.GetHeader("X-Test-User") != "" {
			role = "user"
		}
		c.Set("panel.session", auth.Session{Token: "test-session", User: store.User{ID: 1, Role: role}})
	})
	m.Routes(router.Group(""))

	const path = "/api/backup/panel"
	run := func(method, path, body, user string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if user != "" {
			req.Header.Set("X-Test-User", user)
		}
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		return res
	}
	if out := run(http.MethodGet, path+"/export", "", "user"); out.Code != http.StatusForbidden {
		t.Fatalf("非管理员迁移状态码 = %d", out.Code)
	}
	if out := run(http.MethodPost, path+"/import?preview=true", string(data), ""); out.Code != http.StatusOK || !strings.Contains(out.Body.String(), `"preview":true`) {
		t.Fatalf("预检失败: %d %s", out.Code, out.Body)
	}
	var job store.CronJob
	if err := db.Take(&job, "id = ?", "job-id").Error; err != gorm.ErrRecordNotFound {
		t.Fatalf("预检写入了计划任务: %+v %v", job, err)
	}
	if out := run(http.MethodPost, path+"/import?overwrite=true", string(data), ""); out.Code != http.StatusOK {
		t.Fatalf("导入失败: %d %s", out.Code, out.Body)
	}
	if err := db.Take(&job, "id = ?", "job-id").Error; err != nil ||
		job.Enabled || job.DisabledReason != store.MigratedCronNeedsReview || strings.Contains(job.Config, "scriptPath") {
		t.Fatalf("计划任务未进入待复核状态: %+v %v", job, err)
	}
	if out := run(http.MethodGet, path+"/export", "", ""); out.Code != http.StatusOK ||
		strings.Contains(out.Body.String(), "mcp.config") ||
		strings.Contains(out.Body.String(), "private-mcp-value") ||
		!strings.Contains(out.Body.String(), "custom-rule") {
		t.Fatalf("导出未正确脱敏或缺少 WAF 规则: %d %s", out.Code, out.Body)
	}
}
