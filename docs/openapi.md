# EzPanel OpenAPI

简体中文 · [English](openapi.en.md)

[下载 OpenAPI 3.1 规范](openapi.yaml)。可导入 Swagger UI、Postman 等支持 OpenAPI 3.1 的工具，服务器地址填写当前面板的完整来源地址，例如 `https://panel.example.com` 或 `https://panel.example.com:18081`。

## 创建令牌与调用

1. 登录面板，进入「设置 → 基本设置 → API 令牌」，创建令牌时选择所需模块和有效期。复制创建时返回的明文。
2. 调用时发送 `Authorization: Bearer <令牌>`。路径从 `/api/` 开始，面板登录的随机安全入口无需拼在 API 路径前。
3. 令牌权限取账号权限和令牌范围的交集。账号被停用、令牌到期或吊销后，调用会失效。带 JSON 的请求须使用 `Content-Type: application/json`。

以下示例从环境变量读取令牌，令牌包含 `ezp_` 前缀。站点列表需要 `website` 权限。

```bash
curl --fail-with-body -sS \
  -H "Authorization: Bearer ${EZPANEL_API_TOKEN}" \
  'https://panel.example.com/api/websites?page=1&page_size=20'
```

经过反向代理时，请转发 Authorization，并使用和面板配置匹配的协议与域名。HTTP 来源校验仍适用，代理配置参见 [TLS 与反向代理](operations.md#tls-与反向代理)。

## 接口范围

规范列出了常用业务接口。标记为 `x-ezpanel-admin-session` 的操作需要管理员通过面板登录使用，API 令牌不适用。各操作的 `x-ezpanel-module` 标记所需权限，任务查询另外按任务来源校验。取消息日志、检索列表和提交业务任务时，按调用所需功能授权。

| 模块 | 主要内容 |
| --- | --- |
| 网站、域名、证书与站点监控 | 网站列表、详情、启停、托管域名列表、证书元数据、站点监控概览与 v2 分页 |
| 数据库与备份 | MySQL 连接及库、PostgreSQL 实例及库、备份目标列表、记录和手动站点备份 |
| Docker、应用与插件 | 容器和 Compose 项目、应用商店及数据库选择、部署和重试、应用目录、已安装插件列表 |
| 文件、防火墙与 WAF | 文件列表、防火墙规则查询、WAF 概览 |
| 计划任务、告警与审计 | 运行计划任务、预览 Cron 表达式、查看拨测目标、审计日志分页查询。Shell 和目录备份任务要求管理员会话 |
| 系统概况、多机与任务 | 系统摘要、多机节点列表、异步任务及日志分页 |

### 模块权限标识枚举

创建 API 令牌或配置子账号权限时，共支持以下 21 个标准模块权限标识（`*` 表示全部已授权模块；兼容别名 `software` → `apps`、`toolbox` → `tools`、`site-monitor` → `sitemonitor`）：

`website`、`domain`、`database`、`docker`、`file`、`waf`、`sitemonitor`、`security`、`apps`、`cron`、`terminal`、`tools`、`oplog`、`settings`、`backup`、`certificate`、`alerts`、`phpmyadmin`、`plugins`、`sysinfo`、`node`。

### 多节点代理查询参数 `_node`

对已接入且在线的受管节点发起业务接口调用时，可在请求 URL 上附加查询参数 `?_node=<节点ID>`（省略或传 `local` 表示主控本机）。调用方令牌与账号需**同时具备 `node` 权限和目标接口所属模块权限**；管理员专用操作（标记 `x-ezpanel-admin-session`）仍需主控端管理员面板会话，不能通过 API 令牌绕过。`/api/auth/*`、`/api/nodes/*`、`/api/node-agent/*` 等主控本地路由始终在本机执行，不转发到远端节点。

交互式操作在面板中完成。MCP 使用独立端口和 MCP 凭据，参见 [MCP 配置](operations.md#mcp-独立端口)。插件访问宿主功能使用 [插件 Host API](plugin-dev.md#4-go-sdk-与-host-api)。

多机管理中心的节点接入、批量运维、文件互传和数据库主从编排需要在主控端使用管理员面板会话，面板 API 令牌不能代替该会话。请按[多机管理指南](multi-node.md)操作。

`GET /api/backups/storages` 返回本地存储和可用的远端目标，包括已启用的 S3、WebDAV 等渠道。每项只返回 `id` 和 `name`。在面板备份设置维护渠道，在计划任务中选择远端目标。手动站点备份写入本地。

## 响应与异步任务

JSON 接口使用 `{ "code": 0, "msg": "ok", "data": … }`，失败时 `data` 为 `null`。常见 HTTP 状态包括 `400` 参数有误、`401` 令牌无效、`403` 权限或请求来源不匹配、`404` 资源不存在、`409` 资源冲突和 `429` 超过频率限制。列表查询一般使用 `page` 与 `page_size`，各接口上限见规范。

返回 `data.taskId` 表示任务已提交。可通过 `GET /api/tasks/{taskId}` 读取状态及日志，使用响应中的 `nextOffset` 增量读取。计划任务的手动运行使用 `data.runId`，可在该计划任务的运行历史中查询。

调用任务详情时，将 `TASK_ID` 换成提交响应中的 ID。首次读取使用 `offset=0`，后续把上一页的 `data.nextOffset` 作为新的 `offset`。根据 `data.status` 判断任务是否结束，`running` 表示仍在执行，`success`、`failed` 与 `interrupted` 表示最终状态。

```bash
curl --fail-with-body -sS \
  -H "Authorization: Bearer ${EZPANEL_API_TOKEN}" \
  -H "Accept-Language: zh-CN" \
  'https://panel.example.com/api/tasks/TASK_ID?offset=0&limit=200'
```

可用 `Accept-Language: zh-CN` 或 `Accept-Language: en` 指定面板生成的提示和任务事件语言。命令输出保留原文。程序应读取响应中的状态与错误码。

一次性展示的 API 令牌、MCP 接入说明和部署用数据库密码都属于敏感信息。请存入凭据存储，在日志、脚本仓库和工单中使用掩码。

## 网站监控分页接口 v2

网站监控的 `sites`、`visitors`、`spiders/logs`、`spiders/urls`、`logs/error`、`logs/access` 和 `logs/slow` 提供 `GET /api/v2/site-monitor/<路径>`。沿用原接口的权限、筛选、记录字段和统计范围。分页统一使用 `page` 和 `page_size`。每页最多 100 条，响应的 `data` 包含 `list` 和 `total`。

JSON 失败响应额外提供 `error` 事件码，例如 `api.page.size_limit`。程序可根据该字段处理失败，`msg` 用于展示。原 `/api/site-monitor/` 路径继续返回各接口原有的字段和结构。
