# Domains and TLS certificates

## Connect a DNS provider

1. In **Domains & SSL → DNS Providers**, choose the provider that actually hosts DNS for your domain. Enter and test credentials that can access the domain and the relevant records.
2. Add the domain under **Domains** and select the tested provider. This associates the panel with the provider. The domain's current NS delegation determines which servers answer authoritatively.
3. Record old values and TTLs before editing records. Removing an entry from the panel removes its local registration. The provider still manages existing DNS records.

## Add a record and verify DNS

| Type | Example | Verification |
| --- | --- | --- |
| A or AAAA | Point `www` to your IPv4 or IPv6 address | Use `dig www.example.com A` or `dig www.example.com AAAA` to check the record and the address clients use. |
| CNAME | Point `www` to a target hostname | Enter a hostname as the value. Resolve record conflicts as directed by the provider. |
| TXT | Certificate or service verification | Use the name and value issued by the verifier. Check the authoritative answer before proceeding. |
| MX | A mail server and its priority | Compare both values with your mail service's configuration. |

Refresh the panel list after saving, then verify from a client. Different resolvers may retain previous data, so check the authoritative answer before waiting for a TTL. With Cloudflare proxying, also verify proxy status and origin routing. Use WHOIS and the domain expiry reminder to track renewals.

## Request or import a certificate

1. A request from a row in **Domains** uses the domain's managed DNS automatically. For manual DNS or HTTP file validation, open the request form under **SSL Certificates** and choose an available validation method. Enter the hostnames and certificate brand. If the brand requires EAB, use the values it provides.
2. For automated DNS validation, choose credentials that can edit the zone. For HTTP validation, make sure the hostname routes to the site handling validation. For manual DNS, copy the exact record name and value and resume the order once the record is visible.
3. To import a certificate, supply the chain and corresponding private key where the panel requests them. Protect the key and verify expiry and hostname coverage. Deploy the resulting certificate from the certificate list or select it by hostname in the site's TLS settings.
4. Visit each hostname and check the chain, expiry, and site response before enabling HTTPS redirects and any required renewal tasks.

## Renew and diagnose certificate failures

- **Issuance fails.** Open the request task log, check the hostname and validation method, and verify provider permissions, TXT propagation, or HTTP validation site logs.
- **The certificate was renewed but browsers still see an older one.** Find where TLS terminates, then check the CDN, proxy, site binding, and reload outcome.
- **Renewal and expiry alerts.** Keep validation credentials available, then configure [certificate renewal](backups.md#project-restarts-and-certificate-renewal) under Scheduled tasks. Set expiry reminders from the relevant domain or certificate screen and check the actual expiry date if alerted.
