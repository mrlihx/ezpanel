# Development and builds

[简体中文](development.md) · English

## Local development

Use Go `1.27.4+` and Node.js 24 LTS. The frontend requires Node.js `>=24.22.1 <25`.

```bash
# Initialize a development panel interactively under .dev-panel/
make init-dev

# Start the development backend and Vite dev server (http://127.0.0.1:5173 by default)
make dev

# Run Go vet, ESLint with no warnings, and Prettier checks
make lint

# Run Go unit tests
make test

# Build Linux amd64 and arm64 development binaries with SHA256SUMS in dist/
make build

# Build both architectures with release version metadata
make build VERSION=0.2.4 RELEASE_TAG=v0.2.4
```

Before visiting the Vite server for the first time, open the panel security entry printed by `make init-dev` in the same browser. This sets the entry cookie.

`make frontend` runs `npm run build` for TypeScript checks, Vite bundling, and static asset precompression. Go embeds `web/dist/`. The panel serves gzip or uncompressed content according to client support. For a standard static preview without the precompression step, install the dependencies in `web/` and run `npm exec -- vite build`.

To build a single architecture, build the frontend with the repository's Node 24 version and compile the target binary. For example, build Linux amd64 version `0.2.4`:

```bash
make frontend
mkdir -p dist/amd64
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath \
  -tags "nomsgpack remote_catalog" \
  -ldflags "-s -w -X ezpanel/internal/version.Version=0.2.4 -X ezpanel/internal/version.ReleaseTag=v0.2.4" \
  -o dist/amd64/ezpanel-linux-amd64 ./cmd/ezpanel
(cd dist/amd64 && sha256sum ezpanel-linux-amd64 > SHA256SUMS)
```

On macOS, use `shasum -a 256` in place of `sha256sum` to generate the checksum manifest. On Linux amd64, use `dist/amd64/ezpanel-linux-amd64 version` and `dist/amd64/ezpanel-linux-amd64 version --tag` to check the version and release tag. The example writes the single-architecture binary and manifest to `dist/amd64/`. Builds that use `remote_catalog` load application templates from the signed catalog. For a local build with bundled templates, run `make build VERSION=0.2.4`. The automated workflow below packages and signs official releases.

### Validate a change

- Run `make lint` and `make test` from the repository root for panel code. Run `npm run build` in `web/` to check TypeScript, code splitting, and the production frontend build.
- The plugin SDK and demo each have their own Go module. Run `go test ./...` separately in `sdk/go/` or `examples/ezpanel-demo-plugin/server/` when changing them. The demo uses the published SDK version in its own module.
- For documentation changes, check the bilingual counterparts, relative links, anchors, and screenshot paths. Use `docs/screenshots/zh-CN/` for Simplified Chinese screenshots and `docs/screenshots/en/` for English screenshots. Use the same filename for both versions of a page.

## Development VM and API documentation

Run `make dev` for local development. If the workspace has a configured Ubuntu development VM, run `scripts/dev-vm.sh refresh` to build and refresh that panel. The script checks active jobs and saves a snapshot before replacement. The script, SSH target, and service configuration are provided by each development environment.

The main program registers the HTTP modules. Route permissions apply to both signed-in sessions and API tokens. The [OpenAPI specification](openapi.en.yaml) covers endpoints used by external automation. When editing those endpoints, check methods, paths, module permissions, parameters, and response schemas. The plugin Host API at `/host/v1` and MCP on its own port follow separate protocols. Replication orchestration, file transfers, and node proxying use internal panel routes. See the [multi-node guide](multi-node.en.md) for panel workflows.

## Plugin development

EzPanel provides Go and TypeScript SDKs, plus an example project. Use a ZIP package to install or manage a plugin from the panel.

- [Plugin development guide](plugin-dev.en.md)
- [SDK source](../sdk/)
- [Demo plugin](../examples/ezpanel-demo-plugin/README.en.md)
- Packaging scripts `scripts/build-plugin.sh` and `scripts/pack-plugin.sh`

## UI and log localization

The frontend and Go backend use language packs under `web/src/i18n` and `internal/localize`, respectively. Give each new message a stable code and add the same code to both language packs. Use `{0}`, `{1}`, and so on for arguments. Keep the code when editing the copy.

Render frontend messages with `t(code, ...args)`. Create Go application errors with `localize.Error` or `localize.Wrap`, then use `response.FailEvent` or `response.FailError` for API responses. Use `log.Event(localize.New(code, ...args))` for panel task events and `log.Line` for command output. Historical views, live streams, and exports render events in the selected language. Older text logs remain readable.

## Architecture

```mermaid
flowchart TB
    Browser["Web browser<br/>React 18 + Ant Design 5 + Vite 8"]
    Proxy["Optional reverse proxy / native TLS"]
    Server["EzPanel service (Go 1.27 + Gin)<br/>Embedded web/dist assets"]

    subgraph Core["Core (internal/)"]
        Auth["Authentication and security<br/>JWT / security entry / SourceGuard / AES-GCM"]
        Store["Storage<br/>SQLite (GORM) + JSONL audit logs"]
        Task["Asynchronous task engine<br/>Locks / task logs / SSE"]
        PkgMgr["App and container management<br/>Docker Engine / host tools"]
        Plugin["Plugin host<br/>Process supervision / reverse proxy"]
    end

    subgraph Runtime["Host runtime"]
        Docker["Docker Engine<br/>OpenResty / PHP / MySQL / PostgreSQL / MongoDB / Redis / runtimes"]
        Host["Linux services<br/>nftables / systemd / SSH / Fail2ban / Cron"]
    end

    Agent["External MCP client"] -->|"Dedicated port /mcp"| Server
    Browser -->|HTTPS / WSS / SSE| Proxy --> Server
    Server --> Auth & Store & Task & PkgMgr & Plugin
    PkgMgr -->|Unix socket| Docker
    Server -->|Controlled command execution| Host
```

### Technology stack

| Layer | Technology | Role |
| --- | --- | --- |
| Backend | Go 1.27, Gin 1.12 | Single service binary with embedded frontend assets |
| Storage | SQLite (`glebarez/sqlite` and GORM), JSONL | Pure Go without CGO. Sensitive credentials use AES-GCM. |
| Real-time communication | Gorilla WebSocket, Server-Sent Events (SSE) | Terminal sessions, system monitoring, and live task logs |
| IP geolocation | ip2region and MaxMind DB (MMDB) | Periodically updated offline lookup for public and private addresses |
| Frontend | React 18, TypeScript 5.9, Vite 8 | Client-side routing and code splitting |
| UI and visualization | Ant Design 5, Lucide Icons, ECharts 6 | Light and dark themes with responsive layout |
| Specialized components | Monaco Editor, xterm.js 6, TanStack Query 5, Zustand 5 | Code editing, web terminal, server state, and cache management |

## Source tree and runtime directories

### Source tree

```text
.
├── cmd/
│   ├── catalog-pack/     # Signed app catalog and template packaging CLI
│   ├── ezpanel/          # Panel service and CLI, including recovery and upgrade checks
│   └── plugin-pack/      # Plugin packaging CLI
├── internal/
│   ├── auth/             # Sessions, security entry, Origin/SourceGuard, audit records
│   ├── catalog/          # App catalog sync and signature verification
│   ├── config/           # Configuration loading and reloads
│   ├── eventstream/      # Server-sent event streams
│   ├── executor/         # Controlled execution of host commands
│   ├── geoip/            # Offline IPv4 and IPv6 geolocation and updates
│   ├── hardening/        # System hardening and directory protection
│   ├── localize/         # Bilingual message encoding and request-scoped rendering
│   ├── logview/          # Log reading, pagination, and search
│   ├── pathsafe/         # Filesystem boundary validation
│   ├── pkgmgr/           # Container apps, database instances, upgrades, host tools
│   ├── plugin/           # Plugin installation, process isolation, and proxy routes
│   ├── response/         # Shared API response format and error codes
│   ├── server/           # HTTP and TLS listeners and route registration
│   ├── store/            # SQLite schema, GORM models, encryption, and JSONL audit logs
│   ├── task/             # Background task queue, resource locks, and live logs
│   ├── version/          # Build versions and release tags
│   └── module/           # Feature modules, including websites, Docker, databases, MCP, and WAF
├── web/                  # Frontend. go:embed includes web/dist in the service binary.
├── sdk/                  # Go and TypeScript plugin SDKs
├── examples/             # Example plugins
├── scripts/              # Installer, upgrades, rollback, uninstall, and plugin packaging
├── docs/                 # Operations, development, plugin, and OpenAPI documentation
├── Makefile              # Development, build, lint, and test targets
└── LICENSE               # GNU GPL-3.0
```

### Production layout

```text
/usr/local/bin/ezpanel    # Panel binary and CLI
/opt/ezpanel/             # Default installation root. Override with --install-dir.
├── apps/                 # Container app and database configuration and persistent data
├── log/                  # Panel audit, WAF, and managed application logs
├── data/                 # Private data (0700), including config.yaml, panel.db, Compose, and geolocation
├── plugins/              # Installed plugins
├── tmp/                  # Temporary files. Excluded from upgrade snapshots.
├── trash/                # File and database trash. Excluded from upgrade snapshots.
└── .snapshots/           # Upgrade and rollback snapshots (0700)
```

The default website root is `/www/wwwroot`. Site access logs default to `/www/wwwlogs` and local backups to `/www/backup`. Panel-managed applications keep their settings and data per instance. App store Compose projects live under `data/docker-compose/` inside the installation root. See [backup coverage](operations.en.md#backup-coverage-notifications-and-credentials) before moving a system.

## Automated releases

GitHub Actions checks changes on `main` and pull requests and builds Linux amd64 and arm64 artifacts. Pushing a `vX.Y.Z` tag sets the binary version and creates a signed release. Use `vX.Y.Z-rN` for a revision of the same version. The program still reports `X.Y.Z`.

Release assets include corresponding source, the project license, and notices for Go and frontend dependencies. The release workflow uses a repository-scoped signing key. Branch and pull-request builds receive no signing key.
