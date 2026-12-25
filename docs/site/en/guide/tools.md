# System tools

Select a maintenance tool from **Tools**. Confirm the current node and keep a management connection open when changing networking, mounts, or services.

| Tool | Operation and check |
| --- | --- |
| Disk Cleanup | Review the scanned paths and planned removals, including logs, caches, and backups. Check free space after cleanup. |
| Systemd services | Find the unit by name, check dependencies, and start, stop, or restart it. Verify status and logs. |
| hosts | Edit hostname mappings on the host. Use `getent hosts` to verify the result. |
| IP Settings | Check the interface, address, routes, and gateway. Try the change, verify a new connection, then confirm within the countdown. EzPanel attempts restoration on timeout. |
| Time Zone Settings | Verify the system time zone and check when scheduled tasks and reports will run. |
| Mount Disk | Verify the device, filesystem, and mount point. Use `findmnt` to check the active mount. |
| Mirror Source | Verify the Linux distribution and repository URL, then refresh the APT index. Configure Docker registries separately in Docker settings. |
| Command auditing | Choose a time range and look up relevant command records. |
| Swap / Virtual Memory | Check available space, configure swap, and use `swapon --show` to verify the active settings. |

See [System monitoring history](monitoring.md#system-monitoring-history) for resource metrics and retention settings.

## Example: investigate a sudden loss of disk space

1. In **Overview**, identify which filesystem is filling up. Use `df -h` to confirm the mount point if needed.
2. Scan for cleanup candidates in **Tools → Disk Cleanup** and review the estimated savings. Use the large-file search on the affected mount to find logs, archives, uploads, or application data.
3. Check retention and ownership before selecting items. Clean up files whose role you can identify, then recheck available space. If backups account for most of the growth, review their retention or destination under [Scheduled tasks and backups](backups.md).

## Check Systemd service and startup status

1. Search by unit name and filter by runtime or startup status. Check whether the service is currently running and whether it is enabled to start at boot.
2. Before restarting, check what the unit serves. Refresh its status after the change and open recent logs to locate the first startup error.
3. You can cross-check with `systemctl status <unit-name>`. Test the service by opening a dependent application or making a request.

## Try network changes and check mounts

- **IP Settings.** Record the old address and gateway and keep provider console access available. Select the interface, choose DHCP or static addressing, and check the prefix and gateway if static. Try the change and verify the new address from a second SSH or browser connection before confirming.
- **Mount Disk.** Identify the device, partitions, and filesystem, and choose the mount directory. Use `findmnt <mountpoint>` and `df -h <mountpoint>` to verify the source and capacity. When mounting a volume over an existing directory, the directory shows the volume's contents. Check the data and permissions before starting services that use it.
- **Time zone and scheduling.** After changing the time zone, check the displayed time and review the next scheduled task or monitoring report.

## hosts, repository mirrors, and swap

- **hosts.** Save the current file, then edit local IP and hostname mappings. Use `getent hosts example.com` to check local resolution after saving. Other hosts use their own settings or DNS.
- **Repository mirrors.** Select a mirror for the server's distribution and release, apply it, then refresh APT indexes and check the result. Docker registry mirrors and app download sources are configured separately.
- **Swap.** Check the filesystem, space, and current swap before configuring it. Verify the active device or file using `swapon --show`. Before resizing, review memory and workload state along with the panel prompts.

## Scheduled cleanup and command auditing

1. After manually reviewing cleanup candidates, set a schedule and log retention. Run the first cleanup when you can check its results and verify actual available space.
2. In **Command auditing**, filter recorded events by time or command. Confirm the host and execution time and cross-check [panel audit logs](logs.md) or the relevant service logs. If a record is missing, check collection state and scope first.
3. Refresh the appropriate tool after a change. For networking and mounts, verify with a real service connection or an operating system check such as `findmnt`.
