# Scheduled tasks and backups

## Create a scheduled task

1. Open **Scheduled tasks** and add a website, database, or directory backup, or a shell script. Select the target.
2. Set a schedule and check the Cron preview. Configure retention, timeout, retry, and alerts as needed.
3. Save the task and run it once. Check its run history and output. The panel runs scripts with Bash under its service account, which is root in a standard installation. If a script changes user, check the effective account and path permissions.

## Set up remote backups

1. In the backup settings, add and test WebDAV, FTP, SFTP, S3-compatible storage, or an installed plugin channel.
2. For S3-compatible storage, enter the endpoint, existing bucket, region, and access keys. Cloudflare R2 accepts `auto` for the region. Check your storage configuration for path-style addressing.
3. In the scheduled task, select the enabled destination and choose whether to retain a local copy. Run the task and check the log, backup record, and remote object.

## Restore and troubleshoot

Check the backup type, creation time, and target path or database before restoring. Use a temporary folder or test database to verify the contents before replacing production data. The panel upgrade snapshot covers panel software and data. Websites, databases, and container volumes need their own backups.

For failures, use the run log to distinguish export, archive, and upload errors. If an upload errors after transfer or a record is still pending, check the remote object and backup history. To change destinations, create a new channel for future runs and retain the original channel for access to older backups. See [Backup coverage](../../../operations.en.md#backup-coverage-notifications-and-credentials).

## Example: back up a database every day

1. Add a database backup in **Scheduled tasks**. Select the database instance and a specific database, such as `store`, so the first result is easy to verify.
2. Choose a daily schedule and enter a time such as **03:30**. For a custom schedule, `30 3 * * *` is the corresponding expression. Check the expression and preview shown by the form.
3. Pick a tested remote backup destination. Choose how many backups to keep, or use daily, weekly, and monthly retention. If you also keep a local copy, check free space in the local backup path.
4. Save and run the task once. Check the run result, backup record, and remote object's name and size. After the first scheduled run, verify the actual run time.

### Directory backup and URL tasks

- **Directory backup.** Enter an absolute server path, such as `/www/wwwroot/example`. Apply exclusions for caches or temporary files as shown in the form, then check the resulting archive. Use a database backup task for databases that are actively writing.
- **Shell script.** Use absolute command paths or set a working directory explicitly. Ensure a failure produces a nonzero exit status. Check run output to distinguish a script error from a timeout.
- **URL task.** Enter the URL and select GET or POST, parameters, and User-Agent as required. Review the actual response in the run log. If a request triggers business operations, validate the setup against a low-risk target first.

## Rehearse a restore and locate failures

| Object or problem | Check |
| --- | --- |
| Website or directory archive | Restore to a separate folder first. Check the entry file, directory structure, and required permissions. |
| Database backup | Follow [test database restore](databases.md#restore-a-backup-to-a-test-database) and check key tables and a representative query. |
| Missing remote object | Read the final upload path in the log. Check the bucket, prefix, retention policy, and object permissions. |
| Task does not run at the expected time | Check run history, enabled status, Cron expression, time settings, timeout, and retries. |

## Project restarts and certificate renewal

- **Project restart.** Add a restart task under **Scheduled tasks**, select the specific project, and choose a low-traffic time. After the first manual run, check project state, runtime logs, and site access before relying on the schedule.
- **Certificate renewal.** Add a renewal task and set the lead time and schedule according to expiry and issuer requirements. Confirm that DNS credentials or HTTP validation still work. After renewal, verify the certificate list, site binding, and expiry seen by an actual client.
- **Failure alerts and retention.** Select a notification channel and retry count as needed. If a task times out, use history to distinguish scheduling, export, archive, and upload problems. After changing retention, verify that the expected recovery points remain available.

For site, database, and Compose recovery across modules, see [Restore websites, databases, and containers](restore.md).

## Memory release task

Choose the memory release task type and schedule it for the intended maintenance window. It synchronizes filesystem writes and clears reclaimable Linux page cache, dentries, and inode caches. Check the output and available memory before and after the run alongside [system monitoring](monitoring.md#system-monitoring-history). If the task fails, verify that the environment supports the required Linux interface and permissions.
