<p align="center">
  <img src="docs/images/logo.svg" alt="Cohesion logo" width="56" height="56" />
</p>

<h1 align="center">Cohesion</h1>

<p align="center">
  <strong>Self-hosted file hub for the folders already on your disk</strong><br />
  Browse files in a browser, stream media, share expiring links, and connect over WebDAV, SFTP, or FTP from a single binary.
</p>

<p align="center">
  <strong><a href="https://cohesion.taeu.dev/">cohesion.taeu.dev</a></strong>
</p>

<p align="center">
  <a href="https://github.com/lteawoo/Cohesion/releases/latest"><img src="https://img.shields.io/github/v/release/lteawoo/Cohesion?style=flat-square&label=Release" alt="Release" /></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-AGPL--3.0--only-blue?style=flat-square" alt="License" /></a>
  <a href="https://github.com/lteawoo/Cohesion/releases/latest"><img src="https://img.shields.io/badge/Platforms-macOS%20%7C%20Linux%20%7C%20Windows-lightgrey?style=flat-square" alt="Platforms" /></a>
</p>

<p align="center">
  <a href="#features">Features</a> |
  <a href="https://cohesion.taeu.dev/download/">Download</a> |
  <a href="https://cohesion.taeu.dev/docs/getting-started/">Quick Start</a> |
  <a href="https://cohesion.taeu.dev/changelog/">Changelog</a> |
  <a href="#how-it-runs-and-security">How It Runs</a> |
  <a href="docs/user-guide.md">User Guide</a> |
  <a href="README.ko.md">한국어</a>
</p>

![Cohesion Home showing Continue where you left off and generated file covers](docs/images/home.webp)

- **Existing folders in place.** Point a space at any folder or drive on your PC or server. Cohesion indexes files where they already live instead of copying them into a separate store.
- **Single binary with embedded SQLite.** One executable bundles the web UI and database with no external DB server or background daemon to run.
- **Unified web and client access.** Browser, WebDAV, SFTP, and FTP share the same accounts, space permissions, storage quotas, and web trash.

## Features

### Built-in media playback and document viewers

Open images with zoom and fit, rotate PDFs with range loading, read CBZ comics page by page, scan large text files in sections, and stream audio or video directly in the browser. Matching SMI, SRT, and VTT subtitles load automatically. With FFmpeg installed, containers such as MKV, AVI, MOV, and WMV stream over live HLS with selectable resolutions. Video timestamps and PDF or CBZ page positions sync to your account so you can resume from Home on another device.

![Cohesion video player showing subtitles and playback controls](docs/images/video-player.webp)

### Account-free sharing and mobile access

Send an expiring download link for a single file or a bundle of up to 100 files with one-click ZIP download, or create a folder file request with 4 MiB resumable chunked uploads. Recipients need no account. On the same Wi-Fi network, scan the status bar QR code to open Cohesion on your phone and continue browsing or watching.

<p align="center">
  <img src="docs/images/share.webp" alt="Account-free multi-file download link screen" height="380" />
  &nbsp;&nbsp;
  <img src="docs/images/mobile.webp" alt="Mobile Home screen with Continue where you left off" height="380" />
</p>

### Capabilities at a glance

| Area | Included |
| --- | --- |
| Navigation and continuity | Home (Recently added, Recently opened, Continue where you left off for video, PDF, and CBZ), personal Favorites, cross-space search, shared album and list views |
| Viewers and covers | Images, PDFs (built-in PDFium covers), CBZ comics, large text files, audio artwork, EPUB, and Office or ODF document previews |
| Video streaming | Automatic SMI, SRT, and VTT subtitles, optional FFmpeg live HLS streaming for MKV, AVI, MOV, and WMV, video thumbnails, and manual resolution switching |
| Account-free sharing | Expiring download links (single file or 2–100 files with ZIP download), folder file requests (4 MiB resumable chunked uploads), unified My Shares view |
| File protocols | WebDAV (`/dav` on the HTTP port), optional SFTP and FTP, shared quotas and web trash recovery across protocols |
| Operations and recovery | Per-space roles, audit log, LAN QR code for phones, external HTTPS share origin, one-click verified FFmpeg install on Windows x64 ZIP, in-app self-update with rollback, CLI password recovery |

## Quick Start

### Homebrew (macOS, Linux)

```sh
brew install lteawoo/cohesion/cohesion
brew services start cohesion
```

### Docker Compose

Create a `.env` file in the repository root with `COHESION_SHARE_PATH` set to an existing host folder or drive (such as `/srv/media` or `D:/`), then run:

```sh
docker compose up -d --build
```

Host-mounted SMB folders can be connected the same way.

### Release binaries and Linux packages

Download a `.tar.gz`, `.zip`, `.deb`, or `.rpm` from [GitHub Releases](https://github.com/lteawoo/Cohesion/releases/latest), extract it, and run `./cohesion` (or `.\cohesion.exe` in Windows PowerShell).

Open [http://localhost:3000](http://localhost:3000) to create the administrator account and register your first space. See the [User Guide](docs/user-guide.md) for updates, external HTTPS sharing, systemd setup, and password recovery.

## How It Runs and Security

Cohesion compiles into a static Go binary (`CGO_ENABLED=0`) containing the pre-compressed React frontend and SQLite state storage. Filesystem watchers and periodic rescans keep the index up to date. External tools are optional: install FFmpeg and ffprobe only when you need video thumbnails or HLS transcoding. On Windows x64 ZIP installs, administrators can download and verify a pinned FFmpeg bundle directly from Settings.

- **Server-side session revocation.** Logging out, changing a password, or running administrator recovery invalidates prior session tokens immediately.
- **Protected internal paths.** Configuration, secrets, the SQLite database, and internal state directories cannot be mounted as spaces.
- **Safe defaults.** Includes login rate limiting, account and protocol audit logs, and loopback-only (`127.0.0.1`) default binding in Docker Compose.

## Build from Source

Requires Node 24, pnpm 10, and Go 1.25.

```sh
pnpm install
pnpm dev      # Frontend :5173, Go API :3000
pnpm build    # Single binary with embedded web UI
```

## Documentation

- [User Guide](docs/user-guide.md): installation, Docker Compose, external tools, phone access, sharing, and recovery
- [Backend Guide](docs/backend.md): server architecture, API, and protocol servers
- [Frontend Guide](docs/frontend.md): web UI structure and development setup
- [Media Playback](docs/media-playback.md): container HLS playback paths and subtitle handling details
- [Issue Tracker](https://github.com/lteawoo/Cohesion/issues): bug reports and feature requests

## License

[GNU Affero General Public License v3.0 only](LICENSE)
