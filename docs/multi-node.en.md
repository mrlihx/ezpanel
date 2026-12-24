# Multi-node management

[Simplified Chinese](multi-node.md) · English

## Connect and manage nodes

![Multi-Node Center showing node status, groups, batch controls, and node alerts](screenshots/en/multi-node.webp)

1. Sign in directly on the managed panel. Open **Settings → Security Settings → Node Agent Access**, enable access, and copy the join string. You can also enter the panel address and access token separately on the controller. Store the join string as a credential because it contains the token.
2. On the controller, open **Multi-Node Center → Nodes** from the sidebar node switcher and select **Add Node**. Paste the join string or enter the connection details. Test the connection before saving. Use system CA verification for a trusted certificate. You can pin a self-signed certificate after verifying its fingerprint.
3. Use the node list to view connectivity, versions, and resource summaries, or to organize nodes into groups. Select nodes to run commands or upgrade them using the batch actions next to **Select All**. Review the result for each node. A batch upgrade updates and restarts the selected managed panels. Use **Node Alerts** to choose the monitored nodes, offline threshold, expiration reminders, and notification channels.

Adding nodes, granting access, and running batch operations require a controller administrator session. Other users need the relevant module permission and access to the selected node. After rotating a node's access token, update the node configuration on the controller.

| Page              | Panel path                 |
| ----------------- | -------------------------- |
| Nodes             | `/nodes`                   |
| MySQL replication | `/nodes/replication/mysql` |
| Redis replication | `/nodes/replication/redis` |
| File transfer     | `/nodes/transfer`          |

## Replication connection requirements

Cross-node orchestration requires the controller to connect to managed panels over HTTPS with certificate verification or pinning. The replica connects directly to the primary database at the specified address and port. Verify any suggested address and replica egress IP against the actual path between the two databases. Configure the panel address, database replication address, and cloud security group separately.

**Multi-Node Center → Replication** lists relationships registered by this controller. View manual pairings in each database instance's replication settings. The center reads live status from the instances. Registered relationships remain visible while nodes are unreachable, source identity is unverified, or a Redis TLS migration is pending. Operations on those rows are unavailable until their state can be verified.

### MySQL

1. Open **Multi-Node Center → Replication → MySQL** and select **Add Replication**. Choose the primary and replica nodes and instances. For different nodes, enter the replica's actual egress IP for the connection to the primary. Choose which databases to replicate or leave the selection blank for all application databases. **Sync existing data** performs an initial sync. Back up the target databases first. The task log reports pairing, configuration, and initial sync.
2. Start, stop, or delete an individual replication channel from its row. Stopping pauses its replication threads. Starting resumes from its saved replication position. Deleting removes the channel and retains the replica's existing data. It also removes the associated primary pairing and firewall permissions when ownership can be verified and the resources are unused by other relationships. If cleanup was skipped, check the primary's instance settings.
3. In the primary instance settings, view a pairing record's configuration code and replica allowlist. For manual pairing, paste the configuration code in the replica's instance settings. Protect the configuration code as you would a password.

Default and named channels on the same instance are managed separately. If an older node lacks safe default-channel controls, upgrade the replica panel first. Upgrade is also required when a channel name conflicts with another channel's record ID on an older node. If the source address, port, or replication account has changed, the center rejects the operation. Check the channel in the instance settings.

### Redis

You can select multiple replicas when adding replication from the center. To pair manually, generate a pairing token under **Act as Primary** and paste it under **Act as Replica** in the replica's instance settings. Both workflows support the following modes.

| Mode                  | Primary address and access control                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  |
| --------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Private network / VPN | Enter a private address, an encrypted VPN address, or an internal hostname that resolves to the intended network from the replica. To add firewall permissions automatically, enter the replica's egress IP on that network.                                                                                                                                                                                                                                                                                        |
| Public TLS            | The panel fills in the primary's public IPv4 address when it can detect one. You can also enter the address yourself. Enter the replicas' public egress IPv4 addresses in the allowlist. First-time setup briefly restarts the primary and assigns a dedicated TLS port. Subsequent setup uses the bound port. The panel configures the allowlist. Permit those sources to reach the TLS port in your cloud security group as well. The ordinary remote access option is available in private network and VPN mode. |

Run the primary and set an instance password before generating a pairing token. New Redis instances start with the password `123456`. Change it in the instance settings before enabling remote access. If the panel reports missing public TLS capabilities, upgrade the nodes involved before pairing.

**View Pairing Token** shows the connection mode, address, port, current allowlist, and token as read-only information. **Regenerate** opens the existing token form. When the public IPv4 address changes, use **Change TLS Primary IP** in the primary's instance settings on the controller. The task first checks that the primary and managed replicas are running and that the replication source still matches. It then rotates the certificate and keeps the TLS port, briefly interrupting replication. It reconnects replicas registered by this controller. Reconnect manually paired replicas with the new token. If some managed replicas fail to reconnect, retry with the same target IP and check the task log. Initial pairing or migration can trigger a full sync and replace existing replica data. Before joining a replica that already contains data, back it up and confirm data replacement. Without that confirmation, join an empty instance in read-only mode.

Deleting Redis replication from the center disconnects and promotes the replica, retaining its existing data. The panel removes the associated primary pairing record and allowlist entries when it can. Pairing again can cause a full sync. Delete is the available Redis replication action in the center.

### Previous orchestration after an upgrade

Refresh the replication list after updating. The panel checks existing registrations, retained tasks, and current instance configuration to recover relationships it can verify. If local history identifies a candidate that needs review, verify the node, instance, address, and MySQL channel under **Previous orchestration needs review**, then select **Confirm registration**. Confirmation records the relationship on this controller. If the task history is missing, check the existing replication configuration in the relevant instance settings.

## File transfer and Send to Node

- The file browsers under **Multi-Node Center → File Transfer** start at `/www` on first use or when switching nodes. Reopening the page restores the previous directories when available. Select files or folders and send them to the other side. Review the destination and automatic extraction setting. The confirmation dialog defaults to overwriting same-name files. Select **Skip existing** to preserve files on the destination.
- **Send to Node** in **Files** supports selecting multiple files or folders and sending them to multiple nodes. Use the path pickers for the source and destination. The destination picker starts at `/www`, and existing files are skipped by default. A multi-node job uses the same absolute destination directory on every target.
- The controller stages and relays the data, then uploads it to the targets in chunks. Directories are archived automatically and can be extracted on the target. For large transfers, check connectivity and free storage on the controller and targets. The task log reports success, skips, and failures per target. If prompted, upgrade the source or target panel named in the message.
- If a manually entered path is missing in the file browser, the browser keeps the current directory. Entering a file path opens its parent folder, scrolls to the file, and selects it. For ongoing folder synchronization, install Syncthing from the app store and configure devices, shared folders, and synchronization direction.

[Back to installation and operations](operations.en.md#where-to-find-common-features)
