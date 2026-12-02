package docker

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"gopkg.in/yaml.v3"
)

func TestWordPressStoreUsesOnlyManagedMySQL(t *testing.T) {
	app, ok := findDockerApp("wordpress")
	if !ok {
		t.Fatal("WordPress 模板缺失")
	}
	var config struct {
		Services map[string]struct {
			Environment map[string]string
		}
		Networks map[string]struct {
			External bool
			Name     string
		}
	}
	if err := yaml.Unmarshal([]byte(app.ComposeTemplate), &config); err != nil {
		t.Fatal(err)
	}
	network := config.Networks["default"]
	if len(config.Services) != 1 || config.Services["wordpress"].Environment["WORDPRESS_DB_HOST"] != "${WORDPRESS_DB_HOST}" ||
		!network.External || network.Name != "ezpanel-network" {
		t.Fatal("WordPress 应只部署主服务，并通过面板网络连接 MySQL")
	}

	router := gin.New()
	router.POST("/deploy", (&Module{}).deployDockerApp)
	req := httptest.NewRequest(http.MethodPost, "/deploy", bytes.NewBufferString(`{
		"appId":"wordpress", "env":{"MYSQL_PASSWORD":"temporary-test-password"}
	}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "请选择面板管理的 MySQL 实例") {
		t.Fatalf("未选择面板 MySQL 时应拒绝部署：%d %s", rec.Code, rec.Body.String())
	}
}
