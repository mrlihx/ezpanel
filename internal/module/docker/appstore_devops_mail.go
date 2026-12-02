package docker

var devopsMailDockerApps = []DockerAppSpec{
	{
		ID:             "gitlab",
		Name:           "GitLab",
		Category:       "DevOps",
		Description:    "社区版 Git 托管、合并请求和 CI/CD 平台，使用官方镜像自带的 PostgreSQL 和 Redis。",
		Image:          "gitlab/gitlab-ce:19.6.2-ce.0",
		DefaultPort:    8929,
		Architectures:  []string{"amd64", "arm64"},
		StartupTimeout: 900,
		PublicURLKey:   "GITLAB_EXTERNAL_URL",
		Requirements:   "建议 8 核、16 GB 内存。首次登录账号为 root。HTTPS 地址须通过反向代理接入。",
		EnvFields: []AppEnvField{
			{Label: "Git SSH 映射端口", Key: "SSH_PORT", DefaultValue: "2424", Required: true},
			{Label: "管理员邮箱", Key: "GITLAB_ROOT_EMAIL"},
			{Label: "管理员初始密码", Key: "GITLAB_ROOT_PASSWORD", Secret: true, Required: true, MinLength: 8},
		},
		ComposeTemplate: `services:
  gitlab:
    image: gitlab/gitlab-ce:19.6.2-ce.0
    restart: unless-stopped
    shm_size: 256m
    ports:
      - "{{PORT}}:80"
      - "${SSH_PORT}:22"
    environment:
      GITLAB_EXTERNAL_URL: ${GITLAB_EXTERNAL_URL}
      GITLAB_SSH_PORT: ${SSH_PORT}
      GITLAB_ROOT_EMAIL: ${GITLAB_ROOT_EMAIL}
      GITLAB_ROOT_PASSWORD: ${GITLAB_ROOT_PASSWORD}
      GITLAB_OMNIBUS_CONFIG: |
        external_url ENV.fetch('GITLAB_EXTERNAL_URL')
        letsencrypt['enable'] = false
        nginx['listen_port'] = 80
        nginx['listen_https'] = false
        gitlab_rails['gitlab_shell_ssh_port'] = ENV.fetch('GITLAB_SSH_PORT').to_i
    volumes:
      - gitlab_config:/etc/gitlab
      - gitlab_logs:/var/log/gitlab
      - gitlab_data:/var/opt/gitlab
volumes:
  gitlab_config:
  gitlab_logs:
  gitlab_data:
`,
	},
	{
		ID:            "onedev",
		Name:          "OneDev",
		Category:      "DevOps",
		Description:   "集成 Git 托管、问题跟踪、制品仓库和 CI/CD 的协作平台。",
		Image:         "1dev/server:17.2.6",
		DefaultPort:   6610,
		Architectures: []string{"amd64", "arm64"},
		Databases:     []string{"postgresql"},
		PublicURLKey:  "ONEDEV_EXTERNAL_URL",
		Requirements:  "建议至少 2 核、2 GB 内存。首次启动创建指定的管理员。Docker 构建任务使用独立的 OneDev Agent 或另行配置构建执行器。",
		EnvFields: []AppEnvField{
			{Label: "Git SSH 映射端口", Key: "SSH_PORT", DefaultValue: "6611", Required: true},
			{Label: "管理员账号", Key: "ONEDEV_ADMIN_USER", DefaultValue: "admin", Required: true},
			{Label: "管理员邮箱", Key: "ONEDEV_ADMIN_EMAIL", Required: true},
			{Label: "管理员密码", Key: "ONEDEV_ADMIN_PASSWORD", Secret: true, Required: true},
		},
		ComposeTemplate: `services:
  onedev:
    image: 1dev/server:17.2.6
    restart: unless-stopped
    ports:
      - "{{PORT}}:6610"
      - "${SSH_PORT}:6611"
    environment:
      initial_user: ${ONEDEV_ADMIN_USER}
      initial_email: ${ONEDEV_ADMIN_EMAIL}
      initial_password: ${ONEDEV_ADMIN_PASSWORD}
      initial_server_url: ${ONEDEV_EXTERNAL_URL}
      initial_ssh_root_url: ${ONEDEV_SSH_URL}
      hibernate_dialect: io.onedev.server.persistence.PostgreSQLDialect
      hibernate_connection_driver_class: org.postgresql.Driver
      hibernate_connection_url: jdbc:postgresql://${PG_HOST}:${PG_PORT}/${PG_DATABASE}
      hibernate_connection_username: ${PG_USER}
      hibernate_connection_password: ${PG_PASSWORD}
    volumes:
      - onedev_data:/opt/onedev
networks:
  default:
    external: true
    name: ezpanel-network
volumes:
  onedev_data:
`,
	},
	{
		ID:           "jenkins",
		Name:         "Jenkins",
		Category:     "DevOps",
		Description:  "自动化构建、测试与发布平台，使用官方 LTS 镜像。",
		Image:        "jenkins/jenkins:2.580.3-lts-jdk21",
		DefaultPort:  8082,
		Requirements: "首次访问时，从容器日志或 /var/jenkins_home/secrets/initialAdminPassword 读取解锁密钥。可以通过 WebSocket 连接构建代理。",
		ComposeTemplate: `services:
  jenkins:
    image: jenkins/jenkins:2.580.3-lts-jdk21
    restart: unless-stopped
    ports:
      - "{{PORT}}:8080"
    volumes:
      - jenkins_data:/var/jenkins_home
volumes:
  jenkins_data:
`,
	},
	{
		ID:            "bytebase",
		Name:          "Bytebase",
		Category:      "DevOps",
		Description:   "数据库变更审批、迁移和 SQL 审核平台，使用面板管理的 PostgreSQL 保存元数据。",
		Image:         "bytebase/bytebase:3.25.0",
		DefaultPort:   8093,
		Architectures: []string{"amd64", "arm64"},
		Databases:     []string{"postgresql"},
		PublicURLKey:  "BYTEBASE_EXTERNAL_URL",
		Requirements:  "使用 PostgreSQL 16 或更高版本，应用账号需能在专用数据库中创建对象。首次访问时注册管理员。",
		ComposeTemplate: `services:
  bytebase:
    image: bytebase/bytebase:3.25.0
    restart: unless-stopped
    ports:
      - "{{PORT}}:8080"
    environment:
      PG_URL: ${PG_URL}
    command: ["--port", "8080", "--data", "/var/opt/bytebase", "--external-url", "${BYTEBASE_EXTERNAL_URL}"]
    volumes:
      - bytebase_data:/var/opt/bytebase
networks:
  default:
    external: true
    name: ezpanel-network
volumes:
  bytebase_data:
`,
	},
	{
		ID:            "verdaccio",
		Name:          "Verdaccio",
		Category:      "DevOps",
		Description:   "私有 npm 包仓库，支持缓存上游包。",
		Image:         "verdaccio/verdaccio:6.11.4",
		DefaultPort:   4873,
		Architectures: []string{"amd64", "arm64"},
		Requirements:  "部署时创建初始仓库账号。对外开放前，在 config.yaml 中配置注册限制和包访问权限。",
		EnvFields: []AppEnvField{
			{Label: "仓库账号", Key: "VERDACCIO_USER", DefaultValue: "npmadmin", Required: true},
			{Label: "仓库密码", Key: "VERDACCIO_PASSWORD", Secret: true, Required: true},
		},
		ComposeTemplate: `services:
  verdaccio-auth:
    image: httpd:2.4-alpine
    environment:
      VERDACCIO_USER: ${VERDACCIO_USER}
      VERDACCIO_PASSWORD: ${VERDACCIO_PASSWORD}
    entrypoint: ["/bin/sh", "-ec"]
    command:
      - |
        if [ ! -e /storage/htpasswd ]; then
          umask 077
          printf '%s\n' "$$VERDACCIO_PASSWORD" | htpasswd -iBc /storage/.htpasswd.ezpanel "$$VERDACCIO_USER"
          chown 10001:0 /storage /storage/.htpasswd.ezpanel
          mv /storage/.htpasswd.ezpanel /storage/htpasswd
        fi
    volumes:
      - verdaccio_storage:/storage
  verdaccio:
    image: verdaccio/verdaccio:6.11.4
    restart: unless-stopped
    depends_on:
      verdaccio-auth:
        condition: service_completed_successfully
    ports:
      - "{{PORT}}:4873"
    volumes:
      - verdaccio_storage:/verdaccio/storage
      - verdaccio_config:/verdaccio/conf
      - verdaccio_plugins:/verdaccio/plugins
volumes:
  verdaccio_storage:
  verdaccio_config:
  verdaccio_plugins:
`,
	},
	{
		ID:           "registry",
		Name:         "Registry",
		Category:     "DevOps",
		Description:  "CNCF Distribution 提供的 Docker 和 OCI 镜像仓库，支持账号认证。",
		Image:        "registry:3.1.2",
		DefaultPort:  5000,
		Requirements: "通过 HTTPS 反向代理访问本机映射端口。客户端使用 docker login 登录，随后推送或拉取镜像。",
		EnvFields: []AppEnvField{
			{Label: "仓库账号", Key: "REGISTRY_USER", DefaultValue: "registry", Required: true},
			{Label: "仓库密码", Key: "REGISTRY_PASSWORD", Secret: true, Required: true},
		},
		ComposeTemplate: `services:
  registry-auth:
    image: httpd:2.4-alpine
    environment:
      REGISTRY_USER: ${REGISTRY_USER}
      REGISTRY_PASSWORD: ${REGISTRY_PASSWORD}
    entrypoint: ["/bin/sh", "-ec"]
    command:
      - |
        if [ ! -e /auth/htpasswd ]; then
          umask 077
          printf '%s\n' "$${REGISTRY_PASSWORD}" | htpasswd -iBc /auth/.htpasswd.ezpanel "$${REGISTRY_USER}"
          mv /auth/.htpasswd.ezpanel /auth/htpasswd
        fi
    volumes:
      - registry_auth:/auth
  registry:
    image: registry:3.1.2
    restart: unless-stopped
    depends_on:
      registry-auth:
        condition: service_completed_successfully
    ports:
      - "127.0.0.1:{{PORT}}:5000"
    environment:
      REGISTRY_AUTH: htpasswd
      REGISTRY_AUTH_HTPASSWD_REALM: Registry
      REGISTRY_AUTH_HTPASSWD_PATH: /auth/htpasswd
    volumes:
      - registry_data:/var/lib/registry
      - registry_auth:/auth:ro
volumes:
  registry_data:
  registry_auth:
`,
	},
	{
		ID:             "nexus",
		Name:           "Nexus",
		Category:       "DevOps",
		Description:    "Sonatype Nexus Repository，统一管理 Maven、npm 等软件制品。",
		Image:          "sonatype/nexus3:3.99.0",
		DefaultPort:    8086,
		Architectures:  []string{"amd64", "arm64"},
		StartupTimeout: 600,
		Requirements:   "首次启动可能需要几分钟。登录账号为 admin，使用部署时设置的密码。",
		EnvFields: []AppEnvField{
			{Label: "管理员初始密码", Key: "NEXUS_SECURITY_INITIAL_PASSWORD", Secret: true, Required: true},
		},
		ComposeTemplate: `services:
  nexus:
    image: sonatype/nexus3:3.99.0
    restart: unless-stopped
    ports:
      - "{{PORT}}:8081"
    environment:
      NEXUS_SECURITY_INITIAL_PASSWORD: ${NEXUS_SECURITY_INITIAL_PASSWORD}
    volumes:
      - nexus_data:/nexus-data
volumes:
  nexus_data:
`,
	},
	{
		ID:            "focalboard",
		Name:          "Focalboard",
		Category:      "DevOps",
		Description:   "独立版看板和项目管理工具，使用内置 SQLite。",
		Image:         "mattermost/focalboard:7.11.4",
		DefaultPort:   8002,
		Architectures: []string{"amd64"},
		Requirements:  "此镜像仅提供 Linux amd64。首次访问时注册账号，部署到公网前请检查注册和访问设置。",
		ComposeTemplate: `services:
  focalboard:
    image: mattermost/focalboard:7.11.4
    restart: unless-stopped
    ports:
      - "{{PORT}}:8000"
    volumes:
      - focalboard_data:/opt/focalboard/data
volumes:
  focalboard_data:
`,
	},
	{
		ID:           "gogs",
		Name:         "Gogs",
		Category:     "DevOps",
		Description:  "轻量自托管 Git 服务，使用官方非 root 镜像和内置 SQLite。",
		Image:        "gogs/gogs:next-0.14.4",
		DefaultPort:  10880,
		PublicURLKey: "GOGS_EXTERNAL_URL",
		Requirements: "首次启动使用 SQLite 并创建指定的管理员。启用内置 SSH 服务，Git 克隆地址使用所选 SSH 端口。",
		EnvFields: []AppEnvField{
			{Label: "Git SSH 映射端口", Key: "SSH_PORT", DefaultValue: "10022", Required: true},
			{Label: "管理员账号", Key: "GOGS_ADMIN_USER", DefaultValue: "gitadmin", Required: true},
			{Label: "管理员邮箱", Key: "GOGS_ADMIN_EMAIL", Required: true},
			{Label: "管理员密码", Key: "GOGS_ADMIN_PASSWORD", Secret: true, Required: true},
		},
		ComposeTemplate: `services:
  gogs:
    image: gogs/gogs:next-0.14.4
    restart: unless-stopped
    ports:
      - "{{PORT}}:3000"
      - "${SSH_PORT}:2222"
    environment:
      USER: git
      GOGS_EXTERNAL_URL: ${GOGS_EXTERNAL_URL}
      GOGS_HOSTNAME: ${GOGS_HOSTNAME}
      GOGS_SSH_PORT: ${SSH_PORT}
      GOGS_ADMIN_USER: ${GOGS_ADMIN_USER}
      GOGS_ADMIN_EMAIL: ${GOGS_ADMIN_EMAIL}
      GOGS_ADMIN_PASSWORD: ${GOGS_ADMIN_PASSWORD}
    entrypoint: ["/bin/sh", "-ec"]
    command:
      - |
        mkdir -p /data/gogs/conf /data/git
        config=/data/gogs/conf/app.ini
        if [ ! -e "$$config" ]; then
          umask 077
          key=$$(od -An -v -N 32 -tx1 /dev/urandom | tr -d ' \n')
          cat > "$$config.bootstrap" <<EOF
        RUN_USER = git
        RUN_MODE = prod
        [server]
        DOMAIN = $$GOGS_HOSTNAME
        EXTERNAL_URL = $$GOGS_EXTERNAL_URL
        APP_DATA_PATH = /data/gogs
        START_SSH_SERVER = true
        SSH_PORT = $$GOGS_SSH_PORT
        SSH_LISTEN_PORT = 2222
        [repository]
        ROOT = /data/git/gogs-repositories
        [database]
        TYPE = sqlite3
        PATH = /data/gogs/gogs.db
        [security]
        INSTALL_LOCK = true
        SECRET_KEY = $$key
        EOF
          /app/gogs/gogs admin create-user --config "$$config.bootstrap" --admin \
            --name "$$GOGS_ADMIN_USER" --email "$$GOGS_ADMIN_EMAIL" --password "$$GOGS_ADMIN_PASSWORD"
          mv "$$config.bootstrap" "$$config"
        fi
        unset GOGS_ADMIN_PASSWORD
        exec /app/gogs/gogs web
    volumes:
      - gogs_data:/data
      - gogs_backup:/backup
volumes:
  gogs_data:
  gogs_backup:
`,
	},
	{
		ID:            "goploy",
		Name:          "Goploy",
		Category:      "DevOps",
		Description:   "持续部署、版本回滚和服务器管理工具，使用面板管理的 MySQL。",
		Image:         "zhenorzz/goploy:v1.18.1",
		DefaultPort:   8089,
		Architectures: []string{"amd64"},
		Databases:     []string{"mysql"},
		Requirements:  "此镜像仅提供 Linux amd64。首次启动会在专用 MySQL 数据库中安装表结构。首次使用 admin 和 admin!@# 登录后立即修改密码。",
		ComposeTemplate: `services:
  goploy:
    image: zhenorzz/goploy:v1.18.1
    restart: unless-stopped
    ports:
      - "{{PORT}}:80"
    environment:
      DB_HOST: ${MYSQL_HOSTNAME}
      DB_PORT: ${MYSQL_PORT}
      DB_USER: ${MYSQL_USER}
      DB_USER_PASSWORD: ${MYSQL_PASSWORD}
      DB_NAME: ${MYSQL_DATABASE}
    volumes:
      - goploy_data:/opt/goploy/repository
networks:
  default:
    external: true
    name: ezpanel-network
volumes:
  goploy_data:
`,
	},
	{
		ID:            "mailserver",
		Name:          "Docker Mailserver",
		Category:      "邮局",
		Description:   "基于 Postfix 和 Dovecot 的 SMTP 和 IMAP 邮件服务器。",
		Image:         "ghcr.io/docker-mailserver/docker-mailserver:17.0.0",
		DefaultPort:   25,
		Architectures: []string{"amd64", "arm64"},
		Requirements:  "主端口用于接收外部 SMTP，公网收信须使用 TCP 25。首次启动创建邮箱和自签名证书。公网使用前请配置 MX、PTR、SPF、DKIM、DMARC，将受信任的 fullchain.pem 和 privkey.pem 写入 mailserver_tls 数据卷并重启。",
		EnvFields: []AppEnvField{
			{Label: "邮件服务器域名（FQDN）", Key: "MAIL_HOSTNAME", Required: true},
			{Label: "初始邮箱地址", Key: "MAIL_ACCOUNT", Required: true},
			{Label: "初始邮箱密码", Key: "MAIL_PASSWORD", Secret: true, Required: true},
			{Label: "SMTPS 映射端口", Key: "SMTPS_PORT", DefaultValue: "465", Required: true},
			{Label: "邮件提交映射端口", Key: "SUBMISSION_PORT", DefaultValue: "587", Required: true},
			{Label: "IMAPS 映射端口", Key: "IMAPS_PORT", DefaultValue: "993", Required: true},
		},
		ComposeTemplate: `services:
  mailserver:
    image: ghcr.io/docker-mailserver/docker-mailserver:17.0.0
    hostname: ${MAIL_HOSTNAME}
    restart: unless-stopped
    stop_grace_period: 1m
    ports:
      - "{{PORT}}:25"
      - "${SMTPS_PORT}:465"
      - "${SUBMISSION_PORT}:587"
      - "${IMAPS_PORT}:993"
    environment:
      MAIL_HOSTNAME: ${MAIL_HOSTNAME}
      MAIL_ACCOUNT: ${MAIL_ACCOUNT}
      MAIL_PASSWORD: ${MAIL_PASSWORD}
      SSL_TYPE: manual
      SSL_CERT_PATH: /run/mail-tls/fullchain.pem
      SSL_KEY_PATH: /run/mail-tls/privkey.pem
    entrypoint: ["/usr/bin/dumb-init", "--", "/bin/sh", "-ec"]
    command:
      - |
        if [ ! -e /run/mail-tls/fullchain.pem ] && [ ! -e /run/mail-tls/privkey.pem ]; then
          umask 077
          openssl req -x509 -newkey rsa:2048 -nodes -days 365 -subj "/CN=$${MAIL_HOSTNAME}" \
            -addext "subjectAltName=DNS:$${MAIL_HOSTNAME}" \
            -keyout /run/mail-tls/privkey.pem -out /run/mail-tls/fullchain.pem
        fi
        if [ ! -s /tmp/docker-mailserver/postfix-accounts.cf ]; then
          setup email add "$${MAIL_ACCOUNT}" "$${MAIL_PASSWORD}"
        fi
        unset MAIL_PASSWORD
        exec supervisord -c /etc/supervisor/supervisord.conf
    volumes:
      - mailserver_data:/var/mail
      - mailserver_state:/var/mail-state
      - mailserver_logs:/var/log/mail
      - mailserver_config:/tmp/docker-mailserver
      - mailserver_tls:/run/mail-tls
volumes:
  mailserver_data:
  mailserver_state:
  mailserver_logs:
  mailserver_config:
  mailserver_tls:
`,
	},
	{
		ID:            "maddy",
		Name:          "Maddy Mail Server",
		Category:      "邮局",
		Description:   "支持 SMTP、IMAP 和 DKIM 的轻量邮件服务器，使用内置 SQLite。",
		Image:         "foxcpp/maddy:0.9.8",
		DefaultPort:   25,
		Architectures: []string{"amd64", "arm64"},
		Requirements:  "主端口用于接收外部 SMTP，公网收信须使用 TCP 25。首次启动创建邮箱并生成自签名证书，公开使用前更换 maddy_data 卷内 tls 目录的证书并配置域名 DNS。",
		EnvFields: []AppEnvField{
			{Label: "邮件服务器域名（FQDN）", Key: "MADDY_HOSTNAME", Required: true},
			{Label: "邮箱主域名", Key: "MADDY_DOMAIN", Required: true},
			{Label: "初始邮箱地址", Key: "MADDY_ACCOUNT", Required: true},
			{Label: "初始邮箱密码", Key: "MADDY_PASSWORD", Secret: true, Required: true},
			{Label: "SMTPS 映射端口", Key: "SMTPS_PORT", DefaultValue: "465", Required: true},
			{Label: "邮件提交映射端口", Key: "SUBMISSION_PORT", DefaultValue: "587", Required: true},
			{Label: "IMAPS 映射端口", Key: "IMAPS_PORT", DefaultValue: "993", Required: true},
		},
		ComposeTemplate: `services:
  maddy:
    image: foxcpp/maddy:0.9.8
    hostname: ${MADDY_HOSTNAME}
    restart: unless-stopped
    ports:
      - "{{PORT}}:25"
      - "${SMTPS_PORT}:465"
      - "${SUBMISSION_PORT}:587"
      - "${IMAPS_PORT}:993"
    environment:
      MADDY_HOSTNAME: ${MADDY_HOSTNAME}
      MADDY_DOMAIN: ${MADDY_DOMAIN}
      MADDY_ACCOUNT: ${MADDY_ACCOUNT}
      MADDY_PASSWORD: ${MADDY_PASSWORD}
    entrypoint: ["/bin/sh", "-ec"]
    command:
      - |
        if [ ! -e /data/tls/fullchain.pem ] && [ ! -e /data/tls/privkey.pem ]; then
          apk add --no-cache openssl
          umask 077
          mkdir -p /data/tls
          openssl req -x509 -newkey rsa:2048 -nodes -days 365 -subj "/CN=$${MADDY_HOSTNAME}" \
            -addext "subjectAltName=DNS:$${MADDY_HOSTNAME}" \
            -keyout /data/tls/privkey.pem -out /data/tls/fullchain.pem
        fi
        if [ ! -e /data/.ezpanel-mailbox-initialized ]; then
          accounts=$$(/bin/maddy -config /data/maddy.conf creds list)
          if ! printf '%s\n' "$$accounts" | grep -Fxq -- "$$MADDY_ACCOUNT"; then
            /bin/maddy -config /data/maddy.conf creds create --password "$$MADDY_PASSWORD" -- "$$MADDY_ACCOUNT"
          fi
          accounts=$$(/bin/maddy -config /data/maddy.conf imap-acct list)
          if ! printf '%s\n' "$$accounts" | grep -Fxq -- "$$MADDY_ACCOUNT"; then
            /bin/maddy -config /data/maddy.conf imap-acct create -- "$$MADDY_ACCOUNT"
          fi
          touch /data/.ezpanel-mailbox-initialized
        fi
        unset MADDY_PASSWORD
        exec /bin/maddy -config /data/maddy.conf run
    volumes:
      - maddy_data:/data
volumes:
  maddy_data:
`,
	},
	{
		ID:            "axigen",
		Name:          "Axigen",
		Category:      "邮局",
		Description:   "带 WebAdmin 和 WebMail 的邮件及协作服务器，使用自带文件存储。",
		Image:         "axigen/axigen:10.7.4",
		DefaultPort:   9443,
		Architectures: []string{"amd64"},
		Requirements:  "用 HTTPS 和 admin 账号访问主映射端口，按首次配置向导添加邮件域和许可证。使用 WebMail 时打开相应的 HTTPS 映射端口。在 WebAdmin 更换默认自签名证书。修改管理员密码时同步更新项目环境变量，避免重启恢复旧值。",
		EnvFields: []AppEnvField{
			{Label: "邮件服务器域名（FQDN）", Key: "MAIL_HOSTNAME", Required: true},
			{Label: "管理员密码", Key: "ADMIN_PASSWORD", Secret: true, Required: true},
			{Label: "WebMail HTTPS 映射端口", Key: "WEBMAIL_PORT", DefaultValue: "8443", Required: true},
			{Label: "SMTP 映射端口", Key: "SMTP_PORT", DefaultValue: "25", Required: true},
			{Label: "SMTPS 映射端口", Key: "SMTPS_PORT", DefaultValue: "465", Required: true},
			{Label: "IMAPS 映射端口", Key: "IMAPS_PORT", DefaultValue: "993", Required: true},
			{Label: "POP3S 映射端口", Key: "POP3S_PORT", DefaultValue: "995", Required: true},
		},
		ComposeTemplate: `services:
  axigen:
    image: axigen/axigen:10.7.4
    hostname: ${MAIL_HOSTNAME}
    restart: unless-stopped
    tty: true
    ports:
      - "{{PORT}}:9443"
      - "${WEBMAIL_PORT}:443"
      - "${SMTP_PORT}:25"
      - "${SMTPS_PORT}:465"
      - "${IMAPS_PORT}:993"
      - "${POP3S_PORT}:995"
    environment:
      ADMIN_PASSWORD: ${ADMIN_PASSWORD}
    volumes:
      - axigen_data:/axigen/var
volumes:
  axigen_data:
`,
	},
	{
		ID:           "roundcube",
		Name:         "Roundcube",
		Category:     "邮局",
		Description:  "连接现有 IMAP 和 SMTP 邮件服务器的网页邮箱，使用面板 MySQL 保存用户设置。",
		Image:        "roundcube/roundcubemail:1.7.7-apache",
		DefaultPort:  8880,
		Databases:    []string{"mysql"},
		Requirements: "准备可访问的 IMAP 和 SMTP 服务及邮箱账号。使用 ssl:// 或 tls:// 前缀选择直接 TLS 或 STARTTLS，按服务商要求填写端口。公开访问时通过 HTTPS 反向代理接入。",
		EnvFields: []AppEnvField{
			{Label: "IMAP 地址（例如 ssl://mail.example.org）", Key: "RC_IMAP_HOST", Required: true},
			{Label: "IMAP 端口", Key: "RC_IMAP_PORT", DefaultValue: "993", Required: true},
			{Label: "SMTP 地址（例如 tls://mail.example.org）", Key: "RC_SMTP_HOST", Required: true},
			{Label: "SMTP 端口", Key: "RC_SMTP_PORT", DefaultValue: "587", Required: true},
		},
		// 镜像会把部分环境变量写进 PHP 字面量，连接参数改由配置从环境读取。
		ComposeTemplate: `services:
  roundcube:
    image: roundcube/roundcubemail:1.7.7-apache
    restart: unless-stopped
    ports:
      - "{{PORT}}:80"
    environment:
      ROUNDCUBEMAIL_DB_TYPE: mysql
      ROUNDCUBEMAIL_DB_HOST: ${MYSQL_HOSTNAME}
      ROUNDCUBEMAIL_DB_PORT: ${MYSQL_PORT}
      RC_DB_NAME: ${MYSQL_DATABASE}
      RC_DB_USER: ${MYSQL_USER}
      RC_DB_PASSWORD: ${MYSQL_PASSWORD}
      RC_IMAP_HOST: ${RC_IMAP_HOST}
      RC_IMAP_PORT: ${RC_IMAP_PORT}
      RC_SMTP_HOST: ${RC_SMTP_HOST}
      RC_SMTP_PORT: ${RC_SMTP_PORT}
    configs:
      - source: roundcube_config
        target: /var/roundcube/config/ezpanel.php
    volumes:
      - roundcube_data:/var/www/html
      - roundcube_enigma:/var/roundcube/enigma
networks:
  default:
    external: true
    name: ezpanel-network
volumes:
  roundcube_data:
  roundcube_enigma:
configs:
  roundcube_config:
    content: |
      <?php
      $$config['db_dsnw'] = sprintf('mysql://%s:%s@%s:%d/%s',
          rawurlencode(getenv('RC_DB_USER')), rawurlencode(getenv('RC_DB_PASSWORD')),
          getenv('ROUNDCUBEMAIL_DB_HOST'), (int) getenv('ROUNDCUBEMAIL_DB_PORT'),
          rawurlencode(getenv('RC_DB_NAME')));
      $$config['imap_host'] = getenv('RC_IMAP_HOST') . ':' . (int) getenv('RC_IMAP_PORT');
      $$config['smtp_host'] = getenv('RC_SMTP_HOST') . ':' . (int) getenv('RC_SMTP_PORT');
`,
	},
}
