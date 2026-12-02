package docker

var extraToolDockerApps = []DockerAppSpec{
	{
		ID: "bitwarden", Name: "Bitwarden", Category: "效率/工具",
		Description:  "官方 Bitwarden Lite 密码库，使用内置 SQLite。",
		Requirements: "从 bitwarden.com/host 申请安装 ID 和密钥。请先配置 HTTPS 反向代理，再使用网页密码库。",
		Image:        "ghcr.io/bitwarden/lite:latest", DefaultPort: 8186,
		PublicURLKey: "BW_DOMAIN",
		EnvFields: []AppEnvField{
			{Label: "安装 ID", Key: "BW_INSTALLATION_ID", Required: true},
			{Label: "安装密钥", Key: "BW_INSTALLATION_KEY", Required: true, Secret: true, ExternalSecret: true},
		},
		ComposeTemplate: `services:
  bitwarden:
    image: ghcr.io/bitwarden/lite:latest
    restart: unless-stopped
    ports:
      - "{{PORT}}:8080"
    environment:
      BW_DOMAIN: ${BW_DOMAIN}
      BW_DB_PROVIDER: sqlite
      BW_INSTALLATION_ID: ${BW_INSTALLATION_ID}
      BW_INSTALLATION_KEY: ${BW_INSTALLATION_KEY}
    volumes:
      - bitwarden_data:/etc/bitwarden
volumes:
  bitwarden_data:
`,
	},
	{
		ID: "openvpn", Name: "OpenVPN", Category: "效率/工具",
		Description:  "官方 OpenVPN Access Server，提供管理界面和 VPN 接入。",
		Requirements: "主机需要 /dev/net/tun 和 Docker Compose 2.30 或更新版本。使用 openvpn 账号和部署时设置的密码访问 HTTPS /admin。完成订阅激活和向导后即可配置 VPN 客户端。",
		Image:        "openvpn/openvpn-as:3.2.4-f3c295a7-Ubuntu26", DefaultPort: 943,
		EnvFields: []AppEnvField{
			{Label: "VPN TCP 端口", Key: "OVPN_TCP_PORT", DefaultValue: "4443"},
			{Label: "VPN UDP 端口", Key: "OVPN_UDP_PORT", DefaultValue: "1194"},
			{Label: "初始管理员密码", Key: "OVPN_ADMIN_PASSWORD", Secret: true, Required: true},
		},
		ComposeTemplate: `services:
  openvpn:
    image: openvpn/openvpn-as:3.2.4-f3c295a7-Ubuntu26
    restart: unless-stopped
    post_start:
      - user: "0"
        environment:
          OVPN_ADMIN_PASSWORD: ${OVPN_ADMIN_PASSWORD}
        command:
          - /bin/bash
          - -ec
          - |
            marker=/openvpn/.ezpanel-admin-initialized
            if [ -f "$$marker" ]; then exit 0; fi
            sacli=/usr/local/openvpn_as/scripts/sacli
            for ((attempt=0; attempt<60; attempt++)); do
              if "$$sacli" status 2>/dev/null | grep -q '"api": "on"'; then
                "$$sacli" --user openvpn --new_pass "$$OVPN_ADMIN_PASSWORD" SetLocalPassword >/dev/null
                touch "$$marker"
                exit 0
              fi
              sleep 2
            done
            echo 'OpenVPN Access Server 初始化超时' >&2
            exit 1
    devices:
      - /dev/net/tun:/dev/net/tun
    cap_add:
      - NET_ADMIN
      - MKNOD
    ports:
      - "{{PORT}}:943"
      - "${OVPN_TCP_PORT}:443/tcp"
      - "${OVPN_UDP_PORT}:1194/udp"
    volumes:
      - openvpn_data:/openvpn
volumes:
  openvpn_data:
`,
	},
	{
		ID: "bind-webadmin", Name: "Bind WebAdmin", Category: "效率/工具",
		Description: "基于 BIND 的 DNS 管理与动态域名解析平台。",
		Image:       "registry.cn-hangzhou.aliyuncs.com/darry/bind_front:v1", DefaultPort: 9091,
		RegistryURL: "https://github.com/guofusheng007/bindwebadmin#deploy-by-docker",
		Unavailable: "官方安装包的下载证书已过期，暂时无法通过 HTTPS 下载部署需要的配置。",
	},
	{
		ID: "teslamate", Name: "TeslaMate", Category: "效率/工具",
		Description:  "Tesla 车辆数据记录器，包含 Grafana 仪表板，使用面板 PostgreSQL。",
		Requirements: "首次访问需填写 Tesla 访问令牌。建议在可信网络使用，通过反向代理公开时为 TeslaMate 与 Grafana 配置访问保护。",
		Image:        "teslamate/teslamate:4.5.0", DefaultPort: 4000,
		Databases: []string{"postgresql"},
		EnvFields: []AppEnvField{
			{Label: "令牌加密密钥", Key: "TESLAMATE_ENCRYPTION_KEY", Secret: true, Required: true},
			{Label: "Grafana 端口", Key: "TESLAMATE_GRAFANA_PORT", DefaultValue: "4300"},
			{Label: "Grafana 管理员账号", Key: "TESLAMATE_GRAFANA_USER", DefaultValue: "admin", Required: true},
			{Label: "Grafana 管理员密码", Key: "TESLAMATE_GRAFANA_PASSWORD", Secret: true, Required: true},
		},
		ComposeTemplate: `x-connection: &connection
  DATABASE_HOST: ${PG_HOST}
  DATABASE_PORT: ${PG_PORT}
  DATABASE_NAME: ${PG_DATABASE}
  DATABASE_USER: ${PG_USER}
  DATABASE_PASS: ${PG_PASSWORD}
services:
  teslamate:
    image: teslamate/teslamate:4.5.0
    restart: unless-stopped
    cap_drop: [ALL]
    ports:
      - "{{PORT}}:4000"
    environment:
      <<: *connection
      ENCRYPTION_KEY: ${TESLAMATE_ENCRYPTION_KEY}
      MQTT_HOST: mosquitto
    volumes:
      - ./import:/opt/app/import
    networks: [panel, private]
  grafana:
    image: teslamate/grafana:4.5.0
    restart: unless-stopped
    ports:
      - "${TESLAMATE_GRAFANA_PORT}:3000"
    environment:
      <<: *connection
      GF_SECURITY_ADMIN_USER: ${TESLAMATE_GRAFANA_USER}
      GF_SECURITY_ADMIN_PASSWORD: ${TESLAMATE_GRAFANA_PASSWORD}
    volumes:
      - teslamate_grafana:/var/lib/grafana
    networks: [panel]
  mosquitto:
    image: eclipse-mosquitto:2
    restart: unless-stopped
    command: ["mosquitto", "-c", "/mosquitto-no-auth.conf"]
    volumes:
      - teslamate_mqtt:/mosquitto/data
    networks: [private]
networks:
  panel:
    name: ezpanel-network
    external: true
  private:
    internal: true
volumes:
  teslamate_grafana:
  teslamate_mqtt:
`,
	},
}
