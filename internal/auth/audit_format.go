package auth

import (
	"strings"

	"github.com/gin-gonic/gin"
)

// classifyAudit maps raw route + HTTP method into a clean module category and human-readable Chinese detail.
// Returns skip=true when the route should not be recorded in operation logs.
func classifyAudit(c *gin.Context, module, method, action, name string) (auditModule, target string, skip bool) {
	path := c.FullPath()
	auditModule = module

	// 1. 计划任务：只记录 新增、修改、删除、执行
	if module == "cron" {
		switch {
		case method == "POST" && (path == "/api/crons" || path == "/api/crons/"):
			return "cron", withBracket("新增计划任务", name), false
		case method == "PUT" && path == "/api/crons/:id":
			return "cron", withBracket("修改计划任务", firstNonEmpty(name, c.Param("id"))), false
		case method == "DELETE" && path == "/api/crons/:id":
			return "cron", withBracket("删除计划任务", firstNonEmpty(name, c.Param("id"))), false
		case method == "POST" && path == "/api/crons/:id/run":
			return "cron", withBracket("执行计划任务", firstNonEmpty(name, c.Param("id"))), false
		default:
			return "cron", "", true
		}
	}

	// 2. 应用配置：将所有应用的设置、性能调整、端口、远程访问、扩展等归类为 app_config
	if isAppConfigRoute(module, path) {
		auditModule = "app_config"
		return auditModule, formatAppConfigTarget(c, method, path, name), false
	}

	// 3. 应用管理
	if module == "software" {
		appName := firstNonEmpty(name, c.Param("id"))
		switch {
		case strings.HasSuffix(path, "/install"):
			return "software", withBracket("安装应用", appName), false
		case strings.HasSuffix(path, "/uninstall"):
			return "software", withBracket("卸载应用", appName), false
		case strings.HasSuffix(path, "/update"):
			return "software", withBracket("更新应用", appName), false
		case strings.HasSuffix(path, "/service") || strings.Contains(path, "/instances/:instance/action"):
			return "software", withBracket("控制应用服务", appName), false
		case strings.HasSuffix(path, "/check-updates"):
			return "software", "检查应用更新", false
		default:
			return "software", withBracket(defaultVerb(method)+"应用", appName), false
		}
	}

	// 4. 网站管理
	if module == "website" {
		site := firstNonEmpty(name, c.Param("id"))
		switch {
		case method == "POST" && path == "/api/websites":
			return "website", withBracket("创建网站", site), false
		case method == "DELETE" && path == "/api/websites/:id":
			return "website", withBracket("删除网站", site), false
		case method == "PUT" && path == "/api/websites/:id":
			return "website", withBracket("修改网站基础设置", site), false
		case strings.HasSuffix(path, "/remark"):
			return "website", withBracket("修改网站备注", site), false
		case strings.HasSuffix(path, "/enable"):
			return "website", withBracket("启用网站", site), false
		case strings.HasSuffix(path, "/disable"):
			return "website", withBracket("停用网站", site), false
		case strings.HasSuffix(path, "/start"):
			return "website", withBracket("启动网站", site), false
		case strings.HasSuffix(path, "/stop"):
			return "website", withBracket("停止网站", site), false
		case strings.HasSuffix(path, "/restart"):
			return "website", withBracket("重启网站", site), false
		case strings.HasSuffix(path, "/runtime-restart"):
			return "website", withBracket("重启项目运行环境", site), false
		case strings.HasSuffix(path, "/runtime-registry"):
			return "website", withBracket("修改项目镜像源配置", site), false
		case strings.HasSuffix(path, "/python-packages"):
			return "website", withBracket("管理 Python 依赖包", site), false
		case strings.HasSuffix(path, "/node-packages"):
			return "website", withBracket("管理 Node.js 依赖包", site), false
		case strings.HasSuffix(path, "/ssl") && method == "DELETE":
			return "website", withBracket("关闭网站 SSL", site), false
		case strings.HasSuffix(path, "/ssl/check"):
			return "website", withBracket("检测网站 SSL 证书", site), false
		case strings.Contains(path, "/ssl/bindings"):
			return "website", withBracket(defaultVerb(method)+"网站 SSL 证书绑定", site), false
		case strings.HasSuffix(path, "/ssl") || strings.Contains(path, "/ssl/"):
			return "website", withBracket("配置网站 SSL", site), false
		case strings.HasSuffix(path, "/rewrite"):
			return "website", withBracket("修改网站伪静态规则", site), false
		case strings.HasSuffix(path, "/redirect"):
			return "website", withBracket("修改网站重定向规则", site), false
		case strings.HasSuffix(path, "/extras"):
			return "website", withBracket("修改网站高级与维护设置", site), false
		case strings.HasSuffix(path, "/fix-permissions"):
			return "website", withBracket("修复网站目录权限", site), false
		case strings.HasSuffix(path, "/logs") && method == "DELETE":
			return "website", withBracket("清空网站日志", site), false
		case strings.HasSuffix(path, "/clone"):
			return "website", withBracket("克隆网站", site), false
		case strings.Contains(path, "/snapshots") && strings.HasSuffix(path, "/restore"):
			return "website", withBracket("恢复网站配置快照", site), false
		case strings.Contains(path, "/snapshots"):
			return "website", withBracket("创建网站配置快照", site), false
		case strings.Contains(path, "/advanced/pages"):
			return "website", withBracket("修改网站默认页配置", firstNonEmpty(name, c.Param("kind"))), false
		case strings.HasSuffix(path, "/advanced/default-site"):
			return "website", "修改默认站点配置", false
		case strings.HasSuffix(path, "/advanced/tls"):
			return "website", "修改全局 TLS 协议设置", false
		case strings.HasSuffix(path, "/nginx/reload"):
			return "website", "重载 OpenResty/Nginx 配置", false
		case strings.HasSuffix(path, "/columns"):
			return "website", "保存网站列表显示列", false
		case strings.HasSuffix(path, "/proxy") || strings.Contains(path, "/proxy/"):
			return "website", withBracket("修改网站反向代理", site), false
		case strings.HasSuffix(path, "/php"):
			return "website", withBracket("切换网站 PHP 版本", site), false
		case strings.HasSuffix(path, "/waf"):
			return "waf", withBracket("修改站点 WAF 配置", site), false
		default:
			if !isHTTPMethod(action) && action != "" && name != "" {
				return "website", action + "[" + name + "]", false
			}
			return "website", withBracket(defaultVerb(method)+"网站配置", site), false
		}
	}

	// 5. 数据库管理
	if module == "database" {
		dbName := firstNonEmpty(name, c.Param("name"), c.Param("table"), c.Param("database"), c.Param("id"))
		switch {
		case strings.Contains(path, "/sessions/") && strings.HasSuffix(path, "/kill"):
			return "database", withBracket("终止数据库会话", firstNonEmpty(c.Param("pid"), dbName)), false
		case strings.HasSuffix(path, "/backup-tables"):
			return "database", withBracket("按表备份数据库", dbName), false
		case strings.HasSuffix(path, "/trash/empty"):
			return "database", "清空数据库回收站", false
		case strings.Contains(path, "/trash/") && strings.HasSuffix(path, "/restore"):
			return "database", withBracket("从回收站恢复数据库", dbName), false
		case strings.Contains(path, "/trash/") && method == "DELETE":
			return "database", withBracket("彻底删除回收站数据库", dbName), false
		case strings.Contains(path, "/sqlite/files") && strings.Contains(path, "/backups"):
			if method == "POST" && strings.HasSuffix(path, "/restore") {
				return "database", withBracket("恢复 SQLite 备份", c.Param("filename")), false
			}
			if method == "DELETE" {
				return "database", withBracket("删除 SQLite 备份", c.Param("filename")), false
			}
			return "database", withBracket("备份 SQLite 数据库", dbName), false
		case strings.Contains(path, "/sqlite/files") && strings.HasSuffix(path, "/rows"):
			return "database", withBracket(defaultVerb(method)+" SQLite 数据行", c.Param("table")), false
		case strings.Contains(path, "/sqlite/files") && strings.HasSuffix(path, "/query"):
			return "database", "执行 SQLite SQL 查询", false
		case path == "/api/db/sqlite/files" && method == "POST":
			return "database", withBracket("添加 SQLite 数据库", dbName), false
		case path == "/api/db/sqlite/files/:id" && method == "DELETE":
			return "database", withBracket("移除 SQLite 数据库", dbName), false
		case strings.HasSuffix(path, "/backups/batch"):
			return "database", "批量备份数据库", false
		case strings.Contains(path, "/backups") && strings.HasSuffix(path, "/restore"):
			return "database", withBracket("恢复数据库备份", dbName), false
		case strings.Contains(path, "/backups"):
			if method == "DELETE" {
				return "database", withBracket("删除数据库备份", firstNonEmpty(c.Param("filename"), dbName)), false
			}
			return "database", withBracket("备份数据库", dbName), false
		case strings.HasSuffix(path, "/password/reveal") || strings.HasSuffix(path, "/root-password/reveal"):
			return "database", "", true
		case strings.HasSuffix(path, "/root-password/reset"):
			return "database", withBracket("重置数据库 Root 密码", dbName), false
		case strings.Contains(path, "/root-password"):
			return "database", withBracket("修改数据库 Root 密码", dbName), false
		case strings.Contains(path, "/password"):
			return "database", withBracket("修改数据库密码", dbName), false
		case strings.HasSuffix(path, "/metadata") || strings.HasSuffix(path, "/remark"):
			return "database", withBracket("修改数据库备注", dbName), false
		case strings.HasSuffix(path, "/access"):
			return "database", withBracket("修改数据库访问权限", dbName), false
		case strings.HasSuffix(path, "/query"):
			return "database", withBracket("执行 SQL 查询", dbName), false
		case strings.HasSuffix(path, "/databases/batch"):
			return "database", "批量操作数据库", false
		case strings.HasSuffix(path, "/databases") && method == "POST":
			return "database", withBracket("新建数据库", dbName), false
		case (strings.HasSuffix(path, "/databases/:name") || strings.HasSuffix(path, "/databases/:database")) && method == "DELETE":
			return "database", withBracket("删除数据库", dbName), false
		case strings.HasSuffix(path, "/users") && method == "POST":
			return "database", withBracket("新建数据库用户", dbName), false
		case strings.HasSuffix(path, "/users") && method == "DELETE":
			return "database", withBracket("删除数据库用户", dbName), false
		case strings.HasSuffix(path, "/import/run") || strings.HasSuffix(path, "/run"):
			return "database", withBracket("导入数据库文件", dbName), false
		case strings.HasSuffix(path, "/servers/test"):
			return "database", "测试远程数据库连接", false
		case strings.HasSuffix(path, "/columns"):
			return "database", "保存数据库列表显示列", false
		case strings.Contains(path, "/servers"):
			return "database", withBracket(defaultVerb(method)+"远程数据库配置", dbName), false
		default:
			if !isHTTPMethod(action) && action != "" && name != "" {
				return "database", action + "[" + name + "]", false
			}
			return "database", withBracket(defaultVerb(method)+"数据库", dbName), false
		}
	}

	// 6. 文件管理
	if module == "file" {
		switch {
		case strings.HasSuffix(path, "/create"):
			return "file", withBracket("新建文件/目录", name), false
		case strings.HasSuffix(path, "/content"):
			return "file", withBracket("编辑保存文件", name), false
		case strings.HasSuffix(path, "/rename"):
			return "file", withBracket("重命名文件", name), false
		case strings.HasSuffix(path, "/move"):
			return "file", withBracket("移动文件", name), false
		case strings.HasSuffix(path, "/copy"):
			return "file", withBracket("复制文件", name), false
		case strings.HasSuffix(path, "/delete") || strings.Contains(path, "/trash"):
			return "file", withBracket("删除/清理文件", name), false
		case strings.HasSuffix(path, "/compress"):
			return "file", withBracket("压缩文件", name), false
		case strings.HasSuffix(path, "/extract"):
			return "file", withBracket("解压文件", name), false
		case strings.HasSuffix(path, "/chmod") || strings.HasSuffix(path, "/chown") || strings.Contains(path, "/permissions"):
			return "file", withBracket("修改文件权限", name), false
		case strings.HasSuffix(path, "/remark"):
			return "file", withBracket("修改文件备注", name), false
		case strings.Contains(path, "/upload"):
			return "file", withBracket("上传文件", name), false
		case strings.HasSuffix(path, "/download"):
			return "file", withBracket("下载文件", name), false
		default:
			return "file", withBracket(defaultVerb(method)+"文件", name), false
		}
	}

	// 7. 面板设置
	if module == "settings" {
		switch {
		case strings.HasSuffix(path, "/basic"):
			return "settings", "修改面板基础设置", false
		case strings.HasSuffix(path, "/menus"):
			return "settings", "修改面板菜单设置", false
		case strings.HasSuffix(path, "/account"):
			return "settings", "修改面板账号与安全设置", false
		case strings.HasSuffix(path, "/network"):
			return "settings", "修改面板网络与端口设置", false
		case strings.HasSuffix(path, "/terminal"):
			return "settings", "修改面板终端设置", false
		case strings.HasSuffix(path, "/navigation"):
			return "settings", "修改面板导航设置", false
		case strings.Contains(path, "/security"):
			return "settings", "修改面板安全设置", false
		default:
			if !isHTTPMethod(action) && action != "" {
				return "settings", withBracket(action, name), false
			}
			return "settings", withBracket("修改面板设置", name), false
		}
	}

	// 7.5 认证 / 用户 / API 令牌管理
	if module == "auth" {
		targetID := firstNonEmpty(name, c.Param("id"))
		switch {
		case strings.Contains(path, "/users") && method == "POST":
			return "auth", withBracket("新增面板用户", targetID), false
		case strings.Contains(path, "/users") && strings.HasSuffix(path, "/status"):
			return "auth", withBracket("修改用户状态", targetID), false
		case strings.Contains(path, "/users") && strings.HasSuffix(path, "/password"):
			if action == "修改面板账号" {
				return "auth", withBracket(action, targetID), false
			}
			return "auth", withBracket("重置用户密码", targetID), false
		case strings.Contains(path, "/users") && strings.HasSuffix(path, "/permissions"):
			return "auth", withBracket("修改用户模块权限", targetID), false
		case strings.Contains(path, "/users") && method == "DELETE":
			return "auth", withBracket("删除面板用户", targetID), false
		case strings.Contains(path, "/tokens") && method == "POST":
			return "auth", withBracket("创建 API 访问令牌", targetID), false
		case strings.Contains(path, "/tokens") && method == "DELETE":
			return "auth", withBracket("撤销 API 访问令牌", targetID), false
		case strings.HasSuffix(path, "/totp/setup"):
			return "auth", "初始化双因素认证(2FA)", false
		case strings.HasSuffix(path, "/totp/enable"):
			return "auth", "启用双因素认证(2FA)", false
		case strings.HasSuffix(path, "/totp/disable"):
			return "auth", "关闭双因素认证(2FA)", false
		case strings.Contains(path, "/sso/config"):
			return "auth", "修改单点登录(SSO)配置", false
		case strings.HasSuffix(path, "/password"):
			return "auth", "修改当前账号密码", false
		default:
			if !isHTTPMethod(action) && action != "" {
				return "auth", withBracket(action, targetID), false
			}
			return "auth", withBracket(defaultVerb(method)+"账号安全配置", targetID), false
		}
	}

	// 8. WAF
	if module == "waf" {
		targetID := firstNonEmpty(name, c.Param("id"), c.Param("kind"))
		switch {
		case strings.HasSuffix(path, "/config/reset"):
			return "waf", "重置 WAF 全局配置", false
		case strings.HasSuffix(path, "/config/import"):
			return "waf", "导入 WAF 配置", false
		case strings.HasSuffix(path, "/config"):
			return "waf", "修改 WAF 全局配置", false
		case strings.Contains(path, "/lists/") && strings.HasSuffix(path, "/import"):
			return "waf", withBracket("导入 WAF 名单", targetID), false
		case strings.Contains(path, "/lists/") && method == "DELETE":
			return "waf", withBracket("清空 WAF 名单", targetID), false
		case strings.Contains(path, "/lists/"):
			return "waf", withBracket("修改 WAF 名单", targetID), false
		case strings.Contains(path, "/rules/builtin"):
			return "waf", withBracket("修改 WAF 内置规则", targetID), false
		case strings.Contains(path, "/rules/custom"):
			return "waf", withBracket(defaultVerb(method)+" WAF 自定义规则", targetID), false
		case strings.Contains(path, "/rules"):
			return "waf", withBracket(defaultVerb(method)+" WAF 规则", targetID), false
		case strings.Contains(path, "/bans") && strings.HasSuffix(path, "/firewall"):
			return "waf", withBracket("同步 WAF 封禁至防火墙", targetID), false
		case strings.Contains(path, "/bans") && method == "DELETE":
			return "waf", withBracket("解除 WAF IP 封禁", targetID), false
		case strings.Contains(path, "/bans"):
			return "waf", withBracket("添加 WAF IP 封禁", targetID), false
		case strings.Contains(path, "/events") && strings.HasSuffix(path, "/allow"):
			return "waf", withBracket("从拦截日志添加 WAF 白名单", targetID), false
		case strings.Contains(path, "/events") && method == "DELETE":
			return "waf", "清空 WAF 拦截日志", false
		case strings.Contains(path, "/exemptions"):
			return "waf", withBracket(defaultVerb(method)+" WAF 白名单", targetID), false
		case strings.Contains(path, "/sites"):
			return "waf", withBracket("修改站点 WAF 策略", firstNonEmpty(name, c.Param("siteId"), c.Param("id"))), false
		case strings.HasSuffix(path, "/engine/sync"):
			return "waf", "同步 WAF 引擎配置", false
		case strings.HasSuffix(path, "/geoip/sync"):
			return "waf", "同步 WAF GeoIP 数据库", false
		case strings.HasSuffix(path, "/simulate"):
			return "waf", "执行 WAF 规则模拟测试", false
		case strings.HasSuffix(path, "/digest/test"):
			return "waf", "测试 WAF 摘要通知", false
		default:
			return "waf", withBracket(defaultVerb(method)+" WAF 配置", targetID), false
		}
	}

	// 9. Docker
	if module == "docker" {
		targetID := firstNonEmpty(name, c.Param("id"), c.Param("name"))
		switch {
		case strings.Contains(path, "/containers") && strings.HasSuffix(path, "/action"):
			verbs := map[string]string{
				"start": "启动容器", "stop": "停止容器", "restart": "重启容器",
				"pause": "暂停容器", "unpause": "恢复容器", "kill": "强制终止容器",
			}
			if verb := verbs[strings.ToLower(action)]; verb != "" {
				return "docker", withBracket(verb, targetID), false
			}
			return "docker", withBracket("控制容器状态", targetID), false
		case strings.Contains(path, "/containers") && strings.HasSuffix(path, "/start"):
			return "docker", withBracket("启动容器", targetID), false
		case strings.Contains(path, "/containers") && strings.HasSuffix(path, "/stop"):
			return "docker", withBracket("停止容器", targetID), false
		case strings.Contains(path, "/containers") && strings.HasSuffix(path, "/restart"):
			return "docker", withBracket("重启容器", targetID), false
		case strings.Contains(path, "/containers") && strings.HasSuffix(path, "/update"):
			return "docker", withBracket("更新容器配置", targetID), false
		case strings.Contains(path, "/containers") && strings.HasSuffix(path, "/recreate"):
			return "docker", withBracket("重建容器", targetID), false
		case strings.Contains(path, "/containers") && strings.HasSuffix(path, "/commit"):
			return "docker", withBracket("提交容器为镜像", targetID), false
		case strings.Contains(path, "/containers") && strings.HasSuffix(path, "/exec"):
			return "docker", withBracket("在容器中执行命令", targetID), false
		case strings.Contains(path, "/containers") && strings.Contains(path, "/files/"):
			return "docker", withBracket("操作容器文件", targetID), false
		case strings.Contains(path, "/containers") && method == "DELETE":
			return "docker", withBracket("删除容器", targetID), false
		case strings.Contains(path, "/containers") && method == "POST":
			return "docker", withBracket("创建容器", targetID), false
		case strings.Contains(path, "/images") && strings.HasSuffix(path, "/pull"):
			return "docker", withBracket("拉取 Docker 镜像", targetID), false
		case strings.Contains(path, "/images") && strings.HasSuffix(path, "/push"):
			return "docker", withBracket("推送 Docker 镜像", targetID), false
		case strings.Contains(path, "/images") && strings.HasSuffix(path, "/load"):
			return "docker", withBracket("导入 Docker 镜像", targetID), false
		case strings.Contains(path, "/images") && strings.HasSuffix(path, "/build"):
			return "docker", withBracket("构建 Docker 镜像", targetID), false
		case strings.Contains(path, "/images") && strings.HasSuffix(path, "/tag"):
			return "docker", withBracket("标记 Docker 镜像", targetID), false
		case strings.Contains(path, "/images") && method == "DELETE":
			return "docker", withBracket("删除 Docker 镜像", targetID), false
		case strings.Contains(path, "/networks") && strings.HasSuffix(path, "/connect"):
			return "docker", withBracket("连接 Docker 网络", targetID), false
		case strings.Contains(path, "/networks"):
			return "docker", withBracket(defaultVerb(method)+" Docker 网络", targetID), false
		case strings.Contains(path, "/volumes"):
			return "docker", withBracket(defaultVerb(method)+" Docker 存储卷", targetID), false
		case strings.Contains(path, "/compose"):
			return "docker", withBracket(defaultVerb(method)+" Compose 编排", targetID), false
		case strings.Contains(path, "/prune"):
			return "docker", withBracket("清理闲置 Docker 资源", firstNonEmpty(c.Param("kind"), targetID)), false
		case strings.Contains(path, "/appstore/deploy"):
			return "docker", withBracket("部署 Docker 应用", targetID), false
		default:
			return "docker", withBracket(defaultVerb(method)+" Docker 资源", targetID), false
		}
	}

	// 10. 安全管理
	if module == "security" {
		targetID := firstNonEmpty(name, c.Param("name"), c.Param("id"))
		switch {
		case strings.Contains(path, "/hardening"):
			labels := map[string]string{
				"enable": "开启系统加固", "disable": "关闭系统加固", "scan": "检查系统加固",
				"baseline": "更新加固基线", "pause": "临时解除加固保护", "resume": "恢复加固保护",
			}
			if label := labels[action]; label != "" {
				if action == "enable" || action == "disable" || action == "scan" {
					return "security", label, false
				}
				return "security", withBracket(label, targetID), false
			}
			return "security", withBracket(defaultVerb(method)+"加固规则", targetID), false
		case strings.HasSuffix(path, "/firewall") && method == "PUT":
			return "security", "修改防火墙全局设置", false
		case strings.HasSuffix(path, "/firewall/rules/batch"):
			return "security", "批量操作防火墙规则", false
		case strings.HasSuffix(path, "/firewall/import"):
			return "security", "导入防火墙规则", false
		case strings.HasSuffix(path, "/firewall/ip-pools/update"):
			return "security", "更新防火墙 IP 规则库", false
		case strings.Contains(path, "/firewall/rules") && method == "POST":
			return "security", withBracket("添加防火墙规则", targetID), false
		case strings.Contains(path, "/firewall"):
			return "security", withBracket(defaultVerb(method)+"防火墙规则", targetID), false
		case strings.HasSuffix(path, "/ssh/service"):
			return "security", "控制 SSH 服务状态", false
		case strings.Contains(path, "/ssh/users") && strings.HasSuffix(path, "/password"):
			return "security", withBracket("修改 SSH 用户密码", targetID), false
		case strings.Contains(path, "/ssh/users") && strings.HasSuffix(path, "/keys"):
			return "security", withBracket("配置 SSH 公钥", targetID), false
		case strings.Contains(path, "/ssh/users"):
			return "security", withBracket(defaultVerb(method)+" SSH 用户", targetID), false
		case strings.Contains(path, "/ssh"):
			return "security", "修改 SSH 安全设置", false
		case strings.Contains(path, "/fail2ban"):
			return "security", withBracket(defaultVerb(method)+" Fail2ban 规则", targetID), false
		default:
			return "security", withBracket(defaultVerb(method)+"安全设置", targetID), false
		}
	}

	// 11. 证书管理
	if module == "certificate" {
		certName := firstNonEmpty(name, c.Param("id"))
		switch {
		case strings.Contains(path, "/orders") || strings.Contains(path, "/apply"):
			return "certificate", withBracket("申请 SSL 证书", certName), false
		case strings.Contains(path, "/renew"):
			return "certificate", withBracket("续签 SSL 证书", certName), false
		case strings.Contains(path, "/deploy"):
			return "certificate", withBracket("部署 SSL 证书", certName), false
		case method == "DELETE":
			return "certificate", withBracket("删除 SSL 证书", certName), false
		default:
			return "certificate", withBracket(defaultVerb(method)+" SSL 证书", certName), false
		}
	}

	// 12. 告警管理
	if module == "alerts" {
		targetID := firstNonEmpty(name, c.Param("id"))
		switch {
		case strings.Contains(path, "/channels") && strings.HasSuffix(path, "/test"):
			return "alerts", withBracket("测试告警通道", targetID), false
		case strings.Contains(path, "/channels"):
			return "alerts", withBracket(defaultVerb(method)+"告警通道", targetID), false
		case strings.Contains(path, "/rules"):
			return "alerts", withBracket(defaultVerb(method)+"告警规则", targetID), false
		default:
			return "alerts", withBracket(defaultVerb(method)+"告警配置", targetID), false
		}
	}

	// 13. 应用插件
	if module == "plugins" || strings.HasPrefix(module, "plugin:") {
		pluginID := firstNonEmpty(name, c.Param("id"))
		switch {
		case strings.HasSuffix(path, "/enable"):
			return "plugins", withBracket("启用插件", pluginID), false
		case strings.HasSuffix(path, "/disable"):
			return "plugins", withBracket("停用插件", pluginID), false
		case strings.HasSuffix(path, "/config"):
			return "plugins", withBracket("修改插件配置", pluginID), false
		case method == "DELETE":
			return "plugins", withBracket("卸载插件", pluginID), false
		case method == "POST":
			return "plugins", withBracket("安装插件", pluginID), false
		default:
			return "plugins", withBracket(defaultVerb(method)+"插件", pluginID), false
		}
	}

	// 14. 系统工具
	if module == "toolbox" {
		tool := firstNonEmpty(name, c.Param("name"), c.Param("section"), c.Param("tool"), c.Param("id"))
		switch {
		case strings.Contains(path, "/systemd/services/") && strings.HasSuffix(path, "/action"):
			verbs := map[string]string{
				"start":   "启动 Systemd 服务",
				"stop":    "停止 Systemd 服务",
				"restart": "重启 Systemd 服务",
				"reload":  "重载 Systemd 服务",
				"enable":  "启用 Systemd 开机自启",
				"disable": "禁用 Systemd 开机自启",
			}
			if verb := verbs[strings.ToLower(action)]; verb != "" {
				return "toolbox", withBracket(verb, tool), false
			}
			return "toolbox", withBracket("操作 Systemd 服务", tool), false
		case strings.Contains(path, "/swap"):
			return "toolbox", "调整 Swap 虚拟内存", false
		case strings.Contains(path, "/dns/test"):
			return "toolbox", "测试系统 DNS 延迟", false
		case strings.Contains(path, "/dns"):
			return "toolbox", "修改系统 DNS 设置", false
		case strings.Contains(path, "/timezone") || strings.Contains(path, "/time"):
			return "toolbox", "修改系统时区/时间", false
		case strings.Contains(path, "/hostname"):
			return "toolbox", "修改主机名", false
		case strings.Contains(path, "/kernel"):
			return "toolbox", "修改内核参数", false
		case strings.Contains(path, "/ip"):
			return "toolbox", "修改系统网络 IP 设置", false
		case strings.Contains(path, "/mirrors"):
			return "toolbox", "修改系统软件源镜像", false
		case strings.Contains(path, "/hosts"):
			return "toolbox", "修改系统 Hosts 文件", false
		case strings.Contains(path, "/commands"):
			return "toolbox", "修改常用命令", false
		case strings.Contains(path, "/disk") || strings.Contains(path, "/mount"):
			return "toolbox", withBracket("磁盘挂载操作", tool), false
		case strings.Contains(path, "/cleanup/schedule"):
			return "toolbox", "修改系统定时清理计划", false
		case strings.Contains(path, "/clean"):
			return "toolbox", "执行系统垃圾清理", false
		default:
			return "toolbox", withBracket(defaultVerb(method)+"系统工具", tool), false
		}
	}

	// 15. 默认回退
	if !isHTTPMethod(action) && action != "" && name != "" {
		return auditModule, action + "[" + name + "]", false
	}
	if name != "" {
		return auditModule, withBracket(defaultVerb(method)+"配置", name), false
	}
	return auditModule, path, false
}

func isHTTPMethod(v string) bool {
	switch strings.ToUpper(strings.TrimSpace(v)) {
	case "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS":
		return true
	default:
		return false
	}
}

func isAppConfigRoute(module, path string) bool {
	if module == "database" && strings.Contains(path, "/extensions") {
		return true
	}
	if module != "software" {
		return false
	}
	for _, seg := range []string{
		"/settings", "/options", "/port", "/remote-access",
		"/config", "/extensions", "/php/", "/nginx/",
		"/frp/", "/ftp/", "/clamav/", "/rsync/", "/supervisor/", "/phpmyadmin/",
	} {
		if strings.Contains(path, seg) {
			return true
		}
	}
	return false
}

func formatAppConfigTarget(c *gin.Context, method, path, name string) string {
	appName := firstNonEmpty(name, c.Param("id"), c.Param("instance"))
	switch {
	case strings.Contains(path, "/frp/"):
		return withBracket(defaultVerb(method)+" Frp 服务配置", firstNonEmpty(name, c.Param("role")))
	case strings.Contains(path, "/supervisor/"):
		verb := "保存守护进程配置"
		if strings.HasSuffix(path, "/log") {
			verb = "清理守护进程日志"
			appName = firstNonEmpty(c.Query("name"), "Supervisor")
		} else if strings.HasSuffix(path, "/action") {
			switch c.GetString("panel.auditAction") {
			case "start":
				verb = "启动守护进程"
			case "stop":
				verb = "停止守护进程"
			case "restart":
				verb = "重启守护进程"
			case "delete":
				verb = "删除守护进程"
			}
		}
		return withBracket(verb, appName)
	case strings.Contains(path, "/extensions"):
		ext := firstNonEmpty(c.Param("name"), name)
		if method == "DELETE" {
			return withBracket("卸载应用扩展", ext)
		}
		return withBracket("安装应用扩展", ext)
	case strings.HasSuffix(path, "/port"):
		return withBracket("修改应用端口", appName)
	case strings.HasSuffix(path, "/remote-access"):
		return withBracket("修改远程访问设置", appName)
	case strings.HasSuffix(path, "/options"):
		return withBracket("调整应用性能参数", appName)
	case strings.HasSuffix(path, "/settings") || strings.Contains(path, "/config"):
		return withBracket("修改应用配置文件", appName)
	default:
		return withBracket(defaultVerb(method)+"应用设置", appName)
	}
}

func withBracket(verb, item string) string {
	item = strings.TrimSpace(item)
	if item == "" {
		return verb
	}
	return verb + "[" + item + "]"
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func defaultVerb(method string) string {
	switch method {
	case "POST":
		return "新增"
	case "PUT", "PATCH":
		return "修改"
	case "DELETE":
		return "删除"
	default:
		return "操作"
	}
}
