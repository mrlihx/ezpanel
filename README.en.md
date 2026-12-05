# EzPanel

[简体中文](README.md) · English

**EzPanel is an open-source, self-hosted Linux server management panel.** Deploy websites and containerized apps on a VPS, cloud server, or on-premises host, then manage databases, certificates, files, backups, and logs in one place. EzPanel uses a Go backend and ships the React interface inside the panel binary.

[![Build and Release](https://github.com/mrlihx/ezpanel/actions/workflows/build.yml/badge.svg)](https://github.com/mrlihx/ezpanel/actions/workflows/build.yml)
[![GPL-3.0](https://img.shields.io/badge/License-GPL--3.0-blue)](LICENSE)

[Install](#install) · [Features](#features) · [Screenshots](#screenshots) · [Operations guide](docs/operations.en.md) · [Releases](https://github.com/mrlihx/ezpanel/releases)

![EzPanel dashboard showing system load, CPU, memory, disk, network traffic, and server information](docs/screenshots/dashboard.webp)

## Common workflows

- **Publish a website or web service.** Choose PHP, Go, Python, Node.js, or Java for each project, then manage domains, HTTPS certificates, and backups. Java projects can run an executable JAR, deploy a WAR on Tomcat, or start with a custom command. Use a reverse proxy to route a domain to a service already running.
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

A fresh installation listens on `0.0.0.0` and a random TCP port. Open the direct-access URL from the installer in a browser and replace `<server-public-IP>` with the server's public IP address. Allow the TCP port in any cloud security group or system firewall. To recover the port and security entry, run `sudo ezpanel info` on the server.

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

| Module | What it does |
| --- | --- |
| Websites and certificates | Manage PHP, Go, Python, Node.js, Java, and reverse-proxy sites. Configure multi-domain certificates, ACME issuance and renewal, redirects, snapshots, and access logs. |
| Databases | Manage MySQL, PostgreSQL, MongoDB, Redis, and SQLite. Depending on the engine, manage instances and users, browse data, diagnose issues, import data, and back up or restore databases. |
| Docker and applications | Manage containers, images, networks, volumes, and registries. Import or edit Compose projects, inspect logs, and retry deployments. Refresh the independently signed app catalog to cache deployment files locally. |
| Files and terminal | Browse and edit files, create or extract archives, use trash and public sharing, connect through SFTP or the web terminal, and manage SSH hosts and saved commands. |
| System security and WAF | Manage the system firewall, SSH, and system hardening. Configure WAF rules, observe or block traffic, manage allowlists and denylists, and review security logs. |
| Site monitoring | Review traffic trends, visitor regions, crawlers, URIs, referrers, and status codes per site. Open request details from access logs. |
| Tasks and backups | Schedule jobs, send alerts, configure backup destinations, restore sites, import and export panel settings, and review audit logs. |
| Availability checks | Check services over HTTP, TCP, or Ping and receive alerts through configured channels. |
| Automation and extensions | Use API tokens for OpenAPI, connect to MCP on a dedicated port with separate credentials, or develop plugins with the SDK. |

## Screenshots

<details>
<summary>Websites · Project types, runtimes, and SSL</summary>

![Website list showing PHP, reverse proxy, Go, Python, Node.js, and Java project tabs](docs/screenshots/websites.webp)

</details>

<details>
<summary>Databases · MySQL instances and account management</summary>

![Database page showing five database engines and two running MySQL instances](docs/screenshots/databases.webp)

</details>

<details>
<summary>Docker app store · Browse categories and deploy applications</summary>

![Docker app store showing WordPress, Halo, Gitea, Nextcloud, and other apps](docs/screenshots/docker-app-store.webp)

</details>

<details>
<summary>WAF · Protection status and trends</summary>

![WAF dashboard showing observe mode, protection trends, protected sites, and attack types](docs/screenshots/waf.webp)

</details>

<details>
<summary>Site monitoring · Traffic, visitors, and response times</summary>

![Site monitoring dashboard showing page views, visitors, request rates, response times, and period comparisons](docs/screenshots/site-monitoring.webp)

</details>

## Documentation

- [Installation, feature locations, networking, upgrades, and rollback](docs/operations.en.md)
- [OpenAPI guide](docs/openapi.en.md) · [OpenAPI 3.1 specification](docs/openapi.en.yaml)
- [Source builds, architecture, and releases](docs/development.en.md)
- [Plugin development](docs/plugin-dev.en.md) · [Demo plugin](examples/ezpanel-demo-plugin/README.en.md)
- [Directory protection](internal/hardening/dirguard/README.en.md)
- [All releases and downloads](https://github.com/mrlihx/ezpanel/releases)

## License

EzPanel is licensed under the [GNU GPL-3.0](LICENSE). Each release includes a corresponding source archive and third-party dependency notices.
