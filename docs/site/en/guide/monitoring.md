# Monitoring, WAF, and alerts

## System monitoring history

![System monitoring charts for resource usage, load, CPU, and memory](../../../screenshots/en/system-monitor.webp)

1. Open **Overview** for current load, CPU, memory, disk usage, and traffic.
2. In **Tools → System monitoring**, enable long-term monitoring and save the log retention period. EzPanel stores one sample per minute. Choose a time range to review resource usage, load, and I/O.
3. Under **Monitoring report**, select an enabled notification channel and schedule. Check the displayed time zone and send a test report.

## Website monitoring

![Website monitoring showing traffic trends, request rates, and response times](../../../screenshots/en/site-monitoring.webp)

1. In **Website monitoring → Website List**, enable collection for the site and set a slow request threshold if needed.
2. In **Overview**, choose the site and time range. Check visits, traffic, status codes, and response times.
3. Use **Logs** to find a specific access, error, or slow request. For earlier entries, inspect the log file path displayed by the panel.

## Website protection and WAF

![The WAF overview showing live request rates and protection trends](../../../screenshots/en/waf.webp)

1. Open **WAF → Website protection**, select the site, and check its policy. Use monitoring mode to review rule matches in **WAF logs**.
2. Check for false positives before enabling blocking. Review the protection trends and rule matches. Check source addresses before changing site rules or the allow or block list.
3. If a legitimate request is blocked, look up its time, domain, and source in the WAF log, then adjust the relevant rule or exception.

## CDN and visitor IPs

For website logs and analytics, configure CDN source IPs in the site's log settings or website monitoring list. For WAF, enable CDN support for the site under **Website protection**, then set trusted proxy sources and headers under **Global Settings**. Verify the result using a request from a known address. See the [visitor IP reference](../../../operations.en.md#cdns-and-visitor-ips).

## Alerts and availability probes

In notification settings, add a channel and send a test message, then attach the channel to a rule. Configure node alerts separately in the Multi-Node Center. Availability probes support HTTP, TCP, and Ping. Review the history to confirm the target and expected outcome.

## Investigate a website failure from Overview

1. Under **Website monitoring → Overview**, select the site and time range. Compare request count, average response time, and error codes, and note when the change started.
2. Open **Logs** and narrow by site, time, or URL path. Pick access, error, or slow request logs according to the problem. In the request details, note the status, duration, and client information.
3. Check CPU, memory, load, and I/O in **Tools → System monitoring** over the same period. If only one path is slow, examine app logs or database slow queries. If all sites are affected, check OpenResty, networking, host resources, or a shared service.
4. If **WAF logs** show a matching domain, time, and request, check whether the action was observation or blocking. A rule match and a blocked request are different events.

| Question | Where to look first |
| --- | --- |
| What error did the client see? | Status codes and access logs. For a 502, start with the upstream service and port. |
| Where did requests come from? | Region, visitor, and client statistics. Verify the source IP configuration when using a CDN. |
| Which paths changed? | URI and source trends, followed by individual request logs. |
| Why did WAF handle this request? | Site protection settings, the matching rule and action, and the trusted proxy source. |

## Example: monitor HTTPS availability

Create and test a channel in notification settings, then add an HTTP availability probe.

| Field | Example and meaning |
| --- | --- |
| Target | `https://www.example.com/health`. Use an endpoint reachable from the server running the panel. |
| Expected status | `200`. Use the normal result for that endpoint. |
| Interval and timeout | For example, 60 seconds and 10 seconds. Choose a timeout based on the service's normal response times. |
| Certificate warning and channel | Set the number of days before expiry and choose a tested channel. |

Save, select **Check**, and review **History** for status, duration, and certificate information. HTTP, TCP, and Ping test application response, port connectivity, and host reachability respectively. If no message arrives, check that the probe or rule is enabled, the trigger condition was met, and the notification log shows a valid delivery attempt.

## Website statistics and global collection

| Tab | What to check |
| --- | --- |
| Website List | Enable collection and set the slow request threshold for the site. Make a request and verify that a record appears. |
| Region, visitors, and clients | Compare client locations, visitors, and client types for the same site and time window. Verify client IP handling behind proxies. |
| Web crawlers | Compare crawler traffic and verify User-Agent information from the access log if needed. |
| URI and source | Find which paths or sources changed, then examine specific requests. |
| Status code statistics | Select the site and time window, then drill down from a code or error type to its log. |
| Global Settings | Set retention and storage limits separately for access, slow, session, and error logs. Configure exclusions by URI, method, status, extension, User-Agent, host, or IP. Retest a normal request after changing exclusions. |

## Channels, rules, templates, and notification history

1. Under **Settings → Alert notifications**, create email, webhook, or another supported bot or plugin channel. Fill provider-specific credentials and signing details and send a test message.
2. Set a rule for the actual condition such as resource threshold, container failure, port, or process. Choose the target, threshold, interval, daily notification limit, and tested channels. Verify template values with a test message when changing the format.
3. After a trigger, check delivery and errors in notification history. If there are no entries, verify that the rule is enabled, the target met the threshold, and the daily limit has not been reached.
4. Configure node alerts from [Multi-Node Center](nodes.md#groups-alerts-and-batch-maintenance). Panel login, SSH sign-in, and certificate expiry alerts have separate entries. See [WAF setup](waf.md) for observation, rules, and bans.
