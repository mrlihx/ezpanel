# Panel settings and automation

## Basic settings, defaults, and navigation

| Setting | How to use it |
| --- | --- |
| Name, theme, and language | Change these in the panel's general settings. The web account language and server maintenance CLI language are saved separately. |
| Session timeout | Choose an idle timeout for the management environment. Foreground use extends activity, while background polling does not. Keep a working session while checking a change. |
| Default website and backup paths | Enter usable absolute server paths. Verify the defaults during a new site or task setup. Check the paths of existing sites and backups separately. |
| IP location database | Choose a data source. When switching to QQWry, the previously available IPv4 data remains in use until the download completes. IPv6 keeps using its existing data source. |
| Panel menu | Manage ordering, groups, and visibility in the account's menu layout. Check the navigation after saving and review other accounts separately. |

## Management access, accounts, and single sign-on

1. In security settings, review the panel URL, management port, entry path, bound hostname, TLS, and login notifications. Save the existing URL and keep SSH or another working session open before changes.
2. Assign module access and remote nodes according to the account's role. Set up an administrator authenticator and verify it from a second browser session. Other users can verify their current password and set a new password from their own settings.
3. Enable a supported OIDC login plugin before configuring single sign-on. Select the login channel and copy the panel's displayed callback URL to the identity provider. Enter its Issuer, Client ID, Client Secret, and the account's identity-provider Subject.
4. Keep the current admin session open and verify the callback and account mapping in a new browser window. If it fails, review panel login logs and compare the callback, Issuer, secret, Subject, and public URL.

## OpenAPI, MCP, and external credentials

| Credential | Setup |
| --- | --- |
| OpenAPI token | In **Settings**, open API tokens, choose an expiration, scope, and required modules. Verify the token and panel URL with a permitted read-only request before testing the intended integration. Revoke and rotate lost or exposed tokens. See [OpenAPI](../../openapi.en.md). |
| MCP credential | Create a dedicated credential under **Settings → MCP** and choose tool permissions. If you enable file reads, specify permitted absolute directories. Start the service, copy the client setup from the credential's details, and check its invocation log. See [MCP on a dedicated port](../../operations.en.md#mcp-on-a-dedicated-port). |
| Plugin external credential | Save the secret and bind it to the slot declared by the intended plugin. Check the resource grants and usage, then test. Update the binding and review logs after rotation. |

Panel management, API, MCP, and managed-node access each have their own credentials. Verify the address, scope, and expiration in the appropriate screen. See [alerts](monitoring.md#alerts-and-availability-probes) and [remote backups](backups.md#set-up-remote-backups) for the related settings.

## Export and migrate panel configuration

1. In the source panel's backup settings, open panel configuration backup and migration and export the JSON bundle. It can contain websites, scheduled tasks, channels, and WAF policies. Set up private certificate keys, tokens, and channel passwords again on the destination. Back up site files, databases, and volumes separately.
2. In the same section on the destination, choose configuration import and upload the JSON file. Preview imports and skips by category and check warnings. Existing entries are skipped by default. To overwrite them, export the destination's current settings first, select overwrite, and rerun the precheck.
3. Confirm the import and verify the result, data paths, addresses, and runtimes at the destination. Reconfigure certificates and channel credentials, then check site requests, scheduled tasks, alerts, and WAF policies. See the [restore guide](restore.md) for workload data.
