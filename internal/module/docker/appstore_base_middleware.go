package docker

var baseMiddlewareDockerApps = []DockerAppSpec{
	{
		ID:           "flarum",
		Name:         "Flarum",
		Category:     "建站/博客",
		Description:  "轻量的论坛系统，使用面板 MySQL，自动创建初始管理员。",
		Image:        "ghcr.io/nfrastack/container-flarum:2.0.0",
		DefaultPort:  8088,
		Databases:    []string{"mysql"},
		PublicURLKey: "FLARUM_URL",
		EnvFields: []AppEnvField{
			{Label: "论坛名称", Key: "SITE_TITLE", DefaultValue: "Flarum"},
			{Label: "管理员账号", Key: "ADMIN_USER", DefaultValue: "admin", Required: true},
			{Label: "管理员邮箱", Key: "ADMIN_EMAIL", Required: true},
			{Label: "管理员密码", Key: "ADMIN_PASS", Secret: true, Required: true},
		},
		ComposeTemplate: `services:
  flarum:
    image: ghcr.io/nfrastack/container-flarum:2.0.0
    restart: unless-stopped
    ports:
      - "{{PORT}}:80"
    environment:
      APP_URL: ${FLARUM_URL}
      TIMEZONE: ${EZPANEL_STORE_TZ}
      SITE_TITLE: ${SITE_TITLE}
      ADMIN_USER: ${ADMIN_USER}
      ADMIN_EMAIL: ${ADMIN_EMAIL}
      ADMIN_PASS: ${ADMIN_PASS}
      DB_TYPE: mysql
      DB_HOST: ${MYSQL_HOSTNAME}
      DB_PORT: ${MYSQL_PORT}
      DB_NAME: ${MYSQL_DATABASE}
      DB_USER: ${MYSQL_USER}
      DB_PASS: ${MYSQL_PASSWORD}
    volumes:
      - flarum_data:/data
networks:
  default:
    external: true
    name: ezpanel-network
volumes:
  flarum_data:
`,
	},
	{
		ID:             "maxkey",
		Name:           "MaxKey",
		Category:       "建站/博客",
		Description:    "单点登录和身份管理平台。登录入口为 /maxkey/，管理入口为 /maxkey-mgt/。",
		Requirements:   "官方镜像支持 x86_64。使用独立的 MySQL 8.0+ 数据库，首次部署需要访问 raw.githubusercontent.com 下载校验后的初始化 SQL。新数据库的管理员账号为 admin。",
		Image:          "maxkeytop/maxkey:4.2.0",
		DefaultPort:    9527,
		Architectures:  []string{"amd64"},
		StartupTimeout: 300,
		Databases:      []string{"mysql"},
		PublicURLKey:   "MAXKEY_PUBLIC_URL",
		EnvFields: []AppEnvField{
			{Label: "初始管理员密码", Key: "MAXKEY_ADMIN_PASSWORD", Secret: true, Required: true},
			{Label: "登录令牌签名密钥", Key: "MAXKEY_JWT_SECRET", Secret: true, SecretFormat: "base64url", Required: true},
			{Label: "刷新令牌签名密钥", Key: "MAXKEY_REFRESH_SECRET", Secret: true, SecretFormat: "base64url", Required: true},
		},
		ComposeTemplate: maxKeyStoreCompose,
	},
	{
		ID:           "typecho",
		Name:         "Typecho",
		Category:     "建站/博客",
		Description:  "轻量的 PHP 博客系统，使用面板 MySQL，自动完成安装和管理员初始化。",
		Image:        "joyqi/typecho:nightly-php8.2-apache@sha256:89c32d6a09bf2649b2d5b5bd47f42b4c801cc5b668966b023729a6fcb3a91111",
		DefaultPort:  8066,
		Databases:    []string{"mysql"},
		PublicURLKey: "TYPECHO_SITE_URL",
		EnvFields: []AppEnvField{
			{Label: "管理员账号", Key: "TYPECHO_USER_NAME", DefaultValue: "admin", Required: true},
			{Label: "管理员邮箱", Key: "TYPECHO_USER_MAIL", Required: true},
			{Label: "管理员密码", Key: "TYPECHO_USER_PASSWORD", Secret: true, Required: true},
		},
		ComposeTemplate: `services:
  typecho:
    image: joyqi/typecho:nightly-php8.2-apache@sha256:89c32d6a09bf2649b2d5b5bd47f42b4c801cc5b668966b023729a6fcb3a91111
    restart: unless-stopped
    ports:
      - "{{PORT}}:80"
    environment:
      TIMEZONE: ${EZPANEL_STORE_TZ}
      TYPECHO_INSTALL: "1"
      TYPECHO_DB_NEXT: keep
      TYPECHO_DB_ADAPTER: Pdo_Mysql
      TYPECHO_DB_HOST: ${MYSQL_HOSTNAME}
      TYPECHO_DB_PORT: ${MYSQL_PORT}
      TYPECHO_DB_DATABASE: ${MYSQL_DATABASE}
      TYPECHO_DB_USER: ${MYSQL_USER}
      TYPECHO_DB_PASSWORD: ${MYSQL_PASSWORD}
      TYPECHO_SITE_URL: ${TYPECHO_SITE_URL}
      TYPECHO_USER_NAME: ${TYPECHO_USER_NAME}
      TYPECHO_USER_MAIL: ${TYPECHO_USER_MAIL}
      TYPECHO_USER_PASSWORD: ${TYPECHO_USER_PASSWORD}
    volumes:
      - typecho_data:/app/usr
networks:
  default:
    external: true
    name: ezpanel-network
volumes:
  typecho_data:
`,
	},
	{
		ID:          "openlist",
		Name:        "OpenList",
		Category:    "网盘/文件",
		Description: "聚合网盘和本地文件，支持 WebDAV。首次登录账号为 admin。",
		Image:       "openlistteam/openlist:v4.2.10",
		DefaultPort: 5244,
		EnvFields: []AppEnvField{
			{Label: "初始管理员密码", Key: "OPENLIST_ADMIN_PASSWORD", Secret: true, Required: true},
		},
		ComposeTemplate: `services:
  openlist:
    image: openlistteam/openlist:v4.2.10
    restart: unless-stopped
    ports:
      - "{{PORT}}:5244"
    environment:
      OPENLIST_ADMIN_PASSWORD: ${OPENLIST_ADMIN_PASSWORD}
      UMASK: "022"
    volumes:
      - openlist_data:/opt/openlist/data
volumes:
  openlist_data:
`,
	},
	{
		ID:          "cloudreve",
		Name:        "Cloudreve",
		Category:    "网盘/文件",
		Description: "自建文件存储、分享与离线下载服务，使用面板 PostgreSQL 和 Redis。首次注册用户为管理员。",
		Image:       "cloudreve/cloudreve:4.19.1",
		DefaultPort: 5212,
		Databases:   []string{"postgresql", "redis"},
		EnvFields: []AppEnvField{
			{Label: "BT 下载端口（TCP 和 UDP）", Key: "CLOUDREVE_BT_PORT", DefaultValue: "6888"},
		},
		ComposeTemplate: `services:
  cloudreve:
    image: cloudreve/cloudreve:4.19.1
    restart: unless-stopped
    ports:
      - "{{PORT}}:5212"
      - "${CLOUDREVE_BT_PORT}:6888/tcp"
      - "${CLOUDREVE_BT_PORT}:6888/udp"
    environment:
      CR_CONF_Database.Type: postgres
      CR_CONF_Database.Host: ${PG_HOST}
      CR_CONF_Database.Port: ${PG_PORT}
      CR_CONF_Database.Name: ${PG_DATABASE}
      CR_CONF_Database.User: ${PG_USER}
      CR_CONF_Database.Password: ${PG_PASSWORD}
      CR_CONF_Redis.Server: ${REDIS_HOST}:${REDIS_PORT}
      CR_CONF_Redis.Password: ${REDIS_PASSWORD}
      CR_CONF_Redis.DB: ${REDIS_DB}
    volumes:
      - cloudreve_data:/cloudreve/data
networks:
  default:
    external: true
    name: ezpanel-network
volumes:
  cloudreve_data:
`,
	},
	{
		ID:           "rustfs",
		Name:         "RustFS",
		Category:     "网盘/文件",
		Description:  "兼容 S3 的单节点对象存储。控制台和 S3 API 使用各自的访问端口。",
		Requirements: "单节点单磁盘没有冗余副本，适合测试和小规模使用。",
		Image:        "rustfs/rustfs:1.0.7",
		DefaultPort:  9001,
		EnvFields: []AppEnvField{
			{Label: "S3 API 端口", Key: "RUSTFS_API_PORT", DefaultValue: "9000"},
			{Label: "访问密钥 ID", Key: "RUSTFS_ACCESS_KEY", Required: true},
			{Label: "访问密钥", Key: "RUSTFS_SECRET_KEY", Secret: true, Required: true},
		},
		ComposeTemplate: `services:
  rustfs:
    image: rustfs/rustfs:1.0.7
    restart: unless-stopped
    ports:
      - "{{PORT}}:9001"
      - "${RUSTFS_API_PORT}:9000"
    environment:
      RUSTFS_ADDRESS: ":9000"
      RUSTFS_CONSOLE_ADDRESS: ":9001"
      RUSTFS_CONSOLE_ENABLE: "true"
      RUSTFS_ACCESS_KEY: ${RUSTFS_ACCESS_KEY}
      RUSTFS_SECRET_KEY: ${RUSTFS_SECRET_KEY}
      RUSTFS_OBS_LOG_DIRECTORY: /logs
    command: ["/data"]
    volumes:
      - rustfs_data:/data
      - rustfs_logs:/logs
volumes:
  rustfs_data:
  rustfs_logs:
`,
	},
	{
		ID:          "rabbitmq",
		Name:        "RabbitMQ",
		Category:    "中间件",
		Description: "AMQP 消息代理，附带管理控制台，支持队列、交换机和消息路由。",
		Image:       "rabbitmq:4.4.0-management",
		DefaultPort: 15672,
		EnvFields: []AppEnvField{
			{Label: "AMQP 端口", Key: "RABBITMQ_AMQP_PORT", DefaultValue: "5672"},
			{Label: "管理员账号", Key: "RABBITMQ_DEFAULT_USER", DefaultValue: "admin", Required: true},
			{Label: "管理员密码", Key: "RABBITMQ_DEFAULT_PASS", Secret: true, Required: true},
		},
		ComposeTemplate: `services:
  rabbitmq:
    image: rabbitmq:4.4.0-management
    restart: unless-stopped
    hostname: rabbitmq
    ports:
      - "{{PORT}}:15672"
      - "${RABBITMQ_AMQP_PORT}:5672"
    environment:
      RABBITMQ_DEFAULT_USER: ${RABBITMQ_DEFAULT_USER}
      RABBITMQ_DEFAULT_PASS: ${RABBITMQ_DEFAULT_PASS}
    volumes:
      - rabbitmq_data:/var/lib/rabbitmq
      - rabbitmq_config:/etc/rabbitmq
volumes:
  rabbitmq_data:
  rabbitmq_config:
`,
	},
	{
		ID:           "emqx",
		Name:         "EMQX",
		Category:     "中间件",
		Description:  "MQTT 消息代理，附带管理控制台，支持 MQTT TCP 和 WebSocket。",
		Requirements: "使用上游单节点许可。设备连接认证可在控制台设置。",
		Image:        "emqx/emqx:6.3.3",
		DefaultPort:  18083,
		EnvFields: []AppEnvField{
			{Label: "MQTT 端口", Key: "EMQX_MQTT_PORT", DefaultValue: "1883"},
			{Label: "MQTT WebSocket 端口", Key: "EMQX_WS_PORT", DefaultValue: "8083"},
			{Label: "控制台管理员账号", Key: "EMQX_ADMIN_USERNAME", DefaultValue: "admin", Required: true},
			{Label: "控制台管理员密码", Key: "EMQX_ADMIN_PASSWORD", Secret: true, Required: true},
		},
		ComposeTemplate: `services:
  emqx:
    image: emqx/emqx:6.3.3
    restart: unless-stopped
    hostname: emqx
    ports:
      - "{{PORT}}:18083"
      - "${EMQX_MQTT_PORT}:1883"
      - "${EMQX_WS_PORT}:8083"
    environment:
      EMQX_NODE__NAME: emqx@emqx
      EMQX_DASHBOARD__DEFAULT_USERNAME: ${EMQX_ADMIN_USERNAME}
      EMQX_DASHBOARD__DEFAULT_PASSWORD: ${EMQX_ADMIN_PASSWORD}
    volumes:
      - emqx_data:/opt/emqx/data
      - emqx_logs:/opt/emqx/log
volumes:
  emqx_data:
  emqx_logs:
`,
	},
	{
		ID:          "keydb",
		Name:        "KeyDB",
		Category:    "中间件",
		Description: "兼容 Redis 协议的多线程数据库，使用密码认证和 AOF 持久化。",
		Image:       "eqalpha/keydb:latest@sha256:6537505c42355ca1f571276bddf83f5b750f760f07b2a185a676481791e388ac",
		DefaultPort: 6380,
		EnvFields: []AppEnvField{
			{Label: "连接密码", Key: "KEYDB_PASSWORD", Secret: true, Required: true},
		},
		ComposeTemplate: `services:
  keydb:
    image: eqalpha/keydb:latest@sha256:6537505c42355ca1f571276bddf83f5b750f760f07b2a185a676481791e388ac
    restart: unless-stopped
    ports:
      - "{{PORT}}:6379"
    environment:
      KEYDB_PASSWORD: ${KEYDB_PASSWORD}
    command: ["keydb-server", "/etc/keydb/keydb.conf", "--dir", "/data", "--appendonly", "yes", "--requirepass", "${KEYDB_PASSWORD}"]
    volumes:
      - keydb_data:/data
volumes:
  keydb_data:
`,
	},
	{
		ID:           "kafka",
		Name:         "Kafka",
		Category:     "中间件",
		Description:  "事件流和消息队列服务，使用单节点 KRaft 模式。",
		Requirements: "填写客户端能解析的域名或 IPv4 地址。设置账号密码后，客户端使用 SASL_PLAINTEXT 和 PLAIN。连接仍为明文，仅用于受信网络。",
		Image:        "apache/kafka:4.3.0",
		DefaultPort:  9092,
		EnvFields: []AppEnvField{
			{Label: "客户端访问的域名或 IPv4 地址", Key: "KAFKA_ADVERTISED_HOST", Required: true},
			{Label: "客户端认证账号", Key: "KAFKA_CLIENT_USER"},
			{Label: "客户端认证密码", Key: "KAFKA_CLIENT_PASSWORD", Secret: true},
		},
		ComposeTemplate: `services:
  kafka:
    image: apache/kafka:4.3.0
    restart: unless-stopped
    ports:
      - "{{PORT}}:9092"
    environment:
      KAFKA_NODE_ID: "1"
      KAFKA_PROCESS_ROLES: broker,controller
      KAFKA_LISTENERS: CONTROLLER://:29093,INTERNAL://:19092,EXTERNAL://:9092
      KAFKA_ADVERTISED_LISTENERS: INTERNAL://kafka:19092,EXTERNAL://${KAFKA_ADVERTISED_HOST}:{{PORT}}
      KAFKA_LISTENER_SECURITY_PROTOCOL_MAP: CONTROLLER:PLAINTEXT,INTERNAL:PLAINTEXT,EXTERNAL:${KAFKA_CLIENT_PROTOCOL}
      KAFKA_SASL_ENABLED_MECHANISMS: PLAIN
      KAFKA_LISTENER_NAME_EXTERNAL_PLAIN_SASL_JAAS_CONFIG: ${KAFKA_CLIENT_JAAS}
      KAFKA_CONTROLLER_LISTENER_NAMES: CONTROLLER
      KAFKA_CONTROLLER_QUORUM_VOTERS: 1@kafka:29093
      KAFKA_INTER_BROKER_LISTENER_NAME: INTERNAL
      KAFKA_OFFSETS_TOPIC_REPLICATION_FACTOR: "1"
      KAFKA_TRANSACTION_STATE_LOG_REPLICATION_FACTOR: "1"
      KAFKA_TRANSACTION_STATE_LOG_MIN_ISR: "1"
      KAFKA_SHARE_COORDINATOR_STATE_TOPIC_REPLICATION_FACTOR: "1"
      KAFKA_SHARE_COORDINATOR_STATE_TOPIC_MIN_ISR: "1"
      KAFKA_LOG_DIRS: /var/lib/kafka/data
    volumes:
      - kafka_data:/var/lib/kafka/data
volumes:
  kafka_data:
`,
	},
	{
		ID:           "nacos",
		Name:         "Nacos",
		Category:     "中间件",
		Description:  "服务发现和配置管理平台。单机模式使用内置 Derby，首次打开控制台时初始化管理员。",
		Requirements: "用于受信网络。客户端 gRPC 映射端口必须比 HTTP 映射端口大 1000。令牌密钥应由至少 32 字节的随机内容进行 Base64 编码。",
		Image:        "nacos/nacos-server:v3.3.0",
		DefaultPort:  8849,
		EnvFields: []AppEnvField{
			{Label: "客户端 HTTP 端口", Key: "NACOS_HTTP_PORT", DefaultValue: "8848"},
			{Label: "客户端 gRPC 端口", Key: "NACOS_GRPC_PORT", DefaultValue: "9848"},
			{Label: "令牌签名密钥（Base64）", Key: "NACOS_AUTH_TOKEN", Secret: true, SecretFormat: "base64", Required: true},
			{Label: "服务身份键", Key: "NACOS_AUTH_IDENTITY_KEY", DefaultValue: "serverIdentity", Required: true},
			{Label: "服务身份值", Key: "NACOS_AUTH_IDENTITY_VALUE", Secret: true, Required: true},
		},
		ComposeTemplate: `services:
  nacos:
    image: nacos/nacos-server:v3.3.0
    restart: unless-stopped
    ports:
      - "{{PORT}}:8080"
      - "${NACOS_HTTP_PORT}:8848"
      - "${NACOS_GRPC_PORT}:9848"
    environment:
      MODE: standalone
      PREFER_HOST_MODE: hostname
      NACOS_AUTH_ENABLE: "true"
      NACOS_AUTH_TOKEN: ${NACOS_AUTH_TOKEN}
      NACOS_AUTH_IDENTITY_KEY: ${NACOS_AUTH_IDENTITY_KEY}
      NACOS_AUTH_IDENTITY_VALUE: ${NACOS_AUTH_IDENTITY_VALUE}
    volumes:
      - nacos_data:/home/nacos/data
      - nacos_logs:/home/nacos/logs
volumes:
  nacos_data:
  nacos_logs:
`,
	},
	{
		ID:          "consul",
		Name:        "Consul",
		Category:    "中间件",
		Description: "服务发现、健康检查和 KV 配置存储。启动单节点服务和启用 ACL 的管理界面。",
		Image:       "hashicorp/consul:2.1.1",
		DefaultPort: 8500,
		EnvFields: []AppEnvField{
			{Label: "DNS 端口（TCP 和 UDP）", Key: "CONSUL_DNS_PORT", DefaultValue: "8600"},
			{Label: "初始管理令牌（UUID）", Key: "CONSUL_MANAGEMENT_TOKEN", Secret: true, SecretFormat: "uuid", Required: true},
		},
		ComposeTemplate: `services:
  consul:
    image: hashicorp/consul:2.1.1
    restart: unless-stopped
    command: ["agent", "-server", "-bootstrap-expect=1", "-ui", "-client=0.0.0.0"]
    ports:
      - "{{PORT}}:8500"
      - "${CONSUL_DNS_PORT}:8600/tcp"
      - "${CONSUL_DNS_PORT}:8600/udp"
    environment:
      CONSUL_LOCAL_CONFIG: '{"acl":{"enabled":true,"default_policy":"deny","enable_token_persistence":true,"tokens":{"initial_management":"${CONSUL_MANAGEMENT_TOKEN}"}}}'
    volumes:
      - consul_data:/consul/data
      - consul_config:/consul/config
volumes:
  consul_data:
  consul_config:
`,
	},
	{
		ID:           "sentinel-dashboard",
		Name:         "Sentinel Dashboard",
		Category:     "中间件",
		Description:  "Sentinel 流量治理和熔断降级控制台，支持查看客户端指标和配置规则。",
		Requirements: "首次部署需要访问 github.com 下载经过校验的上游 JAR。默认规则存储在内存中，重启后请由应用重新加载规则。",
		Image:        "eclipse-temurin:17-jre-noble",
		RegistryURL:  "https://github.com/alibaba/Sentinel/blob/1.8/sentinel-dashboard/Dockerfile",
		DefaultPort:  8858,
		EnvFields: []AppEnvField{
			{Label: "控制台账号", Key: "SENTINEL_USERNAME", DefaultValue: "admin", Required: true},
			{Label: "控制台密码", Key: "SENTINEL_PASSWORD", Secret: true, Required: true},
		},
		ComposeTemplate: `services:
  sentinel:
    image: eclipse-temurin:17-jre-noble
    restart: unless-stopped
    ports:
      - "{{PORT}}:8080"
    environment:
      SENTINEL_USERNAME: ${SENTINEL_USERNAME}
      SENTINEL_PASSWORD: ${SENTINEL_PASSWORD}
    entrypoint: ["/bin/sh", "-ec"]
    command:
      - |
        cd /opt/sentinel
        if ! printf '%s  %s\n' 9e0d11bc30006c9f70cde982b456fc7bd03b94ec9ab5c45c034eb66b968ca19e dashboard.jar | sha256sum -c -s; then
          wget -q -O dashboard.jar.tmp https://github.com/alibaba/Sentinel/releases/download/1.8.10/sentinel-dashboard-1.8.10.jar
          printf '%s  %s\n' 9e0d11bc30006c9f70cde982b456fc7bd03b94ec9ab5c45c034eb66b968ca19e dashboard.jar.tmp | sha256sum -c -
          mv dashboard.jar.tmp dashboard.jar
        fi
        exec java -Dserver.port=8080 -Dcsp.sentinel.dashboard.server=localhost:8080 \
          -Dcsp.sentinel.log.dir=/opt/sentinel/logs \
          "-Dsentinel.dashboard.auth.username=$$SENTINEL_USERNAME" \
          "-Dsentinel.dashboard.auth.password=$$SENTINEL_PASSWORD" -jar dashboard.jar
    volumes:
      - sentinel_data:/opt/sentinel
volumes:
  sentinel_data:
`,
	},
	{
		ID:             "apollo",
		Name:           "Apollo",
		Category:       "中间件",
		Description:    "携程开源的配置中心，包含配置服务、管理服务和 Portal，预设 dev 环境。",
		Requirements:   "需要两个独立的 MySQL 8.0+ 数据库和账号。首次部署需要访问 raw.githubusercontent.com 下载校验后的初始化 SQL。新 Portal 数据库的管理员账号为 apollo。",
		Image:          "apolloconfig/apollo-portal:2.5.2",
		DefaultPort:    8070,
		StartupTimeout: 300,
		Databases:      []string{"mysql"},
		EnvFields: []AppEnvField{
			{Label: "Portal 初始管理员密码", Key: "APOLLO_ADMIN_PASSWORD", Secret: true, Required: true},
			{Label: "配置服务客户端域名或 IPv4 地址", Key: "APOLLO_CONFIG_HOST", Required: true},
			{Label: "配置服务客户端端口", Key: "APOLLO_CONFIG_PORT", DefaultValue: "8086"},
			{Label: "Portal MySQL 库名", Key: "MYSQL_PORTAL_DATABASE", DefaultValue: "apollo_portal", Required: true},
			{Label: "Portal MySQL 用户", Key: "MYSQL_PORTAL_USER", DefaultValue: "apollo_portal", Required: true},
			{Label: "Portal MySQL 密码", Key: "MYSQL_PORTAL_PASSWORD", Secret: true, Required: true},
		},
		ComposeTemplate: apolloStoreCompose,
	},
}

const maxKeyStoreCompose = `services:
  db-init:
    image: mysql:8.4.9
    entrypoint: ["/bin/sh", "-ec"]
    environment:
      MYSQL_HOSTNAME: ${MYSQL_HOSTNAME}
      MYSQL_PORT: ${MYSQL_PORT}
      MYSQL_DATABASE: ${MYSQL_DATABASE}
      MYSQL_USER: ${MYSQL_USER}
      MYSQL_PWD: ${MYSQL_PASSWORD}
      MAXKEY_PUBLIC_URL: ${MAXKEY_PUBLIC_URL}
      MAXKEY_ADMIN_PASSWORD_HEX: ${MAXKEY_ADMIN_PASSWORD_HEX}
    command:
      - |
        sql() {
          mysql --get-server-public-key -h "$$MYSQL_HOSTNAME" -P "$$MYSQL_PORT" -u "$$MYSQL_USER" -D "$$MYSQL_DATABASE" --binary-mode --batch --skip-column-names "$$@"
        }
        tables=$$(sql -e 'SHOW TABLES')
        if [ -z "$$tables" ]; then
          curl -fsSL --retry 3 --max-time 60 -o /tmp/maxkey.sql https://raw.githubusercontent.com/dromara/MaxKey/4.2.0/deployment/docker/docker-mysql/docker-entrypoint-initdb.d/latest/maxkey.sql
          printf '%s  %s\n' a19b7af226e8f3b08704a31acee364bc4042446a88d96eaef922014c466b9dd3 /tmp/maxkey.sql | sha256sum -c -
          {
            cat /tmp/maxkey.sql
            printf "\nUPDATE mxk_userinfo SET PASSWORD=UNHEX('%s') WHERE ID='1' AND USERNAME='admin';\n" "$$MAXKEY_ADMIN_PASSWORD_HEX"
          } | sql
        fi
        sql -e 'SELECT id FROM mxk_userinfo LIMIT 0' >/dev/null
        # 只替换上游初始管理应用的演示地址，保留用户后续修改。
        origin_hex=$$(printf '%s' "$$MAXKEY_PUBLIC_URL" | od -An -v -tx1 | tr -d ' \n')
        sql <<SQL
        UPDATE mxk_apps
        SET LOGINURL=CONCAT(UNHEX('$$origin_hex'), '/maxkey-mgt')
        WHERE ID='622076759805923328' AND LOGINURL='http://mgt.maxkey.top/maxkey-mgt';
        UPDATE mxk_apps_cas_details
        SET SERVICE=CONCAT(UNHEX('$$origin_hex'), '/maxkey-mgt/passport/trust/auth'),
            CALLBACKURL=CONCAT(UNHEX('$$origin_hex'), '/maxkey-mgt/passport/trust/auth')
        WHERE ID='622076759805923328' AND SERVICE='http://mgt.maxkey.top/maxkey-mgt/passport/trust/auth'
          AND CALLBACKURL='http://mgt.maxkey.top/maxkey-mgt/passport/trust/auth';
        SQL
    networks: [database]
  maxkey:
    image: maxkeytop/maxkey:4.2.0
    restart: unless-stopped
    command: ["java", "-jar", "maxkey-boot.jar"]
    depends_on:
      db-init:
        condition: service_completed_successfully
    environment:
      DATABASE_HOST: ${MYSQL_HOSTNAME}
      DATABASE_PORT: ${MYSQL_PORT}
      DATABASE_NAME: ${MYSQL_DATABASE}
      DATABASE_USER: ${MYSQL_USER}
      DATABASE_PWD: ${MYSQL_PASSWORD}
      MAXKEY_SERVER_SCHEME: ${MAXKEY_PUBLIC_SCHEME}
      MAXKEY_SERVER_BASEDOMAIN: ${MAXKEY_PUBLIC_HOSTNAME}
      MAXKEY_SERVER_DOMAIN: ${MAXKEY_PUBLIC_HOSTNAME}
      MAXKEY_SERVER_NAME: ${MAXKEY_PUBLIC_URL}
      MAXKEY_SERVER_URI: ${MAXKEY_PUBLIC_URL}/sign
      MAXKEY_SERVER_AUTHZ_URI: ${MAXKEY_PUBLIC_URL}/sign
      MAXKEY_SERVER_MGT_URI: ${MAXKEY_PUBLIC_URL}/maxkey-mgt/login
      MAXKEY_AUTH_JWT_SECRET: ${MAXKEY_JWT_SECRET}
      MAXKEY_AUTH_JWT_REFRESH_SECRET: ${MAXKEY_REFRESH_SECRET}
      SERVER_FORWARD_HEADERS_STRATEGY: framework
      LOGGING_FILE_NAME: /logs/maxkey.log
    volumes:
      - maxkey_logs:/logs
    networks: [default, database]
  maxkey-mgt:
    image: maxkeytop/maxkey-mgt:4.2.0
    restart: unless-stopped
    command: ["java", "-jar", "maxkey-mgt-boot.jar"]
    depends_on:
      db-init:
        condition: service_completed_successfully
    environment:
      DATABASE_HOST: ${MYSQL_HOSTNAME}
      DATABASE_PORT: ${MYSQL_PORT}
      DATABASE_NAME: ${MYSQL_DATABASE}
      DATABASE_USER: ${MYSQL_USER}
      DATABASE_PWD: ${MYSQL_PASSWORD}
      MAXKEY_SERVER_SCHEME: ${MAXKEY_PUBLIC_SCHEME}
      MAXKEY_SERVER_BASEDOMAIN: ${MAXKEY_PUBLIC_HOSTNAME}
      MAXKEY_SERVER_DOMAIN: ${MAXKEY_PUBLIC_HOSTNAME}
      MAXKEY_SERVER_NAME: ${MAXKEY_PUBLIC_URL}
      MAXKEY_SERVER_URI: ${MAXKEY_PUBLIC_URL}/maxkey-mgt-api
      MAXKEY_SERVER_AUTHZ_URI: ${MAXKEY_PUBLIC_URL}/maxkey
      LOGIN_CAS_SERVER: http://maxkey:9527/sign/authz/cas
      LOGIN_CAS_SERVICE: ${MAXKEY_PUBLIC_URL}/maxkey-mgt/passport/trust/auth
      MAXKEY_AUTH_JWT_SECRET: ${MAXKEY_JWT_SECRET}
      MAXKEY_AUTH_JWT_REFRESH_SECRET: ${MAXKEY_REFRESH_SECRET}
      SERVER_FORWARD_HEADERS_STRATEGY: framework
      LOGGING_FILE_NAME: /logs/maxkey-mgt.log
    volumes:
      - maxkey_mgt_logs:/logs
    networks: [default, database]
  maxkey-frontend:
    image: maxkeytop/maxkey-frontend:4.2.0
    restart: unless-stopped
  maxkey-mgt-frontend:
    image: maxkeytop/maxkey-mgt-frontend:4.2.0
    restart: unless-stopped
  maxkey-nginx:
    image: nginx:1.30.0-alpine
    restart: unless-stopped
    depends_on: [maxkey, maxkey-mgt, maxkey-frontend, maxkey-mgt-frontend]
    ports:
      - "{{PORT}}:80"
    entrypoint: ["/bin/sh", "-ec"]
    command:
      - |
        cat > /etc/nginx/conf.d/default.conf <<'CONF'
        map $$http_x_forwarded_proto $$maxkey_proto {
          default $$scheme;
          https https;
        }
        server {
          listen 80;
          absolute_redirect off;
          proxy_set_header Host $$http_host;
          proxy_set_header X-Forwarded-Proto $$maxkey_proto;
          proxy_set_header X-Forwarded-For $$proxy_add_x_forwarded_for;
          location = / { return 302 /maxkey/; }
          location /sign/ { proxy_pass http://maxkey:9527; }
          location /maxkey/ { proxy_pass http://maxkey-frontend:8527; }
          location /maxkey-mgt-api/ { proxy_pass http://maxkey-mgt:9526; }
          location /maxkey-mgt/ { proxy_pass http://maxkey-mgt-frontend:8526; }
        }
        CONF
        exec nginx -g 'daemon off;'
networks:
  database:
    external: true
    name: ezpanel-network
volumes:
  maxkey_logs:
  maxkey_mgt_logs:
`

const apolloStoreCompose = `services:
  db-init:
    image: mysql:8.4.9
    entrypoint: ["/bin/sh", "-ec"]
    environment:
      MYSQL_HOSTNAME: ${MYSQL_HOSTNAME}
      MYSQL_PORT: ${MYSQL_PORT}
      MYSQL_DATABASE: ${MYSQL_DATABASE}
      MYSQL_USER: ${MYSQL_USER}
      MYSQL_PASSWORD: ${MYSQL_PASSWORD}
      MYSQL_PORTAL_DATABASE: ${MYSQL_PORTAL_DATABASE}
      MYSQL_PORTAL_USER: ${MYSQL_PORTAL_USER}
      MYSQL_PORTAL_PASSWORD: ${MYSQL_PORTAL_PASSWORD}
      APOLLO_ADMIN_PASSWORD_HEX: ${APOLLO_ADMIN_PASSWORD_HEX}
    command:
      - |
        sql() {
          MYSQL_PWD="$$db_password" mysql --get-server-public-key -h "$$MYSQL_HOSTNAME" -P "$$MYSQL_PORT" -u "$$db_user" -D "$$db_name" --batch --skip-column-names "$$@"
        }
        initialize() {
          db_name=$$1 db_user=$$2 db_password=$$3
          tables=$$(sql -e 'SHOW TABLES')
          if [ -n "$$tables" ]; then
            sql -e 'SELECT Id FROM AuditLogDataInfluence LIMIT 0' >/dev/null
            return
          fi
          curl -fsSL --retry 3 --max-time 60 -o /tmp/apollo.sql "https://raw.githubusercontent.com/apolloconfig/apollo/v2.5.2/scripts/sql/profiles/mysql-database-not-specified/$$4"
          printf '%s  %s\n' "$$5" /tmp/apollo.sql | sha256sum -c -
          {
            cat /tmp/apollo.sql
            if [ "$$4" = apolloportaldb.sql ]; then
              printf "\nUPDATE Users SET Password=UNHEX('%s') WHERE Username='apollo';\n" "$$APOLLO_ADMIN_PASSWORD_HEX"
            fi
          } | sql
        }
        initialize "$$MYSQL_DATABASE" "$$MYSQL_USER" "$$MYSQL_PASSWORD" apolloconfigdb.sql 8fbef6b70de18d992c97adeef48689e72bcc8e8b857ec7d36ba2bf552d0973a5
        initialize "$$MYSQL_PORTAL_DATABASE" "$$MYSQL_PORTAL_USER" "$$MYSQL_PORTAL_PASSWORD" apolloportaldb.sql 781ca78eea818ee35605bfcfc16e4cb80a049ebe9d435d26713fc095d7481fe4
    networks: [database]
  apollo-configservice:
    image: apolloconfig/apollo-configservice:2.5.2
    restart: unless-stopped
    depends_on:
      db-init:
        condition: service_completed_successfully
    ports:
      - "${APOLLO_CONFIG_PORT}:8080"
    environment:
      SPRING_PROFILES_ACTIVE: github,database-discovery
      SPRING_DATASOURCE_URL: jdbc:mysql://${MYSQL_HOSTNAME}:${MYSQL_PORT}/${MYSQL_DATABASE}?characterEncoding=UTF-8&allowPublicKeyRetrieval=true
      SPRING_DATASOURCE_USERNAME: ${MYSQL_USER}
      SPRING_DATASOURCE_PASSWORD: ${MYSQL_PASSWORD}
      APOLLO_SERVICE_REGISTRY_URI: http://${APOLLO_CONFIG_HOST}:${APOLLO_CONFIG_PORT}/
    healthcheck:
      test: ["CMD", "curl", "--fail", "--silent", "http://127.0.0.1:8080/health"]
      interval: 5s
      timeout: 3s
      retries: 45
    volumes:
      - apollo_config_logs:/opt/logs
    networks: [default, database]
  apollo-adminservice:
    image: apolloconfig/apollo-adminservice:2.5.2
    restart: unless-stopped
    depends_on:
      db-init:
        condition: service_completed_successfully
    environment:
      SPRING_PROFILES_ACTIVE: github,database-discovery
      SPRING_DATASOURCE_URL: jdbc:mysql://${MYSQL_HOSTNAME}:${MYSQL_PORT}/${MYSQL_DATABASE}?characterEncoding=UTF-8&allowPublicKeyRetrieval=true
      SPRING_DATASOURCE_USERNAME: ${MYSQL_USER}
      SPRING_DATASOURCE_PASSWORD: ${MYSQL_PASSWORD}
      APOLLO_SERVICE_REGISTRY_URI: http://apollo-adminservice:8090/
    healthcheck:
      test: ["CMD", "curl", "--fail", "--silent", "http://127.0.0.1:8090/health"]
      interval: 5s
      timeout: 3s
      retries: 45
    volumes:
      - apollo_admin_logs:/opt/logs
    networks: [default, database]
  apollo-portal:
    image: apolloconfig/apollo-portal:2.5.2
    restart: unless-stopped
    depends_on:
      apollo-configservice:
        condition: service_healthy
      apollo-adminservice:
        condition: service_healthy
    ports:
      - "{{PORT}}:8070"
    environment:
      SPRING_PROFILES_ACTIVE: github,auth
      SPRING_DATASOURCE_URL: jdbc:mysql://${MYSQL_HOSTNAME}:${MYSQL_PORT}/${MYSQL_PORTAL_DATABASE}?characterEncoding=UTF-8&allowPublicKeyRetrieval=true
      SPRING_DATASOURCE_USERNAME: ${MYSQL_PORTAL_USER}
      SPRING_DATASOURCE_PASSWORD: ${MYSQL_PORTAL_PASSWORD}
      APOLLO_PORTAL_ENVS: dev
      DEV_META: http://apollo-configservice:8080
    healthcheck:
      test: ["CMD", "curl", "--fail", "--silent", "http://127.0.0.1:8070/health"]
      interval: 5s
      timeout: 3s
      retries: 45
    volumes:
      - apollo_portal_logs:/opt/logs
    networks: [default, database]
networks:
  database:
    external: true
    name: ezpanel-network
volumes:
  apollo_config_logs:
  apollo_admin_logs:
  apollo_portal_logs:
`
