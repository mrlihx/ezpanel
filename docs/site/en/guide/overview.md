# Overview and Message Center

![EzPanel Overview showing resource cards, network trends, and server information](../../../screenshots/en/dashboard.webp)

## Confirm the node and version

1. Check the node switcher first. In a multi-node setup, confirm the intended node and verify its hostname, operating system, kernel, and start time in **Overview**.
2. The top bar shows the panel version. Before updating or restarting, check the selected node and release, and prepare backups and a maintenance window. Open the node again afterwards and verify its version and sign-in.
3. The website, database, container, and scheduled task cards open the associated lists. Use the Message Center or the task window to review background operations.

## Read resource, traffic, and process data

| View | What to check | Next step |
| --- | --- | --- |
| Load, CPU, memory, and root disk | Is this a spike or a lasting change? | Compare samples, then open the matching tab or system monitoring history. |
| Traffic trends | Which interface shows higher upload or download traffic, and when? | Select the actual egress interface and time range. Totals come from interface counters. A reboot or interface replacement resets them, and forwarded traffic may be counted on multiple interfaces. |
| Network details | Which process, listener, or port belongs to the service? | Search by process name, PID, IP, or port. Inspect listeners, remote connections, and sample time. |
| Disk partitions and I/O | Is capacity low, or is the disk busy? | Check the affected mount point and device activity. |
| Processes | Which service is using CPU or memory? | Sort by usage and inspect its PID, account, and details. Use the normal service controls when you need to stop a service. |

## Follow a background task

1. When installing software, importing a database, deploying Compose, or transferring files, note the node, target, and submission time.
2. Open the task window or click the bell to open the Message Center. Filter by status and time. For running jobs, read the latest stage. For a failure, find the first error and review results per target for batch jobs.
3. After a task reports success, verify the effect in the originating module. For installations, check the instance or version and state in **App store**. For backups, check the local or remote file.
4. Before retrying, identify any resources or nodes that were already processed. Retry only the remaining work when the operation supports it.

## Example: investigate an unhealthy service

In **Overview → Traffic → Network Details**, confirm the service's listen port. In **Processes**, verify its account. If the service is running but a client cannot reach it, test its actual address and use [Audit and task logs](logs.md) to look for changes around the same time. Use [system monitoring history](monitoring.md#system-monitoring-history) to examine longer trends.
