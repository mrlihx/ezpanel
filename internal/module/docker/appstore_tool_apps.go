package docker

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"

	"golang.org/x/crypto/bcrypt"
)

var kafkaClientUser = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

func prepareToolStoreCredentials(appID string, env map[string]string) error {
	switch appID {
	case "maxkey", "apollo":
		key, prefix := "MAXKEY_ADMIN_PASSWORD", "{bcrypt}"
		if appID == "apollo" {
			key, prefix = "APOLLO_ADMIN_PASSWORD", ""
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(env[key]), bcrypt.DefaultCost)
		if err != nil {
			return errors.New("初始管理员密码不能超过 72 字节")
		}
		env[key+"_HEX"] = hex.EncodeToString([]byte(prefix + string(hash)))
		delete(env, key)
	case "qbittorrent":
		username := env["QBITTORRENT_ADMIN_USER"]
		if strings.ContainsAny(username, ",;\"\\=") || strings.TrimSpace(username) != username {
			return errors.New("qBittorrent 管理员账号不能包含引号、反斜线、等号、逗号、分号或首尾空格")
		}
		var salt [16]byte
		rand.Read(salt[:])
		hash, err := pbkdf2.Key(sha512.New, env["QBITTORRENT_ADMIN_PASSWORD"], salt[:], 100000, 64)
		if err != nil {
			return err
		}
		env["QBITTORRENT_PASSWORD_HASH"] = base64.StdEncoding.EncodeToString(salt[:]) + ":" + base64.StdEncoding.EncodeToString(hash)
		delete(env, "QBITTORRENT_ADMIN_PASSWORD")
	case "bark-server":
		user, password := env["BARK_SERVER_BASIC_AUTH_USER"], env["BARK_SERVER_BASIC_AUTH_PASSWORD"]
		if (user == "") != (password == "") || strings.Contains(user, ":") {
			return errors.New("Bark 认证账号和密码须同时填写，账号不能包含冒号")
		}
	case "kafka":
		user, password := env["KAFKA_CLIENT_USER"], env["KAFKA_CLIENT_PASSWORD"]
		if (user == "") != (password == "") || (user != "" && !kafkaClientUser.MatchString(user)) {
			return errors.New("Kafka 认证账号和密码须同时填写，账号只支持字母、数字、下划线和连字符")
		}
		env["KAFKA_CLIENT_PROTOCOL"] = "PLAINTEXT"
		env["KAFKA_CLIENT_JAAS"] = "org.apache.kafka.common.security.plain.PlainLoginModule required;"
		if user != "" {
			env["KAFKA_CLIENT_PROTOCOL"] = "SASL_PLAINTEXT"
			quoted := strings.NewReplacer("\\", "\\\\", "\"", "\\\"").Replace(password)
			jaas := "org.apache.kafka.common.security.plain.PlainLoginModule required user_" + user + "=\"" + quoted + "\";"
			// 官方镜像直接生成 Java properties，属性解码后仍须保留 JAAS 的转义。
			var property strings.Builder
			for _, ch := range utf16.Encode([]rune(jaas)) {
				switch {
				case ch == '\\':
					property.WriteString("\\\\")
				case ch > 127:
					fmt.Fprintf(&property, "\\u%04x", ch)
				default:
					property.WriteByte(byte(ch))
				}
			}
			env["KAFKA_CLIENT_JAAS"] = property.String()
			delete(env, "KAFKA_CLIENT_PASSWORD")
		}
	case "gatus":
		user, password := env["GATUS_AUTH_USER"], env["GATUS_AUTH_PASSWORD"]
		if (user == "") != (password == "") || strings.Contains(user, ":") {
			return errors.New("Gatus 认证账号和密码须同时填写，账号不能包含冒号")
		}
		if user != "" {
			hash, err := bcrypt.GenerateFromPassword([]byte(password), 9)
			if err != nil {
				return errors.New("Gatus 认证密码不能超过 72 字节")
			}
			env["GATUS_AUTH_USER_YAML"] = strconv.Quote(strings.ReplaceAll(user, "$", "$$"))
			env["GATUS_AUTH_PASSWORD_HASH"] = base64.StdEncoding.EncodeToString(hash)
		}
		delete(env, "GATUS_AUTH_PASSWORD")
	}
	return nil
}

var toolDockerApps = []DockerAppSpec{
	{
		ID:          "qinglong",
		Name:        "青龙面板",
		Category:    "效率/工具",
		Description: "定时任务管理面板，支持脚本、日志和环境变量管理。",
		Image:       "whyour/qinglong:2.24.0",
		DefaultPort: 5700,
		ComposeTemplate: `services:
  qinglong:
    image: whyour/qinglong:2.24.0
    restart: unless-stopped
    ports:
      - "{{PORT}}:5700"
    volumes:
      - qinglong_data:/ql/data
volumes:
  qinglong_data:
`,
	},
	{
		ID:           "pagespy",
		Name:         "PageSpy",
		Category:     "效率/工具",
		Description:  "网页远程调试工具，查看接入页面的控制台、网络请求和设备信息。",
		Requirements: "调试会话可能包含敏感数据，控制台使用部署时设置的密码登录。",
		Image:        "ghcr.io/huolalatech/page-spy-web:v2.4.10",
		DefaultPort:  6752,
		EnvFields: []AppEnvField{
			{Label: "控制台登录密码", Key: "PAGESPY_PASSWORD", Secret: true, Required: true},
			{Label: "会话签名密钥", Key: "PAGESPY_JWT_SECRET", Secret: true, Required: true},
		},
		ComposeTemplate: `services:
  pagespy:
    image: ghcr.io/huolalatech/page-spy-web:v2.4.10
    restart: unless-stopped
    ports:
      - "{{PORT}}:6752"
    environment:
      AUTH_PASSWORD: ${PAGESPY_PASSWORD}
      JWT_SECRET: ${PAGESPY_JWT_SECRET}
    volumes:
      - pagespy_logs:/app/log
      - pagespy_data:/app/data
volumes:
  pagespy_logs:
  pagespy_data:
`,
	},
	{
		ID:            "domain-admin",
		Name:          "Domain Admin",
		Category:      "效率/工具",
		Description:   "域名和 TLS 证书到期监控，可集中发送提醒。使用内置 SQLite。",
		Image:         "mouday/domain-admin:v1.6.80",
		DefaultPort:   8000,
		Architectures: []string{"amd64", "arm64"},
		EnvFields: []AppEnvField{
			{Label: "管理员账号", Key: "ADMIN_USERNAME", DefaultValue: "admin", Required: true},
			{Label: "管理员密码", Key: "ADMIN_PASSWORD", Secret: true, Required: true},
		},
		ComposeTemplate: `services:
  domain-admin:
    image: mouday/domain-admin:v1.6.80
    restart: unless-stopped
    ports:
      - "{{PORT}}:8000"
    environment:
      ADMIN_USERNAME: ${ADMIN_USERNAME}
      ADMIN_PASSWORD: ${ADMIN_PASSWORD}
    volumes:
      - domain_admin_database:/app/database
      - domain_admin_logs:/app/logs
volumes:
  domain_admin_database:
  domain_admin_logs:
`,
	},
	{
		ID:           "rustdesk",
		Name:         "RustDesk",
		Category:     "效率/工具",
		Description:  "RustDesk 开源版 ID 和中继服务器。客户端使用服务器地址和部署后生成的公钥。",
		Requirements: "NAT 测试端口应比 ID 端口小 1。客户端应能访问 ID 端口（TCP 和 UDP）及 NAT、中继端口（TCP）。公钥位于 rustdesk_data/id_ed25519.pub。",
		Image:        "rustdesk/rustdesk-server:1.1.16",
		DefaultPort:  21116,
		EnvFields: []AppEnvField{
			{Label: "客户端可访问的中继域名或 IPv4 地址", Key: "RUSTDESK_RELAY_HOST", Required: true},
			{Label: "NAT 测试端口（TCP）", Key: "RUSTDESK_NAT_PORT", DefaultValue: "21115"},
			{Label: "中继端口（TCP）", Key: "RUSTDESK_RELAY_PORT", DefaultValue: "21117"},
		},
		ComposeTemplate: `services:
  hbbs:
    image: rustdesk/rustdesk-server:1.1.16
    command: ["hbbs", "-r", "${RUSTDESK_RELAY_HOST}:${RUSTDESK_RELAY_PORT}", "-k", "_"]
    restart: unless-stopped
    ports:
      - "${RUSTDESK_NAT_PORT}:21115/tcp"
      - "{{PORT}}:21116/tcp"
      - "{{PORT}}:21116/udp"
    volumes:
      - rustdesk_data:/root
  hbbr:
    image: rustdesk/rustdesk-server:1.1.16
    command: ["hbbr", "-k", "_"]
    restart: unless-stopped
    depends_on:
      - hbbs
    ports:
      - "${RUSTDESK_RELAY_PORT}:21117/tcp"
    volumes:
      - rustdesk_data:/root
volumes:
  rustdesk_data:
`,
	},
	{
		ID:           "adminer",
		Name:         "Adminer",
		Category:     "效率/工具",
		Description:  "浏览器数据库管理工具。登录时填写目标数据库地址及凭据。",
		Requirements: "可连接面板共享网络内的数据库。请在受信网络使用管理界面。",
		Image:        "adminer:5.4.2",
		DefaultPort:  8087,
		ComposeTemplate: `services:
  adminer:
    image: adminer:5.4.2
    restart: unless-stopped
    ports:
      - "{{PORT}}:8080"
networks:
  default:
    external: true
    name: ezpanel-network
`,
	},
	{
		ID:            "showdoc",
		Name:          "ShowDoc",
		Category:      "效率/工具",
		Description:   "用于团队 API 文档、数据字典和知识库的协作服务。",
		Requirements:  "上游初始账号为 showdoc，密码为 123456。首次登录后请修改密码。",
		Image:         "star7th/showdoc:v3.9.8",
		DefaultPort:   4999,
		Architectures: []string{"amd64", "arm64"},
		ComposeTemplate: `services:
  showdoc:
    image: star7th/showdoc:v3.9.8
    restart: unless-stopped
    ports:
      - "{{PORT}}:80"
    volumes:
      - showdoc_data:/var/www/html
volumes:
  showdoc_data:
`,
	},
	{
		ID:            "qbittorrent",
		Name:          "qBittorrent",
		Category:      "效率/工具",
		Description:   "带 Web 管理界面的 BitTorrent 客户端，独立持久化配置和下载文件。",
		Requirements:  "首次部署使用表单填写的 Web UI 账号和密码。",
		Image:         "ghcr.io/linuxserver/qbittorrent:5.3.1_v2.1.3-ls491",
		DefaultPort:   8081,
		Architectures: []string{"amd64", "arm64"},
		EnvFields: []AppEnvField{
			{Label: "BT 监听端口（TCP 和 UDP）", Key: "TORRENTING_PORT", DefaultValue: "6881"},
			{Label: "Web UI 账号", Key: "QBITTORRENT_ADMIN_USER", DefaultValue: "admin", Required: true},
			{Label: "Web UI 密码", Key: "QBITTORRENT_ADMIN_PASSWORD", Secret: true, Required: true},
		},
		ComposeTemplate: `services:
  qbittorrent-init:
    image: alpine:3.24.0
    entrypoint: ["/bin/sh", "-ec"]
    environment:
      QBITTORRENT_ADMIN_USER: ${QBITTORRENT_ADMIN_USER}
      QBITTORRENT_PASSWORD_HASH: ${QBITTORRENT_PASSWORD_HASH}
    command:
      - |
        mkdir -p /config/qBittorrent
        config=/config/qBittorrent/qBittorrent.conf
        if [ ! -e "$$config" ]; then
          umask 077
          cat > "$$config" <<'CONFIG'
        [LegalNotice]
        Accepted=true
        [Preferences]
        Connection\UPnP=false
        Downloads\SavePath=/downloads/
        Downloads\TempPath=/downloads/incomplete/
        WebUI\Address=*
        WebUI\ServerDomains=*
        CONFIG
          printf '%s\n' "WebUI\\Username=\"$$QBITTORRENT_ADMIN_USER\"" "WebUI\\Password_PBKDF2=\"@ByteArray($$QBITTORRENT_PASSWORD_HASH)\"" >> "$$config"
        fi
    volumes:
      - qbittorrent_config:/config
  qbittorrent:
    image: ghcr.io/linuxserver/qbittorrent:5.3.1_v2.1.3-ls491
    restart: unless-stopped
    depends_on:
      qbittorrent-init:
        condition: service_completed_successfully
    ports:
      - "{{PORT}}:{{PORT}}"
      - "${TORRENTING_PORT}:${TORRENTING_PORT}/tcp"
      - "${TORRENTING_PORT}:${TORRENTING_PORT}/udp"
    environment:
      PUID: "1000"
      PGID: "1000"
      WEBUI_PORT: "{{PORT}}"
      TORRENTING_PORT: ${TORRENTING_PORT}
    volumes:
      - qbittorrent_config:/config
      - qbittorrent_downloads:/downloads
volumes:
  qbittorrent_config:
  qbittorrent_downloads:
`,
	},
	{
		ID:            "home-assistant",
		Name:          "Home Assistant",
		Category:      "效率/工具",
		Description:   "Home Assistant Container，用于管理智能家居设备和自动化。首次访问时创建管理员。",
		Requirements:  "模板使用桥接网络。依赖局域网组播发现或本地设备的集成需要额外配置网络或设备映射。",
		Image:         "ghcr.io/home-assistant/home-assistant:2026.11.3",
		DefaultPort:   8123,
		Architectures: []string{"amd64", "arm64"},
		ComposeTemplate: `services:
  home-assistant:
    image: ghcr.io/home-assistant/home-assistant:2026.11.3
    restart: unless-stopped
    stop_grace_period: 60s
    ports:
      - "{{PORT}}:8123"
    volumes:
      - home_assistant_config:/config
volumes:
  home_assistant_config:
`,
	},
	{
		ID:            "jsonhero",
		Name:          "JsonHero",
		Category:      "效率/工具",
		Description:   "用于浏览、搜索和分享 JSON 文档的 Web 工具。",
		Requirements:  "首次安装从固定上游版本构建镜像，需要访问 GitHub 和 npm。分享链接可读取其对应文档，请在受信网络使用。",
		Image:         "ezpanel-store/jsonhero:1515705",
		RegistryURL:   "https://github.com/triggerdotdev/jsonhero-web/tree/15157053174ba7a0a79c77b2925fbde7e05a6334",
		DefaultPort:   8787,
		Architectures: []string{"amd64", "arm64"},
		EnvFields: []AppEnvField{
			{Label: "会话密钥", Key: "SESSION_SECRET", Secret: true, Required: true},
		},
		ComposeTemplate: `services:
  jsonhero:
    image: ezpanel-store/jsonhero:1515705
    build:
      context: https://github.com/triggerdotdev/jsonhero-web.git#15157053174ba7a0a79c77b2925fbde7e05a6334
    restart: unless-stopped
    command:
      - /bin/sh
      - -ec
      - |
        exec ./node_modules/.bin/miniflare --host 0.0.0.0 --kv-persist /data \
          --binding "SESSION_SECRET=$$SESSION_SECRET"
    ports:
      - "{{PORT}}:8787"
    environment:
      SESSION_SECRET: ${SESSION_SECRET}
    volumes:
      - jsonhero_data:/data
volumes:
  jsonhero_data:
`,
	},
	{
		ID:            "code-server",
		Name:          "Code Server",
		Category:      "效率/工具",
		Description:   "在浏览器中运行 Visual Studio Code，保存工作区和扩展。",
		Requirements:  "对外访问时请通过 HTTPS 反向代理，以支持浏览器安全上下文功能。",
		Image:         "ghcr.io/linuxserver/code-server:4.146.0-ls379",
		DefaultPort:   8443,
		Architectures: []string{"amd64", "arm64"},
		EnvFields: []AppEnvField{
			{Label: "登录密码", Key: "CODE_SERVER_PASSWORD", Secret: true, Required: true},
		},
		ComposeTemplate: `services:
  code-server:
    image: ghcr.io/linuxserver/code-server:4.146.0-ls379
    restart: unless-stopped
    ports:
      - "{{PORT}}:8443"
    environment:
      PUID: "1000"
      PGID: "1000"
      PASSWORD: ${CODE_SERVER_PASSWORD}
      DEFAULT_WORKSPACE: /config/workspace
    volumes:
      - code_server_config:/config
volumes:
  code_server_config:
`,
	},
	{
		ID:           "bark-server",
		Name:         "Bark 服务端",
		Category:     "效率/工具",
		Description:  "供 Bark iOS 客户端注册和发送推送通知的服务端。",
		Requirements: "跨公网使用时，请配置 iOS 客户端可访问的 HTTPS 地址。",
		Image:        "finab/bark-server:v2.4.0",
		DefaultPort:  8082,
		EnvFields: []AppEnvField{
			{Label: "推送认证账号", Key: "BARK_SERVER_BASIC_AUTH_USER"},
			{Label: "推送认证密码", Key: "BARK_SERVER_BASIC_AUTH_PASSWORD", Secret: true},
		},
		ComposeTemplate: `services:
  bark:
    image: finab/bark-server:v2.4.0
    restart: unless-stopped
    ports:
      - "{{PORT}}:8080"
    environment:
      BARK_SERVER_BASIC_AUTH_USER: ${BARK_SERVER_BASIC_AUTH_USER}
      BARK_SERVER_BASIC_AUTH_PASSWORD: ${BARK_SERVER_BASIC_AUTH_PASSWORD}
    volumes:
      - bark_data:/data
volumes:
  bark_data:
`,
	},
	{
		ID:           "gatus",
		Name:         "Gatus",
		Category:     "效率/工具",
		Description:  "服务可用性监控和状态页，使用 SQLite 保存检查历史。",
		Requirements: "安装后可修改 gatus_config/config.yaml 添加监控目标，再重启服务。",
		Image:        "ghcr.io/twin/gatus:v5.38.0",
		DefaultPort:  8083,
		EnvFields: []AppEnvField{
			{Label: "状态页认证账号", Key: "GATUS_AUTH_USER"},
			{Label: "状态页认证密码", Key: "GATUS_AUTH_PASSWORD", Secret: true},
		},
		ComposeTemplate: `services:
  gatus-init:
    image: alpine:3.24.0
    entrypoint: ["/bin/sh", "-ec"]
    environment:
      GATUS_AUTH_USER_YAML: ${GATUS_AUTH_USER_YAML:-}
      GATUS_AUTH_PASSWORD_HASH: ${GATUS_AUTH_PASSWORD_HASH:-}
    command:
      - |
        if [ ! -f /config/config.yaml ]; then
          cat > /config/config.yaml <<'CONFIG'
        storage:
          type: sqlite
          path: /data/gatus.db
        endpoints:
          - name: Gatus
            url: http://127.0.0.1:8080/health
            interval: 1m
            conditions:
              - "[STATUS] == 200"
        CONFIG
          if [ -n "$$GATUS_AUTH_PASSWORD_HASH" ]; then
            printf 'security:\n  basic:\n    username: %s\n    password-bcrypt-base64: "%s"\n' \
              "$$GATUS_AUTH_USER_YAML" "$$GATUS_AUTH_PASSWORD_HASH" >> /config/config.yaml
          fi
        fi
    volumes:
      - gatus_config:/config
  gatus:
    image: ghcr.io/twin/gatus:v5.38.0
    restart: unless-stopped
    depends_on:
      gatus-init:
        condition: service_completed_successfully
    ports:
      - "{{PORT}}:8080"
    environment:
      GATUS_CONFIG_PATH: /config/config.yaml
    volumes:
      - gatus_config:/config
      - gatus_data:/data
volumes:
  gatus_config:
  gatus_data:
`,
	},
	{
		ID:            "myip",
		Name:          "MyIP",
		Category:      "效率/工具",
		Description:   "浏览器 IP 工具箱，提供公网 IP、DNS、地理位置和网络连通性检查。",
		Requirements:  "填写浏览器实际访问的主机名，多项以英文逗号分隔。MaxMind 地理位置和 ASN 数据源需要 GeoLite2 凭据。",
		Image:         "jason5ng32/myip:v8.3.0",
		DefaultPort:   18966,
		Architectures: []string{"amd64", "arm64"},
		EnvFields: []AppEnvField{
			{Label: "允许访问的域名或 IP（小写，无端口）", Key: "ALLOWED_DOMAINS", Required: true},
			{Label: "MaxMind 账号 ID", Key: "MAXMIND_ACCOUNT_ID"},
			{Label: "MaxMind 许可证密钥", Key: "MAXMIND_LICENSE_KEY", Secret: true},
		},
		ComposeTemplate: `services:
  myip:
    image: jason5ng32/myip:v8.3.0
    restart: unless-stopped
    ports:
      - "{{PORT}}:18966"
    environment:
      ALLOWED_DOMAINS: ${ALLOWED_DOMAINS}
      MAXMIND_ACCOUNT_ID: ${MAXMIND_ACCOUNT_ID}
      MAXMIND_LICENSE_KEY: ${MAXMIND_LICENSE_KEY}
    volumes:
      - myip_maxmind:/app/common/maxmind-db
      - myip_as_org:/app/common/as-org-db
      - myip_as_rel:/app/common/as-rel-db
      - myip_peeringdb:/app/common/peeringdb-db
      - myip_oui:/app/common/oui-db
volumes:
  myip_maxmind:
  myip_as_org:
  myip_as_rel:
  myip_peeringdb:
  myip_oui:
`,
	},
}
