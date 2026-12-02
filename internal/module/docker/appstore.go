package docker

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"ezpanel/internal/response"
	"ezpanel/internal/task"
	"github.com/gin-gonic/gin"
)

type AppEnvField struct {
	Label          string `json:"label"`
	Key            string `json:"key"`
	DefaultValue   string `json:"defaultValue"`
	Secret         bool   `json:"secret"`
	ExternalSecret bool   `json:"externalSecret,omitempty"`
	SecretFormat   string `json:"secretFormat,omitempty"`
	Required       bool   `json:"required,omitempty"`
	MinLength      int    `json:"minLength,omitempty"`
	MaxLength      int    `json:"maxLength,omitempty"`
}

type DockerAppSpec struct {
	ID                 string        `json:"id"`
	Name               string        `json:"name"`
	Category           string        `json:"category"`
	Description        string        `json:"description"`
	Image              string        `json:"image"`
	RegistryURL        string        `json:"registryUrl"`
	DefaultPort        int           `json:"defaultPort"`
	EnvFields          []AppEnvField `json:"envFields"`
	Databases          []string      `json:"databases,omitempty"`
	PostgresExtensions []string      `json:"-"`
	Requirements       string        `json:"requirements,omitempty"`
	Architectures      []string      `json:"-"`
	StartupTimeout     int           `json:"-"`
	PublicURLKey       string        `json:"publicUrlKey,omitempty"`
	Unavailable        string        `json:"unavailable,omitempty"`
	ComposeTemplate    string        `json:"composeTemplate"`
}

type DockerAppItem struct {
	DockerAppSpec
	Installed   bool   `json:"installed"`
	ProjectName string `json:"projectName,omitempty"`
	Status      string `json:"status,omitempty"`
	CanRetry    bool   `json:"canRetry,omitempty"`
	CanConnect  bool   `json:"canConnect,omitempty"`
	DataDir     string `json:"dataDir,omitempty"`
}

var dockerAppCatalog = slices.Concat([]DockerAppSpec{
	{
		ID:          "wordpress",
		Name:        "WordPress",
		Category:    "建站/博客",
		Description: "开源内容管理系统与博客建站平台，连接面板管理的 MySQL 实例。",
		Image:       "wordpress:latest",
		DefaultPort: 8080,
		Databases:   []string{"mysql"},
		EnvFields: []AppEnvField{
			{Label: "数据库名称", Key: "MYSQL_DATABASE", DefaultValue: "wordpress", Required: true},
			{Label: "数据库用户", Key: "MYSQL_USER", DefaultValue: "wordpress", Required: true},
			{Label: "数据库密码", Key: "MYSQL_PASSWORD", Secret: true, Required: true},
		},
		ComposeTemplate: `services:
  wordpress:
    image: wordpress:latest
    restart: unless-stopped
    ports:
      - "{{PORT}}:80"
    environment:
      WORDPRESS_DB_HOST: ${WORDPRESS_DB_HOST}
      WORDPRESS_DB_NAME: ${MYSQL_DATABASE}
      WORDPRESS_DB_USER: ${MYSQL_USER}
      WORDPRESS_DB_PASSWORD: ${MYSQL_PASSWORD}
    volumes:
      - wp_data:/var/www/html
networks:
  default:
    external: true
    name: ezpanel-network
volumes:
  wp_data:
`,
	},
	{
		ID:           "halo",
		Name:         "Halo",
		Category:     "建站/博客",
		Description:  "强大易用的现代化开源建站工具，支持丰富主题与插件生态。",
		Image:        "halohub/halo:2.20",
		DefaultPort:  8090,
		Databases:    []string{"mysql"},
		PublicURLKey: "HALO_EXTERNAL_URL",
		ComposeTemplate: `services:
  halo:
    image: halohub/halo:2.20
    restart: unless-stopped
    ports:
      - "{{PORT}}:8090"
    environment:
      SPRING_R2DBC_URL: r2dbc:pool:mysql://${MYSQL_HOST}/${MYSQL_DATABASE}
      SPRING_R2DBC_USERNAME: ${MYSQL_USER}
      SPRING_R2DBC_PASSWORD: ${MYSQL_PASSWORD}
      SPRING_SQL_INIT_PLATFORM: mysql
      HALO_EXTERNAL_URL: ${HALO_EXTERNAL_URL}
    volumes:
      - halo_data:/root/.halo2
networks:
  default:
    external: true
    name: ezpanel-network
volumes:
  halo_data:
`,
	},
	{
		ID:          "gitea",
		Name:        "Gitea",
		Category:    "DevOps",
		Description: "轻量级自托管 Git 代码托管平台，低资源占用且支持 CI/CD Actions。",
		Image:       "gitea/gitea:latest",
		DefaultPort: 3000,
		EnvFields: []AppEnvField{
			{Label: "初始管理员账号", Key: "GITEA_ADMIN_USER", DefaultValue: "gitadmin", Required: true},
			{Label: "初始管理员邮箱", Key: "GITEA_ADMIN_EMAIL", Required: true},
			{Label: "初始管理员密码", Key: "GITEA_ADMIN_PASSWORD", Secret: true, Required: true, MinLength: 8},
			{Label: "SSH 映射端口", Key: "SSH_PORT", DefaultValue: "2222"},
			{Label: "运行用户 UID", Key: "USER_UID", DefaultValue: "1000"},
			{Label: "运行用户 GID", Key: "USER_GID", DefaultValue: "1000"},
		},
		PublicURLKey: "GITEA_ROOT_URL",
		ComposeTemplate: `services:
  gitea:
    image: gitea/gitea:latest
    restart: unless-stopped
    ports:
      - "{{PORT}}:3000"
      - "${SSH_PORT}:22"
    environment:
      GITEA__server__SSH_PORT: ${SSH_PORT}
      GITEA__server__ROOT_URL: ${GITEA_ROOT_URL}
      USER_UID: ${USER_UID}
      USER_GID: ${USER_GID}
      INSTALL_LOCK: "true"
      GITEA_ADMIN_USER: ${GITEA_ADMIN_USER}
      GITEA_ADMIN_EMAIL: ${GITEA_ADMIN_EMAIL}
    secrets:
      - gitea_admin_password
    command:
      - /bin/sh
      - -ec
      - |
        if [ ! -e /data/gitea/conf/app.ini ]; then
          touch /data/gitea/.ezpanel-initializing
        fi
        if [ -e /data/gitea/.ezpanel-initializing ]; then
          /etc/s6/gitea/setup
          su-exec git gitea migrate
          users=$$(su-exec git sqlite3 -readonly /data/gitea/gitea.db 'SELECT COUNT(*) FROM user;')
          if [ "$$users" = 0 ]; then
            su-exec git gitea admin user create --admin --must-change-password=false \
              --username="$$GITEA_ADMIN_USER" --email="$$GITEA_ADMIN_EMAIL" \
              --password="$$(cat /run/secrets/gitea_admin_password)"
          fi
          rm /data/gitea/.ezpanel-initializing
        fi
        exec /usr/bin/s6-svscan /etc/s6
    volumes:
      - gitea_data:/data
volumes:
  gitea_data:
secrets:
  gitea_admin_password:
    environment: GITEA_ADMIN_PASSWORD
`,
	},
	{
		ID:          "nextcloud",
		Name:        "Nextcloud",
		Category:    "网盘/文件",
		Description: "开源私有云存储与在线协作办公平台，支持多端文件同步。",
		Image:       "nextcloud:34-apache",
		DefaultPort: 8081,
		EnvFields: []AppEnvField{
			{Label: "管理员账号", Key: "NEXTCLOUD_ADMIN_USER", DefaultValue: "admin"},
			{Label: "管理员密码", Key: "NEXTCLOUD_ADMIN_PASSWORD", Secret: true, Required: true},
		},
		Databases:    []string{"mysql"},
		PublicURLKey: "NEXTCLOUD_PUBLIC_URL",
		ComposeTemplate: `services:
  nextcloud:
    image: nextcloud:34-apache
    restart: unless-stopped
    ports:
      - "{{PORT}}:80"
    environment:
      MYSQL_HOST: ${MYSQL_HOST}
      MYSQL_DATABASE: ${MYSQL_DATABASE}
      MYSQL_USER: ${MYSQL_USER}
      MYSQL_PASSWORD: ${MYSQL_PASSWORD}
      NEXTCLOUD_TRUSTED_DOMAINS: ${NEXTCLOUD_TRUSTED_DOMAINS}
      OVERWRITECLIURL: ${NEXTCLOUD_PUBLIC_URL}
      NEXTCLOUD_ADMIN_USER: ${NEXTCLOUD_ADMIN_USER}
      NEXTCLOUD_ADMIN_PASSWORD: ${NEXTCLOUD_ADMIN_PASSWORD}
    volumes:
      - nextcloud_data:/var/www/html
networks:
  default:
    external: true
    name: ezpanel-network
volumes:
  nextcloud_data:
`,
	},
	{
		ID:          "alist",
		Name:        "AList",
		Category:    "网盘/文件",
		Description: "支持多存储挂载的文件列表程序，聚合本地与各大网盘。",
		Image:       "xhofe/alist:latest",
		DefaultPort: 5244,
		EnvFields: []AppEnvField{
			{Label: "初始管理员密码（账号 admin）", Key: "ALIST_ADMIN_PASSWORD", Secret: true, Required: true},
			{Label: "PUID", Key: "PUID", DefaultValue: "0"},
			{Label: "PGID", Key: "PGID", DefaultValue: "0"},
			{Label: "UMASK", Key: "UMASK", DefaultValue: "022"},
		},
		ComposeTemplate: `services:
  alist:
    image: xhofe/alist:latest
    restart: unless-stopped
    ports:
      - "{{PORT}}:5244"
    environment:
      PUID: ${PUID}
      PGID: ${PGID}
      UMASK: ${UMASK}
    secrets:
      - alist_admin_password
    command:
      - /bin/sh
      - -ec
      - |
        if [ ! -e data/data.db ]; then
          umask "$$UMASK"
          chown "$$PUID:$$PGID" data
          # 上游首次初始化会打印密码，仅保留失败状态。
          if ! ALIST_ADMIN_PASSWORD="$$(cat /run/secrets/alist_admin_password)" su-exec "$$PUID:$$PGID" ./alist admin >/dev/null 2>&1; then
            echo "AList 管理员初始化失败" >&2
            exit 1
          fi
        fi
        exec /entrypoint.sh
    volumes:
      - alist_data:/opt/alist/data
volumes:
  alist_data:
secrets:
  alist_admin_password:
    environment: ALIST_ADMIN_PASSWORD
`,
	},
	{
		ID:          "uptime-kuma",
		Name:        "Uptime Kuma",
		Category:    "效率/工具",
		Description: "高颜值自托管服务可用性监控工具，支持 HTTP/TCP/Ping 与多种通知渠道。",
		Image:       "louislam/uptime-kuma:2.5.13",
		DefaultPort: 3001,
		ComposeTemplate: `services:
  uptime-kuma:
    image: louislam/uptime-kuma:2.5.13
    restart: unless-stopped
    ports:
      - "{{PORT}}:3001"
    volumes:
      - uptime_kuma_data:/app/data
volumes:
  uptime_kuma_data:
`,
	},
	{
		ID:          "memos",
		Name:        "Memos",
		Category:    "效率/工具",
		Description: "隐私优先的轻量级开源笔记与灵感记录服务，支持 Markdown 与标签检索。",
		Image:       "neosmemo/memos:stable",
		DefaultPort: 5230,
		ComposeTemplate: `services:
  memos:
    image: neosmemo/memos:stable
    restart: unless-stopped
    ports:
      - "{{PORT}}:5230"
    volumes:
      - memos_data:/var/opt/memos
volumes:
  memos_data:
`,
	},
	{
		ID:          "portainer",
		Name:        "Portainer CE",
		Category:    "开发/运维",
		Description: "经典的 Docker 可视化管理平台，支持容器、堆栈及镜像管理。",
		Image:       "portainer/portainer-ce:latest",
		DefaultPort: 9443,
		EnvFields: []AppEnvField{
			{Label: "初始管理员密码（账号 admin）", Key: "PORTAINER_ADMIN_PASSWORD", Secret: true, Required: true, MinLength: 12},
		},
		ComposeTemplate: `services:
  portainer:
    image: portainer/portainer-ce:latest
    restart: unless-stopped
    command: ["--admin-password-file", "/run/secrets/portainer_admin_password"]
    secrets:
      - portainer_admin_password
    ports:
      - "{{PORT}}:9443"
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
      - portainer_data:/data
volumes:
  portainer_data:
secrets:
  portainer_admin_password:
    environment: PORTAINER_ADMIN_PASSWORD
`,
	},
	{
		ID:          "stirling-pdf",
		Name:        "Stirling PDF",
		Category:    "效率/工具",
		Description: "本地部署的一站式 PDF 工具箱，支持合并、拆分、转换、OCR 与加解密。",
		Image:       "stirlingtools/stirling-pdf:3.5.0",
		DefaultPort: 8082,
		EnvFields: []AppEnvField{
			{Label: "启用登录鉴权", Key: "SECURITY_ENABLELOGIN", DefaultValue: "true"},
			{Label: "默认语言", Key: "SYSTEM_DEFAULTLOCALE", DefaultValue: "zh-CN"},
			{Label: "初始管理员账号", Key: "STIRLING_ADMIN_USER", DefaultValue: "admin", Required: true},
			{Label: "初始管理员密码", Key: "STIRLING_ADMIN_PASSWORD", Secret: true, Required: true},
		},
		ComposeTemplate: `services:
  stirling-pdf:
    image: stirlingtools/stirling-pdf:3.5.0
    restart: unless-stopped
    ports:
      - "{{PORT}}:8080"
    environment:
      SECURITY_INITIALLOGIN_USERNAME: ${STIRLING_ADMIN_USER}
      SECURITY_INITIALLOGIN_PASSWORD: ${STIRLING_ADMIN_PASSWORD}
      SECURITY_ENABLELOGIN: ${SECURITY_ENABLELOGIN}
      SYSTEM_DEFAULTLOCALE: ${SYSTEM_DEFAULTLOCALE}
    volumes:
      - stirling_data:/configs
      - stirling_storage:/storage
volumes:
  stirling_data:
  stirling_storage:
`,
	},
	{
		ID:          "vaultwarden",
		Name:        "Vaultwarden",
		Category:    "监控/安全",
		Description: "Bitwarden 兼容密码管理器。默认关闭公开注册，可通过 /admin 邀请用户。",
		Image:       "vaultwarden/server:latest",
		DefaultPort: 8083,
		EnvFields: []AppEnvField{
			{Label: "允许新用户注册", Key: "SIGNUPS_ALLOWED", DefaultValue: "false"},
			{Label: "管理后台 Token", Key: "ADMIN_TOKEN", Secret: true, Required: true},
		},
		PublicURLKey: "VAULTWARDEN_DOMAIN",
		ComposeTemplate: `services:
  vaultwarden:
    image: vaultwarden/server:latest
    restart: unless-stopped
    ports:
      - "{{PORT}}:80"
    environment:
      DOMAIN: ${VAULTWARDEN_DOMAIN}
      SIGNUPS_ALLOWED: ${SIGNUPS_ALLOWED}
      ADMIN_TOKEN: ${ADMIN_TOKEN}
    volumes:
      - vw_data:/data
volumes:
  vw_data:
`,
	},
	{
		ID:          "redis-insight",
		Name:        "Redis Insight",
		Category:    "开发/运维",
		Description: "Redis 官方可视化管理工具，支持键值浏览、性能分析与慢日志排查。",
		Image:       "redis/redisinsight:latest",
		DefaultPort: 5540,
		ComposeTemplate: `services:
  redis-insight:
    image: redis/redisinsight:latest
    restart: unless-stopped
    ports:
      - "{{PORT}}:5540"
    volumes:
      - redis_insight_data:/data
volumes:
  redis_insight_data:
`,
	},
	{
		ID:          "ollama",
		Name:        "Ollama",
		Category:    "AI/大模型",
		Description: "本地大语言模型推理引擎，安装后可下载模型，API 默认仅对本机及面板容器网络开放。",
		Image:       "ollama/ollama:latest",
		DefaultPort: 11434,
		EnvFields: []AppEnvField{
			{Label: "监听地址", Key: "OLLAMA_HOST", DefaultValue: "0.0.0.0"},
			{Label: "跨域白名单", Key: "OLLAMA_ORIGINS"},
		},
		ComposeTemplate: `services:
  ollama:
    image: ollama/ollama:latest
    restart: unless-stopped
    ports:
      - "127.0.0.1:{{PORT}}:11434"
    environment:
      OLLAMA_HOST: ${OLLAMA_HOST}
      OLLAMA_ORIGINS: ${OLLAMA_ORIGINS}
    volumes:
      - ollama_data:/root/.ollama
    networks:
      default:
        aliases: ["{{PROJECT_NAME}}-ollama"]
networks:
  default:
    external: true
    name: ezpanel-network
volumes:
  ollama_data:
`,
	},
	{
		ID:          "open-webui",
		Name:        "Open WebUI",
		Category:    "AI/大模型",
		Description: "类 ChatGPT 风格的开源 AI 对话界面，无缝对接 Ollama 与 OpenAI 兼容 API。",
		Image:       "ghcr.io/open-webui/open-webui:main",
		DefaultPort: 3080,
		EnvFields: []AppEnvField{
			{Label: "初始管理员邮箱", Key: "WEBUI_ADMIN_EMAIL", Required: true},
			{Label: "初始管理员名称", Key: "WEBUI_ADMIN_NAME", DefaultValue: "Admin"},
			{Label: "初始管理员密码", Key: "WEBUI_ADMIN_PASSWORD", Secret: true, Required: true},
			{Label: "Ollama 地址", Key: "OLLAMA_BASE_URL", DefaultValue: ""},
			{Label: "OpenAI 地址", Key: "OPENAI_API_BASE_URL", DefaultValue: ""},
			{Label: "OpenAI 密钥", Key: "OPENAI_API_KEY", DefaultValue: "", Secret: true},
			{Label: "会话密钥", Key: "WEBUI_SECRET_KEY", Secret: true, Required: true},
		},
		ComposeTemplate: `services:
  open-webui:
    image: ghcr.io/open-webui/open-webui:main
    restart: unless-stopped
    ports:
      - "{{PORT}}:8080"
    extra_hosts:
      - "host.docker.internal:host-gateway"
    environment:
      OLLAMA_BASE_URL: ${OLLAMA_BASE_URL}
      OPENAI_API_BASE_URL: ${OPENAI_API_BASE_URL}
      OPENAI_API_KEY: ${OPENAI_API_KEY}
      WEBUI_SECRET_KEY: ${WEBUI_SECRET_KEY}
      WEBUI_ADMIN_EMAIL: ${WEBUI_ADMIN_EMAIL}
      WEBUI_ADMIN_NAME: ${WEBUI_ADMIN_NAME}
      WEBUI_ADMIN_PASSWORD: ${WEBUI_ADMIN_PASSWORD}
    volumes:
      - open_webui_data:/app/backend/data
networks:
  default:
    external: true
    name: ezpanel-network
volumes:
  open_webui_data:
`,
	},
	{
		ID:          "one-api",
		Name:        "One API (New API)",
		Category:    "AI/大模型",
		Description: "主流大模型 API 统一网关与分发管理系统，支持多渠道聚合、额度计费与令牌管理。",
		Image:       "calciumion/new-api:latest",
		DefaultPort: 3002,
		EnvFields: []AppEnvField{

			{Label: "会话密钥", Key: "SESSION_SECRET", Secret: true, Required: true},
		},
		ComposeTemplate: `services:
  new-api:
    image: calciumion/new-api:latest
    restart: unless-stopped
    ports:
      - "{{PORT}}:3000"
    environment:
      SESSION_SECRET: ${SESSION_SECRET}
    volumes:
      - new_api_data:/data
volumes:
  new_api_data:
`,
	},
	{
		ID:          "lobechat",
		Name:        "LobeChat",
		Category:    "AI/大模型",
		Description: "现代化开源 AI 对话框架，支持多模型切换与对话，使用客户端本地存储。知识库需另行部署服务端版。",
		Image:       "lobehub/lobe-chat:1.143.3",
		DefaultPort: 3210,
		EnvFields: []AppEnvField{
			{Label: "OpenAI 密钥", Key: "OPENAI_API_KEY", DefaultValue: "", Secret: true},
			{Label: "代理地址", Key: "OPENAI_PROXY_URL", DefaultValue: ""},
			{Label: "访问密码", Key: "ACCESS_CODE", DefaultValue: "", Secret: true},
		},
		ComposeTemplate: `services:
  lobe-chat:
    image: lobehub/lobe-chat:1.143.3
    restart: unless-stopped
    ports:
      - "{{PORT}}:3210"
    environment:
      OPENAI_API_KEY: ${OPENAI_API_KEY}
      OPENAI_PROXY_URL: ${OPENAI_PROXY_URL}
      ACCESS_CODE: ${ACCESS_CODE}
`,
	},
	{
		ID: "dify", Name: "Dify", Category: "AI/大模型",
		Description: "知识库和工作流平台。需要已启用 pgvector 的 PostgreSQL 专用库、独立插件库和面板 Redis。",
		Image:       "langgenius/dify-web:1.20.0", DefaultPort: 8088,
		Databases:          []string{"postgresql", "redis"},
		PostgresExtensions: []string{"vector"},
		PublicURLKey:       "DIFY_PUBLIC_URL",
		EnvFields: []AppEnvField{
			{Label: "初始化页面密码", Key: "INIT_PASSWORD", Secret: true, Required: true, MaxLength: 30},
			{Label: "插件库名", Key: "DB_PLUGIN_DATABASE", DefaultValue: "dify_plugin", Required: true},
			{Label: "应用密钥", Key: "SECRET_KEY", Secret: true, Required: true},
			{Label: "插件服务密钥", Key: "PLUGIN_DAEMON_KEY", Secret: true, Required: true},
			{Label: "内部 API 密钥", Key: "DIFY_INNER_API_KEY", Secret: true, Required: true},
			{Label: "代码执行密钥", Key: "SANDBOX_API_KEY", Secret: true, Required: true},
		},
		ComposeTemplate: difyStoreCompose,
	},
	fastGPTStoreApp,
	{
		ID:          "anythingllm",
		Name:        "AnythingLLM",
		Category:    "AI/大模型",
		Description: "全能型私有化 RAG 与 AI 工作区，支持文档导入、向量检索与多模型对话。",
		Image:       "mintplexlabs/anythingllm:latest",
		DefaultPort: 3003,
		ComposeTemplate: `services:
  anythingllm:
    image: mintplexlabs/anythingllm:latest
    restart: unless-stopped
    ports:
      - "{{PORT}}:3001"
    extra_hosts:
      - "host.docker.internal:host-gateway"
    environment:
      STORAGE_DIR: /app/server/storage
    volumes:
      - anythingllm_storage:/app/server/storage
      - ./anythingllm.env:/app/server/.env
volumes:
  anythingllm_storage:
`,
	},
	{
		ID: "crossdesk-server", Name: "CrossDesk Server", Category: "效率/工具",
		Description: "CrossDesk 远程桌面服务端，包含 WSS 信令、管理后台和 Coturn 中继。",
		Image:       "crossdesk/crossdesk-server:v1.1.42", DefaultPort: 9099,
		EnvFields: []AppEnvField{
			{Label: "公网 IPv4", Key: "EXTERNAL_IP", Required: true},
			{Label: "本机内网 IPv4", Key: "INTERNAL_IP", Required: true},
			{Label: "Coturn 端口", Key: "COTURN_PORT", DefaultValue: "3478"},
			{Label: "中继最小端口", Key: "MIN_PORT", DefaultValue: "50000"},
			{Label: "中继最大端口", Key: "MAX_PORT", DefaultValue: "60000"},
			{Label: "Coturn 密钥", Key: "COTURN_AUTH_SECRET", Secret: true, Required: true},
			{Label: "Nonce 密钥", Key: "COTURN_STATELESS_NONCE_SECRET", Secret: true, Required: true},
			{Label: "管理员账号", Key: "ADMIN_USERNAME", DefaultValue: "admin", Required: true},
			{Label: "管理员密码", Key: "ADMIN_PASSWORD", Secret: true, Required: true},
		},
		ComposeTemplate: crossDeskStoreCompose,
	},
	{
		ID: "immich", Name: "Immich", Category: "网盘/文件",
		Description: "相册和人脸识别。需要已启用 pgvector 的 PostgreSQL 专用库和面板 Redis，可使用 VectorChord 加速。",
		Image:       "ghcr.io/immich-app/immich-server:v3.4.2", DefaultPort: 2283,
		Databases:          []string{"postgresql", "redis"},
		PostgresExtensions: []string{"vector"},
		ComposeTemplate:    immichStoreCompose,
	},
	{
		ID:          "jellyfin",
		Name:        "Jellyfin",
		Category:    "网盘/文件",
		Description: "完全免费的开源家庭影音媒体服务器，支持多终端串流。将媒体文件放入项目下的 media 目录。",
		Image:       "jellyfin/jellyfin:latest",
		DefaultPort: 8096,
		ComposeTemplate: `services:
  jellyfin:
    image: jellyfin/jellyfin:latest
    restart: unless-stopped
    ports:
      - "{{PORT}}:8096"
    volumes:
      - jellyfin_config:/config
      - jellyfin_cache:/cache
      - ./media:/media:ro
volumes:
  jellyfin_config:
  jellyfin_cache:
`,
	},
	{
		ID:          "n8n",
		Name:        "n8n",
		Category:    "效率/工具",
		Description: "强大的开源可视化工作流自动化引擎，内置数百种节点与 AI Agent 集成。",
		Image:       "n8nio/n8n:latest",
		DefaultPort: 5678,
		EnvFields: []AppEnvField{
			{Label: "可信反向代理层数", Key: "N8N_PROXY_HOPS", DefaultValue: "0"},
		},
		PublicURLKey: "N8N_PUBLIC_URL",
		ComposeTemplate: `services:
  n8n:
    image: n8nio/n8n:latest
    restart: unless-stopped
    ports:
      - "{{PORT}}:5678"
    environment:
      GENERIC_TIMEZONE: ${EZPANEL_STORE_TZ}
      N8N_WEBHOOK_URL: ${N8N_PUBLIC_URL}
      N8N_EDITOR_BASE_URL: ${N8N_PUBLIC_URL}
      N8N_PROXY_HOPS: ${N8N_PROXY_HOPS}
      N8N_SECURE_COOKIE: ${N8N_SECURE_COOKIE}
    volumes:
      - n8n_data:/home/node/.n8n
volumes:
  n8n_data:
`,
	},
	{
		ID:          "grafana",
		Name:        "Grafana",
		Category:    "监控/安全",
		Description: "业界领先的开源监控可视化与指标分析仪表盘平台，支持 Prometheus 等多数据源。",
		Image:       "grafana/grafana:latest",
		DefaultPort: 3004,
		EnvFields: []AppEnvField{
			{Label: "管理员账号", Key: "GF_SECURITY_ADMIN_USER", DefaultValue: "admin"},
			{Label: "管理员密码", Key: "GF_SECURITY_ADMIN_PASSWORD", Secret: true, Required: true},
		},
		PublicURLKey: "GRAFANA_ROOT_URL",
		ComposeTemplate: `services:
  grafana:
    image: grafana/grafana:latest
    restart: unless-stopped
    ports:
      - "{{PORT}}:3000"
    environment:
      GF_SECURITY_ADMIN_USER: ${GF_SECURITY_ADMIN_USER}
      GF_SECURITY_ADMIN_PASSWORD: ${GF_SECURITY_ADMIN_PASSWORD}
      GF_SERVER_ROOT_URL: ${GRAFANA_ROOT_URL}
    volumes:
      - grafana_data:/var/lib/grafana
volumes:
  grafana_data:
`,
	},
	{
		ID:          "nginx-proxy-manager",
		Name:        "Nginx Proxy Manager",
		Category:    "开发/运维",
		Description: "开箱即用的可视化 Nginx 反向代理管理面板，支持一键申请与自动续签 SSL 证书。",
		Image:       "jc21/nginx-proxy-manager:latest",
		DefaultPort: 81,
		EnvFields: []AppEnvField{
			{Label: "初始管理员邮箱", Key: "INITIAL_ADMIN_EMAIL", Required: true},
			{Label: "初始管理员密码", Key: "INITIAL_ADMIN_PASSWORD", Secret: true, Required: true},
			{Label: "HTTP 端口", Key: "HTTP_PORT", DefaultValue: "80"},
			{Label: "HTTPS 端口", Key: "HTTPS_PORT", DefaultValue: "443"},
		},
		ComposeTemplate: `services:
  npm:
    image: jc21/nginx-proxy-manager:latest
    restart: unless-stopped
    ports:
      - "${HTTP_PORT}:80"
      - "{{PORT}}:81"
      - "${HTTPS_PORT}:443"
    environment:
      INITIAL_ADMIN_EMAIL: ${INITIAL_ADMIN_EMAIL}
      INITIAL_ADMIN_PASSWORD: ${INITIAL_ADMIN_PASSWORD}
    volumes:
      - npm_data:/data
      - npm_letsencrypt:/etc/letsencrypt
volumes:
  npm_data:
  npm_letsencrypt:
`,
	},
	{
		ID:          "syncthing",
		Name:        "Syncthing",
		Category:    "网盘/文件",
		Description: "去中心化的跨平台点对点文件同步工具，端到端加密且无需依赖第三方云盘。",
		Image:       "syncthing/syncthing:latest",
		DefaultPort: 8384,
		EnvFields: []AppEnvField{
			{Label: "同步端口（TCP 和 UDP）", Key: "SYNC_PORT", DefaultValue: "22000"},
			{Label: "PUID", Key: "PUID", DefaultValue: "1000"},
			{Label: "PGID", Key: "PGID", DefaultValue: "1000"},
		},
		ComposeTemplate: `services:
  syncthing:
    image: syncthing/syncthing:latest
    restart: unless-stopped
    ports:
      - "{{PORT}}:8384"
      - "${SYNC_PORT}:22000/tcp"
      - "${SYNC_PORT}:22000/udp"
    environment:
      PUID: ${PUID}
      PGID: ${PGID}
    volumes:
      - syncthing_data:/var/syncthing
volumes:
  syncthing_data:
`,
	},
	{
		ID:          "drawio",
		Name:        "Draw.io",
		Category:    "效率/工具",
		Description: "免费开源的在线流程图、架构图与 UML 绘图工具，支持本地私有化部署。",
		Image:       "jgraph/drawio:latest",
		DefaultPort: 8084,
		ComposeTemplate: `services:
  drawio:
    image: jgraph/drawio:latest
    restart: unless-stopped
    ports:
      - "{{PORT}}:8080"
`,
	},
}, additionalDockerApps, baseMiddlewareDockerApps, toolDockerApps, extraToolDockerApps, devopsMailDockerApps)

func findDockerApp(id string) (DockerAppSpec, bool) {
	for _, app := range dockerAppCatalog {
		if app.ID == id {
			return app, true
		}
	}
	return DockerAppSpec{}, false
}

func formatDotEnvLine(key, value string) string {
	cleaned := strings.ReplaceAll(strings.ReplaceAll(value, "\r", ""), "\n", "")
	if strings.ContainsAny(cleaned, " \t#\\\"'$") {
		escaped := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "$", "$$").Replace(cleaned)
		return key + `="` + escaped + `"`
	}
	return key + "=" + cleaned
}

func (m *Module) upgradeComposeProject(c *gin.Context) {
	name := c.Param("project")
	if name == "" {
		name = c.Param("name")
	}
	if !validExistingComposeName(name) {
		response.Fail(c, response.Invalid, "Compose 项目名称无效")
		return
	}
	m.submitComposeTask(c, name, "upgrade", func(ctx context.Context, log *task.Log) error {
		project, err := m.getComposeProject(ctx, name)
		if err != nil {
			return err
		}
		project, err = m.checkComposeFiles(project, true)
		if err != nil {
			return err
		}
		cli, err := detectComposeCLI(ctx)
		if err != nil {
			return err
		}
		if err := cli.run(ctx, project, log, "pull"); err != nil {
			return err
		}
		return m.deployCompose(ctx, cli, project, log, false, true, false)
	})
}

type ContainerFileEntry struct {
	Name        string `json:"name"`
	Path        string `json:"path"`
	IsDir       bool   `json:"isDir"`
	IsSymlink   bool   `json:"isSymlink"`
	LinkTarget  string `json:"linkTarget,omitempty"`
	Size        int64  `json:"size"`
	Mode        string `json:"mode"`
	Permissions string `json:"permissions"`
	Owner       string `json:"owner"`
	Group       string `json:"group"`
	ModTime     string `json:"modTime"`
}

const maxContainerTextFileBytes = 512 * 1024

var containerChmodRe = regexp.MustCompile(`^[0-7]{3,4}$`)

func permStringToOctal(perms string) string {
	if len(perms) < 10 {
		return ""
	}
	var special, u, g, o int
	if perms[1] == 'r' {
		u |= 4
	}
	if perms[2] == 'w' {
		u |= 2
	}
	switch perms[3] {
	case 'x':
		u |= 1
	case 's':
		u |= 1
		special |= 4
	case 'S':
		special |= 4
	}
	if perms[4] == 'r' {
		g |= 4
	}
	if perms[5] == 'w' {
		g |= 2
	}
	switch perms[6] {
	case 'x':
		g |= 1
	case 's':
		g |= 1
		special |= 2
	case 'S':
		special |= 2
	}
	if perms[7] == 'r' {
		o |= 4
	}
	if perms[8] == 'w' {
		o |= 2
	}
	switch perms[9] {
	case 'x':
		o |= 1
	case 't':
		o |= 1
		special |= 1
	case 'T':
		special |= 1
	}
	return fmt.Sprintf("%o%o%o%o", special, u, g, o)
}

func sanitizeContainerPath(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "/", nil
	}
	if strings.ContainsAny(raw, "\x00\r\n") {
		return "", errors.New("路径包含无效字符")
	}
	if !strings.HasPrefix(raw, "/") {
		raw = "/" + raw
	}
	return path.Clean(raw), nil
}

func (m *Module) execContainerCmd(ctx context.Context, id string, cmd []string) (string, int, error) {
	var out struct {
		ID string `json:"Id"`
	}
	if err := m.json(ctx, "POST", "/containers/"+id+"/exec", gin.H{
		"AttachStdout": true,
		"AttachStderr": true,
		"Cmd":          cmd,
	}, &out); err != nil {
		return "", -1, err
	}
	res, err := m.call(ctx, "POST", "/exec/"+out.ID+"/start", gin.H{"Detach": false, "Tty": false}, "")
	if err != nil {
		return "", -1, err
	}
	defer res.Body.Close()
	text, err := readOutput(res.Body)
	if err != nil {
		return "", -1, err
	}
	var inspect struct {
		ExitCode int `json:"ExitCode"`
	}
	if err := m.json(ctx, "GET", "/exec/"+out.ID+"/json", nil, &inspect); err != nil {
		return text, -1, err
	}
	return text, inspect.ExitCode, nil
}

var lsFullISORe = regexp.MustCompile(`^([dlcbps-][rwxstST-]{9}[.@+]?)\s+\d+\s+(\S+)\s+(\S+)\s+(\d+)\s+(\d{4}-\d{2}-\d{2}\s+\d{2}:\d{2}:\d{2}(?:\.\d+)?\s+[+-]\d{4})\s+(.+)$`)
var lsClassicRe = regexp.MustCompile(`^([dlcbps-][rwxstST-]{9}[.@+]?)\s+\d+\s+(\S+)\s+(\S+)\s+(\d+)\s+(\S+\s+\d+\s+\S+)\s+(.+)$`)

func parseContainerLsOutput(dirPath, output string) []ContainerFileEntry {
	entries := []ContainerFileEntry{}
	for _, rawLine := range strings.Split(output, "\n") {
		line := strings.TrimRight(rawLine, "\r")
		if line == "" || strings.HasPrefix(line, "total ") {
			continue
		}
		var perms, owner, group, sizeStr, modTime, namePart string
		if m := lsFullISORe.FindStringSubmatch(line); m != nil {
			perms, owner, group, sizeStr, modTime, namePart = m[1], m[2], m[3], m[4], m[5], m[6]
			if len(modTime) >= 19 {
				modTime = modTime[:19]
			}
		} else if m := lsClassicRe.FindStringSubmatch(line); m != nil {
			perms, owner, group, sizeStr, modTime, namePart = m[1], m[2], m[3], m[4], m[5], m[6]
		} else {
			continue
		}
		name := namePart
		linkTarget := ""
		isSymlink := strings.HasPrefix(perms, "l")
		if isSymlink {
			if idx := strings.Index(namePart, " -> "); idx >= 0 {
				name = namePart[:idx]
				linkTarget = namePart[idx+4:]
			}
		}
		if name == "." || name == ".." || name == "" {
			continue
		}
		size, _ := strconv.ParseInt(sizeStr, 10, 64)
		fullPath := path.Join(dirPath, name)
		entries = append(entries, ContainerFileEntry{
			Name:        name,
			Path:        fullPath,
			IsDir:       strings.HasPrefix(perms, "d"),
			IsSymlink:   isSymlink,
			LinkTarget:  linkTarget,
			Size:        size,
			Mode:        permStringToOctal(perms),
			Permissions: perms,
			Owner:       owner,
			Group:       group,
			ModTime:     modTime,
		})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})
	return entries
}

func (m *Module) listContainerFiles(c *gin.Context) {
	id, ok := resource(c)
	if !ok {
		return
	}
	dirPath, err := sanitizeContainerPath(c.Query("path"))
	if err != nil {
		response.Fail(c, response.Invalid, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()

	out, code, err := m.execContainerCmd(ctx, id, []string{"ls", "-la", "--time-style=full-iso", dirPath})
	if err != nil {
		fail(c, err)
		return
	}
	if code != 0 {
		// BusyBox / Alpine fallback without --time-style
		out, code, err = m.execContainerCmd(ctx, id, []string{"ls", "-la", dirPath})
		if err != nil {
			fail(c, err)
			return
		}
		if code != 0 {
			msg := strings.TrimSpace(out)
			if msg == "" {
				msg = "无法读取容器目录内容，请确认容器正在运行且路径存在"
			}
			response.Fail(c, response.Invalid, response.Summary(msg))
			return
		}
	}
	entries := parseContainerLsOutput(dirPath, out)
	response.OK(c, gin.H{
		"path":    dirPath,
		"entries": entries,
	})
}

func (m *Module) downloadContainerFile(c *gin.Context) {
	id, ok := resource(c)
	if !ok {
		return
	}
	filePath, err := sanitizeContainerPath(c.Query("path"))
	if err != nil || filePath == "/" {
		response.Fail(c, response.Invalid, "请指定要下载的文件路径")
		return
	}
	res, err := m.call(c.Request.Context(), "GET", "/containers/"+id+"/archive?path="+url.QueryEscape(filePath), nil, "")
	if err != nil {
		fail(c, err)
		return
	}
	defer res.Body.Close()

	base := path.Base(filePath)
	tr := tar.NewReader(res.Body)
	hdr, err := tr.Next()
	if err != nil {
		fail(c, fmt.Errorf("读取容器文件失败：%w", err))
		return
	}
	if hdr.Typeflag == tar.TypeDir {
		response.Fail(c, response.Invalid, "暂不支持直接下载目录，请选择具体文件")
		return
	}
	filename := base
	if filename == "" || filename == "." || filename == "/" {
		filename = hdr.Name
	}
	c.Header("Content-Type", "application/octet-stream")
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`, strings.ReplaceAll(filename, `"`, ""), url.PathEscape(filename)))
	if hdr.Size >= 0 {
		c.Header("Content-Length", strconv.FormatInt(hdr.Size, 10))
	}
	c.Status(http.StatusOK)
	_, _ = io.Copy(c.Writer, tr)
}

func (m *Module) copyTarToContainer(ctx context.Context, id, destDir string, tarBody io.Reader) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, "http://docker/containers/"+id+"/archive?path="+url.QueryEscape(destDir), tarBody)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-tar")
	res, err := m.client.Do(req)
	if err != nil {
		return errors.New("无法连接本机Docker，请检查安装和服务状态")
	}
	defer res.Body.Close()
	if res.StatusCode >= 400 {
		var msg struct {
			Message string `json:"message"`
		}
		_ = json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&msg)
		if msg.Message == "" {
			msg.Message = res.Status
		}
		return fmt.Errorf("Docker：%s", msg.Message)
	}
	_, _ = io.Copy(io.Discard, res.Body)
	return nil
}

func (m *Module) copyFileToContainer(ctx context.Context, id, filePath string, data []byte, mode int64) error {
	destDir := path.Dir(filePath)
	baseName := path.Base(filePath)
	if baseName == "" || baseName == "." || baseName == "/" {
		return errors.New("文件路径无效")
	}
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	hdr := &tar.Header{
		Name:     baseName,
		Mode:     mode,
		Size:     int64(len(data)),
		ModTime:  time.Now(),
		Typeflag: tar.TypeReg,
	}
	if err := tw.WriteHeader(hdr); err != nil {
		return err
	}
	if len(data) > 0 {
		if _, err := tw.Write(data); err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return m.copyTarToContainer(ctx, id, destDir, &buf)
}

func (m *Module) readContainerFileContent(c *gin.Context) {
	id, ok := resource(c)
	if !ok {
		return
	}
	filePath, err := sanitizeContainerPath(c.Query("path"))
	if err != nil || filePath == "/" {
		response.Fail(c, response.Invalid, "请指定要读取的文件路径")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()

	res, err := m.call(ctx, "GET", "/containers/"+id+"/archive?path="+url.QueryEscape(filePath), nil, "")
	if err != nil {
		fail(c, err)
		return
	}
	defer res.Body.Close()

	tr := tar.NewReader(res.Body)
	hdr, err := tr.Next()
	if err != nil {
		fail(c, fmt.Errorf("读取容器文件失败：%w", err))
		return
	}
	if hdr.Typeflag == tar.TypeDir {
		response.Fail(c, response.Invalid, "无法在线编辑目录")
		return
	}

	var data []byte
	if hdr.Typeflag == tar.TypeSymlink || hdr.Typeflag == tar.TypeLink {
		out, code, execErr := m.execContainerCmd(ctx, id, []string{"head", "-c", strconv.Itoa(maxContainerTextFileBytes + 1), "--", filePath})
		if execErr != nil {
			fail(c, execErr)
			return
		}
		if code != 0 {
			msg := strings.TrimSpace(out)
			if msg == "" {
				msg = "无法读取符号链接指向的文件"
			}
			response.Fail(c, response.Invalid, response.Summary(msg))
			return
		}
		data = []byte(out)
	} else {
		if hdr.Size > maxContainerTextFileBytes {
			response.Fail(c, response.Invalid, "文件超过 512KB，暂不支持在线编辑")
			return
		}
		data, err = io.ReadAll(io.LimitReader(tr, maxContainerTextFileBytes+1))
		if err != nil {
			fail(c, fmt.Errorf("读取容器文件内容失败：%w", err))
			return
		}
	}

	if len(data) > maxContainerTextFileBytes {
		response.Fail(c, response.Invalid, "文件超过 512KB，暂不支持在线编辑")
		return
	}
	if bytes.IndexByte(data, 0) >= 0 {
		response.Fail(c, response.Invalid, "检测到二进制文件，暂不支持在线编辑")
		return
	}
	response.OK(c, gin.H{
		"path":    filePath,
		"content": string(data),
		"size":    len(data),
	})
}

func (m *Module) writeContainerFileContent(c *gin.Context) {
	id, ok := resource(c)
	if !ok {
		return
	}
	var in struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if !response.Bind(c, &in) {
		return
	}
	filePath, err := sanitizeContainerPath(in.Path)
	if err != nil || filePath == "/" {
		response.Fail(c, response.Invalid, "请指定有效的文件路径")
		return
	}
	if len(in.Content) > maxContainerTextFileBytes {
		response.Fail(c, response.Invalid, "文件内容超过 512KB 上限")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()
	if err := m.copyFileToContainer(ctx, id, filePath, []byte(in.Content), 0644); err != nil {
		fail(c, err)
		return
	}
	response.OK(c, gin.H{"path": filePath, "size": len(in.Content)})
}

func (m *Module) mkdirContainerPath(c *gin.Context) {
	id, ok := resource(c)
	if !ok {
		return
	}
	var in struct {
		Path string `json:"path"`
	}
	if !response.Bind(c, &in) {
		return
	}
	dirPath, err := sanitizeContainerPath(in.Path)
	if err != nil || dirPath == "/" {
		response.Fail(c, response.Invalid, "请指定有效的目录路径")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()
	out, code, err := m.execContainerCmd(ctx, id, []string{"mkdir", "-p", "--", dirPath})
	if err != nil {
		fail(c, err)
		return
	}
	if code != 0 {
		msg := strings.TrimSpace(out)
		if msg == "" {
			msg = "创建目录失败"
		}
		response.Fail(c, response.Invalid, response.Summary(msg))
		return
	}
	response.OK(c, gin.H{"path": dirPath})
}

func (m *Module) createContainerFile(c *gin.Context) {
	id, ok := resource(c)
	if !ok {
		return
	}
	var in struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if !response.Bind(c, &in) {
		return
	}
	filePath, err := sanitizeContainerPath(in.Path)
	if err != nil || filePath == "/" {
		response.Fail(c, response.Invalid, "请指定有效的文件路径")
		return
	}
	if len(in.Content) > maxContainerTextFileBytes {
		response.Fail(c, response.Invalid, "文件内容超过 512KB 上限")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()
	if err := m.copyFileToContainer(ctx, id, filePath, []byte(in.Content), 0644); err != nil {
		fail(c, err)
		return
	}
	response.OK(c, gin.H{"path": filePath, "size": len(in.Content)})
}

func (m *Module) renameContainerPath(c *gin.Context) {
	id, ok := resource(c)
	if !ok {
		return
	}
	var in struct {
		OldPath string `json:"oldPath"`
		NewPath string `json:"newPath"`
	}
	if !response.Bind(c, &in) {
		return
	}
	oldPath, err := sanitizeContainerPath(in.OldPath)
	if err != nil || oldPath == "/" {
		response.Fail(c, response.Invalid, "源路径无效")
		return
	}
	newPath, err := sanitizeContainerPath(in.NewPath)
	if err != nil || newPath == "/" {
		response.Fail(c, response.Invalid, "目标路径无效")
		return
	}
	if oldPath == newPath {
		response.OK(c, gin.H{"oldPath": oldPath, "newPath": newPath})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()
	out, code, err := m.execContainerCmd(ctx, id, []string{"mv", "--", oldPath, newPath})
	if err != nil {
		fail(c, err)
		return
	}
	if code != 0 {
		msg := strings.TrimSpace(out)
		if msg == "" {
			msg = "重命名失败"
		}
		response.Fail(c, response.Invalid, response.Summary(msg))
		return
	}
	response.OK(c, gin.H{"oldPath": oldPath, "newPath": newPath})
}

func (m *Module) deleteContainerPaths(c *gin.Context) {
	id, ok := resource(c)
	if !ok {
		return
	}
	var in struct {
		Paths []string `json:"paths"`
	}
	if !response.Bind(c, &in) {
		return
	}
	if len(in.Paths) == 0 {
		response.Fail(c, response.Invalid, "请指定要删除的路径")
		return
	}
	cleaned := make([]string, 0, len(in.Paths))
	for _, raw := range in.Paths {
		p, err := sanitizeContainerPath(raw)
		if err != nil {
			response.Fail(c, response.Invalid, err.Error())
			return
		}
		if p == "/" {
			response.Fail(c, response.Invalid, "禁止删除根目录 /")
			return
		}
		cleaned = append(cleaned, p)
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()
	cmd := append([]string{"rm", "-rf", "--"}, cleaned...)
	out, code, err := m.execContainerCmd(ctx, id, cmd)
	if err != nil {
		fail(c, err)
		return
	}
	if code != 0 {
		msg := strings.TrimSpace(out)
		if msg == "" {
			msg = "删除失败"
		}
		response.Fail(c, response.Invalid, response.Summary(msg))
		return
	}
	response.OK(c, gin.H{"deleted": cleaned})
}

func (m *Module) chmodContainerPath(c *gin.Context) {
	id, ok := resource(c)
	if !ok {
		return
	}
	var in struct {
		Path string `json:"path"`
		Mode string `json:"mode"`
	}
	if !response.Bind(c, &in) {
		return
	}
	targetPath, err := sanitizeContainerPath(in.Path)
	if err != nil || targetPath == "/" {
		response.Fail(c, response.Invalid, "请指定有效的文件或目录路径")
		return
	}
	mode := strings.TrimSpace(in.Mode)
	if !containerChmodRe.MatchString(mode) {
		response.Fail(c, response.Invalid, "权限模式须为 3-4 位八进制数字（如 644 或 0755）")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()
	out, code, err := m.execContainerCmd(ctx, id, []string{"chmod", mode, "--", targetPath})
	if err != nil {
		fail(c, err)
		return
	}
	if code != 0 {
		msg := strings.TrimSpace(out)
		if msg == "" {
			msg = "修改权限失败"
		}
		response.Fail(c, response.Invalid, response.Summary(msg))
		return
	}
	response.OK(c, gin.H{"path": targetPath, "mode": mode})
}

func (m *Module) uploadContainerFile(c *gin.Context) {
	id, ok := resource(c)
	if !ok {
		return
	}
	dirPath, err := sanitizeContainerPath(c.PostForm("dir"))
	if err != nil {
		response.Fail(c, response.Invalid, err.Error())
		return
	}
	fileHeader, err := c.FormFile("file")
	if err != nil {
		response.Fail(c, response.Invalid, "请选择要上传的文件")
		return
	}
	filename := path.Base(strings.ReplaceAll(strings.TrimSpace(fileHeader.Filename), "\\", "/"))
	if filename == "" || filename == "." || filename == ".." || filename == "/" || strings.ContainsAny(filename, "\x00\r\n") {
		response.Fail(c, response.Invalid, "上传文件名无效")
		return
	}
	src, err := fileHeader.Open()
	if err != nil {
		fail(c, fmt.Errorf("读取上传文件失败：%w", err))
		return
	}
	defer src.Close()

	pr, pw := io.Pipe()
	go func() {
		tw := tar.NewWriter(pw)
		hdr := &tar.Header{
			Name:     filename,
			Mode:     0644,
			Size:     fileHeader.Size,
			ModTime:  time.Now(),
			Typeflag: tar.TypeReg,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			_ = pw.CloseWithError(err)
			return
		}
		if _, err := io.Copy(tw, src); err != nil {
			_ = pw.CloseWithError(err)
			return
		}
		if err := tw.Close(); err != nil {
			_ = pw.CloseWithError(err)
			return
		}
		_ = pw.Close()
	}()
	defer pr.Close()

	if err := m.copyTarToContainer(c.Request.Context(), id, dirPath, pr); err != nil {
		fail(c, err)
		return
	}
	response.OK(c, gin.H{
		"path": path.Join(dirPath, filename),
		"name": filename,
		"size": fileHeader.Size,
	})
}
