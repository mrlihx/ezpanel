package docker

var additionalDockerApps = []DockerAppSpec{
	{
		ID:           "freshrss",
		Name:         "FreshRSS",
		Category:     "效率/工具",
		Description:  "RSS 订阅阅读器，支持定时刷新，使用 SQLite 保存订阅。",
		Requirements: "初始管理员账号使用英文字母和数字。",
		Image:        "freshrss/freshrss:latest",
		DefaultPort:  8085,
		PublicURLKey: "FRESHRSS_PUBLIC_URL",
		EnvFields: []AppEnvField{
			{Label: "初始管理员账号", Key: "FRESHRSS_ADMIN_USER", DefaultValue: "admin", Required: true},
			{Label: "初始管理员密码", Key: "FRESHRSS_ADMIN_PASSWORD", Secret: true, Required: true, MinLength: 7},
			{Label: "每小时刷新分钟", Key: "CRON_MIN", DefaultValue: "13,43"},
		},
		ComposeTemplate: `services:
  freshrss:
    image: freshrss/freshrss:latest
    restart: unless-stopped
    ports:
      - "{{PORT}}:80"
    environment:
      CRON_MIN: "${CRON_MIN}"
      FRESHRSS_ADMIN_USER: ${FRESHRSS_ADMIN_USER}
      FRESHRSS_PUBLIC_URL: ${FRESHRSS_PUBLIC_URL}
    secrets:
      - freshrss_admin_password
    command:
      - /bin/sh
      - -ec
      - |
        if [ ! -e data/applied_migrations.txt ] && [ ! -e data/config.php ]; then
          touch data/.ezpanel-initializing
        fi
        if [ -e data/.ezpanel-initializing ]; then
          if [ ! -e data/applied_migrations.txt ]; then
            ./cli/do-install.php --db-type sqlite --default-user "$$FRESHRSS_ADMIN_USER" --base-url "$$FRESHRSS_PUBLIC_URL"
          fi
          ./cli/create-user.php --user "$$FRESHRSS_ADMIN_USER" --password "$$(cat /run/secrets/freshrss_admin_password)" || [ "$$?" -eq 3 ]
          ./cli/access-permissions.sh --only-userdirs
          rm data/.ezpanel-initializing
        fi
        [ -z "$$CRON_MIN" ] || cron
        . /etc/apache2/envvars
        exec apache2 -D FOREGROUND
    volumes:
      - freshrss_data:/var/www/FreshRSS/data
      - freshrss_extensions:/var/www/FreshRSS/extensions
volumes:
  freshrss_data:
  freshrss_extensions:
secrets:
  freshrss_admin_password:
    environment: FRESHRSS_ADMIN_PASSWORD
`,
	},
	{
		ID:           "paperless-ngx",
		Name:         "Paperless-ngx",
		Category:     "网盘/文件",
		Description:  "文档归档与 OCR 检索工具，使用 SQLite 和面板 Redis。",
		Image:        "ghcr.io/paperless-ngx/paperless-ngx:latest",
		DefaultPort:  8000,
		Databases:    []string{"redis"},
		PublicURLKey: "PAPERLESS_URL",
		EnvFields: []AppEnvField{
			{Label: "初始管理员账号", Key: "PAPERLESS_ADMIN_USER", DefaultValue: "admin", Required: true},
			{Label: "初始管理员密码", Key: "PAPERLESS_ADMIN_PASSWORD", Secret: true, Required: true},
			{Label: "会话签名密钥", Key: "PAPERLESS_SECRET_KEY", Secret: true, Required: true},
		},
		ComposeTemplate: `services:
  paperless:
    image: ghcr.io/paperless-ngx/paperless-ngx:latest
    restart: unless-stopped
    ports:
      - "{{PORT}}:8000"
    environment:
      PAPERLESS_DBENGINE: sqlite
      PAPERLESS_ADMIN_USER: ${PAPERLESS_ADMIN_USER}
      PAPERLESS_ADMIN_PASSWORD: ${PAPERLESS_ADMIN_PASSWORD}
      PAPERLESS_REDIS: ${REDIS_URL}
      PAPERLESS_TIME_ZONE: ${EZPANEL_STORE_TZ}
      PAPERLESS_SECRET_KEY: "${PAPERLESS_SECRET_KEY}"
      PAPERLESS_URL: "${PAPERLESS_URL}"
    volumes:
      - paperless_data:/usr/src/paperless/data
      - paperless_media:/usr/src/paperless/media
      - ./consume:/usr/src/paperless/consume
      - ./export:/usr/src/paperless/export
networks:
  default:
    external: true
    name: ezpanel-network
volumes:
  paperless_data:
  paperless_media:
`,
	},
	{
		ID:          "navidrome",
		Name:        "Navidrome",
		Category:    "网盘/文件",
		Description: "自托管音乐库，兼容 Subsonic 客户端。将音乐放入项目目录下的 music 文件夹。",
		Image:       "navidrome/navidrome:latest",
		DefaultPort: 4533,
		ComposeTemplate: `services:
  navidrome:
    image: navidrome/navidrome:latest
    restart: unless-stopped
    ports:
      - "{{PORT}}:4533"
    volumes:
      - navidrome_data:/data
      - ./music:/music:ro
volumes:
  navidrome_data:
`,
	},
	{
		ID:          "audiobookshelf",
		Name:        "Audiobookshelf",
		Category:    "网盘/文件",
		Description: "有声书和播客媒体库，支持跨设备同步播放进度。项目目录提供 audiobooks 和 podcasts 文件夹。",
		Image:       "ghcr.io/advplyr/audiobookshelf:latest",
		DefaultPort: 13378,
		ComposeTemplate: `services:
  audiobookshelf:
    image: ghcr.io/advplyr/audiobookshelf:latest
    restart: unless-stopped
    ports:
      - "{{PORT}}:80"
    volumes:
      - audiobookshelf_config:/config
      - audiobookshelf_metadata:/metadata
      - ./audiobooks:/audiobooks
      - ./podcasts:/podcasts
volumes:
  audiobookshelf_config:
  audiobookshelf_metadata:
`,
	},
	{
		ID:           "mealie",
		Name:         "Mealie",
		Category:     "效率/工具",
		Description:  "家庭食谱管理、膳食计划与购物清单。使用官方初始账号登录后，请立即修改密码。",
		Image:        "ghcr.io/mealie-recipes/mealie:v3.31.0",
		DefaultPort:  9925,
		PublicURLKey: "BASE_URL",
		ComposeTemplate: `services:
  mealie:
    image: ghcr.io/mealie-recipes/mealie:v3.31.0
    restart: unless-stopped
    ports:
      - "{{PORT}}:9000"
    environment:
      DB_ENGINE: sqlite
      ALLOW_SIGNUP: "false"
      BASE_URL: "${BASE_URL}"
    volumes:
      - mealie_data:/app/data
volumes:
  mealie_data:
`,
	},
	{
		ID:          "adguard-home",
		Name:        "AdGuard Home",
		Category:    "监控/安全",
		Description: "为局域网提供 DNS 过滤与查询日志。首次配置时保留容器内管理端口 3000 和 DNS 端口 53。",
		Image:       "adguard/adguardhome:v1.0.0",
		DefaultPort: 3090,
		EnvFields: []AppEnvField{
			{Label: "DNS 端口（TCP 和 UDP）", Key: "DNS_PORT", DefaultValue: "53"},
		},
		ComposeTemplate: `services:
  adguard-home:
    image: adguard/adguardhome:v1.0.0
    restart: unless-stopped
    ports:
      - "{{PORT}}:3000"
      - "${DNS_PORT}:53/tcp"
      - "${DNS_PORT}:53/udp"
    environment:
      ADGUARD_HOME_DEFAULT_WEB_PORT: "3000"
    volumes:
      - adguard_config:/opt/adguardhome/conf
      - adguard_work:/opt/adguardhome/work
volumes:
  adguard_config:
  adguard_work:
`,
	},
	{
		ID:          "lxserver",
		Name:        "LX Music Server",
		Category:    "网盘/文件",
		Description: "LX Music 数据同步服务与网页播放器，访问 /admin 管理同步账号。",
		Image:       "xcq0607/lxserver:latest",
		DefaultPort: 9527,
		EnvFields: []AppEnvField{
			{Label: "管理员密码", Key: "ADMIN_PASSWORD", Secret: true, Required: true},
			{Label: "网页播放器密码", Key: "WEBPLAYER_PASSWORD", Secret: true, Required: true},
		},
		ComposeTemplate: `services:
  lxserver:
    image: xcq0607/lxserver:latest
    restart: unless-stopped
    ports:
      - "{{PORT}}:9527"
    environment:
      NODE_ENV: production
      ADMIN_PASSWORD: "${ADMIN_PASSWORD}"
      ENABLE_WEBPLAYER_AUTH: "true"
      WEBPLAYER_PASSWORD: "${WEBPLAYER_PASSWORD}"
    volumes:
      - lxserver_data:/server/data
      - lxserver_cache:/server/cache
      - lxserver_music:/server/music
volumes:
  lxserver_data:
  lxserver_cache:
  lxserver_music:
`,
	},
}
