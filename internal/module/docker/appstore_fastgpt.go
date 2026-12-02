package docker

var fastGPTStoreApp = DockerAppSpec{
	ID:             "fastgpt",
	Name:           "FastGPT",
	Category:       "AI/大模型",
	Description:    "开源知识库与可视化工作流平台，使用独立的 MongoDB 副本集、pgvector、Redis 和 RustFS。",
	Image:          "ghcr.io/labring/fastgpt:v4.17.6",
	DefaultPort:    3005,
	Architectures:  []string{"amd64", "arm64"},
	StartupTimeout: 300,
	PublicURLKey:   "FASTGPT_PUBLIC_URL",
	Requirements:   "建议至少 8 GB 内存，CPU 需支持 MongoDB 8.x。首次以 root 和部署时设置的密码登录，按界面提示激活。包含代码沙盒，Agent 沙盒需单独配置。",
	EnvFields: []AppEnvField{
		{Label: "首次登录密码", Key: "FASTGPT_INITIAL_PASSWORD", Secret: true, Required: true},
		{Label: "MongoDB 密码", Key: "FASTGPT_MONGO_PASSWORD", Secret: true, SecretFormat: "base64url", Required: true},
		{Label: "向量库密码", Key: "FASTGPT_VECTOR_PASSWORD", Secret: true, SecretFormat: "base64url", Required: true},
		{Label: "Redis 密码", Key: "FASTGPT_REDIS_PASSWORD", Secret: true, SecretFormat: "base64url", Required: true},
		{Label: "RustFS 访问密钥", Key: "FASTGPT_STORAGE_SECRET", Secret: true, Required: true},
		{Label: "AI Proxy 数据库密码", Key: "FASTGPT_PROXY_DB_PASSWORD", Secret: true, SecretFormat: "base64url", Required: true},
		{Label: "AI Proxy 令牌", Key: "FASTGPT_PROXY_TOKEN", Secret: true, Required: true},
		{Label: "插件服务令牌", Key: "FASTGPT_PLUGIN_TOKEN", Secret: true, Required: true},
		{Label: "代码沙盒令牌", Key: "FASTGPT_CODE_TOKEN", Secret: true, Required: true},
		{Label: "系统 API 密钥", Key: "FASTGPT_ROOT_KEY", Secret: true, Required: true},
		{Label: "应用加密密钥", Key: "FASTGPT_AES_KEY", Secret: true, Required: true},
		{Label: "文件访问密钥", Key: "FASTGPT_FILE_TOKEN_KEY", Secret: true, Required: true},
		{Label: "调用签名密钥", Key: "FASTGPT_INVOKE_TOKEN", Secret: true, SecretFormat: "base64url", Required: true},
	},
	ComposeTemplate: fastGPTStoreCompose,
}

// 基于上游 pgvector 部署模板；Agent 沙盒可独立扩展，常规部署无需 Docker 套接字。
const fastGPTStoreCompose = `x-app-image: &app-image ghcr.io/labring/fastgpt:v4.17.6
x-mongo-uri: &mongo-uri "mongodb://fastgpt:${FASTGPT_MONGO_PASSWORD}@fastgpt-mongo:27017/fastgpt?authSource=admin&replicaSet=rs0"
x-shared-env: &shared-env
  REDIS_URL: redis://default:${FASTGPT_REDIS_PASSWORD}@fastgpt-redis:6379
  STORAGE_VENDOR: minio
  STORAGE_REGION: us-east-1
  STORAGE_ACCESS_KEY_ID: fastgpt
  STORAGE_SECRET_ACCESS_KEY: ${FASTGPT_STORAGE_SECRET}
  STORAGE_PUBLIC_BUCKET: fastgpt-public
  STORAGE_PRIVATE_BUCKET: fastgpt-private
  STORAGE_DOWNLOAD_URL_MODE: short-proxy
  STORAGE_S3_ENDPOINT: http://fastgpt-storage:9000
  STORAGE_S3_FORCE_PATH_STYLE: "true"
services:
  fastgpt-mongo:
    image: mongo:8.3.17
    restart: unless-stopped
    environment:
      MONGO_INITDB_ROOT_USERNAME: fastgpt
      MONGO_INITDB_ROOT_PASSWORD: ${FASTGPT_MONGO_PASSWORD}
    entrypoint:
      - bash
      - -ec
      - |
        key=/data/db/.replica-key
        if [ ! -s "$$key" ]; then
          (umask 077; openssl rand -base64 128 > "$$key")
        fi
        chown mongodb:mongodb "$$key"
        exec docker-entrypoint.sh mongod --keyFile "$$key" --replSet rs0
    volumes:
      - fastgpt_mongo:/data/db
    healthcheck:
      test:
        - CMD-SHELL
        - >-
          mongosh --quiet --username fastgpt --password="$$MONGO_INITDB_ROOT_PASSWORD" --authenticationDatabase admin --eval '
          try { rs.status(); } catch (error) {
            if (error.code !== 94) throw error;
            rs.initiate({_id:"rs0",members:[{_id:0,host:"fastgpt-mongo:27017"}]});
          }
          quit(db.hello().isWritablePrimary && db.hello().setName === "rs0" ? 0 : 1);'
      interval: 10s
      timeout: 8s
      retries: 8
      start_period: 30s
  fastgpt-vector:
    image: pgvector/pgvector:0.8.7-pg18
    restart: unless-stopped
    environment:
      POSTGRES_USER: fastgpt
      POSTGRES_DB: fastgpt
      POSTGRES_PASSWORD: ${FASTGPT_VECTOR_PASSWORD}
    volumes:
      - fastgpt_vector:/var/lib/postgresql
    healthcheck:
      test: ["CMD", "pg_isready", "-h", "127.0.0.1", "-U", "fastgpt", "-d", "fastgpt"]
      interval: 5s
      timeout: 5s
      retries: 12
  fastgpt-redis:
    image: redis:7.2-alpine
    restart: unless-stopped
    environment:
      REDISCLI_AUTH: ${FASTGPT_REDIS_PASSWORD}
    command: ["redis-server", "--requirepass", "${FASTGPT_REDIS_PASSWORD}", "--appendonly", "yes", "--maxmemory-policy", "noeviction"]
    volumes:
      - fastgpt_redis:/data
    healthcheck:
      test: ["CMD", "redis-cli", "ping"]
      interval: 5s
      timeout: 3s
      retries: 10
  fastgpt-storage:
    image: rustfs/rustfs:1.0.4
    restart: unless-stopped
    security_opt: [no-new-privileges:true]
    environment:
      RUSTFS_ACCESS_KEY: fastgpt
      RUSTFS_SECRET_KEY: ${FASTGPT_STORAGE_SECRET}
      RUSTFS_VOLUMES: /data
      RUSTFS_ADDRESS: ":9000"
      RUSTFS_CONSOLE_ENABLE: "false"
    volumes:
      - fastgpt_storage:/data
      - fastgpt_storage_logs:/logs
    healthcheck:
      test: ["CMD", "curl", "-fsS", "http://127.0.0.1:9000/health"]
      interval: 10s
      timeout: 5s
      retries: 10
      start_period: 30s
  fastgpt-aiproxy-db:
    image: postgres:18.7
    restart: unless-stopped
    networks: [proxy]
    environment:
      POSTGRES_USER: aiproxy
      POSTGRES_DB: aiproxy
      POSTGRES_PASSWORD: ${FASTGPT_PROXY_DB_PASSWORD}
    volumes:
      - fastgpt_proxy_db:/var/lib/postgresql
    healthcheck:
      test: ["CMD", "pg_isready", "-h", "127.0.0.1", "-U", "aiproxy", "-d", "aiproxy"]
      interval: 5s
      timeout: 5s
      retries: 12
  fastgpt-aiproxy:
    image: ghcr.io/labring/aiproxy:v0.7.7
    restart: unless-stopped
    networks: [proxy]
    depends_on:
      fastgpt-aiproxy-db: {condition: service_healthy}
    environment:
      ADMIN_KEY: ${FASTGPT_PROXY_TOKEN}
      SQL_DSN: postgres://aiproxy:${FASTGPT_PROXY_DB_PASSWORD}@fastgpt-aiproxy-db:5432/aiproxy
      BILLING_ENABLED: "false"
      DISABLE_MODEL_CONFIG: "true"
      LOG_DETAIL_STORAGE_HOURS: "1"
    healthcheck:
      test: ["CMD", "curl", "-fsS", "http://127.0.0.1:3000/api/status"]
      interval: 5s
      timeout: 5s
      retries: 10
  fastgpt-code:
    image: ghcr.io/labring/fastgpt-code-sandbox:v5.0.0
    restart: unless-stopped
    networks: [code]
    security_opt: [no-new-privileges:true]
    environment:
      SANDBOX_TOKEN: ${FASTGPT_CODE_TOKEN}
      CHECK_INTERNAL_IP: "true"
    healthcheck:
      test: ["CMD", "node", "-e", "fetch('http://127.0.0.1:3000/health').then(res=>process.exit(res.ok?0:1))"]
      interval: 10s
      timeout: 10s
      retries: 8
  fastgpt-plugin:
    image: ghcr.io/labring/fastgpt-plugin:v1.2.0
    restart: unless-stopped
    depends_on:
      fastgpt-mongo: {condition: service_healthy}
      fastgpt-storage: {condition: service_healthy}
      fastgpt-redis: {condition: service_healthy}
    environment:
      <<: *shared-env
      MONGODB_URI: "mongodb://fastgpt:${FASTGPT_MONGO_PASSWORD}@fastgpt-mongo:27017/fastgpt_plugin?authSource=admin&replicaSet=rs0"
      AUTH_TOKEN: ${FASTGPT_PLUGIN_TOKEN}
      FASTGPT_BASE_URL: http://fastgpt-app:3000
    healthcheck:
      test: ["CMD", "curl", "-fsS", "http://127.0.0.1:3000/health"]
      interval: 10s
      timeout: 10s
      retries: 8
  fastgpt-app:
    image: *app-image
    restart: unless-stopped
    stop_grace_period: 30s
    networks: [default, public, proxy, code]
    depends_on:
      fastgpt-mongo: {condition: service_healthy}
      fastgpt-storage: {condition: service_healthy}
      fastgpt-vector: {condition: service_healthy}
      fastgpt-redis: {condition: service_healthy}
      fastgpt-aiproxy: {condition: service_healthy}
      fastgpt-code: {condition: service_healthy}
      fastgpt-plugin: {condition: service_healthy}
    environment:
      <<: *shared-env
      HOSTNAME: 0.0.0.0
      FE_DOMAIN: ${FASTGPT_PUBLIC_URL}
      MONGODB_URI: *mongo-uri
      PG_URL: postgresql://fastgpt:${FASTGPT_VECTOR_PASSWORD}@fastgpt-vector:5432/fastgpt
      AIPROXY_API_ENDPOINT: http://fastgpt-aiproxy:3000
      AIPROXY_API_TOKEN: ${FASTGPT_PROXY_TOKEN}
      PLUGIN_BASE_URL: http://fastgpt-plugin:3000
      PLUGIN_TOKEN: ${FASTGPT_PLUGIN_TOKEN}
      CODE_SANDBOX_URL: http://fastgpt-code:3000
      CODE_SANDBOX_TOKEN: ${FASTGPT_CODE_TOKEN}
      ROOT_KEY: ${FASTGPT_ROOT_KEY}
      AES256_SECRET_KEY: ${FASTGPT_AES_KEY}
      FILE_TOKEN_KEY: ${FASTGPT_FILE_TOKEN_KEY}
      INVOKE_TOKEN_SECRET: ${FASTGPT_INVOKE_TOKEN}
    healthcheck:
      test: ["CMD", "curl", "-fsS", "http://127.0.0.1:3000/"]
      interval: 10s
      timeout: 8s
      retries: 12
      start_period: 20s
  fastgpt-root-init:
    image: *app-image
    user: "0:0"
    depends_on:
      fastgpt-app: {condition: service_healthy}
    environment:
      MONGODB_URI: *mongo-uri
      FASTGPT_INITIAL_PASSWORD: ${FASTGPT_INITIAL_PASSWORD}
    volumes:
      - fastgpt_setup:/setup
    entrypoint:
      - /bin/sh
      - -ec
      - |
        if [ ! -f /setup/root-initialized ]; then
          node /app/scripts/reset-root-password.cjs "$$FASTGPT_INITIAL_PASSWORD"
          touch /setup/root-initialized
        fi
  fastgpt-web:
    image: nginx:1.30.0-alpine
    restart: unless-stopped
    depends_on:
      fastgpt-root-init: {condition: service_completed_successfully}
    networks: [public]
    ports:
      - "{{PORT}}:80"
    configs:
      - source: fastgpt-nginx
        target: /etc/nginx/conf.d/default.conf
networks:
  public:
  proxy:
  code:
volumes:
  fastgpt_mongo:
  fastgpt_vector:
  fastgpt_redis:
  fastgpt_storage:
  fastgpt_storage_logs:
  fastgpt_proxy_db:
  fastgpt_setup:
configs:
  fastgpt-nginx:
    content: |
      server {
          listen 80;
          client_max_body_size 500m;
          location / {
              resolver 127.0.0.11 valid=10s;
              set $$fastgpt_upstream fastgpt-app:3000;
              proxy_pass http://$$fastgpt_upstream;
              proxy_http_version 1.1;
              proxy_set_header Host $$http_host;
              proxy_set_header X-Forwarded-For $$proxy_add_x_forwarded_for;
              proxy_set_header X-Forwarded-Proto $$scheme;
              proxy_buffering off;
              proxy_read_timeout 600s;
          }
      }
`
