package auth

import (
	"ezpanel/internal/localize"
	"github.com/gin-gonic/gin"
	"net/http/httptest"
	"testing"
)

func TestHardeningAuditDescription(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, item := range []struct{ method, path, action, expected string }{
		{"PUT", "/api/security/hardening", "enable", "开启系统加固"},
		{"PUT", "/api/security/hardening", "disable", "关闭系统加固"},
		{"POST", "/api/security/hardening/rules/:id/action", "pause", "临时解除加固保护[配置文件]"},
		{"DELETE", "/api/security/hardening/rules/:id", "DELETE", "删除加固规则[配置文件]"},
	} {
		router := gin.New()
		router.Handle(item.method, item.path, func(c *gin.Context) {
			_, target, skip := classifyAudit(c, "security", item.method, item.action, "配置文件")
			target = localize.Chinese.AuditTarget(target)
			if skip || target != item.expected {
				t.Errorf("%s: target=%q skip=%v", item.action, target, skip)
			}
		})
		router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(item.method, item.path, nil))
	}
}

func TestClassifyAuditDescriptions(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cases := []struct {
		module   string
		method   string
		pattern  string
		reqPath  string
		action   string
		name     string
		wantMod  string
		wantText string
		wantSkip bool
	}{
		{"website", "PUT", "/api/websites/:id/extras", "/api/websites/1/extras", "PUT", "example.com", "website", "修改网站高级与维护设置[example.com]", false},
		{"website", "PUT", "/api/websites/:id/rewrite", "/api/websites/1/rewrite", "PUT", "example.com", "website", "修改网站伪静态规则[example.com]", false},
		{"website", "POST", "/api/websites/:id/snapshots", "/api/websites/1/snapshots", "POST", "example.com", "website", "创建网站配置快照[example.com]", false},
		{"settings", "PUT", "/api/settings/account", "/api/settings/account", "PUT", "", "settings", "修改面板账号与安全设置", false},
		{"settings", "PUT", "/api/settings/network", "/api/settings/network", "PUT", "", "settings", "修改面板网络与端口设置", false},
		{"waf", "PUT", "/api/waf/config", "/api/waf/config", "PUT", "", "waf", "修改 WAF 全局配置", false},
		{"waf", "POST", "/api/waf/bans", "/api/waf/bans", "POST", "1.2.3.4", "waf", "添加 WAF IP 封禁[1.2.3.4]", false},
		{"security", "POST", "/api/security/firewall/rules", "/api/security/firewall/rules", "POST", "443/tcp", "security", "添加防火墙规则[443/tcp]", false},
		{"security", "PUT", "/api/security/firewall", "/api/security/firewall", "PUT", "", "security", "修改防火墙全局设置", false},
		{"auth", "POST", "/api/auth/users", "/api/auth/users", "POST", "alice", "auth", "新增面板用户[alice]", false},
		{"auth", "POST", "/api/auth/tokens", "/api/auth/tokens", "POST", "ci-bot", "auth", "创建 API 访问令牌[ci-bot]", false},
		{"database", "POST", "/api/db/servers/:sid/sessions/:pid/kill", "/api/db/servers/local/sessions/42/kill", "POST", "", "database", "终止数据库会话[42]", false},
		{"database", "POST", "/api/db/servers/:sid/databases/:name/backup-tables", "/api/db/servers/local/databases/app/backup-tables", "POST", "app", "database", "按表备份数据库[app]", false},
		{"database", "PUT", "/api/db/instances/mysql/:instance/replication/config", "/api/db/instances/mysql/default/replication/config", "PUT", "", "database", "配置 MySQL 主从参数[default]", false},
		{"database", "POST", "/api/db/instances/mysql/:instance/replication/users", "/api/db/instances/mysql/default/replication/users", "POST", "repl@%", "database", "创建 MySQL 复制账号[repl@%]", false},
		{"database", "POST", "/api/db/instances/mysql/:instance/replication/source", "/api/db/instances/mysql/default/replication/source", "POST", "192.168.10.10:3306", "database", "配置 MySQL 从库主源[192.168.10.10:3306]", false},
		{"database", "POST", "/api/db/instances/mysql/:instance/replication/pair/create", "/api/db/instances/mysql/default/replication/pair/create", "POST", "192.168.10.97:3306", "database", "生成 MySQL 主从配对代码[192.168.10.97:3306]", false},
		{"database", "POST", "/api/db/instances/mysql/:instance/replication/pair/apply", "/api/db/instances/mysql/default/replication/apply", "POST", "192.168.10.97:3306", "database", "应用 MySQL 主从配对代码[192.168.10.97:3306]", false},
		{"docker", "POST", "/api/docker/containers/:id/action", "/api/docker/containers/web/action", "restart", "web", "docker", "重启容器[web]", false},
		{"toolbox", "POST", "/api/toolbox/systemd/services/:name/action", "/api/toolbox/systemd/services/nginx.service/action", "enable", "nginx.service", "toolbox", "启用 Systemd 开机自启[nginx.service]", false},
	}

	for _, tc := range cases {
		router := gin.New()
		router.Handle(tc.method, tc.pattern, func(c *gin.Context) {
			mod, target, skip := classifyAudit(c, tc.module, tc.method, tc.action, tc.name)
			target = localize.Chinese.AuditTarget(target)
			if mod != tc.wantMod || target != tc.wantText || skip != tc.wantSkip {
				t.Errorf("%s %s: got (%q, %q, %v), want (%q, %q, %v)",
					tc.method, tc.pattern, mod, target, skip, tc.wantMod, tc.wantText, tc.wantSkip)
			}
		})
		router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(tc.method, tc.reqPath, nil))
	}
}
