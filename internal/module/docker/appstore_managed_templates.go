package docker

const immichStoreCompose = `services:
  immich:
    image: ghcr.io/immich-app/immich-server:v3.4.2
    restart: unless-stopped
    ports:
      - "{{PORT}}:2283"
    environment:
      DB_HOSTNAME: ${PG_HOST}
      DB_PORT: ${PG_PORT}
      DB_USERNAME: ${PG_USER}
      DB_PASSWORD: ${PG_PASSWORD}
      DB_DATABASE_NAME: ${PG_DATABASE}
      REDIS_HOSTNAME: ${REDIS_HOST}
      REDIS_PORT: ${REDIS_PORT}
      REDIS_PASSWORD: ${REDIS_PASSWORD}
      REDIS_DBINDEX: ${REDIS_DB}
    volumes:
      - immich_upload:/data
  immich-machine-learning:
    image: ghcr.io/immich-app/immich-machine-learning:v3.4.2
    restart: unless-stopped
    volumes:
      - immich_model_cache:/cache
networks:
  default:
    external: true
    name: ezpanel-network
volumes:
  immich_upload:
  immich_model_cache:
`

const crossDeskStoreCompose = `services:
  crossdesk-server:
    image: crossdesk/crossdesk-server:v1.1.42
    restart: unless-stopped
    network_mode: host
    environment:
      EXTERNAL_IP: ${EXTERNAL_IP}
      CROSSDESK_SERVER_PORT: "{{PORT}}"
      COTURN_PORT: ${COTURN_PORT}
      COTURN_AUTH_SECRET: ${COTURN_AUTH_SECRET}
      ADMIN_USERNAME: ${ADMIN_USERNAME}
      ADMIN_PASSWORD: ${ADMIN_PASSWORD}
    volumes:
      - ./data:/var/lib/crossdesk
      - ./logs:/var/log/crossdesk
    healthcheck:
      test: ["CMD-SHELL", "test -s /var/lib/crossdesk/certs/api.crossdesk.cn.key && test -s /var/lib/crossdesk/certs/api.crossdesk.cn_bundle.crt"]
      interval: 5s
      timeout: 3s
      retries: 12
      start_period: 10s
  coturn:
    image: coturn/coturn:4.17.2-r0-debian
    restart: unless-stopped
    user: "0:0"
    network_mode: host
    entrypoint: ["turnserver"]
    depends_on:
      crossdesk-server:
        condition: service_healthy
    volumes:
      - ./data/certs:/certs:ro
    command:
      - -n
      - --listening-port=${COTURN_PORT}
      - --listening-ip=${INTERNAL_IP}
      - --relay-ip=${INTERNAL_IP}
      - --external-ip=${EXTERNAL_IP}/${INTERNAL_IP}
      - --min-port=${MIN_PORT}
      - --max-port=${MAX_PORT}
      - --use-auth-secret
      - --static-auth-secret=${COTURN_AUTH_SECRET}
      - --stateless-nonce-secret=${COTURN_STATELESS_NONCE_SECRET}
      - --realm=crossdesk
      - --fingerprint
      - --dtls
      - --cert=/certs/api.crossdesk.cn_bundle.crt
      - --pkey=/certs/api.crossdesk.cn.key
      - --cli=false
      - --no-multicast-peers
`

const difyStoreCompose = `x-dify: &api
  image: langgenius/dify-api:1.20.0
  restart: unless-stopped
  volumes:
    - dify_storage:/app/api/storage
  networks: [application, panel]
x-dify-env: &api-env
  SECRET_KEY: ${SECRET_KEY}
  DB_HOST: ${PG_HOST}
  DB_PORT: ${PG_PORT}
  DB_USERNAME: ${PG_USER}
  DB_PASSWORD: ${PG_PASSWORD}
  DB_DATABASE: ${PG_DATABASE}
  REDIS_HOST: ${REDIS_HOST}
  REDIS_PORT: ${REDIS_PORT}
  REDIS_PASSWORD: ${REDIS_PASSWORD}
  REDIS_DB: ${REDIS_DB}
  CELERY_BROKER_URL: ${CELERY_BROKER_URL}
  VECTOR_STORE: pgvector
  PGVECTOR_HOST: ${PG_HOST}
  PGVECTOR_PORT: ${PG_PORT}
  PGVECTOR_USER: ${PG_USER}
  PGVECTOR_PASSWORD: ${PG_PASSWORD}
  PGVECTOR_DATABASE: ${PG_DATABASE}
  STORAGE_TYPE: opendal
  OPENDAL_SCHEME: fs
  OPENDAL_FS_ROOT: storage
  PLUGIN_DAEMON_URL: http://plugin-daemon:5002
  PLUGIN_DAEMON_KEY: ${PLUGIN_DAEMON_KEY}
  INNER_API_KEY_FOR_PLUGIN: ${DIFY_INNER_API_KEY}
  CODE_EXECUTION_ENDPOINT: http://sandbox:8194
  CODE_EXECUTION_API_KEY: ${SANDBOX_API_KEY}
  SSRF_PROXY_HTTP_URL: http://egress-proxy:3128
  SSRF_PROXY_HTTPS_URL: http://egress-proxy:3128
  FILES_URL: ${DIFY_PUBLIC_URL}
  INTERNAL_FILES_URL: http://api:5001
  CONSOLE_API_URL: ""
  CONSOLE_WEB_URL: ${DIFY_PUBLIC_URL}
  APP_API_URL: ""
  APP_WEB_URL: ${DIFY_PUBLIC_URL}
  SERVICE_API_URL: ${DIFY_PUBLIC_URL}
  MIGRATION_ENABLED: "true"
services:
  api:
    <<: *api
    environment:
      <<: *api-env
      MODE: api
      INIT_PASSWORD: ${INIT_PASSWORD}
    networks: [application, panel, sandbox]
    healthcheck:
      test: ["CMD", "curl", "-f", "http://localhost:5001/health"]
      interval: 10s
      timeout: 5s
      start_period: 30s
      retries: 8
  worker:
    <<: *api
    environment:
      <<: *api-env
      MODE: worker
      MIGRATION_ENABLED: "false"
    networks: [application, panel, sandbox]
  worker-beat:
    <<: *api
    environment:
      <<: *api-env
      MODE: beat
      MIGRATION_ENABLED: "false"
  web:
    image: langgenius/dify-web:1.20.0
    restart: unless-stopped
    networks: [application]
    environment:
      NEXT_PUBLIC_ENABLE_AGENT_V2: "false"
      CONSOLE_API_URL: ""
      APP_API_URL: ""
  plugin-daemon:
    image: langgenius/dify-plugin-daemon:0.6.15-local
    restart: unless-stopped
    networks: [application, panel]
    environment:
      SERVER_PORT: "5002"
      SERVER_KEY: ${PLUGIN_DAEMON_KEY}
      DIFY_INNER_API_URL: http://api:5001
      DIFY_INNER_API_KEY: ${DIFY_INNER_API_KEY}
      DB_HOST: ${PG_HOST}
      DB_PORT: ${PG_PORT}
      DB_USERNAME: ${PG_USER}
      DB_PASSWORD: ${PG_PASSWORD}
      DB_DATABASE: ${DB_PLUGIN_DATABASE}
      DB_SSL_MODE: disable
      REDIS_HOST: ${REDIS_HOST}
      REDIS_PORT: ${REDIS_PORT}
      REDIS_PASSWORD: ${REDIS_PASSWORD}
      REDIS_DB: ${REDIS_DB}
      FORCE_VERIFYING_SIGNATURE: "true"
      PLUGIN_STORAGE_TYPE: local
      PLUGIN_STORAGE_LOCAL_ROOT: /app/storage
      PLUGIN_WORKING_PATH: /app/storage/cwd
    volumes:
      - dify_plugins:/app/storage
  sandbox:
    image: langgenius/dify-sandbox:0.2.15
    restart: unless-stopped
    networks: [sandbox]
    environment:
      API_KEY: ${SANDBOX_API_KEY}
      GIN_MODE: release
      ENABLE_NETWORK: "true"
      HTTP_PROXY: http://egress-proxy:3128
      HTTPS_PROXY: http://egress-proxy:3128
  egress-proxy:
    image: ubuntu/squid:latest@sha256:6a097f68bae708cedbabd6188d68c7e2e7a38cedd05a176e1cc0ba29e3bbe029
    restart: unless-stopped
    networks: [sandbox, application]
    configs:
      - source: squid
        target: /etc/squid/squid.conf
  gateway:
    image: nginx:1.28-alpine
    restart: unless-stopped
    ports:
      - "{{PORT}}:80"
    networks: [application]
    depends_on: [api, web, plugin-daemon]
    configs:
      - source: gateway
        target: /etc/nginx/conf.d/default.conf
networks:
  application:
  sandbox:
    internal: true
  panel:
    external: true
    name: ezpanel-network
volumes:
  dify_storage:
  dify_plugins:
configs:
  gateway:
    content: |
      server {
        listen 80;
        client_max_body_size 100m;
        proxy_http_version 1.1;
        proxy_set_header Host $$http_host;
        proxy_set_header X-Forwarded-For $$proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $$http_x_forwarded_proto;
        proxy_read_timeout 3600s;
        proxy_buffering off;
        location /console/api { proxy_pass http://api:5001; }
        location /api { proxy_pass http://api:5001; }
        location /v1 { proxy_pass http://api:5001; }
        location /files { proxy_pass http://api:5001; }
        location /mcp { proxy_pass http://api:5001; }
        location /e/ { proxy_pass http://plugin-daemon:5002; }
        location / { proxy_pass http://web:3000; }
      }
  squid:
    content: |
      http_port 3128
      acl allowed_ports port 80 443
      acl private_targets dst 0.0.0.0/8 10.0.0.0/8 100.64.0.0/10 127.0.0.0/8 169.254.0.0/16 172.16.0.0/12 192.168.0.0/16 224.0.0.0/3 ::/128 ::1/128 fc00::/7 fe80::/10 ff00::/8
      http_access deny !allowed_ports
      http_access deny private_targets
      http_access allow all
      cache deny all
`
