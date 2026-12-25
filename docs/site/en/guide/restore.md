# Restore websites, databases, and containers

## Identify what must be restored

| Target | What the backup should cover | Where to verify |
| --- | --- | --- |
| Static site or reverse proxy | Site files, run directory, site or proxy configuration, and domain bindings | A temporary directory or validation site |
| Website with a database | Files and database from a consistent recovery point, environment configuration, and uploaded files | A temporary directory and test database |
| Compose application | Compose configuration, environment values, named volumes, bind mounts, database backups, and image versions | A validation project with separate ports and data paths |
| Website configuration only | The expected revision in the site's configuration snapshots | Site settings and a test request |
| Panel software and panel data | Pre-upgrade panel snapshot and separate workload backups | Review the snapshot and service state in [upgrade rollback](../../operations.en.md#roll-back-from-an-upgrade-snapshot) |

## Restore a website with its database

1. In [Scheduled tasks and backups](backups.md), check the times and locations of the site and database archives. Choose a consistent recovery point. When the backup times differ, account for writes that occurred between them.
2. Extract the site into a temporary directory. Check the layout, app configuration, and upload directory. Create a validation database, follow the [test restore](databases.md#restore-a-backup-to-a-test-database), and check the tables and key records.
3. Open a validation site or start the app in isolation. Set its runtime, run directory, and test database connection. Test the homepage, sign-in or a representative query, and the upload directory. Keep the validation deployment separate from production notifications and write targets.
4. Before production restoration, back up the current state and pause writes. Switch the files and database connection, verify domains, TLS, jobs, and access, then resume tasks and traffic. Keep the previous data and working backups until validation is complete.

## Restore a Compose service and its volumes

1. Open the project under **Docker → Compose**. Save the working Compose file, environment values, and image tags. Use the mount details to identify named volumes, bind mounts, and any database outside the project. Check the corresponding backups.
2. Restore data to separate volumes or directories in a validation environment using compatible images and configuration. Point external volume names and absolute paths at the validation targets. Restore databases using the application's supported export and import procedure.
3. After pausing production writes, restore production data. Start dependencies and wait until they are ready before starting app services. Check container logs, health, persistent data, and a representative application query.
4. If an application version is incompatible, check whether it already ran a database migration. Rolling back an image or Compose file changes the service definition. Restore workload data from the compatible recovery point separately.

## Roll back website configuration only

If the change was in the OpenResty site configuration, open configuration snapshots in the site's settings. Verify the time and note, then restore the target revision. The panel restores the configuration and reloads OpenResty. Verify the domain, proxy, certificate, and access log. Restore files and databases from their respective backups when needed.
