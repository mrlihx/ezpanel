# Multi-node management

![The Multi-Node Center showing node status, resource usage, and management controls](../../../screenshots/en/multi-node.webp)

## Add and maintain a node

1. Sign in on the managed server, enable multi-node access in **Settings → Security**, and copy the connection string. It contains a token, so store it as a credential.
2. On the controller, open **Multi-Node Center → Nodes** from the sidebar node switcher and select **Add Node**. Paste the connection string or enter the address and token manually. For a self-signed certificate, verify its fingerprint before pinning it.
3. Test the connection, save it, and check status, version, latency, and resource usage. Other users need permission for both the node and the relevant module.
4. Check selected nodes before running a batch command or upgrade. Review results for each node. Use **Node Alerts** to set the offline threshold and notification channel.

## Set up replication

1. Use verified HTTPS or a pinned fingerprint to connect to participating remote panels. Confirm that the replica can reach the primary's advertised address and database port, and check the replica's egress IP and cloud firewall.
2. Open **Replication**, choose MySQL or Redis, and select the source and target instances. Back up the destination first. MySQL can copy selected databases and optionally synchronize existing data. A full Redis sync may replace existing replica data.
3. Review pairing and initial-sync results in the job log. Confirm the replica is connected in instance-level replication settings.

See [Replication connection requirements](../../../multi-node.en.md#replication-connection-requirements) for MySQL channels, Redis public TLS, and older versions.

## Transfer files

Open **Multi-Node Center → File Transfer**, select the nodes, and check the source and target folder. Select the skip-existing option to keep same-name target files. For distribution to several servers, use **Send to Node** from **Files**. Check free space on the controller and targets, then review each node's result. See the [file transfer reference](../../../multi-node.en.md#file-transfer-and-send-to-node).

## Fill in the new node form

| Field | Example or selection |
| --- | --- |
| Name and group | Use a name such as `prod-web-01`. Grouping production and test nodes makes batch selections easier to verify. |
| Panel address | Enter the address reachable from the controller, such as `https://panel-node.example.com`. Retain the required port and path as shown in the connection string or form. |
| Access token | Copy it from multi-node access settings on the managed panel. After rotation, update the node on the controller and test again. |
| TLS mode | Use system validation for a trusted CA certificate. You can pin a self-signed certificate after verifying its fingerprint through a trusted channel. |
| Expiration date | Enter the actual service or server renewal date so node alerts can remind you. |

If the connection fails, verify the domain, port, and certificate from the controller, then distinguish **Offline** from **Auth Error**. Once connected, select **Manage** and verify the hostname before making changes. For batch operations, review the selection and each node's job result before retrying any failures.

## Check the two network connections

| Connection | What to check |
| --- | --- |
| Controller panel → managed panel | Panel address, certificate validation or pin, token, and firewall access from the controller. |
| Replica database → primary database | Primary's actual listen address and replication port, replica egress source, and source allowlist. Redis public TLS uses its own replication port. |

Stopping MySQL replication pauses the selected channel. Starting it resumes from its saved position. Removing Redis replication disconnects and promotes the replica. Rejoining may trigger a full sync. Review the instance's source and replication status after the job. Back up an existing replica's data before accepting initial sync or data replacement.

## Example: distribute an archive to several nodes

Select `release.tar.gz` in **Files** and choose **Send to Node**. Select the destination nodes and an absolute directory all of them can use, such as `/www/releases`. Choose **Skip existing** if an older file with the same name should remain. Review transferred, skipped, and failed items by node, then verify each destination. The two-pane transfer screen has a different conflict default, so check the confirmation before sending.

## Groups, alerts, and batch maintenance

- **Groups and node details.** Create a group under **Nodes** and assign it when editing a node. Verify environment tags, notes, and expiration date. Filter or search before selecting targets, and distinguish the controller's local node from managed servers.
- **Node alerts.** Set the scope, check interval, offline threshold, expiry lead time, and channels. Test delivery and verify each node's state and expiry. Update connection credentials when authorization fails.
- **Batch execution.** Review the selected nodes and the command before submitting. Check the output and exit status per node. Avoid repeating the command on completed targets.
- **Batch upgrade.** Confirm release, backups, and a maintenance window first. Check upgrade logs, reconnect status, and version per node. Diagnose failures individually before retrying.
- **Replication changes.** Use the [multi-node reference](../../multi-node.en.md) for manual pairing, adoption of historical orchestration, and Redis public TLS primary address changes. Verify peer addresses and connection state afterwards.
