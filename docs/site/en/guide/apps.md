# Panel apps and plugins

## Choose the right installation entry

| Requirement | Entry point | Where to manage it |
| --- | --- | --- |
| PHP, Node.js, Python, Java, Go, .NET, or Bun runtime | Sidebar **App store → Runtimes** | Configure an installed version, then select it in the website project. |
| MySQL, PostgreSQL, MongoDB, or Redis instance | Sidebar **App store → Database** | Manage each instance's version, state, and settings. Create databases, manage accounts, and back up data under **Databases**. |
| File sync, network, download, or process tools | Sidebar **App store → Tools** | Open the selected app's settings, service controls, and logs. |
| App deployed as a Compose project | **Docker → App store** | See [Docker apps and Compose](docker.md). |
| EzPanel extension | Sidebar **App store → Tools → Import** | Use the plugin's settings, authorization, and service controls. |

## Install, configure, and upgrade apps

1. Find the software in its category and select a version or branch. Use a recognizable name for a database instance and check version compatibility with the data you may need to restore. If the form offers a source, choose one you have verified and the server can reach.
2. Review download, build, and startup progress in the Message Center. After completion, check the installed version, instance state, logs, and listener in the apps or instances screen.
3. Manage multi-version runtimes individually. After switching a website to a new version, test required extensions, startup, and requests before removing the old runtime.
4. Back up stateful data and configuration before upgrading a service or database. Check which sites and processes use an installation before removing it, and review which instance data the removal will affect.

## Configure host tools

| Tool | What to configure and verify |
| --- | --- |
| OpenResty and PHP | Check versions and service state. When saving OpenResty configuration, review the reload and error logs. Configure extensions for the specific PHP runtime serving the site. |
| phpMyAdmin and FTP | Verify the app's address and service status. Set FTP account and directory permissions, then test that the account can use its intended directory. Sign in to phpMyAdmin with the appropriate database account. |
| Syncthing | Pair both devices and choose the shared folder, peer, and sync direction. Verify both ends using a small file before sharing production data. |
| Rsync | Configure the receiver's module, directory, and credentials, then set a source and target module for the sender task. Check the schedule and both sets of logs. When stopping sync, verify sender jobs and the receiver service separately. |
| Supervisor | Set the startup command, working directory, account, and restart policy. Start the program and review its state and output. |
| Cloudflared, Tailscale, and FRP | Enter configuration for an authorized tunnel or network. FRP has separate client and server settings. Check service state, logs, and the configured destination after saving. |
| ClamAV | Check signature updates and service state, then scan a specific directory. Review results before deciding how to handle a flagged file. |

## Configure file sync and receivers

1. **Rsync.** Configure the receiver's directory, account, and allowed sources, then verify that its service is running. In the sender task, choose a local or remote target, source and destination directories or module, sync mode, and schedule. Use a small test set to verify the write path and conflict behavior. To stop a sync, disable the sender job and manage the receiver separately according to the needs of other jobs.
2. **Syncthing.** Enter the remote device ID, name, and address. For each shared folder, check the corresponding folder ID, each host's local path, sync direction, and authorized devices. For one-way distribution, verify the sender and receiver directions. Set version retention based on available space, then use a test file to check both devices and folder status.
3. **FTP.** Create a dedicated account and restrict its root directory. Check the service address, control port, and passive port range. Test upload and download with that account, then read the transfer log. For SSH-based file transfers, see [SFTP](terminal.md).

## Manage tunnels, processes, and scans

- **Cloudflared.** Use the token for a tunnel you administer. Save the token in service settings, start the service, and verify that the tunnel is online and that its public entry reaches the intended origin.
- **Tailscale.** Use an authorized Auth Key and confirm the node name and Tailscale IP. Enable advertised routes, accepted routes, or exit node behavior only as needed, and verify approval in the network's management console.
- **FRP.** Set the server listen address and allowed forwarding ports. Use the corresponding server address and authentication on the client. Check the local target and public entry for each proxy, then verify both the connection logs and authorized access path.
- **Supervisor.** Enter the working directory and startup command for the actual service account. Set the process count, priority, autostart, and restart behavior as needed. Review status, stdout, and stderr, then test the program's response.
- **ClamAV.** Verify signature updates before adding a scan policy and directory. Review the detection action, run a small manual scan, and check its output before scheduling automatic scans.

## Import and authorize a plugin

1. Import a trusted plugin ZIP from **App store → Tools**. Review its name, version, entry points, sandbox, and permissions. If the ID already exists, inspect additions to capabilities and access during the upgrade review.
2. After installing, open the plugin's settings and fill in required configuration. Enable necessary capabilities and authorize the sites, databases, or other resources it uses.
3. Under **Settings → External credentials**, bind any required secrets to the plugin's declared slots. If the plugin includes a service, start it from the plugin service controls and check its state.
4. Verify the plugin from its menu or resource action. If it reports missing permission, check both the capability and the resource grant. Review authorization changes before upgrade and back up required data before removing a plugin. For packaging and signing, see [Plugin development](../../plugin-dev.en.md).
