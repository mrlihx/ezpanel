# Databases

![The MySQL database list showing accounts, backups, and import actions](../../../screenshots/en/databases.webp)

## Install an instance and connect an application

1. Install the engine from **App store**, then open **Databases** and select MySQL, PostgreSQL, MongoDB, or Redis.
2. Check that the instance is running. Use the toolbar controls for a single instance or the individual instance controls for multiple instances. In MySQL, **Add Database** can create a database and its account together.
3. Use the instance's address, port, and credentials in the application. If both services run in containers on the same host, check their Docker networks. The host's `127.0.0.1` and an app container's `127.0.0.1` refer to different environments.
4. If a service needs remote access, restrict the listening port and allowed sources and check your cloud firewall. Change a new Redis instance's initial password before allowing remote connections.

Register an existing SQLite 3 file from the SQLite tab or open it in the read-only SQLite browser from **Files**.

## Back up, import, and diagnose

1. Use the relevant database's backup action and verify the timestamp and database name. See [Scheduled tasks and backups](backups.md) for recurring or remote backups.
2. Before import, confirm the engine, format, instance, and target database. Import to a test database first and check the tables and application queries before a production restore.
3. For connection failures, test the actual address and port from the application's environment, then check credentials, allowed sources, and grants. Use MySQL instance settings to inspect metrics, live sessions, and slow queries.

Set up MySQL or Redis pairing in instance settings, or [orchestrate replication](nodes.md#set-up-replication) in the Multi-Node Center.

## Example: create a MySQL database for an app

Choose **Add Database** on the MySQL tab. Replace the example names and choose the actual connection source.

| Field | Example | What to enter |
| --- | --- | --- |
| Database and username | `store`, `store_app` | Give the app its own account. Check the target MySQL instance before submitting. |
| Character set | `utf8mb4` | A common choice for new apps. For migrations, follow the source database and application's requirements. |
| Password | Generate it in the form | Save it to the application's credential configuration. |
| Access rights | Local or specified IP | Use the source MySQL will see. A container or remote app can connect from an address other than the host's public IP. |

Match the application's host, port, database, username, and password to the instance, then test from the application's own environment. When changing a password, identify callers first, update their credentials, reload them, and test a new connection. **Permissions** controls account sources. Check listeners and firewall rules separately.

## Find data in each engine

| Engine | Where to look |
| --- | --- |
| PostgreSQL | Check the database and account on the relevant instance. Before importing, confirm that the client tool matches the backup format and that the target database is correct. |
| MongoDB | Open data management from the database list, choose a collection, and check your filters. For failed connections, check the authentication database in the app's URI. |
| Redis | Open the instance data browser, choose a logical database, and look up a key. Check its type and remaining lifetime. If the app sees no data, compare the instance and logical database it uses. |
| SQLite | Register the SQLite 3 file by its server path, then select a table in the browser. Verify that the panel and app paths refer to the same file. |

## Restore a backup to a test database

1. Download or locate a backup from the original database. Create a test target such as `store_restore` on the same engine.
2. Open **Import** for the test database. Choose an upload, existing backup, or server file as offered by the form. Confirm the file format and target name before running the import.
3. Check the result by reviewing tables, records, and a representative query. If a SQL file contains statements that create or switch databases, check those names before deciding which environment to use.

| Symptom | What to check first |
| --- | --- |
| Connection timeout | Test the address, port, network, and firewall from the application host or container. |
| Access denied | Verify the account, password, database grants, and client source address. |
| The uploaded backup did not change the data | Check the import log for parsing errors and confirm the selected instance and database. |
| More slow queries after import | Compare MySQL slow query logs, sessions, and metrics to identify the affected queries before tuning. |

## Register a remote database and switch instances

1. Under MySQL, open **Remote Database** and add an address and port the panel server can reach, together with the authorized management credentials. Grant remote access only from the intended source on the database host.
2. Test and save the connection. Filter by database location or instance. Before creating a database, restoring data, or editing an account, confirm whether the target is local or external.
3. For multiple managed instances, use each instance's settings to verify state, port, container address, and data directory. After changes to a port or password, test the instance before updating app or scheduled task settings.
4. Check which databases share an account before changing grants or credentials. PostgreSQL creation lets you create a new account or reuse an existing role where offered. Check other callers before rotating a shared role's password.

## Table backups, removal recovery, and performance

- **Table backup.** In MySQL use **Table Backup** for the target database, select the tables, then verify the output and backup history. If the selected tables depend on other tables, include that data or take a complete database backup.
- **Trash.** Before deleting a database, confirm how to recover it and keep a separate backup. For a recovery from **Trash**, verify the original instance, database, and file, then confirm the destination and check for same-name data.
- **Performance analysis.** Start with live metrics and sessions, then use slow queries to identify the affected workload. Change parameters individually and measure the result. Review Redis persistence and memory policy, MongoDB cache and slow operation settings, and PostgreSQL connection and memory settings in their instance settings.
- **Replication.** Use instance settings for manual MySQL or Redis pairing or [Multi-Node Replication](nodes.md#set-up-replication) across nodes. Keep backups separately from the replica.
