# EzPanel user guide

Start with [installation and first sign-in](install.md). If you already have a panel, choose a feature from the sidebar or match its panel entry below. Some features require an installed runtime, an enabled plugin, or an account with the corresponding permissions.

## Find a feature by panel entry

| Panel entry | Guide |
| --- | --- |
| Overview and its notification bell | [Overview and Message Center](overview.md) |
| Websites | [Website projects and runtimes](websites.md) |
| Domains & SSL | [Domains and TLS certificates](domains.md) |
| Databases | [Accounts, instances, and database recovery](databases.md) |
| Docker | [Apps, images, containers, and Compose](docker.md) |
| App store | [Panel apps, tools, and plugins](apps.md) |
| Node switcher → Multi-Node Center | [Connection, batch maintenance, replication, and transfer](nodes.md) |
| Files | [File manager, sharing, and WebDAV](files.md) |
| Terminal | [Terminal, SSH, SFTP, and replay](terminal.md) |
| Scheduled tasks | [Schedules, backups, project restarts, and renewal](backups.md) |
| Website monitoring | [Website collection and analytics](monitoring.md#website-monitoring) |
| WAF | [WAF modes, rules, bans, and false positives](waf.md) |
| Audit logs | [Audit, login, service, and task logs](logs.md) |
| Security | [Firewall, SSH protection, and system hardening](security.md) |
| Settings | [General settings, SSO, credentials, and automation](settings.md) |
| Tools | [System monitoring](monitoring.md#system-monitoring-history) and [system maintenance tools](tools.md) |

## Start with an example

- **Publish your first static site.** [Install the panel](install.md), follow the [static site example](websites.md#example-deploy-a-static-site), then set up DNS and HTTPS.
- **Give an app a database and a backup.** [Create a MySQL database](databases.md#example-create-a-mysql-database-for-an-app), schedule a [daily backup](backups.md#example-back-up-a-database-every-day), and rehearse a test restore.
- **Adopt an existing Compose project.** [Check the working directory, Compose file, and variables](docker.md#check-four-fields-before-importing), then verify ports, logs, and storage after startup.
- **Diagnose a slow, failing, or blocked website.** Follow the [website failure workflow](monitoring.md#investigate-a-website-failure-from-overview) to compare requests, host metrics, and WAF logs over the same period.
- **Restore a website, database, or container.** Use the [restore guide](restore.md) to identify needed backups, validate them in isolation, and plan a production cutover.

For deployment, upgrades, and rollback details, see the [operations reference](../../operations.en.md). For integration, see [OpenAPI](../../openapi.en.md) and [plugin development](../../plugin-dev.en.md).
