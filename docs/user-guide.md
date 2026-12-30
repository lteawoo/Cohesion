# Cohesion user guide

## Quick Start

### Install with Homebrew

```bash
brew install lteawoo/cohesion/cohesion
brew services start cohesion
```

Then open `http://localhost:3000`. Linux Homebrew services use `$(brew --prefix)/var/cohesion` for state, or `/var/lib/cohesion` if the service account can write that directory and read its existing config.

### Or Download a Release

1. Download the latest package from [GitHub Releases](https://github.com/lteawoo/Cohesion/releases).
2. Extract the archive.
3. From the extracted directory, run `./cohesion` on Linux or macOS, or `.\cohesion.exe` in Windows PowerShell. A new direct Linux install under your own account defaults to `~/.cohesion`.
4. Open `http://localhost:3000` in your browser.

If your existing direct Linux install keeps its config and database under `/var/lib/cohesion`, set `COHESION_STATE_ROOT=/var/lib/cohesion` when starting it and when running password recovery. Linux systemd and `.deb`/`.rpm` services use `/var/lib/cohesion` by default.

### Run a release binary at boot

Use these commands for a production binary at a permanent path. Homebrew users should keep using `brew services`. For Docker, inspect the host's Compose restart policy. For an existing Linux package or archive service, keep its original unit and use `systemctl`. Stop any existing instance before switching managers. Back up the state directory, including config, database and secrets. Confirm the actual path before continuing.

On macOS or Linux, run the following from the extracted directory under the account that owns the data. Replace the example path if you use custom state. The account needs execute access to the binary and read/write access to state. Ensure it can also reach every share without a desktop session.

```sh
sudo ./cohesion service install --user "$(id -un)" --state-root "$HOME/.cohesion"
sudo ./cohesion service start
./cohesion service status
sudo ./cohesion service enable
```

On Windows, open an administrator PowerShell in the installation directory. Use the original user's absolute state path. Register the service first, then grant `NT SERVICE\Cohesion` read and execute access to the program and modify access to its state directory. Grant only the required access to shared files. Mapped drives from a desktop session may be unavailable.

```powershell
.\cohesion.exe service install --state-root "C:\Users\Alex\.cohesion"
# Check the service account permissions before starting.
.\cohesion.exe service start
.\cohesion.exe service status
.\cohesion.exe service enable
```

Check the server address and existing account before enabling startup. Stop immediately if you see initial setup on an existing installation. Verify the original directory, database path and account permissions. A missing disk or network mount can leave an empty mount point. Check that storage is mounted before starting the service.

- `start`, `stop` and `restart` affect the current process. `enable` and `disable` change startup at boot.
- `status` reports JSON. An unknown field means the manager could not confirm that setting.
- `uninstall` removes the registration created by this command and leaves state on disk. Stop first. Use the package manager to remove package services.
- In **Settings → Server → Service management**, administrators can refresh status. Available controls depend on the manager. If an OS request is denied, use the local CLI with administrator privileges. The existing server restart button reloads the application within its process.
- After repeated startup failures, inspect logs before trying again. For launchd, wait two minutes after four failed starts. For systemd, check `journalctl -u cohesion`. For Windows, check Service Control Manager events.

For a manual upgrade, stop the service, back up state and replace the binary at the registered path. Start it and verify `/api/health`, the version and existing shares. If verification fails, stop it and restore the previous binary and matching state backup before starting again. Windows in-app updates need service control and installation directory permissions. Prefer a manual upgrade when these permissions are unavailable.

#### Service account checks on macOS

During `sudo ./cohesion service install`, the installer runs `/bin/test` through non-interactive `/usr/bin/sudo` as the selected account. macOS resolves its groups. The account must be able to execute the binary and read, write and enter the state directory. If a check fails, verify the account's permissions and local sudo policy. The installer does not change group membership or file permissions.

#### Optional web restart on Linux

For a binary registered with `cohesion service install`, the web UI checks whether the service account can restart `cohesion.service`. Some polkit versions reject queries with unit and verb details from an unprivileged process. If the restart control is missing, a host administrator can opt in with the following policy. Cohesion installs no rules automatically.

1. Review [the action definition](polkit/kr.taeu.cohesion.policy) and [the example rule](polkit/49-cohesion.rules). Use a dedicated service account. Any process running as that account will be able to restart this unit. Replace `REPLACE_WITH_SERVICE_USER` with the exact local account name.
2. Install the action under `/usr/share/polkit-1/actions/` and the edited rule under `/etc/polkit-1/rules.d/`, keeping their filenames. Both files must be owned by root and writable only by root. Check for existing files and conflicting rules first.
3. Refresh **Service management** as a Cohesion administrator. The `kr.taeu.cohesion.restart` action only enables the control. systemd checks `org.freedesktop.systemd1.manage-units` for the exact unit and restart verb on each request. The example grants no startup changes or control over other units. After a restart, verify the new PID and health. To revoke these grants, remove only the two files you added and refresh the page.

New CLI registrations use `KillMode=mixed` so systemd signals the main process first and lets the restart command finish. Remaining processes are subject to systemd's final kill phase. Existing units are unchanged. If a restart returns HTTP 503, check the PID and journal before retrying. A denied request leaves the PID unchanged, while an older unit may have restarted before it could acknowledge the request.

### Install with Docker Compose

Open the Cohesion source directory with `compose.yaml`. Create a `.env` file there with the absolute path of an existing folder or drive on the Docker host.

| What to share | Entry in `.env` |
| --- | --- |
| A Windows drive | `COHESION_SHARE_PATH=D:/` |
| A Windows folder | `COHESION_SHARE_PATH=D:/Media` |
| A Linux folder | `COHESION_SHARE_PATH=/srv/media` |
| A macOS folder | `COHESION_SHARE_PATH=/Users/alex/Media` |

On Windows, use Docker Desktop in Linux containers mode and make the drive available for file sharing if Docker Desktop prompts for access. Run the following from the source directory.

```sh
docker compose up -d --build
```

Open [localhost:3000](http://localhost:3000), finish administrator setup, and add a space. The folder picker starts at `/shares`. With the whole D drive connected, `D:\Media` is `/shares/Media` and `D:\Projects` is `/shares/Projects`. Each can be its own space with its own permissions. Folders you add on the host appear under `/shares` without recreating the container.

- The mount is read/write by default. Changes in Cohesion update the original files when the container's user has permission. To make the mount read-only for every space on it, set `read_only: true` on the `/shares` volume entry in Compose. On Linux the image uses UID and GID 1000 by default. Set `COHESION_UID` and `COHESION_GID` in `.env` before the first build if the folders require a different account.
- The `cohesion-state` volume keeps the database, configuration, and credentials when you recreate the container. Keep the Compose project name and volume when updating. `docker compose down -v` removes the state for this installation.
- Set `COHESION_HTTP_PORT` in `.env` to change the host port. Set `COHESION_BIND_ADDRESS=0.0.0.0` to allow connections from your LAN. The default publishes HTTP and WebDAV on loopback. FTP and SFTP are disabled and their ports are unpublished in the Compose example.
- If a Linux host already mounts an SMB share in a local directory, use that directory as `COHESION_SHARE_PATH`. Mount it on the host before starting Compose.

## Find recent files on Home

Choose **Cohesion** in the header to return home. **Recently added** shows files the server first found after it finished indexing a space for the first time. A photo copied into a space today appears under today even if its modification date is years earlier.

**Recently opened** shows your own viewing history across devices signed in to the same account. Opening a file again moves it to the top of your history. Both tabs show only spaces you can currently read. Choose a file’s location to go to its containing folder.

**Continue where you left off** appears above the tabs when you have a video, PDF, or CBZ comic in progress. Each card shows your saved time or page, a progress line, and a cover or video thumbnail when available. Choose one of the three most recently opened items to resume. Videos open paused. Reaching the end removes the item from this section. Opening a finished document directly still returns to its last page.

## Keep favorite files and folders

In a space, open a file or folder's action menu and choose **Add to favorites**. On a phone, press and hold the item and open **More**. Choose **Favorites** in the sidebar or mobile navigation to open the file or enter the folder. Choose **Remove from favorites** in the item menu to unpin it. Favorites start in the order you pinned them, newest first. Use the sort menu to order them by name, size or modification time. Favorites are private to your account and available on your other signed-in devices.

Renaming or moving an item through Cohesion updates its favorite, including entries inside a moved folder. Moving it to trash removes the favorite. The list only shows items in spaces you can read. If you move a file directly on the host, add its new location to Favorites. If an external application replaces a file at the same path between scans, the favorite continues to open that path.

## Connect an SMB share

Sign in as a server administrator and choose **+** in **Spaces**, then **SMB**. Enter the server name, share name and an account that can read the share. Test the connection, choose the folder to expose, and add the space. Select **Local** to add a folder already mounted by the host.

Cohesion connects from the server or container to TCP port 445 using SMB 3.1.1 with signing. Use a dedicated read-only account. Limit its access on the SMB server to the folders you intend to publish. Configure the Samba share to disallow symbolic links if another account can modify its contents.

Members with read access can browse and download individual files. In **Settings → External storage**, administrators can test a connection, replace its password, and pause or resume it. Pausing the connection interrupts new reads in every space that uses it.

## Connect Google Drive

1. As a server administrator, choose **+** in **Spaces**, then **Google Drive**. If setup is required, copy the callback address shown by Cohesion.
2. In a Google Cloud project, enable the Google Drive API and create a **Web application** OAuth client. Add the callback address under **Authorized redirect URIs**, then download the client JSON.
3. In Cohesion, select the JSON and choose **Save and continue**. The callback must use the server's public HTTPS address or HTTP on localhost.
4. Choose **Google account connection**, complete Google's consent flow and select the folder to add.

Cohesion requests read access to the files your Google account can see. Space members can browse and download ordinary files within the selected folder. Manage or reauthorize the connection in **Settings → External storage**. Reauthorization uses the original Google account.

For server-managed installations, set `COHESION_GOOGLE_DRIVE_OAUTH_FILE` to the Web client JSON path and `COHESION_GOOGLE_DRIVE_REDIRECT_URI` to the registered callback before starting Cohesion. Keep that file in server storage with restricted access. Cohesion uses these settings when present. For UI-managed setup, keep the database and external storage encryption key together in server backups.

## Browse a space

Folders, search results, Home and Favorites share the album and list views. Use the view switch to change all four for your account in this browser. On a desktop, click to select a file and double-click to open it. On a phone, tap to open and press and hold to select. When you download a selection from several spaces, each space produces a separate download. Your browser may ask you to allow multiple downloads. From Home or Favorites, follow an item’s location to upload to its folder, rename the item or move it.

The footer shows the current folder. If a long path runs out of room, open the ellipsis to jump to a parent folder. In grid view, file names can wrap to three lines. Selecting a file shows its name and size one line above the path. Selecting several files shows their count and combined size. When the selection includes a folder, the footer omits the size.

Cohesion indexes files and prepares thumbnails and covers on the server, including when every browser is closed. The grid shows the file icon until an image is ready. Opening a folder leaves the worker’s queue in its original order. Video thumbnails require FFmpeg. For seekable videos, the worker uses ffprobe to find the frame at 10% of the running time. If that frame is nearly black, it tries one third of the way through. Without a usable duration or direct seeking, it tries one second, then the start. Existing video thumbnails stay visible while the worker refreshes them after higher-priority new files.

The worker uses the following sources for file covers.

| Format | Cover shown in the grid |
| --- | --- |
| PDF | First page rendered by the built-in PDFium engine. Password-protected PDFs keep their icon. |
| MP3, AAC, WAV, FLAC, M4A, M4B, OGG, OGA, Opus | Embedded album artwork. The audio player uses the same cached cover. |
| DOCX, XLSX, PPTX | The raster thumbnail designated inside the Office package, when the authoring application saved one. |
| ODT, ODS, ODP, ORA, KRA | The preview image saved inside the document or artwork. |
| EPUB, CBZ | The EPUB's designated raster cover, or the first image page in CBZ sorted by name and number. |
| JPEG, PNG, GIF, WebP, BMP, TIFF | A scaled image. |

For Korean PDFs without embedded fonts, the server uses Malgun Gothic on Windows, an Apple Korean font on macOS, or a supported Noto CJK or Nanum Gothic installation on Linux. Missing glyphs can occur if the server lacks a suitable font.

Pages and album covers retain their proportions in the grid. Files without a supported cover keep their icon until the file changes. Plain text, source code, general archives and legacy Office documents also use file icons. A grid cover can be available even when the full document format has no dedicated viewer.

Open **Tasks** at the bottom right of the explorer, including on the home or search screen. The panel shows what the workers are doing across the spaces you can read. Each row shows the current file or folder. When a batch finishes, its result stays in recent activity for up to one hour. Open a partial or failed result to see up to five affected paths. Checks that find no changes leave no entry. Other members can see the shared processing triggered by your upload. Your personal transfer entries stay in your browser tab. On a phone, the panel opens from the bottom. **Download started** means the browser has taken over the download. Check your browser’s downloads for its final status.

**My transfers** shows browser transfers. **Server jobs** shows the number of entries found during indexing and the number of thumbnails processed out of the batch total. The task summary can show progress and issues that need attention at the same time. A previous scan failure appears as **Resolved** once the space is online again. Clearing recent results only changes your view in this browser. Unresolved issues remain visible.

### Manage file processing

Sign in as an administrator and open **Settings → File processing**. Check whether the server detects FFmpeg, then select a space to see which thumbnails still need attention. Each failed file shows its relative path and the reason processing stopped.

After correcting the cause, retry the failed thumbnails for that space. An unresolved file stays on the list while the worker retries it and disappears when its thumbnail is ready or the source is removed. Clearing a result in **Tasks** only dismisses it in your browser. The settings page keeps showing the server’s current state even after the recent activity has expired.

Choose **Manage index** beside a local space to check the last scan, indexed files and folders, and generated thumbnails. Expand a scan to see additions, modifications, removals and exclusions. Administrators can see the latest 50 scans with changes per space within 30 days, with up to 100 relative paths per scan. **Rescan** checks the entire space for changes.

Under **Index settings**, pause processing to keep existing search results while stopping new scans and thumbnail jobs. Current processing can finish. The pause persists across server restarts. Resuming checks the entire space. Thumbnail priority applies across spaces. The server processes one thumbnail at a time by default. Raising **Concurrent thumbnails** to two, three or four may increase CPU and memory use.

To exclude a folder, right-click it in the explorer and select **Exclude from index…**. You can also open **Index settings** under **Settings → Spaces**. Enter a space-relative folder such as `Movies/temp` or an extension such as `.tmp`, press Enter and save. Folder rules include subfolders. Excluded files leave search and recently added lists after the next scan. Their cached thumbnails are removed. Files, permissions, favorites and reading or playback progress are preserved. Remove a rule and save to include those files again. Exclusions do not restrict access.

### Manage external tools

Open **Settings → External tools** as an administrator. Expand **FFmpeg** to see the executable paths and versions used by the server. Video thumbnails need FFmpeg. Resolution conversion also needs ffprobe and a supported video encoder. Image thumbnails use the built-in decoder.

On a Windows x64 ZIP installation, **Install or update** downloads a pinned FFmpeg bundle and verifies its checksum. Cohesion activates the pair after both programs pass their version checks. If the download or verification fails, the previous installation stays active. Existing manual installations in the service account’s configuration directory under `media-tools` and on its PATH remain usable.

For a system-managed installation, install or update FFmpeg with the server’s package manager and choose **Recheck**. If you changed the service account’s PATH, restart the service so it inherits the change. When Cohesion detects the restored tool, the worker retries thumbnails that failed because of it. **Manage tool** beside a tool-related failure opens the corresponding entry.

## Review storage and duplicates

Open **Storage insights** and choose **Start analysis**. One analysis runs on the server at a time. You can leave the page and check progress or cancel from **Tasks** in the explorer. Results belong to your account, expire 30 minutes after completion and disappear on server restart. Analysis stops after six hours. An offline space may be skipped.

Select a space or a rectangle to explore folder sizes. The map shows up to 12 of the largest entries. The list includes smaller entries and replaces the map on phones. Select a file type below the usage bar to filter the list. Select a file name to preview it or the folder icon to open its location. Use Back to return to the list.

**Used** includes trash and items outside the search index. File distribution and daily history cover indexed files. The server records the first successful indexed size of each day and shows up to 90 observations per space. Missing days have no measurement.

**Duplicates** groups nonempty files across readable local spaces by size and content. Expand a group to compare paths. Choose **Keep this file** to change the retained copy for this batch. This clears the selection in that group. The change takes effect when a copy from the group moves to trash. Files outside the selected space appear for comparison only.

**Suggest copies** selects from expanded, displayed rows. It skips read-only files, your favorites, recognized shared paths and names containing “backup” or “백업”. Review the selection, especially backups, grouped download links and files used by others. One copy per group is reserved. **Unmodified for a year** uses modification time, which cannot tell you when someone last opened a file.

Confirm up to 100 files per batch. Cohesion checks write access and file metadata, compares duplicate contents again and skips entries that fail validation. Review the updated results before another batch. Run a fresh analysis to include external changes. After a move, discard selections in other tabs and reopen Storage insights. Restore mistakes from **Trash**. Moving files there does not free disk space. Emptying trash permanently deletes its contents.

## Search for files

Enter at least two characters in the search box and press Enter to see all matches. Results start in relevance order. Use the sort menu to order them by name, modification time or size.

Open **Search filters** to choose a space, enter a folder path relative to its root, or narrow results by type, extension, modification date or size in bytes. Both dates include the entire local day. Choose **Apply**. To clear the filters, choose **Reset** and then **Apply**.

Choose **Load more** below the results to get the next 80 matches. If the request fails, choose **Retry**. After opening a folder from the results, use the previous-folder arrow to return to your place in the search.

## Open a file

Open a file from a space or search result. Use the back arrow to return to your place in the list. Images have zoom and fit controls. PDFs have page navigation, zoom, fit, and rotation. Text files have word wrap and type size controls. For large text files, use the section arrows to read more.

Open a CBZ comic to read it one page at a time. Use the page arrows, the left and right arrow keys, or swipe across a fitted page on a touch screen. Pages follow the same filename order as the grid cover, so `2.jpg` comes before `10.jpg`. The server sends the requested page and keeps the archive on the server.

The reader supports standard, single-volume ZIP archives with up to 16,384 entries and a central directory of up to 2 MiB. ZIP64 and split archives are unsupported. Each page can be up to 32 MiB uncompressed and 24 megapixels. BMP and TIFF pages are served as JPEGs.

In the music or video player, use the timeline to seek and open playback settings to change speed. Videos with matching subtitle files in the same folder show captions automatically. For example, place `Film.en.srt` or `Film (한글).smi` beside `Film.mp4`. To use a differently named file, open **CC → Other subtitles in this folder** and choose the subtitle. You can switch languages in a multilingual SAMI file or turn subtitles off for the current video. Manual video resolution selection requires FFmpeg and ffprobe on the server.

When you reopen a video, it starts paused at the position you last watched. Press play to continue or choose the start-over control to return to the beginning. Watching to the end clears the saved position. PDFs and CBZ comics reopen on your last page.

Your place follows your account across devices. In folders, search results, Home and Favorites, album view shows a thin progress line and list view shows the video time or page. Files you have never started have no progress indicator.

## Connect a file client

Use the same host and HTTP port as the web interface for WebDAV, with `/dav` appended to the URL. For FTP or SFTP, enable the protocol on the server and connect to its configured port. Browser and client writes count toward the same space quota. Files deleted through these protocols can be restored from the web trash.

## Updating

### Homebrew Install

Use Homebrew to update Cohesion:

```bash
brew update
brew upgrade cohesion
```

Homebrew installs do not support in-app self-update.
Open **Settings → About** to see the running version, check for updates, and open the release notes. **Last installed** shows the version and date of the last recorded successful installation. If checking for a release fails, choose **Try again**. On supported direct installs, administrators can reinstall the current version under **Installation options**.

### Direct Release Install

- On Linux and Windows, use the in-app update in **Settings → About** when available. The bundled updater replaces the executable and checks that the new server starts, with rollback if verification fails.
- For a manual update on any platform, stop Cohesion, replace both the `cohesion` and `cohesion-updater` executables from the new archive, and restart with the same state and runtime roots. [GitHub Releases](https://github.com/lteawoo/Cohesion/releases)

### Linux Service Install

- For an archive installed with systemd, run `sudo ./install.sh --user <service-user>` from the new archive with the same service account and any custom install or state paths.
- For a `.deb` or `.rpm` install, upgrade using the package manager or the latest package for your distribution.

### Docker Compose Install

Update the source in the same project directory and run `docker compose up -d --build` again. Compose reuses the state volume. A build displays `dev` unless you set `COHESION_VERSION` to the version of the source you built.

## First Time Setup

1. Open Cohesion in your browser.
2. Complete the initial admin setup.
3. Create a space for your files.
4. Upload files or connect your WebDAV, FTP, or SFTP client.

## Connect a phone

On the computer running Cohesion, open **Status → Open on phone**. Connect your phone to the same local network and scan the QR code with its camera. If the server has multiple addresses, select the interface connected to your phone’s network. Guest Wi-Fi with client isolation can block the connection. The QR code contains the local server address and opens the normal sign-in flow.

For recipients outside your network, configure a reachable HTTPS endpoint for Cohesion, then enter its origin (for example `https://files.example.com`) in **Settings → Server → External HTTPS sharing address** and save. This setting (`public_origin`) applies immediately to newly copied download and file request links, including links you copy from localhost. Clear and save the field to use the browser’s current address again. Keep the server running and open a newly copied link on a phone with Wi-Fi turned off to check access. Existing messages retain the address originally sent.

## Reset an administrator password

Open a terminal on the computer running Cohesion and use the account and data directory of that installation.

```bash
cohesion admin reset-password
```

For a downloaded binary, run `./cohesion admin reset-password` on macOS or Linux, or `.\cohesion.exe admin reset-password` in Windows PowerShell, from the directory containing the executable. For the standard Linux package service, use `sudo -u cohesion env COHESION_STATE_ROOT=/var/lib/cohesion cohesion admin reset-password`. If you use a different state root when starting Cohesion, set the same `COHESION_STATE_ROOT` for recovery.

For Docker Compose, run `docker compose exec cohesion cohesion admin reset-password`.

Check the displayed database path. Press Enter to select the only administrator, or type the username from the list. Enter the new password twice. The terminal hides both password entries. Press Ctrl+C to cancel. After the confirmation message, sign in with the new password.

## Resume a browser upload

Files larger than 8 MiB upload in 4 MiB chunks. If your connection drops or you reload the page, reconnect and open **Tasks** in the same browser tab. Choose **Resume upload** and select the original file. Cohesion checks its name, size and modification time, then continues from the last chunk the server confirmed. A session expires after 24 hours without a successful chunk. Choose **Cancel** to release it sooner.

## Collect files with a request link

1. Open the destination folder with a space account that can upload files. Choose **File request** (the link icon).
2. Set the expiry in days and total size limit in MiB. Create the link and copy the entire address, including the part after `#`. For external recipients, set the external HTTPS sharing address or open Cohesion at a reachable HTTPS address before copying.
3. The recipient opens the link and selects a file on their phone or computer. They can submit without an account and see only their own transfer. Files with the same name get a numbered suffix.
4. After an interruption or reload, select **Resume upload** in the same tab and choose the original file. The server retains partial uploads for 24 hours after the last accepted chunk, up to the expiry or closure of the link.
5. Reopen **File request** in the folder to see received bytes or close the link. Open **File request** at the space root to see and close your requests across all folders. Closing stops pending submissions and keeps previously received files.

The link accepts files only while the original folder is at its original path. Reconnecting that volume restores access. To receive files at a new location, create a new request. The destination filesystem must support hard links and stable directory IDs (for example APFS, ext4 or NTFS).

## Share files for download

1. Sign in as a space manager with file read access. Open the file's menu, or select 2–100 files in the same folder and choose **Create download link** from the selection actions. Check the selection count and total size, then set an expiry (1–365 days).
2. Create the link and copy the full address, including the part after `#`. Use the configured external sharing address or open Cohesion at the HTTPS address your recipient can reach. Anyone with the link can download the shared copy until access ends.
3. The recipient opens the link on their phone or computer, checks the filenames and sizes, and downloads a file. A multi-file link also offers **Download all as ZIP**. No account is required.
4. Choose **Manage download links** in the space's toolbar to close a link. You can still close it after moving or deleting the original. Expiry and closure stop new downloads. Removing the issuer's sharing permission also blocks access.

Each link stores a private copy on the server. Editing or replacing the source file leaves that copy at the version you shared. Create a new link to send an updated version.

## Manage your shares

Open **My Shares** from the sidebar or mobile menu to manage the download links and file requests you created. Copy a link, change its expiration, or end access there. Closed and expired links appear in **History** for up to 90 days.
