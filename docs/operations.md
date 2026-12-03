# 安装与运维

## 安装前与首次登录

正式部署建议使用 Ubuntu 22.04+ 或 Debian 12+，采用 amd64 或 arm64 的 Linux 主机，并以 root 权限在交互终端执行 [安装命令](../README.md#一键部署)。Docker 及网站、数据库运行环境可在面板中按需安装。

首次安装记录终端给出的地址和凭据。忘记端口或安全入口时，在服务器运行 `sudo ezpanel info`。面板直连端口和网站的 HTTP/HTTPS 端口分别由面板与网站运行环境提供。

## 本地构建与自建发布源

本地搭建可用 `make build` 构建两个 Linux 架构的面板，并生成 `SHA256SUMS`。安装器也接受管理员明确信任的 HTTPS 发布目录。

```bash
sudo bash scripts/install.sh install --release-dir ./dist
sudo bash scripts/install.sh install --release-url https://your-release-host/path
```

官方 Release 安装会核验签名并检查 SHA-256。本地或自建发布源使用 SHA-256 校验，清单来源由操作者确认。

## 安全设计

- **访问入口**：全新安装默认监听 `0.0.0.0:<随机端口>`，首次安装生成随机安全入口和强密码（只在交互终端显示一次）。`ezpanel external-access --mode off` 可切回回环监听。
- **Origin 与入口保护**：内置 SourceGuard 校验浏览器 `Origin`，安全入口校验签发限时 `HttpOnly` Cookie；业务 API、WebSocket 与插件路由均强制认证。
- **凭据加密**：数据库密码、SSH 私钥、私有仓库凭据等敏感信息均采用 **AES-GCM** 加密存储；查看密码接口强制附带 `Cache-Control: no-store`。
- **网络与文件系统边界**：
  - `pathsafe` 保护系统关键目录免遭误删或路径穿越；
  - 计划任务 URL 与文件远程下载均拦截云元数据（`169.254.169.254`、`100.100.100.200`、`fd00:ec2::254`）及本机面板管理端口；
  - `nftables` 防火墙通过 `docker_guard` 覆盖默认 `docker0`、面板托管网桥 `ezpanel0` 以及 Compose `br-*` 桥接网络。
- **管理员会话**：宿主机文件管理、本地终端、Docker 管理、插件安装与凭据管理、Shell 任务及目录备份需要用管理员浏览器会话操作。普通用户仍可按授权连接自己的远程 SSH 主机。
- **远程 SSH 指纹**：首次连接或指纹变化时，终端显示实际指纹。核对后点击「信任并连接」，面板会保存指纹并在同一条连接上继续认证。
- **会话隔离**：浏览器 Cookie 按主机名隔离，不按端口隔离。公开部署面板时，请将面板放在独立 HTTPS 主机名上，避免与第三方应用共用同一个 IP 登录地址或域名。
- **动态口令**：每个管理员的绑定单独存储。关闭或替换已启用的动态口令时，需要当前验证器生成的新验证码。
- **公开文件分享**：默认允许分享建站目录。其他专用分享目录可在 `config.yaml` 的 `shareRoots` 列表中设置，使用绝对路径，修改后重启面板。备份和面板数据目录禁止公开分享。目录内新增的普通文件会自动进入分享。打包上限为 1,000 个文件和压缩前 500 MiB。旧版只保存路径的链接、原目标被替换或变成符号链接的链接，需要重新创建。
- **真实活动续期**：仅真实用户操作才延长空闲会话，后台监控轮询不会导致会话永不过期。

---

## TLS、反向代理与运维命令

### 配置文件示例（`/opt/ezpanel/data/config.yaml`，权限 `0600`）

```yaml
listenAddr: 127.0.0.1
port: 18081
publicUrl: https://panel.example.com
trustedProxies:
  - 127.0.0.1/32
# 原生 TLS 时填写证书链与私钥路径；由前置反向代理终止 TLS 时保持为空
tlsCert: ""
tlsKey: ""
timezone: Asia/Shanghai
```

- 经 HTTPS 反向代理访问时，请确保代理透传 `Host`、`X-Forwarded-Host`、`X-Forwarded-Proto`、`X-Forwarded-For` 以及 WebSocket 所需 `Upgrade` / `Connection` 请求头，并仅将实际代理地址写入 `trustedProxies`。

### MCP 独立端口

在「设置 → MCP」创建凭据、勾选工具权限并启动服务。全新安装默认停止服务且凭据列表为空。凭据的「查看」可导出客户端接入说明，「日志」按该凭据筛选调用。

具有「文件只读」权限的凭据需要指定一个或多个绝对目录，每行一个。已有凭据在保存目录后可恢复文件读取。升级时，面板会为仍在列表中的旧版单令牌凭据轮换密钥，客户端需要从「查看」重新复制。只存在于旧配置中的密钥会失效，需要重新创建凭据。

MCP 默认使用 TCP `18765`。当面板恰好占用该端口时，未显式配置的 MCP 默认改用 `18766`。管理员可点击独立端口旁的「修改」，范围为 `1–65535`，须与面板端口不同。运行中更换端口会重新监听，目标端口占用时保留原入口。停止服务会释放端口。

- 客户端在独立端口请求 `/mcp`，使用 MCP 凭据的 Bearer 请求头。面板上的凭据、状态和日志仍从「设置 → MCP」管理。旧版已接入的客户端升级后需更新地址或重新下载接入说明。
- MCP 继承面板监听地址。面板使用原生 TLS 时，MCP 使用同一套证书。若面板只在回环地址监听，可在可信代理上单独配置 MCP 的 HTTPS 入口，转发到 `127.0.0.1:<MCP 端口>/mcp`，保留 Authorization 及原始 Host。此时客户端使用代理的 HTTPS 地址。
- 直连部署时，按需在防火墙和云安全组放通独立端口，限定可信网段或指定客户端。跨不可信网络使用 HTTPS。

### 常用 CLI 运维命令

安装器将命令安装到 `/usr/local/bin/ezpanel`。默认数据目录为 `/opt/ezpanel`，配置相关命令可附加 `--install-dir <路径>`。

在终端直接运行 `ezpanel` 可打开运维菜单。输入数字并回车执行对应操作，`?` 重新显示菜单，`0` 退出。以 root 登录时直接运行 `ezpanel`，普通用户可用 `sudo ezpanel` 执行管理操作。

外网直连开关可在菜单选择，也可使用 `ezpanel external-access --mode on` 或 `--mode off`。它切换非回环网卡监听；独立反向代理的公网入口由反向代理管理。面板升级沿用已有监听设置。

```bash
sudo ezpanel
sudo ezpanel info
sudo ezpanel status
sudo ezpanel start       # 停止和重启分别使用 stop 和 restart
sudo ezpanel logs --follow
sudo ezpanel ready
sudo ezpanel reset-port --port 18080
sudo ezpanel reset-entry                 # 随机生成，也可指定 --entry
sudo ezpanel reset-username --username admin_new
sudo ezpanel reset-password              # 交互式输入，旧会话失效
sudo ezpanel unlock-login --ip 192.0.2.10
sudo ezpanel hardening-recover           # 紧急解除系统加固锁定
ezpanel help
ezpanel help reset-port
```

同一来源 IP 连续输错 5 次后锁定 1 小时。CLI 的面板端口、入口重置与 Web 页面的热更新分别按命令提示执行。通过反向代理访问时，改端口后须同步调整代理的上游端口。

## 常用功能入口

| 任务 | 操作路径和约束 |
| --- | --- |
| 创建站点与绑定证书 | 先在「应用商店」准备 OpenResty 和所需运行环境，再到「网站」新建。SSL 设置按域名切换，覆盖多个域名的证书可共用。配置 HTTPS 跳转前先确认目标域名已被有效证书覆盖。 |
| 管理数据库 | 在「应用商店 → 数据库」安装或管理实例，在「数据库」使用对应引擎的库、用户、备份、诊断等功能。Docker 业务通过面板容器网络连接时，可保持宿主机数据库端口仅在本机监听。 |
| Docker 一键部署 | 在「Docker → 应用商店」检查端口和依赖。WordPress、Halo、Nextcloud 选择面板 MySQL，Paperless-ngx 选择面板 Redis。Dify 和 Immich 需要 PostgreSQL 专用库、向量扩展及面板 Redis。Dify 还需要独立插件库。部分模板可配置外部访问地址，对外服务所需的反向代理和证书在网站模块配置。 |
| 处理 Compose 部署失败 | 在任务日志查看镜像拉取、端口或初始化错误。商店里的已登记项目可在 Compose 中管理，支持时可在商店对原项目重试。重建前确认命名卷和宿主目录的备份。 |
| 文件分享 | 目录链接读取当前目录内容，新增文件符合分享路径约束时会进入分享。整目录打包下载最多 1,000 个文件，压缩前合计最多 500 MiB。 |
| 服务器维护 | 「工具」依次提供磁盘清理、Systemd 服务、hosts、IP 设置、时区设置、磁盘挂载、镜像源、命令审计、Swap/虚拟内存。「终端 → 常用命令」提供保存和管理，终端会话中也可选择。 |
| 告警与拨测 | 在「设置 → 告警通知」配置渠道和规则，通过可用性拨测查看 HTTP、TCP、Ping 的检查记录。 |
| 外部自动化 | 在设置中创建有期限、按模块授权的 API 令牌，并参考 [OpenAPI](openapi.md)。MCP 和插件分别使用自己的认证方式。 |

### 商店应用数据目录

点击应用名称可打开镜像仓库或上游构建页面。新装容器使用宿主机部署时的系统时区。之后修改系统时区时，已有 Compose 项目按其原配置运行。

在「已安装」查看已登记的应用，包括已停止的实例。点击「管理」打开对应的 Compose 项目。MinIO 已移出商店，已有实例可直接在「容器编排」管理。

支持首次初始化凭据的应用可在部署表单填写账号、密码或密钥。Web 管理员密码默认留空，可点击「随机」。需要宿主机公网或内网 IPv4 的表单会自动填写识别结果，也可手动修正。使用应用内安装向导、固定用户名或外部账号的模板，按部署弹窗里的说明完成配置。

有受支持外部数据库接入方式的模板可复用面板实例。FastGPT 使用同一项目内部的 MongoDB 副本集、pgvector、Redis、RustFS 及 AI Proxy 数据库，数据库端口仅供项目容器访问。

新装 GitLab 使用官方镜像自带的 PostgreSQL 和 Redis。部署时可设置初始 root 密码，数据保存在该项目的 `gitlab_data` 卷。

一键新装会把模板中的普通命名卷放到宿主机项目目录的 `volumes/<卷名>`，默认位于 `/opt/ezpanel/data/docker-compose/<项目名>/`。模板已有的相对目录挂载也位于该项目目录，例如媒体、导入文件或应用配置。商店卡片可查看和复制项目目录。应用使用面板数据库时，数据库继续由所选实例独立保存和备份。

停止、重试、重建或移除容器都会保留这些宿主机目录。删除项目时勾选「删除工作目录」会一同删除目录里的业务数据。备份请同时考虑项目目录、外接数据库和独立配置的存储。

### 独立发布应用目录

应用表单保存在 `internal/catalog/docker/<应用 ID>/app.yaml`，容器定义保存在同目录的 `compose.yaml`。新增应用时把 ID 加到 `docker/index.yaml`。推荐镜像源由同一个目录中的 `sources/docker-mirrors.yaml` 管理。

1. 在可信环境生成目录专用密钥。将私钥 PEM 保存到 GitHub Actions 密钥 `EPANEL_CATALOG_PRIVATE_KEY`，将公钥 PEM 配到启用同步的面板。

   ```bash
   umask 077
   openssl genpkey -algorithm ED25519 -out catalog-private.pem
   openssl pkey -in catalog-private.pem -pubout -out catalog-public.pem
   ```

2. 把目录变更合入 `main`，运行 GitHub Actions 的 **Publish App Catalog**，输入从 1 开始的递增版本。工作流会校验并签名，随后把 `catalog.json` 发布到 `catalog-data` 分支。也可以用 `go run ./cmd/catalog-pack -check` 做本地格式校验，或通过 `-revision` 和 `-out` 打包并托管到任意 HTTPS 静态站点。
3. 在安装目录下的 `config.yaml` 配置发布地址和实际公钥，重启面板。使用本仓库工作流时，地址如下。

   ```yaml
   catalogUrl: https://raw.githubusercontent.com/mrlihx/ezpanel/catalog-data/catalog.json
   catalogPublicKey: |
     -----BEGIN PUBLIC KEY-----
     替换为目录公钥正文
     -----END PUBLIC KEY-----
   ```

面板启动后立即尝试同步，随后每 30 分钟刷新。远端故障或验签失败时沿用最后一份有效缓存，首次运行用内置目录。要恢复旧内容，按更大的版本号重新发布。已装应用继续用本地 Compose、`.env` 和卷。Docker 基础配置里可以添加推荐镜像源，点击「保存配置」后才会应用到 Docker。

远程模板使用面板支持的 Compose 字段，挂载范围限于项目相对路径和声明的数据卷。已有的 Portainer、CrossDesk Server、JSON Hero、OpenVPN 依赖额外宿主权限或构建能力，远程包可发布经过面板审核的对应 Compose 原文。调整这些特殊模板的部署能力需要随面板版本发布。

---

## 升级、回滚与卸载

日常升级直接使用 [README 的一键部署命令](../README.md#一键部署)。版本相同时，可以选择仅重装程序，保留面板配置、数据库、插件和业务文件。需要固定发布时，可通过 `--version` 指定标签。

```bash
# 升级前检查活动任务与运行状态
sudo ezpanel upgrade-check

# 固定版本升级（自动在 .snapshots/ 保存旧二进制与 data/ 快照，失败自动回滚）
sudo bash ezpanel-install.sh upgrade --version v0.1.1-r2

# 指定快照手动回滚，将下面的目录名替换为实际快照目录名
sudo bash ezpanel-install.sh rollback --snapshot /opt/ezpanel/.snapshots/SNAPSHOT_NAME

# 卸载面板（默认仅移除服务与二进制，保留 data/、apps/ 与业务数据）
sudo bash ezpanel-install.sh uninstall

# 彻底清理面板私有数据与插件（仍始终保留网站、数据库、应用容器与业务备份）
sudo bash ezpanel-install.sh uninstall --purge
```

---
