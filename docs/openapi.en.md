# EzPanel OpenAPI

[简体中文](openapi.md) · English

[Download the OpenAPI 3.1 specification](openapi.en.yaml). Import it into Swagger UI, Postman, or another tool that supports OpenAPI 3.1. Set the server URL to your panel's origin, such as `https://panel.example.com` or `https://panel.example.com:18081`.

## Create a token and make a request

1. Sign in and open **Settings → Basic settings → API tokens**. Create a token with the modules and expiration you need. Copy the token when it is displayed.
2. Send `Authorization: Bearer <token>`. API paths begin with `/api/`. The random security entry used for sign-in is omitted from API paths.
3. The account and the token must both grant the requested permission. Requests fail when the account is disabled or the token expires or is revoked. For a JSON body, send `Content-Type: application/json`.

The example reads a token with the `ezp_` prefix from an environment variable. Listing sites requires the `website` permission.

```bash
curl --fail-with-body -sS \
  -H "Authorization: Bearer ${EZPANEL_API_TOKEN}" \
  'https://panel.example.com/api/websites?page=1&page_size=20'
```

When using a reverse proxy, forward the Authorization header and use the scheme and hostname configured in EzPanel. The panel still checks the HTTP origin. See [TLS and reverse proxy](operations.en.md#tls-and-reverse-proxy).

## API coverage

The specification lists commonly used endpoints. Operations marked `x-ezpanel-admin-session` require an administrator signed in through the panel. The `x-ezpanel-module` extension identifies module permissions. Task requests also check the module that created the task. Grant the permissions needed for the lists, logs, and tasks your integration uses.

| Module | Coverage |
| --- | --- |
| Websites, domains, certificates, and monitoring | List and inspect sites, start and stop them, list hosted domains, read certificate metadata, and view monitoring statistics |
| Databases and backups | MySQL connections and databases, PostgreSQL instances and databases, backup destinations, records, and manual site backups |
| Docker, applications, and plugins | Containers, Compose projects, app store and database selection, deployment and retry, panel application catalog, and installed plugins |
| Files, firewall, and WAF | Directory listing, firewall rule listing, and WAF overview |
| Scheduled tasks, availability checks, and audit logs | Run schedules, preview Cron expressions, list probe targets, and query operation audit logs. Shell and directory backup tasks require an administrator session. |
| System, multi-node, and tasks | System summary, managed node list, asynchronous tasks, and paginated logs |

### Module permission identifiers

API tokens and sub-accounts use the following 21 canonical module permission identifiers (`*` grants all modules permitted by the user role; legacy aliases `software` → `apps`, `toolbox` → `tools`, and `site-monitor` → `sitemonitor` are normalized automatically):

`website`, `domain`, `database`, `docker`, `file`, `waf`, `sitemonitor`, `security`, `apps`, `cron`, `terminal`, `tools`, `oplog`, `settings`, `backup`, `certificate`, `alerts`, `phpmyadmin`, `plugins`, `sysinfo`, `node`.

### Multi-node proxy query parameter (`_node`)

To target an online managed node through the controller, append `?_node=<nodeId>` to a supported `/api/...` endpoint (omitting `_node` or passing `local` targets the local controller). Both the account and the API token must grant `node` **and** the target endpoint's module permission. Operations marked `x-ezpanel-admin-session` still require an interactive administrator panel session and cannot be invoked with an API token. Controller-only routes (`/api/auth/*`, `/api/nodes/*`, `/api/node-agent/*`) always run on the local panel.

Use the panel for interactive operations. MCP uses a dedicated port and its own credentials. See [MCP on a dedicated port](operations.en.md#mcp-on-a-dedicated-port). Plugins use the [Host API](plugin-dev.en.md#4-go-sdk-and-host-api) to access host capabilities.

Node registration, batch operations, file transfer, and database replication orchestration require an administrator panel session on the controller. Use the workflows in the [multi-node guide](multi-node.en.md).

`GET /api/backups/storages` lists local storage and available remote targets, including enabled S3 and WebDAV channels. Each entry returns `id` and `name`. Configure channels in the panel's backup settings and select remote targets in scheduled jobs. Manual site backups write to local storage.

## Responses and asynchronous tasks

JSON responses use `{ "code": 0, "msg": "ok", "data": … }`. On failure, `data` is `null`. Common HTTP statuses are `400` for invalid parameters, `401` for invalid credentials, `403` for permission or origin failures, `404` for missing resources, `409` for a conflict, and `429` for rate limiting. Most list requests use `page` and `page_size`. Limits are listed per endpoint in the specification.

A response with `data.taskId` means a task was submitted. Use `GET /api/tasks/{taskId}` for its status and logs and the returned `nextOffset` to read later lines. A manual run of a scheduled task returns `data.runId`. Look it up in the run history for that schedule.

Replace `TASK_ID` with the ID from the submission response. Start at `offset=0` and use each response's `data.nextOffset` in the next request. Read `data.status` to determine whether the task has finished. The terminal states are `success`, `failed`, and `interrupted`.

```bash
curl --fail-with-body -sS \
  -H "Authorization: Bearer ${EZPANEL_API_TOKEN}" \
  -H "Accept-Language: en" \
  'https://panel.example.com/api/tasks/TASK_ID?offset=0&limit=200'
```

Send `Accept-Language: en` or `Accept-Language: zh-CN` for panel-generated messages and job events. Command output retains its original text. Use status and error codes for programmatic decisions.

Treat API tokens, exported MCP connection instructions, and database passwords used for deployments as secrets. Keep them in a credential store and redact them in logs, repositories, and support tickets.

## Website monitoring pagination API v2

The `sites`, `visitors`, `spiders/logs`, `spiders/urls`, `logs/error`, `logs/access`, and `logs/slow` endpoints are available at `GET /api/v2/site-monitor/<path>`. Permissions, filters, record fields, and the scope of statistics follow the original endpoints. Use `page` and `page_size` to request up to 100 records per page. The response contains `data.list` and `data.total`.

JSON error responses include a stable `error` event code, such as `api.page.size_limit`. Use it for programmatic handling and display `msg` to users. The original `/api/site-monitor/` routes retain their response formats.
