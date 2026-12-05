# EzPanel

简体中文 · [English](README.en.md)

**EzPanel 是一款开源、自托管的 Linux 服务器运维面板。** 适合在 VPS、云服务器或自建主机上部署网站和容器应用，并集中管理数据库、证书、文件、备份与日志。后端使用 Go，React 界面随面板二进制一起分发。

[![Build and Release](https://github.com/mrlihx/ezpanel/actions/workflows/build.yml/badge.svg)](https://github.com/mrlihx/ezpanel/actions/workflows/build.yml)
[![GPL-3.0](https://img.shields.io/badge/License-GPL--3.0-blue)](LICENSE)

[一键部署](#一键部署) · [主要功能](#主要功能) · [界面预览](#界面预览) · [运维文档](docs/operations.md) · [版本下载](https://github.com/mrlihx/ezpanel/releases)

![EzPanel 概览显示系统负载、CPU、内存、磁盘、网卡流量与服务器信息](docs/screenshots/dashboard.webp)

## 典型用法

- **上线网站或 Web 服务**。按项目选择 PHP、Go、Python、Node.js 或 Java 运行环境，管理站点域名、HTTPS 证书和备份。Java 项目可以启动可执行 JAR、用 Tomcat 部署 WAR，或使用自定义命令。已经运行的服务可以通过反向代理绑定域名。
- **部署自托管应用**。在 Docker 应用商店选择 WordPress、Gitea、Nextcloud 等应用，设置镜像标签、端口和环境变量。支持的模板可以选择面板管理的数据库。部署后可在容器编排中查看项目状态、配置和日志。
- **监控日常运行**。在概览查看宿主机资源，在网站监控按站点筛选流量、访客、响应状态和访问日志。WAF 可以先观察规则命中情况，再按站点使用拦截策略。备份、计划任务和告警也在同一个面板中管理。

## 一键部署

支持 Linux amd64、arm64，推荐 Ubuntu 22.04+ 或 Debian 12+。在使用 systemd 的服务器上以 root 权限运行安装器。下载脚本需要 Bash 和 curl，首次安装会检查 OpenSSL、Docker Engine 和 Compose 等环境，按需安装缺少的软件。

新安装和以后升级都用同一条命令。在目标服务器的交互终端运行。

中国大陆服务器可从 Gitee 获取脚本。

```bash
curl -fsSL https://gitee.com/mrlihx/ezpanel/raw/main/scripts/install.sh -o ezpanel-install.sh && sudo bash ezpanel-install.sh
```

其他地区可从 GitHub 获取脚本。

```bash
curl -fsSL https://raw.githubusercontent.com/mrlihx/ezpanel/main/scripts/install.sh -o ezpanel-install.sh && sudo bash ezpanel-install.sh
```

已经以 root 登录时可省略 `sudo`。脚本优先选择最新正式版，尚无正式版时使用最新[预览版](https://github.com/mrlihx/ezpanel/releases)。安装器识别当前架构，并在运行二进制前验证签名和 SHA-256。

首次安装按服务器公网出口选择首选源，中国大陆优先 Gitee，其他地区优先 GitHub。安装后，面板沿用首选源，可在版本更新弹窗切换。命令行也支持 `--release-source github`、`--release-source gitee` 或 `--release-source auto`。

首次安装时，请记录终端显示的密码、监听端口和安全入口。默认目录为 `/opt/ezpanel`。已有实例发现新版本时，脚本会提示确认并先创建备份。版本相同时，可输入 `REINSTALL` 仅重装程序，保留系统服务、面板配置和所有数据。

直接运行安装脚本时，先输入 `1` 使用英文或输入 `2` 使用简体中文。直接回车使用英文。也可用 `--lang en` 或 `--lang zh-CN` 指定语言并跳过选择。

### 首次访问

全新安装默认监听 `0.0.0.0` 和一个随机 TCP 端口。用浏览器打开终端给出的外网直连地址，把 `<服务器公网IP>` 换成实际公网 IP。有云安全组或系统防火墙时，需允许该 TCP 端口。需要找回端口和入口时，在服务器运行 `sudo ezpanel info`。

首次直连使用 HTTP。配置 HTTPS 请参阅 [TLS 与反向代理](docs/operations.md#tls-与反向代理)。

## 终端运维

以 root 登录后输入 `ezpanel`，选数字并回车即可操作，`0` 退出。选择 `20` 可切换命令行语言，选择后下次打开菜单时继续使用。命令行语言与网页账号的语言分别保存。

| 命令 | 用途 |
| --- | --- |
| `ezpanel info` | 查看面板地址、账号和版本 |
| `ezpanel status` | 查看服务状态 |
| `ezpanel start` / `ezpanel stop` / `ezpanel restart` | 管理服务 |
| `ezpanel logs --follow` | 跟踪面板日志 |
| `ezpanel external-access --mode on` / `--mode off` | 开启或关闭外网直连 |
| `ezpanel help` | 查看命令、参数和中文说明 |

## 主要功能

| 模块 | 能力 |
| --- | --- |
| 网站与证书 | 管理 PHP、Go、Python、Node.js、Java 和反向代理站点。支持多域名证书、ACME 申请与续签、重定向、站点快照和访问日志。 |
| 数据库 | 管理 MySQL、PostgreSQL、MongoDB、Redis 和 SQLite。按引擎提供多实例、账号管理、数据浏览、诊断、导入和备份恢复。 |
| Docker 与应用 | 管理容器、镜像、网络、卷和镜像仓库。支持 Compose 导入、修订、日志和部署重试。应用商店使用可独立更新的签名目录，刷新后将部署配置缓存到本地文件。 |
| 文件与终端 | 管理和编辑文件、解压与压缩、回收站、公开分享、SFTP、在线终端、SSH 主机和常用命令。 |
| 系统安全与 WAF | 提供系统防火墙、SSH 管理、系统加固、网站防护规则、观察与拦截模式、黑白名单和防护日志。 |
| 网站监控 | 按站点查看访问趋势、访客地区、爬虫、URI、来源和状态码，支持从访问日志打开请求详情。 |
| 任务与备份 | 支持计划任务、投递告警、备份渠道、站点恢复、面板配置导出导入和操作审计。 |
| 可用性拨测 | 使用 HTTP、TCP 或 Ping 检查服务可用性，并通过告警渠道接收通知。 |
| 自动化与扩展 | 使用 API 令牌访问 OpenAPI，使用独立端口和凭据接入 MCP，或通过 SDK 开发插件。 |

## 界面预览

<details>
<summary>网站项目 · 项目类型、运行环境与 SSL</summary>

![网站项目列表显示 PHP、反向代理及 Go、Python、Node.js、Java 项目入口](docs/screenshots/websites.webp)

</details>

<details>
<summary>数据库 · MySQL 多实例与账号管理</summary>

![数据库页面显示五种数据库引擎和两个运行中的 MySQL 实例](docs/screenshots/databases.webp)

</details>

<details>
<summary>Docker 应用商店 · 分类浏览与一键部署</summary>

![Docker 应用商店显示 WordPress、Halo、Gitea、Nextcloud 等应用](docs/screenshots/docker-app-store.webp)

</details>

<details>
<summary>WAF · 防护状态与趋势</summary>

![WAF 安全概览显示观察模式、防护趋势、受保护站点和攻击类型](docs/screenshots/waf.webp)

</details>

<details>
<summary>网站监控 · 流量趋势、访客与响应耗时</summary>

![网站监控显示浏览量、访客数、QPS、响应耗时与同期趋势](docs/screenshots/site-monitoring.webp)

</details>

## 文档

- [安装、功能入口、网络配置、升级与回滚](docs/operations.md)
- [OpenAPI 使用指南](docs/openapi.md) · [OpenAPI 3.1 规范](docs/openapi.yaml)
- [源码构建、架构与自动发布](docs/development.md)
- [插件开发](docs/plugin-dev.md) · [演示插件](examples/ezpanel-demo-plugin/README.md)
- [目录实时保护](internal/hardening/dirguard/README.md)
- [所有版本和下载](https://github.com/mrlihx/ezpanel/releases)

## 许可证

EzPanel 采用 [GPL-3.0](LICENSE)。每个 Release 为对应二进制提供源码归档和第三方依赖许可说明。
