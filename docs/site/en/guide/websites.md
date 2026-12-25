# Websites, domains, and TLS

![The websites page showing project types, statuses, document roots, and SSL settings](../../../screenshots/en/websites.webp)

## Create a website

1. Install OpenResty from **App store**. Install the runtime required by your project. A static site or reverse proxy for an existing service may only need OpenResty.
2. In **Websites**, select a project type and add a project. Enter its name, domain, and directory. If you reuse an existing directory, check permissions on the subdirectories the application needs.
3. Point your DNS records at the server or upstream proxy. Allow the site's HTTP and HTTPS ports as needed, and open the domain to check the site.
4. Open the project's **Settings** to configure its certificate, runtime, and rewrite rules. Test HTTPS before enforcing redirects.

| Project type | Configuration |
| --- | --- |
| PHP or static | Add the site under PHP projects and select the PHP version or static mode. Change the runtime in project settings and use the current rewrite entry to review the saved rules. |
| Reverse proxy | Enter an upstream address reachable by OpenResty. Test that address and port from the host. |
| Go, Python, or Node.js | Enter the project directory, startup command, and listen port. Standard container-hosted projects map an additional host port for the reverse proxy. |
| Java | Run an executable JAR directly, use Tomcat for a WAR, or specify a custom command. |
| .NET or Bun | Install the runtime, then enter the startup command and port on the corresponding project tab. |

## Manage DNS and issue a certificate

1. To manage DNS in EzPanel, add and test the provider account in **Domains & SSL**, then add the domain and edit its records. You can also manage records directly with your existing DNS provider.
2. Request a certificate in **Domains & SSL** and complete the selected domain validation. Automated DNS validation requires provider credentials that can edit the domain, including at renewal time.
3. In the site's SSL settings, select the domain and a certificate that covers it. Test each bound domain and check the certificate chain, expiry, and redirects.

## Troubleshoot access

- **The site is unreachable.** Check the A and AAAA records, cloud firewall, OpenResty status, and domain binding.
- **The site returns 502 or the project fails to start.** Check project logs and test the mapped port from the host. A containerized app normally listens on `0.0.0.0` at its configured project port.
- **HTTPS fails.** Verify certificate coverage and the scheme and port used by any upstream proxy. See [CDN and visitor IPs](monitoring.md#cdn-and-visitor-ips) for traffic behind a CDN.

## Example: deploy a static site

| Field | Example | What to enter |
| --- | --- | --- |
| Domain | `www.example.com` | Use a hostname you control. Bind every hostname people will use. |
| Site root | `/www/wwwroot/example` | Enter an absolute server path. Open **Files** and check for `index.html` and the accompanying assets. |
| PHP version | Static mode | For a project that builds into `dist/`, upload its contents or point the site at the directory that contains the entry file. |

1. Create a site under **Websites → PHP projects** and enter the values above. Check for any existing files you want to keep before using the directory.
2. Open the homepage and one asset such as `/assets/logo.svg`. If only the assets return 404, check the uploaded directory structure and the asset base path in your build configuration.
3. If navigation works from the homepage but opening a subpage directly returns 404, set up your framework's route fallback under rewrite rules. Test the homepage, a deep route, and an asset after saving.

## Example: proxy a domain to an existing app

Suppose the app already serves HTTP at `http://127.0.0.1:3000`. Run `curl -I http://127.0.0.1:3000/` on the server to see whether the upstream replies. Use a regular GET if the app restricts HEAD requests.

1. Create a project under **Websites → Reverse proxy**. Set the domain to something like `app.example.com` and enter an upstream address that OpenResty can reach.
2. If OpenResty and the app use different network environments, test the address from OpenResty's network. For a containerized app, check the host mapping or the Docker network the two services share.
3. Check the status code in access logs after saving. After adding TLS, test sign-in redirects and WebSocket features. If the app redirects to the wrong URL, check its public URL and the Host and scheme headers passed by the proxy.

## Set the PHP run directory

The project root can contain your entire application while the run directory only serves public files. For example, set the run directory to the framework's `public` folder in the site directory settings. Match the PHP version and extensions to the application's requirements. The PHP CLI and the site's PHP-FPM can have different settings. After deploying, use the site error log to diagnose PHP errors, write permissions, and rewrite rules.

## Deploy a project using a language runtime

1. Install the required version under **App store → Runtimes**. Upload your project files, then select the language tab under **Websites**, fill in the working directory and domain, and set the startup mode and environment values.
2. The project port is where the process listens, and the host port is where the container is mapped. For example, a process might listen on `0.0.0.0:5185` and map to host port `46769`. Test the address reachable from the proxy, such as `127.0.0.1:46769` on the host. Allow direct public access only if needed.
3. Check **Project log** after startup. Once the process is running, check website logs to distinguish a process start problem from a domain or proxy problem. Reload the service as required after changing dependencies, runtime, or environment, then retest.

| Project | What to check |
| --- | --- |
| PHP | Version, extensions, run directory, entry file, and rewrites. The PHP projects page also manages the CLI runtime separately. |
| Go | Target Linux architecture, executable or build output, launch arguments, and listener. |
| Python | Environment version, dependencies, and launch command. With WSGI, verify the working directory and app object. With a custom command, check the actual listener. |
| Node.js | Node version, package manager, and startup script in `package.json`. Use module management for dependencies when needed. |
| Java | Executable JAR, Tomcat WAR, or custom command. Check the Java or Tomcat version, JVM arguments, and port. |
| .NET and Bun | The appropriate runtime, published files, dependencies, launch command, and listening port. |

## Site policies, snapshots, and cloning

| Setting | Operation and check |
| --- | --- |
| Redirect | Set the target, 301 or 302, and whether to retain the original path. Test requests with paths and query parameters and check for loops. |
| Hotlink protection and traffic limits | Select file extensions and allowed domains for hotlink protection. Review concurrency, per-IP, and bandwidth limits. Test normal and restricted requests after saving. |
| Proxy, rewrites, and config | Save a configuration snapshot before changing upstreams, routes, or config. Verify the OpenResty reload and the website error log after saving. |
| Configuration snapshots | Record the reason for the snapshot. See [website configuration rollback](restore.md#roll-back-website-configuration-only). |
| Clone site | Use a distinct name, domain, and destination and review the clone scope in the form. Verify that the resulting site's database, credentials, and jobs match its intended environment. |

For DNS, certificate issuance, deployment, and renewal, see [Domains and TLS certificates](domains.md).

## Maintenance mode, authentication, and caching

Open **Maintenance/performance** in the intended site's project settings.

| Setting | Operation and check |
| --- | --- |
| Maintenance mode | Specify allowed source IPs and an optional maintenance page. Verify site access from an allowed source and the maintenance response from a separate test source. Disable the mode and retest when maintenance ends. |
| Basic Auth | Set a site username and separate password. Use HTTPS and check both unauthenticated and authorized requests. Check authorization header forwarding when a proxy or CDN is involved. |
| Gzip and browser caching | Check the response encoding after enabling compression and the cache headers after changing cache duration. Give changed static assets new URLs or filenames so existing caches do not continue serving the old files. |
