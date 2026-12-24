# Installation and operations

[简体中文](operations.md) · English

This guide describes the current source tree. If an installed release is missing a feature, check the build and the capabilities advertised by the nodes involved.

## Before installing and signing in

For production, use a Linux amd64 or arm64 host running Ubuntu 22.04+ or Debian 12+. Run the [installation command](../README.en.md#install) as root in an interactive terminal. The installer sets up Docker Engine and Compose on first install. Install website runtimes and database instances as needed from the panel app store.

1. Save the full panel URL, administrator username, and initial password displayed after installation. The URL includes a random port and security entry. The initial password appears once. Use `sudo ezpanel info` to find the URL or username and `sudo ezpanel reset-password` if you lose the password.
2. A fresh production install enables the panel-managed system firewall and allows the panel and SSH management ports. If your provider uses a cloud security group or external firewall, allow the required ports there as well.
3. Sign in with the URL provided by the installer. The initial direct connection uses HTTP. For public access, configure a dedicated HTTPS entry as described in [TLS and reverse proxy](#tls-and-reverse-proxy). The panel management port and website HTTP/HTTPS ports are configured independently.

### Installation troubleshooting

- **Docker installation fails.** On APT-based systems the installer refreshes package indexes and prefers the distribution's `docker.io` package. It can configure Docker's official repository for Ubuntu or Debian when needed. Debian 13 may require `docker-cli` separately. If a package has no installation candidate, inspect `apt-cache policy docker.io docker-ce docker-cli` and the output of `apt-get update`. Check both `docker version` and `docker compose version` after installation.
- **The panel fails to start.** Run `systemctl status ezpanel` and `journalctl -u ezpanel -n 100 --no-pager`. For `203/EXEC`, check the service's `ExecStart` path, its target if it is a symlink, executable permissions, and the Linux architecture. Keep the existing installation directory when reinstalling the program, then run `ezpanel ready`.
- **The service is running but the page is unreachable.** Use `ezpanel info` to check the listener, port, and entry path. Check the cloud security group, host firewall, or reverse proxy in the access path. If the installer could not detect a public IP, use the one assigned by your provider.

## Local builds and custom release sources

Run `make build` to build the panel for both supported Linux architectures and generate `SHA256SUMS`. See [Development and builds](development.en.md#local-development) for versioned and amd64-only builds. For the single-architecture example, use `./dist/amd64` in place of `./dist` below. The installer also accepts an HTTPS release directory explicitly trusted by the administrator.

```bash
sudo bash scripts/install.sh install --release-dir ./dist
sudo bash scripts/install.sh install --release-url https://your-release-host/path
```

The installer verifies signatures and SHA-256 checksums for official releases. Local and custom sources use SHA-256 checksums from a manifest that the operator must trust.

## Security model

- **Panel access.** A fresh install listens on `0.0.0.0:<random-port>` and generates a random security entry and a strong password. The password is shown once in the interactive terminal. Use `ezpanel external-access --mode off` to listen on loopback only.
- **Origin and entry checks.** SourceGuard checks browser origins. After the security entry is verified, the panel issues a time-limited `HttpOnly` cookie. Panel APIs and WebSockets require authentication. Public file shares and plugin webhooks use their own access checks.
- **Credential encryption.** Sensitive values such as database passwords, SSH private keys, and private registry credentials are stored encrypted with AES-GCM. Endpoints that display passwords send `Cache-Control: no-store`.
- **Network and filesystem boundaries.** The `pathsafe` package checks file paths and protected directories. URL-based scheduled tasks and remote file downloads cannot access cloud metadata endpoints or the local panel management port. The `nftables` firewall applies `docker_guard` to the default `docker0` bridge, the panel-managed `ezpanel0` bridge, and Compose `br-*` bridges.
- **Administrator sessions.** Local terminals, Docker administration, plugin installation and credentials, shell tasks, and directory backups require an administrator signed in through the browser. Other users can connect to their own remote SSH hosts when authorized.
- **Server files.** Users granted Server files can manage server files from their browser session. Grant this permission only to trusted accounts. Users can change their password under **Settings → Security**.
- **WebDAV.** Create shares under **Files → More → WebDAV**. Each share can use its own domain and port. OpenResty forwards requests to the local panel WebDAV service. Use **SSL settings** to enable HTTPS with a valid certificate already in the panel. Switching updates the links for all shares using that endpoint. Administrators can create writable shares with separate credentials and a default upload limit of 100 MiB. The panel installation, its parent directories, and virtual system directories remain protected. Anonymous shares allow browsing and downloading from eligible public directories.
- **Menu layout.** Hidden items, order, and groups are saved per account. The original administrator inherits the previous global layout.
- **Remote SSH fingerprints.** On first connection or after a key change, the terminal shows the presented fingerprint. Verify it and select **Trust and connect** to store the fingerprint and continue authentication on the same connection.
- **Session isolation.** Browsers scope cookies by hostname. Use a dedicated HTTPS hostname for a public installation to isolate its session from other applications on the same server.
- **Two-factor authentication.** Each administrator has a separate TOTP enrollment. Disabling or replacing it requires a fresh code from the current authenticator.
- **Public file shares.** The website root is available for sharing by default. Add dedicated sharing roots as absolute paths in `shareRoots` in `config.yaml`, then restart the panel. Backups and panel data cannot be shared publicly. New regular files in a shared directory become available through the same link. Archives are limited to 1,000 files and 500 MiB before compression. Recreate legacy links that stored only the path, or links whose target was replaced or turned into a symlink.
- **Session timeout.** Under **Settings → Basic settings**, set an idle timeout of 1–168 hours. Opening the panel and interacting with it renew activity. Background refreshes keep the existing expiration. A sign-in lasts up to 30 days.

## TLS and reverse proxy

### Configuration example

Save this in `/opt/ezpanel/data/config.yaml` with permissions `0600`.

```yaml
listenAddr: 127.0.0.1
port: 18081
publicUrl: https://panel.example.com
trustedProxies:
  - 127.0.0.1/32
# For native TLS, set the certificate chain and key paths.
# Leave these empty if the reverse proxy terminates TLS.
tlsCert: ""
tlsKey: ""
timezone: Asia/Shanghai
```

For an HTTPS reverse proxy, forward `Host`, `X-Forwarded-Host`, `X-Forwarded-Proto`, `X-Forwarded-For`, and the WebSocket `Upgrade` and `Connection` headers. Add only the proxies that are actually used to `trustedProxies`.

## MCP on a dedicated port

In **Settings → MCP**, create credentials, grant the required tools, and start the service. On a new installation, MCP is stopped and has no credentials. Open **View** on a credential to export client setup instructions. **Logs** shows calls made with that credential.

A credential with file-read permission needs one or more absolute directories, one per line. Save the directories to restore file reads for an existing credential. An upgrade rotates legacy single-token credentials still present in the list. Copy their new keys from **View**. Keys found only in the old configuration expire and require a new credential.

The default MCP port is TCP `18765`. If the panel already uses that port and MCP has no explicit port, MCP defaults to `18766`. Use **Edit** next to the port to specify a different number between `1` and `65535`. Changing a running server's port rebinds the listener. If the new port is busy, the old listener stays active. Stopping MCP releases its port.

When started on a non-loopback address, MCP adds an allow rule for its TCP port in the panel-managed firewall. An existing rule keeps its source scope. Port changes and shutdown update or remove only rules added by MCP. If the firewall is off, the rule is saved and the firewall remains off.

- Clients send requests to `/mcp` on the MCP port and authenticate with the MCP credential in a Bearer header. Continue managing credentials, status, and logs in **Settings → MCP**. Update existing clients to use the new address after upgrading, or export the setup instructions again.
- MCP inherits the panel's listen address and, with native TLS, its certificate. If the panel listens on loopback, configure a separate public HTTPS entry on a trusted reverse proxy and forward it to `127.0.0.1:<MCP-port>/mcp`. Preserve Authorization and the original Host. Clients connect to the proxy's HTTPS URL.
- When connecting directly, allow the dedicated port in the firewall and cloud security group as needed. Limit inbound access to trusted networks or clients and use HTTPS across untrusted networks.

The legacy `POST /api/mcp/token/rotate` endpoint is deprecated and remains available to existing clients. Manage separate credentials for new integrations in **Settings → MCP**.

## Common CLI commands

Select `[20] Language` in the CLI menu to switch between English and Simplified Chinese. EzPanel remembers the choice for future CLI sessions. The web panel stores each account’s language separately under **Settings → Basic settings**.

The installer places `ezpanel` at `/usr/local/bin/ezpanel`. The default installation directory is `/opt/ezpanel`, and the configuration and database live in `/opt/ezpanel/data/`. If you use a custom directory, append `--install-dir <path>` to commands that read panel settings.

Run `ezpanel` to open the operations menu. Enter a number and press Enter. Use `?` to show the menu again or `0` to exit. Run it directly as root or use `sudo ezpanel` for administrative operations.

| Purpose | Command |
| --- | --- |
| Show the address, username, and version | `sudo ezpanel info` |
| Check service status | `sudo ezpanel status` |
| Inspect startup errors or follow logs | `sudo ezpanel logs` or `sudo ezpanel logs --follow` |
| Check the security entry and panel readiness | `sudo ezpanel ready` |
| Check for active tasks that would block an upgrade | `sudo ezpanel upgrade-check` |
| Start, stop, or restart the service | `sudo ezpanel start`, `sudo ezpanel stop`, or `sudo ezpanel restart` |
| Change the panel management port | `sudo ezpanel reset-port --port 18080` |
| Regenerate the security entry | `sudo ezpanel reset-entry`. Add `--entry` to choose an entry. |
| Change the administrator username | `sudo ezpanel reset-username --username admin_new` |
| Reset the administrator password and invalidate old sessions | `sudo ezpanel reset-password`. Enter the new password in the terminal. |
| Clear a login lockout for a source IP | `sudo ezpanel unlock-login --ip 192.0.2.10` |
| Recover from system hardening in an emergency | `sudo ezpanel hardening-recover` |
| Show command help | `ezpanel help` or `ezpanel help reset-port` |

Toggle direct external access in the menu, or run `sudo ezpanel external-access --mode on` or `sudo ezpanel external-access --mode off`. Turning it off binds the panel to loopback. The reverse proxy still manages its own public endpoint. If you change the panel port, update the upstream on the proxy or check the cloud security-group rule for direct access.

After five failed password checks from one IP, sign-in from that IP is locked for one hour. Changing the listen address or security entry from the command line briefly stops a running panel and restarts it with the new configuration.

## Where to find common features

| Task | Steps and requirements |
| --- | --- |
| Create a site and bind a certificate | Install OpenResty and any required runtimes in **App store**, then create the site under **Websites**. In SSL settings, choose the domain to configure. Multiple domains can share a certificate that covers all of them. Check coverage before enabling HTTPS redirects. |
| Deploy a Java project | Install Java or Tomcat in **App store → Runtimes** and choose a launch mode under **Websites → Java projects**. Run an executable JAR, such as a Spring Boot application, deploy a WAR on Tomcat, or enter a custom command. |
| Manage a database | Install or manage instances under **App store → Databases**. Open **Databases** to work with engine-specific databases, users, backups, and diagnostics. Containers connected through the panel network can use the database while its host port remains bound to loopback. |
| Manage multiple nodes | Open **Multi-Node Center** from the sidebar node switcher. Run batch operations, set up MySQL or Redis replication, or transfer files between nodes. See the [multi-node guide](multi-node.en.md) for setup and upgrade requirements. |
| Deploy from the Docker app store | In **Docker → App store**, check ports and dependencies. WordPress, Halo, and Nextcloud use a panel-managed MySQL instance. Paperless-ngx uses Redis. Dify and Immich require a dedicated PostgreSQL database with the vector extension and panel-managed Redis. Dify also needs a separate plugin database. Some templates accept a public URL. Configure public reverse proxies and certificates in **Websites**. |
| Troubleshoot a Compose deployment | Check task logs for failed image pulls, port conflicts, or initialization errors. Registered deployments appear in **Compose**. Templates that support retry also offer it in the app store. Verify backups of named volumes and host directories before recreating a project. |
| Share files | Directory links show current contents. New files appear when they meet the share's path restrictions. Directory archives are limited to 1,000 files and 500 MiB before compression. |
| Maintain a server | **Tools** includes disk cleanup, systemd services, hosts, IP settings, time zones, disk mounts, package mirrors, command auditing, and swap. Save and manage commands under **Terminal → Saved commands**, or select them inside a terminal session. |
| Configure alerts and availability checks | In **Settings → Alerts**, configure channels and rules, then open availability checks to see HTTP, TCP, and Ping results. |
| Review system history and try network changes | Open **Tools → System monitoring** to configure retention and scheduled reports. In **Tools → IP Settings**, try network changes and confirm them before the timer expires. The panel attempts to restore the previous configuration on timeout. |
| Choose an IP geolocation database | In **Settings → Basic settings → IP location database**, select a source. Choosing QQWry downloads IPv4 data automatically. The existing database handles IPv6 and requests made during the download. |
| Set up external automation | Create expiring API tokens with module permissions in **Settings** and follow the [OpenAPI guide](openapi.en.md). MCP and plugins use separate authentication. |

### Website runtimes and ports

- **PHP and rewrite rules.** Open **Websites → Project settings** to choose an installed PHP runtime, set the document root, or edit rewrite rules. **Current** in the preset list shows the saved rule. Built-in presets include a `location / { ... }` block. The generated OpenResty configuration indents the rule according to its nesting.
- **Shared document roots.** Sites can use the same directory with their own names and domain bindings. Distinct roots that contain each other are rejected. Site deletion cannot remove a directory another site references. Ownership changes for existing roots apply to the root directory itself. Check the permissions of any subdirectory the application needs to write to.
- **Project port and host port.** Standard managed Go, Python, Node.js, and Java projects have a project port inside the container and a mapped port on the host. The create form preselects a random host port and saves it with the project. You can enter an available port instead. Python projects using the custom command's automatic port detection use the detected upstream.
- **Domain access and direct access.** If a program listens on container address `0.0.0.0:5185` and maps to host port `46769`, the standard reverse proxy connects to `127.0.0.1:46769` on the host. Enable the port access checkbox to publish and allow the host port in the managed firewall. Configure cloud security groups separately. For a port conflict, check host listeners and existing container mappings. For a startup check failure, read the project logs and verify where the application listens and how it responds over HTTP.
- **PHP extension mirrors.** On builds that offer the option, the PHP install form lets you select an APT mirror for the container. By default it uses the base image's sources. A selected mirror is applied when the new PHP environment is built. Registry pulls and host package mirrors are configured separately. A new PHP environment prepares `bcmath`, `sysvsem`, `sockets`, `soap`, `shmop`, `pcntl`, OPcache, `intl`, `gettext`, `gd`, and `ftp` by default, reusing extensions already loaded by the base image.

- **.NET and Bun projects.** Install the runtime in the app store, then select its project type under **Websites** and set the start command and ports. You can also install Cloudflared or Tailscale in the panel app store and complete setup in the application's settings.
- **Site policies and runtime diagnostics.** Use website project settings to manage hotlink protection and traffic limits. OpenResty application settings provide configuration and runtime information. **PHP Info** shows the current PHP CLI environment. FPM pools may have their own settings.

### DNS hosting and certificates

Configure and test a DNS account under **Domains & SSL → DNS Providers**, then register the domain under **Domains** to manage its records. Built-in providers include Cloudflare, Alibaba Cloud, Tencent Cloud DNSPod, Huawei Cloud, Volcengine, and Baidu AI Cloud. Use the credential type shown by the provider form. The domain page also shows WHOIS information. Removing an entry from the panel leaves the provider's DNS records intact.

Use **Domains & SSL → SSL Certificates** to request or manage certificates. Select an available brand and validation method. For automatic DNS validation, use a provider that can manage the target domain. Keep the credential available for renewal.

### Databases and Docker management

- **Databases** shows instances, databases, and accounts by engine. A single instance has lifecycle controls in the toolbar. With multiple instances, open the popover to operate on each instance. MySQL instance settings include live metrics, sessions, slow queries, and parameter settings. PostgreSQL, MongoDB, and Redis have engine-specific interfaces. Register an existing SQLite 3 file or open the read-only SQLite browser from the file list. See [replication connection requirements](multi-node.en.md#replication-connection-requirements) for MySQL and Redis pairing and orchestration.
- **Docker → Containers** shows port mappings, resource use, configuration, and logs, with lifecycle controls. Use the Images, Networks, Volumes, and Registries tabs to manage images, connectivity, persistent storage, and registries. Volume details show a structured view and Docker's raw data.
- **Docker → Compose** manages imported projects and deployments from the app store. Open a project to view its Compose file, environment, containers, and logs. Use the upgrade preview to review services, current images, and candidate images before confirming an upgrade. If a managed Dozzle or Traefik project requires an admin endpoint migration, set an administrator password. The migrated admin endpoint binds to localhost. Docker registries and mirrors control image pulls. Package sources inside a container come from its image or build configuration.

### Files, terminals, and scheduled tasks

- **Files** supports uploads, editing, search, permissions, remote URL downloads, and Git cloning. Use public links for files intended for sharing. Configure **Files → More → WebDAV** for mountable shares or separate authentication. See [File transfer and Send to Node](multi-node.en.md#file-transfer-and-send-to-node) to send files or folders across nodes.
- **Terminal** gives administrators a local terminal. Users can connect to their authorized remote SSH hosts. File transfer uses the target server's SFTP permissions.
- **Scheduled tasks** supports Cron previews, manual runs, and run history. Tasks run in the background and their output is available in the log view. Configure timeouts, retries, and failure alerts per task. You can also remove records in bulk from the run history. The standard panel service runs as root and starts shell scripts with `/bin/bash`. If a script switches user or invokes a container, check directory permissions for the effective user inside that process.

### Backup coverage, notifications, and credentials

- **Backup targets.** Under **Settings → Backup Settings**, add and test a WebDAV, FTP, SFTP, S3-compatible, or supported plugin destination. Enable it and select it in the website, database, or directory backup schedule. Manually created backups write a local file. The schedule controls whether a local copy of a remote backup is retained. Check the type, destination, and timestamp before restoring. Panel upgrade snapshots recover the panel program and data. Back up applications, databases, and volumes separately.
- **S3-compatible storage.** Enter the endpoint, existing bucket, region, Access Key ID, and Secret Access Key. Set an optional prefix such as `ezpanel`. Use `auto` for Cloudflare R2's region. Self-hosted MinIO and RustFS can use path-style addressing as appropriate for the deployment. Alibaba OSS and Tencent COS use virtual-hosted style. Test the channel, then run a backup and review its log.
- **Backup failures and recovery.** Check the run log to distinguish database export, archive creation, and remote upload. If an older WebDAV job reports `file already closed` after uploading, check the remote file and the panel backup record before rerunning it. If a remote upload is pending registration, keep the original endpoint, bucket, and prefix while the panel verifies and registers the remote object. To change locations, add a channel and move the schedules to it. Existing backups can still be accessed through their original channel.
- **Notification channels.** In **Settings → Alerts**, configure email, webhooks, WeCom, DingTalk, Feishu, WeChat ClawBot, or plugin channels. Group bots use their webhook and any required signing secret. ClawBot supports QR code binding. Test delivery before selecting a channel in an alert rule, node alert, or scheduled monitoring report. Review HTTP, TCP, and Ping results in the availability checks.
- **Settings → External credentials** stores API secrets that can be bound to slots declared by plugins. Use separate OpenAPI or MCP credentials for external automation. See [OpenAPI](openapi.en.md) and [plugin authorization](plugin-dev.en.md#permission-and-authorization-settings).

### System monitoring and reports

Under **Tools → System monitoring**, enable long-term monitoring and save the log retention period. The panel samples once per minute. Use the date filters to review CPU, memory, disk, load, and network trends. **Monitoring report** can run daily, every Monday, or on the first of each month. Select an enabled notification channel and set a send time in the time zone shown in the dialog. You can send a test report before saving.

### Log viewing

- Some log windows show a tail from the last 24 hours by default. To view earlier raw logs, open the displayed path in the file manager. Task logs with paginated history can load earlier entries from the top of the view.
### Website monitoring and WAF

- Under **Website monitoring → Website list**, enable data collection for each site and configure its slow-request threshold as needed. Use **Overview** to select a site and date range, then choose charts or a table. Open access, error, or slow-request logs to investigate individual requests.
- Use **WAF → Website protection** to manage per-site policies, and **Global Settings** to choose the operating mode. Monitoring records rule matches. Blocking enforces active rules. Review protection trends in **Security overview**, inspect matches in **WAF logs**, and manage IP rules in the allowlist and denylist.

### CDNs and visitor IPs

- **Website logs and monitoring** use the site's own setting. Update the same switch under **Websites → Project settings → Logs → CDN visitor IP** or **Site Monitoring → Website list**. New sites start with it off. The default header is `X-Forwarded-For`. When enabling the switch, select the header actually written by your proxy.
- **WAF** uses the CDN switch for each site under **WAF → Website protection**. Configure source addresses and headers under **WAF → Global settings → Trusted proxies**. If no custom source addresses are set, WAF shows the selected header as unverified in its logs. When sources are configured, requests that match can use a verified visitor IP in WAF IP rules. Built-in CDN rules continue to use their own address lists.

### App store data directories

Click an app name to open its registry repository or upstream build page. A new container uses the host time zone at deployment. Existing Compose projects continue using their configured time zone after the host changes.

For applications that let you choose a version, the deployment form defaults to `latest` and accepts other tags published by the registry. If a template defaults to a specific release tag, the form shows the exact image it will pull. The selected tag is saved in the new Compose project.

**Installed** shows registered applications, including stopped instances. Select **Manage** to open the Compose project. Existing MinIO instances are still available in **Compose** after MinIO's removal from the store.

When supported, enter the initial account, password, or secret in the deployment form. The web administrator password starts blank and can be generated with **Random**. Forms that require a public or private host IPv4 address prefill the detected address and let you edit it. If a template uses an in-app installation wizard, fixed usernames, or external accounts, follow its deployment dialog.

Templates that support an external database can reuse a panel-managed instance. FastGPT uses a MongoDB replica set, pgvector, Redis, RustFS, and an AI Proxy database within its own project. Their database ports are available only to project containers.

A fresh GitLab deployment uses PostgreSQL and Redis bundled in its official image. Set the initial root password during deployment. Data lives in the project's `gitlab_data` volume.

New one-click deployments place ordinary named volumes in `volumes/<volume-name>` in the host's project directory, which defaults to `/opt/ezpanel/data/docker-compose/<project-name>/`. Relative mounts for media, imports, or configuration also live under that project directory. View or copy its path from the app card. A panel-managed external database stays in its own instance and is backed up separately.

Stopping, retrying, recreating, or removing a container retains its host directories. Selecting **Delete working directory** when deleting a project also removes application data stored there. Include the project directory, external databases, and separately configured storage in backups.

### Publish an app catalog independently

Application forms are defined in `internal/catalog/docker/<app-id>/app.yaml`. The adjacent `compose.yaml` defines containers. Add new IDs to `docker/index.yaml`. Recommended mirrors are maintained in `sources/docker-mirrors.yaml` under the catalog root.

When catalog changes reach `main`, **Publish App Catalog** publishes the signed `index.json` and YAML under `revisions/<catalog-revision>/docker/<app-id>/` to the GitHub `catalog-data` branch. The manifest lists apps and the SHA-256 of each configuration file. The workflow also publishes `catalog.json` for older panels and first installs. You can run it manually. The revision defaults to a Unix timestamp. To roll back a template, republish the old content with a higher revision.

Release binaries get app templates from the signed catalog. The installer verifies and stores the initial catalog included with the release. EzPanel checks for changes at startup and every 30 minutes. When it finds a new manifest, it verifies and downloads files into `data/catalog/files/` before switching the catalog. A manual refresh also downloads any missing files for the current version. A failed sync leaves the last valid catalog in use. Installed apps keep their existing Compose files, `.env` files, and volumes.

Sign a custom catalog with an Ed25519 key. Set `EPANEL_CATALOG_PRIVATE_KEY`, run `go run ./cmd/catalog-pack -revision <version> -out catalog.json`, and publish the result over HTTPS. In **Docker → App store**, open the settings button to the left of Refresh and enter the URL and public key. Restoring the default URL uses the official signed catalog. Manage Docker registry mirrors under **Docker → Settings**.

Remote templates use supported Compose fields. Mounts are limited to relative project paths and declared volumes. Portainer, CrossDesk Server, JSON Hero, and OpenVPN require additional host permissions or build features. A remote catalog can publish the corresponding Compose definitions reviewed by the panel. Changes to those templates' deployment capabilities ship with panel releases.

## Upgrade, roll back, or uninstall

### Upgrade or reinstall the current version

Use the [installation command](../README.en.md#install) to open the installer menu. Run `sudo ezpanel upgrade-check` before starting to see any active tasks. To select a version, replace `RELEASE_TAG` with a newer published tag.

```bash
sudo bash ezpanel-install.sh upgrade --version 'RELEASE_TAG'
```

To reinstall the same version, enter `REINSTALL` when prompted. The installer replaces the program and continues using existing settings and data.

### Roll back from an upgrade snapshot

Before an upgrade, the installer saves the binary, systemd service file, `data/`, and existing `plugins/` under `.snapshots/`. On an upgrade failure, it tries to restore that snapshot. The snapshot is for rolling back the panel. Keep separate website and database backups, especially for databases with ongoing writes.

Replace `SNAPSHOT_NAME` with the snapshot directory name. Run the command and enter `ROLLBACK` when prompted.

```bash
sudo bash ezpanel-install.sh rollback --snapshot /opt/ezpanel/.snapshots/SNAPSHOT_NAME
```

Rollback replaces panel data and plugins from the snapshot. It also replaces any Compose files and volumes stored in the panel's `data/` directory. Stop those containers and back up the projects separately before rolling back. The installer moves the current panel data into a diagnostic directory in the snapshot.

### Choose what to remove

| Operation | How to run it | What it removes |
| --- | --- | --- |
| Standard uninstall | Select `[99]` in the CLI menu or run `sudo ezpanel uninstall` | Removes the panel binary and systemd service. Settings, application environments, and application data remain. |
| Standard uninstall with data removal | `sudo bash ezpanel-install.sh uninstall --purge` | Also removes `data/`, `plugins/`, `tmp/`, `trash/`, and `.snapshots/` within the installation directory. `data/` can contain Docker app projects, `.env` files, and volume data. |
| Full uninstall | Select `[98]` in the CLI menu or run `sudo ezpanel purge` | Stops and removes services and local data whose ownership can be verified, including listed sites, databases, backups, and Docker application resources. |

Use the standard uninstall to keep Docker applications. Before using the installer's `uninstall --purge`, inspect and back up application files and volumes under `data/`.

Run `sudo ezpanel purge --preview` before a full uninstall to see what will be removed and kept. During the uninstall, type the confirmation sentence exactly as shown in the interactive terminal. Docker Engine, Compose, their runtime configuration, and the SSH configuration remain. Containers, volumes, networks, and images are cleaned up as listed. On APT systems, cleanup checks installation transactions from older versions. Remote databases, off-site backups, and resources whose ownership is unknown are kept. To return the entire system to its pre-install state, restore a system snapshot taken before installation.
