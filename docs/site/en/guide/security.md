# Security and access

## Configure the panel address

1. Record the current management port, entry path, and SSH access details. Run `sudo ezpanel info` to view the management address.
2. For a public hostname, choose native TLS or a reverse proxy. With native TLS, configure the certificate chain and private key in the panel. If a proxy terminates TLS, set its hostname, scheme, and upstream address to match your deployment.
3. For a proxy on the same host, you can bind the panel to loopback if appropriate. Test sign-in through the complete HTTPS entry URL.
4. When changing the management port, update the proxy upstream and cloud firewall as needed. The change can briefly restart the service, so keep your SSH session open.

See [TLS and reverse proxy](../../../operations.en.md#tls-and-reverse-proxy) for configuration. For a lost port, entry path, or password, see [service health and sign-in recovery](install.md#check-service-health-and-upgrade).

## Firewall, SSH, and audit logs

- In **Security**, restrict access by service and source. Manage any cloud firewall separately. Keep your current SSH session open during changes and verify access from a second session.
- In the panel's security settings, review management IP restrictions and admin accounts. Ensure authorized automation uses updated credentials after rotation.
- Use **Audit logs** to find panel activity by time or action. Use command auditing in **Tools** to inspect the system command records available in your version.

## Authorize automation and plugins

Create an expiring API token in **Settings** and assign the module permissions it needs. Use [OpenAPI](../../../openapi.en.md) to integrate with the panel. MCP uses a [dedicated port and credentials](../../../operations.en.md#mcp-on-a-dedicated-port). Bind plugin credentials to declared slots in **Settings → External credentials** and enable the permissions required by the plugin.

## Assign an everyday operations account

1. In **Settings**, open user management and create a standard user with a separate password. Select the role and only the module permissions needed for the job.
2. If the user needs remote nodes, grant access to specific nodes and check the permissions for the relevant modules.
3. Sign in as the new user and verify the menus and operations they need. Keep administrator-session features such as the local terminal for administrators. File access gives the account access to server files, so review that grant carefully.
4. To enable an administrator's time-based one-time password, scan the code with an authenticator and verify a current code. Replacing or disabling an existing authenticator requires a current code.

## Example: change the panel management port

1. Save the current address from `sudo ezpanel info` and keep your SSH session open. Check that the new port is free.
2. Prepare firewall rules or the proxy upstream for your actual connection path. For direct access, allow the new TCP port from your management IP. Behind a reverse proxy, you can keep the public HTTPS address and update only the upstream port.
3. Change the management port, then test the complete entry URL in a second browser window. Verify sign-in before removing the old rule. If direct access fails, use SSH to check the listener, host firewall, and cloud firewall.

| Access problem | Recovery |
| --- | --- |
| Opening the host and port does not show the sign-in page | Run `sudo ezpanel info` for the complete entry path. |
| Sign-in reports that the source is locked | Keep an SSH session available and check the reported source and lock status. An admin can unlock that source using the [CLI operations reference](../../operations.en.md#common-cli-commands). |
| The reverse proxy loads the homepage, but sign-in or Terminal fails | Check the public URL, trusted proxy address, original hostname and scheme, and WebSocket forwarding. |
| API token requests fail | Check expiry, module permissions, and the endpoint. Use dedicated MCP credentials and address for MCP requests. |

## Add and verify a system firewall rule

1. In **Security → System Firewall**, verify the selected node and firewall status and record current rules for the panel, SSH, and workloads. Keep a working SSH connection and provider console access.
2. Depending on the available options and use case, select a port, IP, forwarding, or geographic rule. Set the applicable protocol, port, source, direction, and policy, and record the rule's purpose. Limit management ports to authorized sources.
3. After saving, make a new connection from an allowed source and verify the restriction from a separate test source. Check the cloud security group separately. Verify Docker-published ports with an actual external connection when they are in scope.
4. Use rule filters and port details to identify overlapping rules. Review all destinations before importing rules. If a change is wrong, use the surviving connection to restore the previous rule and verify management access again.

## Manage SSH and login protection

1. Open **Security → SSH management** and check the service and listen port. Before an SSH port change, prepare the new host and cloud firewall rules. Keep the current session open and test a separate connection on the new port.
2. Review password login, key login, and root login in SSH basic settings. Before disabling an authentication method, verify that an authorized operations account can sign in and perform the required operations using the remaining method. Check the account and source in SSH login logs.
3. Configure protection for the services shown in the panel. Check the service, port, retry limit, observation window, and ban time, then use the protection logs to verify. MySQL login protection also needs the correct instance and readable authentication failure log.
4. If a legitimate administrator source is blocked, use an existing authorized connection to check the protection log. Verify the source before lifting the specific ban, then investigate thresholds and authentication settings. Panel login locks, SSH protection, and WAF bans have separate controls.

## Configure system hardening and recover maintenance access

1. In **Security → System hardening**, check system support and existing rules. Start with monitoring on intended paths. Enable recursive monitoring where needed and exclude frequently written paths such as uploads, caches, and logs.
2. Immutable and append-only protection depend on filesystem attribute support. Append-only applies to supported regular files. Test on a small set of known paths before using either mode more widely.
3. Enable the individual rule and the main switch, then verify rule state and events. If a legitimate install, update, or write is blocked, identify the specific protected path.
4. Pause an affected rule temporarily when necessary for maintenance. Once the change is checked, update the baseline or resume protection as appropriate. If panel access is unavailable, follow the [system hardening recovery command](../../operations.en.md#common-cli-commands) from a trusted host session and review rule state afterwards.
