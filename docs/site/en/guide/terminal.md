# Terminal, SSH, and SFTP

## Open a local or remote session

1. Open **Terminal** from the sidebar. Administrators can open a local terminal. For remote access, select a saved host or add one first.
2. Add a host from the host management screen. Enter a recognizable name, address, port, and username. Choose password or private key according to the SSH server's configuration. If the key is encrypted, enter its passphrase and use a dedicated operations account.
3. On the first connection or after a host key changes, verify the SSH fingerprint through a trusted channel before accepting it. If a known fingerprint is correct but authentication fails, check the host, username, key, and server-side sign-in policy.
4. After connecting, check the host, effective account, and working directory with `hostname`, `whoami`, and `pwd`. Recheck them when switching terminal tabs for maintenance work.

## Upload or download in the same connection

Open the file sidebar of a remote session. Browse to a remote directory, then upload or use the file's download action. The SFTP connection uses the remote SSH account's permissions. Elevating a shell command does not change that account for file transfers.

- A failed upload may point to the wrong destination, low disk space, or insufficient access for the SSH account.
- For system configuration, upload to a location the account can write, verify the content, and install it using your authorized maintenance process.
- Check the resulting file path and size. For distribution to several panel nodes, use [Multi-Node File Transfer](nodes.md#transfer-files).

## Save commands and replay a session

Save approved procedures under **Commands**. Name them by action or use case, and keep reusable plaintext passwords and tokens out of them. When selecting a command from a session, check the host and directory before running it.

Use the terminal's more-actions menu to start or stop recording and open a replay. Recording applies to the active tab and is available in that browser. It can include command output and any sensitive data displayed in the terminal. Review recordings before sharing. Use audit logs for server-side records that must be available across devices.
