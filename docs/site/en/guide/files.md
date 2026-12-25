# Files and terminal

## Upload, edit, and organize files

1. Open **Files** and enter an absolute path or browse folders. Enter an existing file path to select that file. A missing path leaves the current folder open.
2. Use the upload action to select files from your computer. Use the file's actions to edit, move, copy, or change permissions. Keep a copy of configuration files before edits and validate changes against service logs or a request.
3. Check the current directory and selection before archiving, extracting, or removing files. For a remote URL or Git clone, check the source and confirm the destination after the job finishes.
4. If an application cannot write, check the file and parent directory owners, permissions, free space, and the account the process runs under.

## Choose a transfer method

| Task | Method |
| --- | --- |
| Publish a file that can be shared publicly | Create a share link from **Files**. A directory share reflects its current contents, including eligible files added later. |
| Require authentication or support mounting | Configure **WebDAV** under **Files → More**, then verify the share path and credentials. |
| Move files between panel nodes | Use [File Transfer](nodes.md#transfer-files) and check whether existing files are skipped or overwritten. |
| Upload or download over SSH | Select an authorized SSH host in **Terminal**. File access follows the remote account's SFTP permissions. |

## Use the terminal

Open **Terminal** and confirm which host the session uses. If a remote connection fails, check the SSH address, port, authentication, and access from the same network. Save recurring commands in the terminal's command list. Confirm the host, current directory, and full command before restarting a service or removing files.

## Example: replace files for a website release

1. Copy the project's root path from **Websites** and open it in **Files**. If the site has a separate run directory, open the directory it actually serves.
2. Upload the new files to a temporary folder. Before extracting, check the archive's top-level layout and destination to avoid introducing an extra directory layer. Preview the entry file and assets, then choose whether to overwrite or skip existing files.
3. Keep a copy of the old release before replacing it. If you are relying on **Trash**, check that each file actually has a recoverable entry and verify its original path before emptying it.
4. Open the new homepage and one asset. If you see the old release, check the run directory, browser cache, and CDN cache.

## Set permissions for the account that runs the app

Open the permissions dialog and review the owner and access bits before changing them. An application needs access to parent directories to reach files. It also needs write permission on upload and cache directories. Verify changes on a small selection before applying them in bulk, especially when the directory contains sensitive configuration.

| Symptom | What to check |
| --- | --- |
| The file opens in the panel, but the website returns 403 | Check the site's run directory, entry file, and access to the parent directories for OpenResty or the application account. |
| The app can read files but cannot upload or cache | Check the actual destination, runtime account, owner, write permission, and free space. |
| An upload succeeds but extraction fails | Check destination access, space for the extracted files, and conflict messages in the task log. |

## Create a WebDAV share

Open **Files → More → WebDAV** and add a share. Select the absolute directory and enter its entry URL, such as `https://dav.example.com:8443`. For a writable share, enable authentication, set separate credentials, and adjust the upload limit for the intended use. With HTTPS enabled, the panel uses a valid certificate that matches the hostname. After saving, copy the generated share URL and verify directory listing, upload, and download with a test file.

Use unauthenticated sharing for directories intended to be public and read-only. Review the entire directory before sending its link. New files may appear in an existing directory share. To remove access, revoke the share and confirm that the old link stops working.

## Search, compare, and import files

1. Open the target directory before searching by name, then check each result's full path. Save frequently used directories as favorites and verify the selected node when switching paths.
2. Use file comparison to review configuration changes before editing. After saving, verify the effect in the app. For bulk moves and permissions, first use properties and paths to confirm the selected scope.
3. For URL downloads or Git cloning, specify a trusted source and absolute destination. Check the task log and verify the resulting file name, path, and directory structure.
4. Use file operation logs to check recent actions and results, and disk usage to identify large folders. Use the read-only browser for SQLite files. See [Terminal, SSH, and SFTP](terminal.md) for working over SSH.
