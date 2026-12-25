<div align="center">

# EzPanel

[简体中文](README.md) · English

**EzPanel is an open-source, self-hosted Linux server management panel.** Deploy websites and Docker apps, and manage databases, HTTPS certificates, files, backups, and logs from one web interface.

[![Build](https://img.shields.io/github/actions/workflow/status/mrlihx/ezpanel/build.yml?branch=main&label=Build&logo=github)](https://github.com/mrlihx/ezpanel/actions/workflows/build.yml)
[![release](https://img.shields.io/github/v/release/mrlihx/ezpanel?include_prereleases&label=release)](https://github.com/mrlihx/ezpanel/releases)
[![GPL-3.0](https://img.shields.io/badge/License-GPL--3.0-blue)](LICENSE)

[User guide](https://mrlihx.github.io/ezpanel/en/guide/) · [Install](#install) · [Features](#features) · [Screenshots](#screenshots) · [Operations guide](docs/operations.en.md) · [Releases](https://github.com/mrlihx/ezpanel/releases)

![EzPanel dashboard showing system load, CPU, memory, disk, network traffic, and server information](docs/screenshots/en/dashboard.webp)

</div>


## Common workflows

- **Publish a website or web service.** Choose PHP, Go, Python, Node.js, Java, .NET, or Bun for each project, then manage domains, HTTPS certificates, and backups. Java projects can run an executable JAR, deploy a WAR on Tomcat, or start with a custom command. Use a reverse proxy to route a domain to a service already running.
- **Deploy a self-hosted application.** Choose WordPress, Gitea, Nextcloud, or another application from the Docker app store. Set the image tag, ports, and environment variables. Templates that support an external database can use a panel-managed instance. Open Compose to inspect each project's status, configuration, and logs.
- **Monitor day-to-day operations.** See host resources on the dashboard, then use Site Monitoring for traffic, visitors, response status, and access logs by site. Observe WAF rule matches before enabling blocking for individual sites. Manage backups, scheduled tasks, and alerts from the same panel.

## Install

EzPanel supports Linux amd64 and arm64. Ubuntu 22.04+ and Debian 12+ are recommended. Run the installer as root on a server that uses systemd. Bash and curl are required to download and run the script. The installer checks for OpenSSL, Docker Engine, and Compose on first install and installs missing dependencies as needed.

Use the same command for a fresh installation or an upgrade. Run it in an interactive terminal on the target server.

Servers in mainland China can download the script from Gitee.

```bash
curl -fsSL https://gitee.com/mrlihx/ezpanel/raw/main/scripts/install.sh -o ezpanel-install.sh && sudo bash ezpanel-install.sh
```

Servers in other regions can download it from GitHub.

```bash
curl -fsSL https://raw.githubusercontent.com/mrlihx/ezpanel/main/scripts/install.sh -o ezpanel-install.sh && sudo bash ezpanel-install.sh
```

If you are already root, omit `sudo`. The installer prefers the latest stable release and falls back to the latest [preview release](https://github.com/mrlihx/ezpanel/releases) when no stable release is available. It detects the host architecture and verifies the signature and SHA-256 checksum before running the binary.

On first install, the server's public egress determines the preferred release source. Gitee is preferred in mainland China and GitHub elsewhere. The panel saves that choice, and you can change it in the update dialog. The command line also accepts `--release-source github`, `--release-source gitee`, or `--release-source auto`.

Save the password, port, and security entry displayed in the terminal after installation. The default directory is `/opt/ezpanel`. When the installer finds an update for an existing installation, it asks for confirmation and takes a backup first. To reinstall the same version, enter `REINSTALL` to replace the binary while keeping the system service, settings, and data.

When running the installer directly, enter `1` for English or `2` for Simplified Chinese. Press Enter to use English. Pass `--lang en` or `--lang zh-CN` to skip the language prompt.

### First sign-in

A fresh installation listens on `0.0.0.0` and a random TCP port. Open the external address shown by the installer. If it contains an IP placeholder, substitute the server's public IP and keep the port and security entry. Allow the TCP port in any cloud security group or system firewall. To recover the port and security entry, run `sudo ezpanel info` on the server.

The initial direct connection uses HTTP. See the [TLS and reverse proxy guide](docs/operations.en.md#tls-and-reverse-proxy) to configure HTTPS.

## Terminal administration

As root, run `ezpanel` to open the administration menu. Select a numbered option and press Enter. Choose `0` to exit or `20` to change the command-line language. The menu remembers the choice independently of your web account.

| Command | Purpose |
| --- | --- |
| `ezpanel info` | Show the panel URL, account, and version |
| `ezpanel status` | Show service status |
| `ezpanel start` / `ezpanel stop` / `ezpanel restart` | Manage the service |
| `ezpanel logs --follow` | Follow panel logs |
| `ezpanel external-access --mode on` / `--mode off` | Enable or disable direct external access |
| `ezpanel help` | Show commands, flags, and help |

## Features

| Module | What you can do |
| --- | --- |
| Overview and message box | Track CPU, memory, disk, network traffic, processes, and server information. Check background task status and logs in the message box. |
| Websites, domains, and certificates | Deploy PHP, Go, Python, Node.js, Java, .NET, Bun, and reverse-proxy sites. Manage DNS records, runtimes, access logs, and site backups. Issue certificates from multiple providers, renew ACME certificates, and configure HTTPS redirects. |
| Databases | Manage MySQL, PostgreSQL, MongoDB, Redis, and local SQLite files. Depending on the engine, install containerized instances, connect to remote databases, manage accounts and permissions, browse data, import and export, back up and restore, or inspect performance. |
| Multi-node management | Register and monitor nodes, configure alerts, and run batch commands or upgrades. Set up MySQL and Redis replication and transfer files between nodes. See the [multi-node guide](docs/multi-node.en.md). |
| Docker and app stores | Manage containers, images, networks, volumes, and registries. Import, edit, and deploy Compose projects and inspect their logs. Deploy from the signed Docker catalog or install runtimes, database instances, and host tools from the panel app store. |
| Files and terminal | Edit and search files, change permissions, download from URLs, clone Git repositories, and handle archives, trash, public links, and WebDAV. Maintain hosts with the web terminal, remote SSH, SFTP, and saved commands. |
| System security and WAF | Manage the firewall, SSH, and system hardening. Use real-time directory protection on supported Linux kernels. Configure per-site WAF monitoring or blocking, allowlists and denylists, rules, IP bans, and protection trends. |
| Website monitoring | Filter page views, unique visitors, IPs, requests, traffic, and response times by site and date. Analyze visitor regions, crawlers, clients, URIs, referrers, and status codes. Inspect access, error, and slow-request logs. |
| Scheduled tasks, backups, and alerts | Schedule scripts, URL requests, project restarts, certificate renewal, and backups. Back up sites, databases, and directories locally or to S3, WebDAV, and other remote targets. Send alerts through email, webhooks, WeCom, DingTalk, Feishu, WeChat ClawBot, or supported plugins. Check service availability over HTTP, TCP, or Ping. |
| Panel settings and host tools | Manage accounts, sessions, TOTP, the panel domain, TLS, external credentials, and audit logs. Maintain systemd services, networking, mirrors, disks, time zones, and swap. |
| Automation and extensions | Use scoped, expiring OpenAPI tokens or connect to MCP on a dedicated port with its own credentials. Use the plugin SDK to add menus, jobs, event handlers, backup storage, notifications, and more. |

See the [operations guide](docs/operations.en.md) for setup, feature locations, port mapping, and backup coverage.

## Screenshots

<details>
<summary>Websites · Project types, runtimes, and SSL</summary>

![Website list showing PHP, reverse proxy, Go, Python, Node.js, Java, .NET, and Bun project tabs](docs/screenshots/en/websites.webp)

</details>

<details>
<summary>Databases · MySQL accounts, permissions, and backups</summary>

![Database page showing five database engines and MySQL account, permission, import, and backup actions](docs/screenshots/en/databases.webp)

</details>

<details>
<summary>Docker app store · Browse and deploy containerized apps</summary>

![Docker app store showing application categories, image tags, default ports, and deployment options](docs/screenshots/en/docker-app-store.webp)

</details>

<details>
<summary>WAF · Protection status and trends</summary>

![WAF dashboard showing observe mode, protection trends, protected sites, and attack types](docs/screenshots/en/waf.webp)

</details>

<details>
<summary>Website monitoring · Traffic, visitors, and response times</summary>

![Website monitoring dashboard showing page views, visitors, request rates, response times, and period comparisons](docs/screenshots/en/site-monitoring.webp)

</details>

<details>
<summary>System monitoring · Resource history and reports</summary>

![System monitoring in dark mode showing report controls, log retention, resource usage, and load averages](docs/screenshots/en/system-monitor.webp)

</details>

<details>
<summary>Multi-Node Center · Node status and batch operations</summary>

![Multi-Node Center showing connectivity, resource usage, and controls for batch operations, replication, and file transfer](docs/screenshots/en/multi-node.webp)

</details>

## Documentation

- [EzPanel website](https://mrlihx.github.io/ezpanel/en/)
- [Installation, feature locations, networking, upgrades, and rollback](docs/operations.en.md)
- [Multi-node management, MySQL and Redis replication, and file transfer](docs/multi-node.en.md)
- [OpenAPI guide](docs/openapi.en.md) · [OpenAPI 3.1 specification](docs/openapi.en.yaml)
- [Source builds, architecture, and releases](docs/development.en.md)
- [Plugin development](docs/plugin-dev.en.md) · [Demo plugin](examples/ezpanel-demo-plugin/README.en.md)
- [Directory protection](internal/hardening/dirguard/README.en.md)
- [All releases and downloads](https://github.com/mrlihx/ezpanel/releases)

## License

EzPanel is licensed under the [GNU GPL-3.0](LICENSE). Each release includes a corresponding source archive and third-party dependency notices.
