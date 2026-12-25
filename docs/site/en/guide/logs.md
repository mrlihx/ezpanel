# Audit and logs

## Find the right log

| Question | Where to look | Useful fields |
| --- | --- | --- |
| Who changed a panel setting, and when? | **Audit logs → Panel logs → Audit logs** | Time, account, source IP, action, and result. |
| Why did panel sign-in fail? | **Audit logs → Panel logs → Login logs** | Username, source IP, and result. Host SSH sign-ins have their own log. |
| Why is the panel unhealthy or unreachable after an update? | Panel runtime logs, or `sudo ezpanel logs` over SSH when the panel is down | Startup time, release, and the first error. |
| Which scheduled task failed? | Panel scheduled-task logs or run history in **Scheduled tasks** | Task, actual run time, outcome, and output. |
| Why did a site return 5xx or get blocked? | Website logs, monitoring logs, or WAF logs | Site, time, URI, status, duration, and WAF action. |
| What went wrong with a particular instance or container? | Application logs under **Audit logs**, or a container's logs under **Docker** | Software, version, instance, container, and log source. |
| What happened after an operation was submitted? | Message Center or the background task window | Task, stage, error, and individual target results. |

## Correlate actions and failures

1. Record the node, time, affected site or app, and symptoms. Start with a narrow time range and widen it as needed.
2. Use the log closest to the failure. If a deployment job failed, open the task log. If the job succeeded but the service misbehaves, check logs or metrics for the service itself.
3. Compare the audit history over the same time range. Identify the account and object involved, then verify the resulting state with the configuration, service status, or a test request. Panel and SSH login records cover different entry points.
4. If a panel window only shows recent log lines, use the displayed path to find archived or rotated files. Before sharing an excerpt, remove credentials, cookies, private paths, and personal details while retaining the relevant timestamp, status, and error.

## Example: retry a failed Compose deployment

1. Find the deployment in the Message Center and identify the first error. If the job failed during image pull, check the image name, tag, registry credentials, and mirror.
2. If the image pulled but a container did not start, open the project under **Docker → Compose** and review the failing service's logs. Identify port conflicts, missing variables, and incorrect mounts separately.
3. Check for containers, volumes, or project records left by the first run. Preserve persistent data, correct the configuration, and retry the existing project. Then test an actual request.
