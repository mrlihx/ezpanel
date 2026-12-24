# 开发与构建

简体中文 · [English](development.en.md)

## 本地开发与构建

### 环境依赖
- **Go**：`1.27.4+`
- **Node.js**：`Node 24 LTS`（`web/package.json` 要求 `>=24.22.1 <25`）

### 常用开发命令

```bash
# 初始化本地开发面板（交互式生成 .dev-panel/）
make init-dev

# 同时启动后端开发服务与 Vite 前端热更新（默认 http://127.0.0.1:5173）
make dev

# 执行静态检查（go vet + ESLint 零警告 + Prettier 格式检查）
make lint

# 执行后端单元测试
make test

# 构建 Linux amd64 / arm64 开发二进制及 SHA256SUMS（输出到 dist/）
make build

# 构建标注发行版本的 Linux 双架构二进制
make build VERSION=0.2.4 RELEASE_TAG=v0.2.4
```

> 首次打开 Vite 开发地址前，请先在同一浏览器访问 `make init-dev` 输出的面板安全入口地址以获取入口 Cookie。

`make frontend` 调用 `npm run build` 执行 TypeScript 检查、Vite 构建和静态资源预压缩。Go 会嵌入 `web/dist/`。面板按客户端支持情况提供 gzip 或原始内容。要生成供普通静态服务器预览的未预压缩资源，可在 `web/` 安装依赖后单独运行 `npm exec -- vite build`。

只需要一个架构时，先用仓库指定的 Node 24 构建前端，再编译目标程序。例如构建 Linux amd64 的 `0.2.4` 版本：

```bash
make frontend
mkdir -p dist/amd64
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath \
  -tags "nomsgpack remote_catalog" \
  -ldflags "-s -w -X ezpanel/internal/version.Version=0.2.4 -X ezpanel/internal/version.ReleaseTag=v0.2.4" \
  -o dist/amd64/ezpanel-linux-amd64 ./cmd/ezpanel
(cd dist/amd64 && sha256sum ezpanel-linux-amd64 > SHA256SUMS)
```

macOS 可用 `shasum -a 256` 替代 `sha256sum` 生成校验清单。可在 Linux amd64 上用 `dist/amd64/ezpanel-linux-amd64 version` 和 `dist/amd64/ezpanel-linux-amd64 version --tag` 核对版本及标签。示例在 `dist/amd64/` 存放单架构二进制及校验清单。使用 `remote_catalog` 构建时，应用模板由签名应用目录提供。需要内置应用模板的本地构建可用 `make build VERSION=0.2.4`。正式发行的打包和签名由下方的自动发布流程完成。

### 按改动范围验证

- 面板代码使用根目录的 `make lint` 和 `make test`。前端修改还可在 `web/` 执行 `npm run build`，检查 TypeScript、资源分块和生产构建结果。
- 插件 SDK 与演示插件各自拥有 Go module。在 `sdk/go/` 或 `examples/ezpanel-demo-plugin/server/` 单独执行 `go test ./...`。演示插件依赖已发布的 SDK，测试演示插件时默认使用对应的发行版。
- 文档和截图更新可核对中英文页面对应关系、相对链接、锚点及图片路径。中文截图放在 `docs/screenshots/zh-CN/`，英文截图放在 `docs/screenshots/en/`。同一页面的两种截图使用相同文件名。

## 开发机与接口文档

本机开发可执行 `make dev`。已有本地开发机配置的工作区可用 `scripts/dev-vm.sh refresh` 构建和更新 Ubuntu 开发面板。脚本会检查活动任务并在替换前保存快照。该脚本、SSH 目标和服务配置由各开发环境单独提供。

HTTP 模块由 main 注册，面板登录会话与 API 令牌经过路由权限判断。[OpenAPI 规范](openapi.yaml)记录面向外部自动化的接口。修改这类路由时，同时核对方法、路径、模块权限、参数和响应结构。插件 Host `/host/v1` 以及独立端口的 MCP 接口属于各自协议。「多机管理中心」的编排、文件互传及节点代理使用面板内部接口，相关用法见[多机管理指南](multi-node.md)。

## 插件开发

EzPanel 提供完整的 Go 与 TypeScript 插件 SDK 以及示例工程，支持在面板中通过 ZIP 包动态安装与管理：

- 插件开发规范与接口文档：[docs/plugin-dev.md](plugin-dev.md)
- 插件 SDK 目录：[sdk/](../sdk/)
- 示例插件：[examples/ezpanel-demo-plugin/](../examples/ezpanel-demo-plugin/)
- 插件打包脚本：`scripts/build-plugin.sh`、`scripts/pack-plugin.sh`

## 界面与日志翻译

前端和 Go 后端分别使用 `web/src/i18n` 和 `internal/localize` 中的语言包。新增面板提示时，先选固定编号，在中英文语言包中使用同一个编号，变量用 `{0}`、`{1}` 表示。修改文案时继续沿用原编号。

前端用 `t(code, ...args)` 渲染。Go 业务错误用 `localize.Error` 或 `localize.Wrap` 创建，API 用 `response.FailEvent` 或 `response.FailError` 输出。面板任务用 `log.Event(localize.New(code, ...args))` 保存事件；命令输出用 `log.Line` 写原文。读历史、实时推送和导出按当前语言渲染，旧文本日志继续兼容。

## 技术架构

### 整体架构

```mermaid
flowchart TB
    Browser["Web 浏览器<br/>React 18 + Ant Design 5 + Vite 8"]
    Proxy["可选反向代理 / 原生 TLS"]
    Server["EzPanel 单体服务 (Go 1.27 + Gin)<br/>内嵌 web/dist 静态资源"]

    subgraph Core["核心层 (internal/)"]
        Auth["认证与安全<br/>JWT / 安全入口 / SourceGuard / AES-GCM"]
        Store["持久化层<br/>SQLite (GORM) + JSONL 操作日志"]
        Task["异步任务引擎<br/>互斥锁 / 任务日志 / SSE 推送"]
        PkgMgr["应用与容器管理<br/>Docker Engine / 宿主机工具"]
        Plugin["插件宿主<br/>子进程托管 / 反向代理"]
    end

    subgraph Runtime["宿主机运行环境"]
        Docker["Docker Engine<br/>OpenResty / PHP / MySQL / PG / Mongo / Redis / Runtime"]
        Host["Linux 系统服务<br/>nftables / systemd / SSH / Fail2ban / Cron"]
    end

    Agent["外部 MCP 客户端"] -->|"独立端口 /mcp"| Server
    Browser -->|HTTPS / WSS / SSE| Proxy --> Server
    Server --> Auth & Store & Task & PkgMgr & Plugin
    PkgMgr -->|Unix Socket| Docker
    Server -->|受控命令执行| Host
```

### 技术栈

| 层级 | 技术选型 | 说明 |
| --- | --- | --- |
| 后端语言与框架 | Go 1.27、Gin 1.12 | 单二进制部署，内嵌前端静态产物 |
| 数据存储 | SQLite（`glebarez/sqlite` + GORM）、JSONL | 纯 Go 无 CGO 依赖；敏感凭据使用 AES-GCM 加密 |
| 实时通信 | Gorilla WebSocket、SSE（Server-Sent Events） | 终端、系统监控、异步任务日志实时推送 |
| 离线归属地 | ip2region + MaxMindDB (MMDB) | 自动定期更新，内网与公网均本地解析 |
| 前端框架 | React 18、TypeScript 5.9、Vite 8 | 客户端路由与按需分包 |
| UI 与可视化 | Ant Design 5、Lucide Icons、ECharts 6 | 亮色/暗色主题切换，响应式布局 |
| 专业组件 | Monaco Editor、xterm.js 6、TanStack Query 5、Zustand 5 | 代码编辑、Web 终端、服务端状态与缓存管理 |

## 目录结构与运行布局

### 源码目录结构

```text
.
├── cmd/
│   ├── catalog-pack/     # 签名应用清单与校验打包工具
│   ├── ezpanel/          # 面板主服务与 CLI（server / info / ready / version / reset-password / upgrade-check / hardening-recover）
│   └── plugin-pack/      # 插件打包 CLI 工具
├── internal/
│   ├── auth/             # 会话认证、安全入口、Origin/SourceGuard 与操作审计
│   ├── catalog/          # 应用商店目录与镜像源同步校验
│   ├── config/           # 配置加载与运行时热更新
│   ├── eventstream/      # SSE 事件流封装
│   ├── executor/         # 受控宿主机命令执行器
│   ├── geoip/            # 离线 IPv4/IPv6 归属地查询与自动更新
│   ├── hardening/        # 系统加固与目录守护
│   ├── localize/         # 中英文双语消息编码与按请求渲染
│   ├── logview/          # 日志读取与分页检索
│   ├── pathsafe/         # 文件路径安全边界校验
│   ├── pkgmgr/           # Docker 容器应用、数据库多实例、安全升级与宿主机工具管理
│   ├── plugin/           # 插件安装、隔离托管与代理路由
│   ├── response/         # 统一 API 响应与错误码
│   ├── server/           # HTTP/TLS 监听与模块路由注册
│   ├── store/            # SQLite Schema、GORM 模型、AES-GCM 加密、JSONL 操作日志存储
│   ├── task/             # 异步任务队列、资源锁与实时日志
│   ├── version/          # 构建版本与发布标签信息
│   └── module/           # 业务模块（alerts / backup / certificate / cron / database / docker / file / mcp / oplog / phpmyadmin / security / settings / sitemonitor / software / sysinfo / terminal / toolbox / waf / website）
├── web/                  # 前端工程（构建产物 web/dist 通过 go:embed 嵌入后端）
├── sdk/                  # 插件开发 SDK（Go 与 TypeScript）
├── examples/             # 示例插件（ezpanel-demo-plugin）
├── scripts/              # 安装 / 升级 / 回滚 / 卸载与插件打包脚本
├── docs/                 # 维护、开发、插件与 OpenAPI 文档
├── Makefile              # 构建、开发、检查与测试入口
└── LICENSE               # GNU GPL-3.0 开源协议
```

### 生产运行目录布局

```text
/usr/local/bin/ezpanel    # 面板主程序与终端命令
/opt/ezpanel/             # 默认运行与数据根目录（可通过 --install-dir 自定义）
├── apps/                 # 容器化应用与数据库实例配置及持久化数据
├── log/                  # 面板审计、WAF 与托管应用日志
├── data/                 # 面板私有数据（权限 0700：config.yaml、panel.db、docker-compose/、geoip/、plugin/）
├── plugins/              # 已安装的自定义插件程序
├── tmp/                  # 面板临时文件目录（不进入升级快照）
├── trash/                # 文件管理与数据库回收站（不进入升级快照）
└── .snapshots/           # 升级与回滚快照目录（权限 0700）
```

站点默认位于 `/www/wwwroot`，站点访问日志默认写入 `/www/wwwlogs`，本地业务备份默认位于 `/www/backup`。面板应用的配置与数据由各应用实例管理，商店 Compose 项目位于安装目录的 `data/docker-compose/`。具体备份和迁移范围参见 [运维文档](operations.md#备份范围通知与凭据)。

## 自动发布

GitHub Actions 会检查 main 和 PR，并构建 Linux amd64、arm64 产物。推送 `vX.Y.Z` 标签时，构建会注入对应版本，并生成带签名的 Release。标签也可用 `vX.Y.Z-rN` 表示同版本的发布修订，程序版本仍为 `X.Y.Z`。

发布包附带对应源码、项目许可证、Go 与前端第三方依赖许可说明。发布步骤使用仓库限定的签名密钥；分支和 PR 的构建不接收签名密钥。
