# EzPanel demo plugin

[简体中文](README.md) · English

- Plugin ID `ezpanel-demo-plugin`
- Version `0.2.2`
- The UI follows the panel’s Simplified Chinese or English setting and defaults to Simplified Chinese on older panels that omit the language. Custom content and raw runtime logs retain their original text.
- Author EzPanel, [project homepage](https://github.com/mrlihx/ezpanel)

This demo for **EzPanel SDK 1 / Host v1** shows the manifest, an isolated frontend, the Linux systemd sandbox, Host API calls, callbacks, app store settings, and extension providers.

The demo uses an isolated page. The panel can open it in the sidebar layout or in a new tab. The demo shows how to keep the same plugin route and context when navigating between its views.

## What the demo covers

| Area | Features | Source |
| --- | --- | --- |
| Manifest and runtime | Isolated UI, `homepage`, embedded or new-tab mode, Linux `sandbox` (CPU, memory, process count, loopback), and nested menus | `plugin.yaml` |
| Configuration fields | `text`, `password` (`secret: true`), `number`, `boolean`, `select`, `file`, and `directory` | `plugin.yaml`, `server/main.go` |
| Frontend PanelSDK | `sdk.api` with `AbortSignal` and binary bodies, `sdk.navigate`, context, resource and file pickers, task logs, messages, dialogs, dark mode, lazy loading, and `dispose()` | `frontend/src/entry.tsx`, `frontend/src/views/` |
| UI extensions | Dashboard card (`GET /api/dashboard`), an embedded site settings tab, multi-select file menus, and resource menus for sites, containers, databases, and certificates | `plugin.yaml`, `server/handlers_core.go` |
| Core Host features | `Host.Info`, `Host.KV*` (List/Get/Set/Delete), `Host.Log`, `Host.Sysinfo` (including system load and disk usage), and an hour of monitoring history | `server/handlers_core.go`, `frontend/src/views/OverviewView.tsx` |
| Resource management | Site details, logs, lifecycle, and backups. Container logs, metrics, and lifecycle. Database name listing, backups, and restore. Certificate binding, HTTPS redirects, and renewal. Compose deployment. System application status and lifecycle. | `server/handlers_resources.go`, `frontend/src/views/ResourcesView.tsx` |
| Controlled filesystem | `FSList`, `FSStat`, `FSHash`, `FSRead`, `FSWrite`, `FSMkdir`, `FSDelete`, `FSOpen`, `FSUpload`, scoped to `fsRoots: [/tmp]` | `server/handlers_files.go`, `frontend/src/views/FilesView.tsx` |
| Jobs and webhooks | The parameterized `quick-inspect` job, the multi-step `staged-workflow`, `Host.JobProgress`, and HMAC-SHA256 webhooks with replay protection | `server/main.go`, `frontend/src/views/AutomationView.tsx` |
| Events and notifications | All five event types through `p.OnEvent`, deduplication by `event.ID`, and `Host.Notify` | `server/state.go`, `server/main.go` |
| Providers and hooks | Backup storage, notifications, ACME DNS, Compose deployment hooks, custom monitoring probes, and an OIDC sign-in provider | `server/storage.go`, `server/main.go`, `frontend/src/views/ProvidersView.tsx` |
| Credentials, security, and audit | `Host.Credential` with a redacted fingerprint in the UI, `Host.SecurityStatus`, `Host.ScanHardening`, `Host.AuditHistory`, and `Host.Task` | `server/handlers_extensions.go`, `frontend/src/views/SecurityView.tsx` |
| Plugin-to-plugin services | `services.provide` for `echo-service` and `summary-service`, plus `p.OnService` | `server/main.go` |

New Linux process plugins run in a sandbox by default. Compatibility-mode `exec.run` and `execAllow` are mutually exclusive with an explicit `sandbox`. The demo uses the sandbox and leaves out `exec.run`.

## Build and package

Run this command in the demo directory.

```bash
./build.sh
```

1. The script installs frontend dependencies and runs `tsc --noEmit && vite build`. React, React DOM, Ant Design, and Ant Design Icons are shared with the panel and marked external.
2. It cross-compiles static Linux amd64 and arm64 binaries.
3. It runs the repository's `scripts/pack-plugin.sh`, which validates the manifest and files with `internal/plugin.ReadManifest`, and writes `ezpanel-demo-plugin-0.2.2.zip`.

## Install and use the plugin

1. **App store → Tools → Imported app.** Upload `ezpanel-demo-plugin-0.2.2.zip`. Review the permissions, risks, and sandbox scope before installing.
2. **Settings → Service.** Inspect status, version, plugin ID, and homepage. Start, stop, restart, update, or uninstall the plugin.
3. **Settings → Configuration.** Fill in the required `WEBHOOK_SECRET` with at least 32 random bytes, for example the output of `openssl rand -hex 32`. The other fields demonstrate all seven configuration types. Settings support JSON import and export.
4. **Settings → Authorization.** Choose no access, all resources, or specific resources for sites, containers, databases, certificates, Compose, and system apps. Select notification channels and bind a credential to `demo-api-key`. Choose event subscriptions and configure or run `quick-inspect` and `staged-workflow`.
5. **Settings → Capabilities / Logs.** Review the permission matrix under Capabilities. View live, redacted backend output under Logs.
6. Trigger the example webhook with the following request.

```bash
TS=$(date +%s)
PATH_STR="/plugin-webhooks/ezpanel-demo-plugin/staged-workflow"
BODY='{"params":{"NOTE":"webhook-test"}}'
SIG=$(printf '%s\n%s\n%s' "$PATH_STR" "$TS" "$BODY" | openssl dgst -sha256 -hmac "$WEBHOOK_SECRET" -hex | awk '{print $NF}')
curl -X POST "https://YOUR_PANEL$PATH_STR" \
  -H "Content-Type: application/json" \
  -H "X-Panel-Request: 1" \
  -H "X-Ezpanel-Timestamp: $TS" \
  -H "X-Ezpanel-Signature: $SIG" \
  -d "$BODY"
```

### Verify language behavior

Open the plugin from **Extensions** in the panel, then switch the panel language under **Settings → Basic settings**. Compare the sidebar menu, plugin tab labels, validation prompts, and overview card. The frontend reads `sdk.language`, the manifest provides translated labels, and the backend uses `Accept-Language` for generated interface text. User-entered greetings, notifications, and logs keep their original content.

## Call a service from another plugin

The demo provides `echo-service` and `summary-service`. A plugin cannot depend on itself. Declare the demo as a dependency in a second plugin, grant `services.call`, and call the service through the Host SDK.

```yaml
dependencies:
  ezpanel-demo-plugin: "0.2.2"
permissions:
  - services.call
```

```go
var out map[string]any
err := p.Host.CallService(ctx, "ezpanel-demo-plugin", "echo-service", map[string]string{"hello": "world"}, &out)
```

## Optional offline signing

```bash
openssl genpkey -algorithm Ed25519 -out signing.key
openssl pkey -in signing.key -pubout -out ezpanel-demo-plugin.pub
openssl dgst -sha256 -binary -out ezpanel-demo-plugin.digest ezpanel-demo-plugin-0.2.2.zip
openssl pkeyutl -sign -rawin -inkey signing.key -in ezpanel-demo-plugin.digest -out ezpanel-demo-plugin.sig
```
