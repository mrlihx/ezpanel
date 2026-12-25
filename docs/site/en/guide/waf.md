# WAF setup and false positives

![WAF overview with requests and protection trends](../../../screenshots/en/waf.webp)

## Observe traffic before blocking

1. In **WAF → Website protection**, identify the site and hostname to protect. Check the global operating mode, current site policy, and proxy sources.
2. Start in monitoring mode. Exercise the site's normal homepage, sign-in, API, and upload paths. In **WAF logs**, check the site, time, matching rule, and action.
3. Enable the required blocking policies when the normal flows are understood. Repeat the normal requests and review observation and block counts, status codes, and traffic under **Security overview**. If real users are affected, identify the matching event before adjusting the rule.

## Configure lists and rules

| Setting | How to use it |
| --- | --- |
| IP, User-Agent, and URL lists | Choose the appropriate allow or deny list and check the scope. With a CDN, confirm which client IP is actually used. |
| Custom rule | Name the rule, choose target sites, and verify priority, action, request field, and match criteria. Test with a normal request on a validation site. |
| Protection rules | Record the rule and its scope before changing it. Verify the request methods and sizes your apps use when tuning upload, HTTP, and API policies. |
| Rate limits and automatic bans | Set windows and thresholds based on ordinary traffic, and distinguish IP, URL, and API scopes. Review which sources will be affected before integrating the system firewall. |
| Alerts | Select a configured channel, send a test or verify summary settings, and review delivery alongside matching events. |

## Verify trusted proxies and bans

1. Enable CDN support for the site and verify proxy ranges and the actual forwarding header in **Global Settings → Trusted Proxies**. Send a normal request from a known source and check the recorded visitor IP.
2. In **WAF logs**, locate the ban entry and review its source, reason, time, and current state. Before lifting a false-positive ban, verify the actual source. Afterwards, check whether the rule, list, or automatic ban will trigger again.
3. If the forwarded IP is shown as unverified, correct the trusted source and header before relying on it for access control. Website monitoring uses separate visitor IP settings. See [Monitoring and CDN](monitoring.md#cdn-and-visitor-ips).

## Example: diagnose a blocked legitimate upload

Record the site, time, upload path, and request size. Find the corresponding WAF event and determine whether it matched a size limit, path policy, or protection rule. Compare the request with the site's legitimate upload requirements and adjust the narrowest applicable scope. Repeat the upload and check related functionality and logs.
