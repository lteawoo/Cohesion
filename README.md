# Cohesion

Cohesion is a self-hosted file hub for your PC or server.

Use it to browse files in the browser, connect through WebDAV, FTP, or SFTP, and control access with spaces, accounts, roles, and permissions.

## Why Cohesion

- Keep your files under your control
- Manage files from a clean browser-based interface
- Connect with existing clients through WebDAV
- Add SFTP access when you need it
- Separate access by space, user, role, and permission

## What You Can Do

- Create space-based file areas
- Upload, download, copy, move, rename, and delete files
- Create folders and manage large file collections
- Switch between grid and table views
- Download multiple files as a ZIP
- Navigate a space's folders from the sidebar or mobile menu
- Preview images, PDFs, text, audio, and video from the file browser and search results
- Manage accounts, roles, and permissions from the web UI

## Ways to Connect

- Web UI: `http://<host>:<port>`
- WebDAV: `http://<host>:<port>/dav`
- FTP: `<host>:<ftp_port>` when enabled
- SFTP: `<host>:<sftp_port>` when enabled

Browser uploads and FTP, SFTP, and WebDAV writes share each space's storage quota. Files deleted through these protocols can be restored from the web trash.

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
3. From the extracted directory, run `./cohesion` on Linux or macOS, or `.\cohesion.exe` in Windows PowerShell. A new direct Linux install under your own account defaults to `~/.cohesion`. With the v0.15.1 Linux archive, use `COHESION_STATE_ROOT="$HOME/.cohesion" ./cohesion` to select that directory explicitly.
4. Open `http://localhost:3000` in your browser.

If your existing direct Linux install keeps its config and database under `/var/lib/cohesion`, set `COHESION_STATE_ROOT=/var/lib/cohesion` when starting it and when running password recovery. Linux systemd and `.deb`/`.rpm` services use `/var/lib/cohesion` by default.

## Updating

### Homebrew Install

Use Homebrew to update Cohesion:

```bash
brew update
brew upgrade cohesion
```

Homebrew installs do not support in-app self-update.
In the app, update guidance appears in `Settings > About`.

### Direct Release Install

- On Linux and Windows, use the in-app update in **Settings → About** when available. The bundled updater replaces the executable and checks that the new server starts, with rollback if verification fails.
- For a manual update on any platform, stop Cohesion, replace both the `cohesion` and `cohesion-updater` executables from the new archive, and restart with the same state and runtime roots. [GitHub Releases](https://github.com/lteawoo/Cohesion/releases)

### Linux Service Install

- For an archive installed with systemd, run `sudo ./install.sh --user <service-user>` from the new archive with the same service account and any custom install or state paths.
- For a `.deb` or `.rpm` install, upgrade using the package manager or the latest package for your distribution.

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

Check the displayed database path. Press Enter to select the only administrator, or type the username from the list. Enter the new password twice. The terminal hides both password entries. Press Ctrl+C to cancel. After the confirmation message, sign in with the new password.

## Resume a browser upload

Files larger than 8 MiB upload in 4 MiB chunks. If your connection drops or you reload the page, reconnect and open the transfer center in the same browser tab. Choose **Resume upload** and select the original file. Cohesion checks its name, size and modification time, then continues from the last chunk the server confirmed. A session expires after 24 hours without a successful chunk. Choose **Cancel** to release it sooner.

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

## Good Fit For

- Personal file hubs at home
- Small teams that want self-hosted file access
- Users who want browser access and client-based sync side by side
- Simple internal sharing with clear permission boundaries

## Documentation

The backend guide covers server paths, the updater (`cmd/updater/`), and administrator recovery (`admin_password.go`). The frontend guide covers the web interface and its API integration. [Backend documentation](docs/backend.md) · [Frontend documentation](docs/frontend.md)

## License

Cohesion is licensed under `GNU Affero General Public License v3.0 (AGPL-3.0-only)`.
