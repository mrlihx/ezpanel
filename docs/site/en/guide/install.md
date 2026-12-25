# Installation and first sign-in

## Prepare the server

Use a Linux amd64 or arm64 server with systemd. Ubuntu 22.04+ and Debian 12+ are recommended. You need an SSH account with sudo access, Bash, and curl. The installer sets up Docker Engine and Compose on first install. If the server already runs production workloads, check ports, data locations, and your maintenance window.

## Run the installer

Run the command in an interactive terminal on the target server and follow the language and installation prompts.

```bash
curl -fsSL https://raw.githubusercontent.com/mrlihx/ezpanel/main/scripts/install.sh -o ezpanel-install.sh && sudo bash ezpanel-install.sh
```

If access to GitHub is slow on the server, use the Gitee mirror.

```bash
curl -fsSL https://gitee.com/mrlihx/ezpanel/raw/main/scripts/install.sh -o ezpanel-install.sh && sudo bash ezpanel-install.sh
```

## Sign in

1. Save the complete address, admin username, and initial password shown in the terminal. The address includes the management port and entry path. The initial password appears once.
2. For remote sign-in, allow the management port in your cloud firewall and restrict it to your management IP. Open the complete address and replace any IP placeholder.
3. The initial direct connection uses HTTP. Set the interface language in **Settings** after signing in. For public access, [configure HTTPS](security.md#configure-the-panel-address).
4. Install the runtimes or database engines you need from **App store**. Continue with the [website](websites.md) or [database](databases.md) guide.

## Check service health and upgrade

| Situation | Check |
| --- | --- |
| Open the terminal administration menu | Run `sudo ezpanel`. See the [terminal administration menu](#terminal-administration-menu) for option numbers and commands. |
| Find the entry path or username | `sudo ezpanel info` |
| Reset a forgotten password | Run `sudo ezpanel reset-password` and follow the prompt |
| Address fails to load | Run `sudo ezpanel ready`, then check the listening address, entry path, and cloud firewall |
| Service fails to start | Run `sudo ezpanel status` or `sudo ezpanel logs` and check missing dependencies or files |
| Plan an upgrade | Back up your workloads, run `sudo ezpanel upgrade-check` for active jobs, and rerun the installer |

For same-version reinstall, snapshot rollback, and removal, see [Upgrade, rollback, and removal](../../../operations.en.md#upgrade-roll-back-or-uninstall).

## Terminal administration menu

Connect to the server over SSH and run `sudo ezpanel` in an interactive terminal. If you are already root, run `ezpanel`. Enter an option number, press Enter, and respond to any prompts. The username, port, and source IP below are examples.

| Option | Purpose | Equivalent command or menu action |
| --- | --- | --- |
| `1` | Show the panel address, username, and version | `sudo ezpanel info` |
| `2` | Check panel service status | `sudo ezpanel status` |
| `3` | Start the panel | `sudo ezpanel start` |
| `4` | Stop the panel | `sudo ezpanel stop` |
| `5` | Restart the panel | `sudo ezpanel restart` |
| `6` | Show panel logs | `sudo ezpanel logs`, or `sudo ezpanel logs --follow` to follow them |
| `7` | Change the administrator username | `sudo ezpanel reset-username --username admin_new` |
| `8` | Reset the administrator password and invalidate old sessions | `sudo ezpanel reset-password`, then enter the new password at the prompt |
| `9` | Change the panel management port | `sudo ezpanel reset-port --port 18080` |
| `10` | Reset the security entry. Leave it blank to generate one. | `sudo ezpanel reset-entry`, optionally with `--entry newentry` |
| `11` | Enable or disable direct external access | `sudo ezpanel external-access --mode on` or `sudo ezpanel external-access --mode off` |
| `12` | Clear a panel login lockout for a source IP address | `sudo ezpanel unlock-login --ip 192.0.2.10` |
| `13` | Remove the panel's User-Agent restrictions | `sudo ezpanel clear-ua` |
| `14` | Disable two-factor authentication for the initial administrator | `sudo ezpanel disable-totp` |
| `15` | Remove the panel's bound domain | `sudo ezpanel clear-domain` |
| `16` | Disable the panel's native TLS | `sudo ezpanel disable-ssl` |
| `17` | Open the panel upgrade flow | `sudo ezpanel upgrade` |
| `19` | Show command help | `ezpanel help` |
| `20` | Change and save the terminal menu language | Choose `20`, then `1` for English or `2` for Simplified Chinese |
| `98` | Purge the panel and the data listed in the removal plan | `sudo ezpanel purge`. First review the plan with `sudo ezpanel purge --preview`. |
| `99` | Uninstall the panel software and service while retaining data | `sudo ezpanel uninstall` |
| `0` | Exit the menu | Enter `0` and press Enter |
| `?` | Show the menu again | Enter `?` and press Enter |

Review the [removal options](../../../operations.en.md#choose-what-to-remove) before uninstalling. See [Common CLI commands](../../../operations.en.md#common-cli-commands) for readiness, upgrade checks, and other commands you can run directly.

## Record the first installation details

| Item | Example | How to use it |
| --- | --- | --- |
| Panel management URL | `http://203.0.113.10:18081/example-entry` | This illustrates the parts of the URL. Use the exact address printed by your installer. |
| Admin username | The account printed in the terminal | The initial password is shown once. Store the account and password in a password manager. |
| Architecture and directory | `uname -m`, default directory `/opt/ezpanel` | Check these when diagnosing startup, upgrades, or recovery. |
| Management and site ports | The installer's TCP port, and commonly 80 and 443 for websites | Allow ports according to each service. Restrict the management port to allowed sources before opening the full entry URL. |

When the service starts, run `sudo ezpanel ready` to check readiness. After signing in, confirm the host and version shown in **Overview**, then install any required OpenResty, language runtime, or database service. Use the App Store task log to check completion.

## Diagnose installation and access failures

1. **A download or dependency fails.** Identify whether the failure is downloading the installer, retrieving release files, resolving packages, or installing Docker. Switch to the other official download location if appropriate, or review [installation troubleshooting](../../operations.en.md#installation-troubleshooting) for package sources and Compose.
2. **The service fails to start.** Run `sudo ezpanel status`, then find the first error in `sudo ezpanel logs`. A Systemd `203/EXEC` error calls for checking the executable, architecture, permissions, and configured `ExecStart`.
3. **The panel is ready locally, but remote connections time out.** Check the listening port from SSH, then follow the connection path through cloud and host firewalls, any proxy, and DNS.
4. **The server responds, but sign-in never appears.** Copy the complete entry path from `sudo ezpanel info` and verify the scheme. Behind a proxy, confirm its public hostname matches the panel's configured public URL.

## Before and after an upgrade

Before upgrading, back up websites, databases, and persistent application data, then check active tasks. After the upgrade, check readiness, sign-in, a known site, and the state of nodes, backups, and services. Before restoring a panel snapshot, review its [rollback scope](../../operations.en.md#roll-back-from-an-upgrade-snapshot) and back up current panel data and any workload data stored under the installation directory.
