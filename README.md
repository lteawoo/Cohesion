# Cohesion

Cohesion is a self-hosted file hub for your PC or server. Open folders on your own disks in a browser, share files by link, or reach the same files from a WebDAV, SFTP, or FTP client.

![Cohesion’s file browser showing folders and illustrated field guides in a shared space](docs/images/explorer.webp)

## Get started

Install and start Cohesion with Homebrew on macOS or Linux.

```sh
brew install lteawoo/cohesion/cohesion
brew services start cohesion
```

Open [localhost:3000](http://localhost:3000), create your administrator account, and add a space pointing to a folder on disk. You can browse files already in that folder or upload new ones.

For Windows, macOS, or Linux, you can also download a release archive, extract it, and run `./cohesion` (or `.\cohesion.exe` in PowerShell). [Download the latest release](https://github.com/lteawoo/Cohesion/releases/latest)

To run in a container and share existing host folders, [install with Docker Compose](docs/user-guide.md#install-with-docker-compose).

## Working with files

- **Browse and open.** Zoom into an image, rotate a PDF, read a CBZ comic page by page, or adjust line wrapping and type size while reading text. Music and video share playback, seeking, and speed controls. The video player automatically displays matching SMI, SRT, or VTT subtitles and offers selectable resolutions with FFmpeg.
- **Send and collect.** Share a file or a bundle through an expiring download link. Send a file request when someone needs to upload into your folder. Recipients can use either link without an account.
- **Control access.** Give people access by space and role. Browser and protocol clients share the same storage quotas and trash.

![An illustrated field guide opened in Cohesion’s image viewer](docs/images/viewer.webp)

## Documentation

- [User guide](docs/user-guide.md) — installation, updates, phone access, sharing, and administrator recovery
- [Backend guide](docs/backend.md) · [Frontend guide](docs/frontend.md)
- [Report an issue](https://github.com/lteawoo/Cohesion/issues)

## License

[GNU Affero General Public License v3.0 only](LICENSE)
