<div align="center">

# EzPanel

简体中文 · [English](README.en.md)

**EzPanel 是一款开源、自托管的 Linux 运维面板。** 通过同一个 Web 界面部署网站和 Docker 应用，集中管理数据库、HTTPS 证书、文件、备份和日志。

[![Build](https://img.shields.io/github/actions/workflow/status/mrlihx/ezpanel/build.yml?branch=main&label=Build&logo=github)](https://github.com/mrlihx/ezpanel/actions/workflows/build.yml)
[![release](https://img.shields.io/github/v/release/mrlihx/ezpanel?include_prereleases&label=release)](https://github.com/mrlihx/ezpanel/releases)
[![GPL-3.0](https://img.shields.io/badge/License-GPL--3.0-blue)](LICENSE)

[使用手册](https://mrlihx.github.io/ezpanel/guide/) · [一键部署](#一键部署) · [主要功能](#主要功能) · [界面预览](#界面预览) · [运维文档](docs/operations.md) · [版本下载](https://github.com/mrlihx/ezpanel/releases)

![EzPanel 概览显示系统负载、CPU、磁盘、网卡流量和内存占用最高的进程](docs/screenshots/zh-CN/dashboard.webp)

</div>


## 典型用法

- **上线网站或 Web 服务**。按项目选择 PHP、Go、Python、Node.js、Java、.NET 或 Bun 运行环境，管理站点域名、HTTPS 证书和备份。Java 项目可以启动可执行 JAR、用 Tomcat 部署 WAR，或使用自定义命令。已经运行的服务可以通过反向代理绑定域名。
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

全新安装默认监听 `0.0.0.0` 和一个随机 TCP 端口。用浏览器打开终端给出的「外网地址」。如果显示 IP 占位符，请换成实际公网 IP，保留端口和安全入口。有云安全组或系统防火墙时，需允许该 TCP 端口。需要找回端口和入口时，在服务器运行 `sudo ezpanel info`。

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

| 模块 | 可完成的操作 |
| --- | --- |
| 概览与消息盒子 | 查看 CPU、内存、磁盘、网卡流量、进程和服务器信息，在消息盒子查看后台任务的状态与日志。 |
| 网站、域名与证书 | 部署 PHP、Go、Python、Node.js、Java、.NET、Bun 或反向代理站点。管理域名解析、运行环境、访问日志与站点备份。支持多品牌证书签发、ACME 续签和 HTTPS 跳转。 |
| 数据库 | 按引擎管理 MySQL、PostgreSQL、MongoDB、Redis 和本机 SQLite 文件。支持容器化实例、远程数据库接入、账号与权限、数据浏览、导入导出、备份恢复和性能诊断，具体操作取决于引擎。 |
| 多机管理中心 | 集中接入节点、监控及告警，批量执行命令或升级。支持 MySQL、Redis 跨节点主从复制和文件互传。参见[操作指南](docs/multi-node.md)。 |
| Docker 与应用商店 | 管理容器、镜像、网络、数据卷和仓库。使用 Compose 导入、编辑和部署项目，查看运行日志。可从签名应用目录一键部署，也可在面板应用商店安装运行环境、数据库和运维工具。 |
| 文件与终端 | 支持文件编辑与搜索、权限修改、URL 下载、Git 克隆、压缩解压、回收站、公开分享和 WebDAV。使用在线终端、远程 SSH、SFTP 与常用命令维护服务器。 |
| 系统安全与 WAF | 管理防火墙、SSH 和系统加固，在支持的 Linux 内核上启用目录实时保护。WAF 提供按站点配置的观察与拦截模式、黑白名单、规则、封禁记录和防护趋势。 |
| 网站监控 | 按站点和日期分析 PV、UV、IP、请求量、流量和响应耗时，支持访客地区、爬虫、客户端、URI、来源、状态码及访问、错误和慢请求日志。 |
| 计划任务、备份与告警 | 定时执行脚本、访问 URL、重启项目、续签证书或备份业务数据。为站点、数据库和目录配置本地或 S3、WebDAV 等异地备份。通过邮件、Webhook、企业微信、钉钉、飞书、微信 ClawBot 或支持的插件发送告警。通过 HTTP、TCP 或 Ping 拨测服务可用性。 |
| 面板设置与运维工具 | 管理账号、会话、动态口令、入口域名、TLS、外部凭据和操作审计。使用工具页维护 systemd 服务、网络、镜像源、磁盘、时区和 Swap。 |
| 自动化与扩展 | 使用带权限和有效期的 OpenAPI 令牌，使用独立端口及凭据接入 MCP。通过插件 SDK 扩展菜单、任务、事件、备份存储和通知等能力。 |

部署步骤、功能入口、容器端口和备份范围见 [安装与运维](docs/operations.md)。

## 界面预览

<details>
<summary>网站项目 · 项目类型、运行环境与 SSL</summary>

![网站项目列表显示 PHP、反向代理、Go、Python、Node.js、Java、.NET 和 Bun 项目入口](docs/screenshots/zh-CN/websites.webp)

</details>

<details>
<summary>数据库 · MySQL 账号、权限与备份</summary>

![数据库页面显示五种数据库引擎，以及 MySQL 的账号、权限、导入与备份操作](docs/screenshots/zh-CN/databases.webp)

</details>

<details>
<summary>Docker 应用商店 · 分类浏览与一键部署</summary>

![Docker 应用商店显示 WordPress、Halo、Gitea、Nextcloud 等应用](docs/screenshots/zh-CN/docker-app-store.webp)

</details>

<details>
<summary>WAF · 防护状态与趋势</summary>

![WAF 安全概览显示观察模式、防护趋势、受保护站点和攻击类型](docs/screenshots/zh-CN/waf.webp)

</details>

<details>
<summary>网站监控 · 流量趋势、访客与响应耗时</summary>

![网站监控显示浏览量、访客数、QPS、响应耗时与同期趋势](docs/screenshots/zh-CN/site-monitoring.webp)

</details>

<details>
<summary>系统监控 · 历史趋势与监控日报</summary>

![深色模式下的系统监控界面显示监控日报、历史保留和资源使用趋势](docs/screenshots/zh-CN/system-monitor.webp)

</details>

<details>
<summary>多机管理中心 · 节点状态与批量运维</summary>

![多机管理中心显示节点连通性、资源使用以及批量运维、主从复制和文件互传入口](docs/screenshots/zh-CN/multi-node.webp)

</details>

## 文档

- [EzPanel 官网](https://mrlihx.github.io/ezpanel/)
- [安装、功能入口、网络配置、升级与回滚](docs/operations.md)
- [多机管理、MySQL / Redis 主从复制及文件互传](docs/multi-node.md)
- [OpenAPI 使用指南](docs/openapi.md) · [OpenAPI 3.1 规范](docs/openapi.yaml)
- [源码构建、架构与自动发布](docs/development.md)
- [插件开发](docs/plugin-dev.md) · [演示插件](examples/ezpanel-demo-plugin/README.md)
- [目录实时保护](internal/hardening/dirguard/README.md)
- [所有版本和下载](https://github.com/mrlihx/ezpanel/releases)

## 许可证

EzPanel 采用 [GPL-3.0](LICENSE)。每个 Release 为对应二进制提供源码归档和第三方依赖许可说明。
