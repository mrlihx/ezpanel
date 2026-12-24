# EzPanel plugin development guide (SDK 1 / Host v1)

[简体中文](plugin-dev.md) · English

The plugin Host API authenticates with the plugin's identity. For external scripts that use a panel API token, see the [OpenAPI guide](openapi.en.md).

A plugin can be `static` (frontend only) or `process` (frontend with a separate backend process). New installations default to an isolated frontend in a sandboxed iframe and, for Linux processes, a separate UID/GID launched through `systemd-run`. Compatibility packages that declare `exec.run` use a different process model. High-risk Host permissions start disabled. Administrators can enable them in the plugin's **Settings → Capabilities**.

Install plugins from sources you trust. Source builds report `0.0.0-dev` (compatibility version `0.0.0`). Published releases use `x.y.z`.

## 1. Quick start

### 1.1 Minimal plugin manifest

A frontend-only manifest uses defaults for `type`, `ui`, `sdkVersion`, `minPanelVersion`, and `permissions`.

```yaml
id: my-static-plugin
name: My static plugin
version: 0.1.0
author: your-name
menu:
  title: My plugin
  icon: AppstoreOutlined
  order: 100
```

The presence of `entry` makes the following a process plugin with a Go backend.

```yaml
id: my-plugin
name: My plugin
version: 0.1.0
author: your-name
homepage: https://example.com
entry:
  linux-amd64: bin/linux-amd64/server
  linux-arm64: bin/linux-arm64/server
menu:
  title: My plugin
  icon: AppstoreOutlined
  order: 100
permissions: [sysinfo.read]
```

For a complete example, see the [demo manifest](../examples/ezpanel-demo-plugin/plugin.yaml).

### 1.2 Build and package

#### Build and package with one command

Run this from the repository root with Go and Node.js 24 LTS installed.

```bash
scripts/build-plugin.sh -f examples/ezpanel-demo-plugin
```

`scripts/build-plugin.sh` writes `<id>-<version>.zip` from the project's standard directories.

1. If `frontend/package.json` exists, it installs missing dependencies and runs `npm run build`.
2. It collects frontend artifacts from the first available directory in this order: `package/web`, `web`, `frontend/dist`.
3. If `server/go.mod` exists, it cross-compiles for each architecture declared in `entry` with `CGO_ENABLED=0`.
4. It uses `scripts/pack-plugin.sh` to validate and write the ZIP.

Use `-f` or `--force` to replace an existing ZIP, `-o <output-path>` to choose the destination, or `--dev` to package only the current platform's binary.

#### Package an existing build

For a backend written in another language or artifacts built in CI, run `scripts/pack-plugin.sh` after producing the artifacts. It validates and packages files without executing code or hooks from the package.

```bash
# 1. Build the frontend (writes package/web/entry.js)
npm --prefix examples/ezpanel-demo-plugin/frontend ci
npm --prefix examples/ezpanel-demo-plugin/frontend run build

# 2. Compile the backend for both Linux architectures
mkdir -p examples/ezpanel-demo-plugin/package/bin/linux-amd64 examples/ezpanel-demo-plugin/package/bin/linux-arm64
(cd examples/ezpanel-demo-plugin/server && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o ../package/bin/linux-amd64/server .)
(cd examples/ezpanel-demo-plugin/server && CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -o ../package/bin/linux-arm64/server .)

# 3. Write the plugin ZIP
cp examples/ezpanel-demo-plugin/plugin.yaml examples/ezpanel-demo-plugin/README.md examples/ezpanel-demo-plugin/package/
scripts/pack-plugin.sh -f examples/ezpanel-demo-plugin/package
```

Packages are limited to 200 MiB compressed, 500 MiB unpacked, 200 MiB per file, and 5,000 files. The ZIP contains `plugin.yaml`, declared entry points, regular files under `web/`, and an optional `README.md`.

### 1.3 Import, upgrade, and start

1. Upload the ZIP under **App store → Tools → Imported app**. The panel inspects its manifest. If the plugin already exists, the panel opens the upgrade flow.
2. Review permissions, risks, and authorization changes. Confirm the installation or upgrade. Newly installed plugins start disabled.
3. Fill in required settings under **Settings → Configuration**, enable necessary permissions under **Capabilities**, and choose resource scopes under **Authorization**. Use **Service → Service control** to start the plugin.

## 2. Manifest reference

The [manifest parser](../internal/plugin/manifest.go) rejects unknown fields, duplicate keys, implicit type conversions, and YAML aliases. Use a string for `env.default`. A static plugin cannot declare a backend entry.

### Identity and runtime fields

| Field | Required | Default | Requirements |
| --- | --- | --- | --- |
| `id` | Yes | — | Matches `^[a-z][a-z0-9-]{2,31}$`. Reserved IDs are `api`, `ui`, `host`, `panel`, and `plugins`. |
| `name` | Yes | — | 1–64 characters |
| `version` | Yes | — | Strict `x.y.z` with no leading zeros or prerelease suffix |
| `description` | No | `""` | Up to 512 characters |
| `author` | No | `""` | Up to 128 characters |
| `homepage` | No | `""` | Clickable author URL using `http://` or `https://` |
| `type` | No | `process` with `entry`, otherwise `static` | `static` or `process` |
| `minPanelVersion` | No | `"0.0.0"` | Strict `x.y.z`. The panel must match the major version and meet the minimum version. |
| `sdkVersion` | No | `1` | Integer `1` |
| `ui` | No | `"web/entry.js"` | An existing `.js` file under `web/` |
| `openMode` | No | `"embed"` | `embed` opens in the panel. `new_tab` opens a browser tab with the sidebar. |
| `entry` | For process plugins | — | Relative paths for `linux-amd64` and `linux-arm64`. ZIP executable bits are unnecessary. |
| `permissions` | No | `[]` | Required Host capabilities in section 4 |
| `fsRoots` | With `fs.*` | `[]` | Allowed root directories for Host file access |
| `execAllow` | With `exec.run` | `[]` | Absolute command paths for compatibility mode. Shells and interpreters cannot act as launchers. |
| `dependencies` | No | `{}` | Up to 20 plugin dependencies and minimum versions, such as `{ shared-storage: "1.2.0" }` |

Frontend isolation is enabled by default, so developers can omit `uiMode`. Administrators can toggle it under **Settings → Service → Service control**. Upgrades and rollbacks preserve their choice. Legacy `settings` values for `modal`, `drawer`, `none`, `width`, and `height` still parse.

### Sidebar and resource menus

```yaml
menu:
  title: Cloud storage tools
  icon: folder
  order: 10
  children:
    - {title: Files, path: files}
    - {title: Sync history, path: history}
permissions: [sites.read, containers.read, databases.read, certificates.read]
resourceActions:
  sites: Inspect site
  containers: Inspect container
  databases: Inspect database
  certificates: Inspect certificate
```

- Omit `children` for a single entry. A submenu accepts up to 16 relative paths. The frontend reads the selected path from `sdk.route`. Menu icons come from the panel's allowlist, with a default for unknown icons.
- Resource menu actions receive `{ kind, id, name, engine }` in `sdk.context?.resource`. For MySQL, PostgreSQL, and MongoDB, `id` is the connection or instance ID and `name` is the database name. For SQLite, `id` is the registered file ID.

### Configuration fields and Linux sandbox

The `env` schema accepts `key` (matching `^[A-Z][A-Z0-9_]{0,63}$`), `label`, a string `default`, `required`, `secret`, `type`, `options`, and `help`. Available types are `text`, `password`, `number`, `boolean`, `select`, `file`, and `directory`. JSON import and export are supported. Exports omit fields marked `secret`.

The sandbox is enabled for process plugins by default. Compatibility-mode plugins declaring `exec.run` cannot declare `sandbox`.

```yaml
sandbox:
  cpuPercent: 100   # 0–1600. An omitted value or 0 defaults to 100 (one core).
  memoryMiB: 256    # 16–16384. Default 256.
  maxProcesses: 64  # 8–1024. Default 64.
  network: loopback # loopback (default) or outbound
```

### Plugin localization

Plugin authors provide translations in `plugin.yaml` under `translations`, with dictionaries for `en` and `zh-CN`. Keys use stable manifest field paths, such as `name`, `menu.title`, and `env.PORT.label`. The panel localizes the plugin name, description, menus, extension labels, job titles, and field help. If an entry is missing, the panel displays the original string.

```yaml
name: Status Helper
description: View service status
menu:
  title: Service status
  icon: Activity
  order: 60
translations:
  zh-CN:
    name: 状态助手
    description: 查看服务运行状态
    menu.title: 服务状态
```

Inside a plugin page, use `sdk.language` to select the plugin's own language pack. Older panels may omit this field, so fall back to the plugin's default language. For submenus use `menu.children.<path>.title`. For job fields use `jobs.<job-id>.params.<key>.label` or `.help`. An option can have a label at `env.<key>.options.<value>`; its stored value stays the same. Older source-text dictionaries still load.

On plugin UI requests made through `sdk.api`, the panel forwards its current language as `Accept-Language`. Use it for backend-generated interface text, including dashboard descriptions and validation errors. Background callbacks do not necessarily have a browser language. Give them a documented default and keep saved user text and raw logs intact.

## 3. Frontend development with PanelSDK

See the [TypeScript definitions](../sdk/ts/panel-sdk.d.ts).

### Build requirements

- Output browser ESM with Vite and use `base: './'`.
- Mark `react`, `react/jsx-runtime`, `react/jsx-dev-runtime`, `react-dom`, `react-dom/client`, `antd`, and `@ant-design/icons` external. The panel shares React 18.3.1, Ant Design 5.29.3, and Ant Design Icons 5.6.1 with plugins.
- Scope styles to `[data-panel-plugin="<id>"]`. An optional `web/entry.css` can provide entry styles. Use package-relative paths for chunks, fonts, and images.
- Clean up timers, subscriptions, and `AbortController` work in effect cleanup. Export `dispose()` if the plugin needs cleanup on unmount.

### SDK reference

| API | Purpose |
| --- | --- |
| `sdk.pluginId` / `sdk.dark` / `sdk.route` | Plugin ID, dark-mode state, and current subroute |
| `sdk.language` | Panel language, when provided by the host |
| `sdk.context` | `siteId`, `filePaths`, and `resource` for the current context |
| `sdk.api<T>(path, init?)` | Call the plugin backend at `/api/*`. Adds session and validation headers, unwraps `data`, accepts `AbortSignal`, and throws a `PanelAPIError` with a `code` on failure. |
| `sdk.navigate(path)` | Navigate within the plugin. Use this instead of setting up a separate `BrowserRouter`. |
| `sdk.pickFile(initialPath?)` / `sdk.pickDirectory(initialPath?)` | Open the panel picker. Cancel returns `null`. |
| `sdk.pickResource(kind)` | Pick an authorized item from `sites`, `containers`, `databases`, `certificates`, or `channels`. |
| `sdk.showTask(taskId)` | Open the panel's task log drawer. |
| `sdk.message` / `sdk.modal` | Ant Design message and modal instances from `App.useApp()` |

Both isolated and embedded frontends use the same SDK. An isolated iframe cannot access the parent DOM or call the panel API directly with `fetch`. Use the SDK for those interactions.

## 4. Go SDK and Host API

The Go SDK module is `github.com/mrlihx/ezpanel/sdk/go` and uses the standard library. Import a published version in the demo or an independent project.

```sh
go get github.com/mrlihx/ezpanel/sdk/go/panelsdk@v1.0.0
```

Go SDK tags use `sdk/go/vX.Y.Z` and are versioned separately from the panel. To try local SDK changes, use `go mod edit -replace github.com/mrlihx/ezpanel/sdk/go=/path/to/ezpanel/sdk/go` temporarily.

This route requires `sysinfo.read`. Register the absolute plugin API path without a method prefix. From the frontend call `sdk.api('/overview')`.

```go
package main

import (
    "encoding/json"
    "errors"
    "log"
    "net/http"

    "github.com/mrlihx/ezpanel/sdk/go/panelsdk"
)

func main() {
    p, err := panelsdk.New()
    if err != nil {
        log.Fatal(err)
    }
    err = p.HandleFunc("/api/overview", func(w http.ResponseWriter, r *http.Request) {
        if r.Method != http.MethodGet {
            w.WriteHeader(http.StatusMethodNotAllowed)
            return
        }

        w.Header().Set("Content-Type", "application/json")
        info, err := p.Host.Sysinfo(r.Context())
        if err != nil {
            var hostErr *panelsdk.APIError
            if errors.As(err, &hostErr) {
                w.WriteHeader(hostErr.Status)
                _ = json.NewEncoder(w).Encode(map[string]any{"code": hostErr.Code, "msg": hostErr.Message})
                return
            }
            w.WriteHeader(http.StatusBadGateway)
            _ = json.NewEncoder(w).Encode(map[string]any{"code": 5000, "msg": "Host API unavailable"})
            return
        }
        _ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": info})
    })
    if err != nil {
        log.Fatal(err)
    }
    if err := p.Run(); err != nil {
        log.Fatal(err)
    }
}
```

### Permission and authorization settings

- `exec.run`, `fs.write`, `databases.restore`, `backups.restore`, `backup.storage`, and `credentials.read` start disabled at install or when first added during an upgrade.
- Administrators can toggle declared permissions under **Settings → Capabilities**. Changes take effect immediately. Disabling a capability also disables related resource scopes, credentials, notifications, events, or task settings under **Authorization**.
- A disabled or undeclared capability returns HTTP 403 and identifies the missing permission. Forward the Host `APIError` to the frontend so users can see which capability they need.

### Runtime limits and lifecycle

- `panelsdk` checks `X-Panel-Proxy-Token` and the plugin and user headers injected by the panel. The panel also provides fixed environment variables. Keep tokens and secret settings out of logs.
- Host API requests are limited to 20 per second with a burst of 20. KV storage allows 1,000 entries and 64 KiB per value. Regular text I/O supports UTF-8 up to 2 MiB, and streamed uploads support up to 100 MiB. Command execution defaults to 30 seconds with a maximum of 300 seconds and 1 MiB total output. Logs retain three 5 MiB files and drop lines over 64 KiB.
- During the health check, only `/host/v1/info` is available. Wait for the plugin to enter `running` before using other Host endpoints.

### Host API permissions

| Permission | Host route under `/host/v1` | Go SDK | Purpose |
| --- | --- | --- | --- |
| `sysinfo.read` | `GET /sysinfo` | `Host.Sysinfo` | CPU, memory, disk, and network overview |
| `fs.read` | `GET /fs/stat`, `list`, `hash`, `read`, `stream` | `Host.FSStat` / `FSList` / `FSHash` / `FSRead` / `FSOpen` / `FSOpenRange` | Read files under `fsRoots`. Streams accept `offset` and `limit` up to 50 MiB per call. Use `FSOpenRange` for larger files. |
| `fs.write` (high risk) | `POST /fs/write`, `mkdir`, `delete`, `PUT /fs/stream` | `Host.FSWrite` / `FSMkdir` / `FSDelete` / `FSUpload` | Write or remove files under `fsRoots` |
| `exec.run` (high risk) | `POST /exec` | `Host.Exec` | Run an allowlisted command in compatibility mode |
| `sites.read` | `GET /resources/sites`, `GET /sites/:id` | `Host.Sites`, `Host.SiteDetail` | List and inspect authorized sites |
| `sites.logs.read` | `GET /sites/:id/logs` | `Host.SiteLogs` | Read the end of an authorized site's log |
| `sites.control` / `sites.restart` | `POST /sites/:id/control`, `restart` | `Host.ControlSite`, `Host.RestartSite` | Start, stop, or restart authorized sites |
| `containers.read` | `GET /resources/containers` | `Host.Containers` | List authorized containers |
| `containers.logs.read` / `metrics.read` | `GET /containers/:id/logs`, `stats` | `Host.ContainerLogs`, `Host.ContainerStats` | Read logs and metrics for authorized containers |
| `containers.control` | `POST /containers/:id/control` | `Host.ControlContainer` | Start, stop, or restart authorized containers |
| `databases.read` | `GET /resources/databases` | `Host.Databases` | Read authorized database instances and connections |
| `databases.backup` | `GET /databases/:id/names`, `POST /databases/:id/backup` | `Host.DatabaseNames`, `CreateDatabaseBackup` | List databases and submit MySQL/MariaDB backups |
| `databases.restore` (high risk) | `GET /databases/:id/backups`, `POST /databases/:id/restore` | `Host.DatabaseBackups`, `RestoreDatabaseBackup` | Restore authorized database backups |
| `certificates.read` / `bind` / `renew` | `GET /resources/certificates`, `POST /sites/:id/certificate`, `POST /certificates/:id/renew` | `Host.Certificates`, `BindSiteCertificate`, `RenewCertificate` | Read, bind, and renew certificates |
| `backups.read` / `create` / `verify` | `GET /resources/backups`, `GET /sites/:id/backups`, `POST /sites/:id/backup`, `verify` | `Host.Backups`, `SiteBackupHistory`, `CreateSiteBackup`, `VerifySiteBackup` | Read, create, and verify website backups |
| `backups.restore` (high risk) | `POST /sites/:id/backups/:backup/restore` | `Host.RestoreSiteBackup` | Restore a website backup while the site is stopped |
| `compose.read` / `deploy` | `GET /resources/compose`, `POST /compose/:name/deploy` | `Host.ComposeProjects`, `DeployCompose` | Read and deploy Compose projects |
| `apps.read` / `control` | `GET /resources/apps`, `GET /apps/:id`, `POST /apps/:id/control` | `Host.Applications`, `AppStatus`, `ControlApp` | Inspect and control panel-managed apps |
| `monitoring.read` | `GET /monitoring/history` | `Host.MonitoringHistory` | Read the last hour of monitoring samples |
| `security.read` / `hardening.scan` | `GET /security`, `POST /security/scan` | `Host.SecurityStatus`, `Host.ScanHardening` | Inspect security status or start a hardening scan |
| `notifications.send` | `POST /notify` | `Host.Notify` | Send a notification through an authorized channel (once per minute) |
| `credentials.read` (high risk) | `GET /credentials/:slot` | `Host.Credential` | Read the plaintext value of a bound credential |
| `services.call` | `POST /services/:id/:name` | `Host.CallService` | Call a service offered by a declared dependency |
| `audit.read` | `GET /audit` | `Host.AuditHistory` | Read this plugin's audit history |
| Plugin state and tasks | `/info`, `/log`, `/kv*`, `/tasks/:id` | `Host.Info` / `Log` / `KV*` / `Task` | Available to process plugins without an extra declaration |

## 5. Jobs, events, and extensions

### 5.1 Scheduled jobs and webhooks

```yaml
permissions: [jobs.run]
jobs:
  - id: backup-audit
    title: Check website backups
    steps: [check-env, run-backup, send-notice] # Optional workflow. Up to 2 min per step and 10 min total.
```

- Register one `p.OnJob(func(ctx context.Context, job panelsdk.JobInvocation) (string, error) { ... })` callback. Dispatch by `job.JobID` and `job.Step`. Use `Host.JobProgress(ctx, job.TaskID, percent, message)` to record progress.
- A job can declare up to eight non-secret fields in `params`. Administrators set its Cron schedule under **Settings → Authorization**.
- For webhooks, set `webhook: true`, grant `jobs.webhook`, and declare a required password field named `WEBHOOK_SECRET` at least 32 bytes long, with no default. Call `POST /plugin-webhooks/<plugin-id>/<job-id>` with `X-Panel-Request: 1`, `X-Ezpanel-Timestamp`, and an HMAC-SHA256 `X-Ezpanel-Signature`. Sign the path, timestamp, and raw body joined by newline characters.

### 5.2 Event subscriptions

```yaml
permissions: [events.subscribe, backups.read]
events: [site.backup.finished]
```

Receive events with `p.OnEvent(func(ctx context.Context, event panelsdk.Event) error { ... })`. Deduplicate by `event.ID`. Each delivery has a 10-second timeout, up to five retries, and seven days of history.

| Event | Trigger | Required permission |
| --- | --- | --- |
| `site.backup.finished` | Site backup finished | `backups.read` |
| `certificate.renewal.finished` | Certificate renewal finished | `certificates.read` |
| `site.project.finished` | Node.js, Python, or autostart project task finished | `sites.read` |
| `compose.task.finished` | Compose task finished | `compose.read` |
| `database.backup.finished` | MySQL/MariaDB backup finished | `databases.backup` |

### 5.3 UI extension points

- **Site settings.** Declare `sites.read` and `siteAction: { title: "Check backups", embed: true }` to add an embedded settings tab. The frontend gets the site ID from `sdk.context?.siteId`.
- **File menu.** Declare `fs.read`, `fsRoots`, and `fileAction: { title: "Inspect files", multiple: true }`. Read the selected paths from `sdk.context?.filePaths`.
- **Dashboard card.** Declare `dashboard.widget` and `dashboard: { title: "File checks" }`. The panel requests `GET /api/dashboard` every 60 seconds. Return `{code: 0, data: {value, description}}`.

### 5.4 Providers, services, and hooks

- **Backup storage** (high-risk `backup.storage` with `backupProvider`). Implement `panelsdk.BackupStorage` (`Test`, `Upload`, `Open`, `Delete`) and register it with `p.OnBackupStorage`. `Upload` receives an archive stream and a `Key` relative to the channel root. When the object is missing, return `fs.ErrNotExist` from `Open` so the panel can distinguish a missing backup from a storage access failure.
- **Notifications** (`notifications.provider` and `notificationProvider`). Receive `ProviderNotice` in `p.OnNotification` and deliver it within 15 seconds.
- **ACME DNS** (`acme.dns` and `dnsProvider`). Implement TXT record `present` and `remove` in `p.OnDNSChange`.
- **External credentials** (high-risk `credentials.read` and `credentialSlots`). Read the value bound to a slot with `Host.Credential(ctx, slot)`.
- **OIDC single sign-on** (`ssoProvider: { title: "..." }`, available to static plugins as well). Configure the issuer and client secret in the panel's single sign-on settings.
- **Plugin services.** Providers declare `services.provide` and `services`, then register `p.OnService`. Callers declare `services.call` and `dependencies`, then use `Host.CallService`. Requests are limited to 16 KiB and responses to 32 KiB, with a 20-second timeout.
- **Custom monitoring checks** (`monitoring.provide` and `checks`). Register a `p.OnMonitorCheck` callback with a 10-second timeout.
- **Compose deployment hooks** (`deployment.hooks`). Register `p.OnDeployment`. The panel invokes hooks in plugin ID order before and after deployment. A failed pre-deployment hook stops deployment. Each call has a 10-second timeout.

## 6. Signing and troubleshooting

### Optional offline Ed25519 signing

The administrator can install the public key at `plugins/.trusted-keys/<plugin-id>.pub` under the panel installation directory. Use permissions `0700` for the directory and `0600` for the key. The publisher can generate the 64-byte signature as follows.

```bash
openssl genpkey -algorithm Ed25519 -out signing.key
openssl pkey -in signing.key -pubout -out my-plugin.pub
openssl dgst -sha256 -binary -out my-plugin.digest my-plugin.zip
openssl pkeyutl -sign -rawin -inkey signing.key -in my-plugin.digest -out my-plugin.sig
```

### Troubleshooting

| Symptom | What to check |
| --- | --- |
| Invalid manifest, unknown fields, or duplicate keys | Check for unsupported fields, duplicated keys, or numeric or Boolean values in `env.default`. Quote the default to make it a string. |
| Missing entry for this architecture | Release ZIPs need entries for `linux-amd64` and `linux-arm64`. For a local-only build, use `--dev`. |
| Isolated plugin declares a privileged command | A manifest with `sandbox` cannot use `exec.run` or `execAllow`. Run the required program inside the plugin process environment. |
| Missing permission at runtime | Enable the relevant permission under **Settings → Capabilities**. High-risk permissions start disabled. |
| An authorization option cannot be selected or saved | Enable its required permission under **Settings → Capabilities** first. |
| Restore a previous version | Use **Settings → Service → Service control → Restore previous version**. The panel keeps one complete snapshot of the package, settings, KV, and private data. |
