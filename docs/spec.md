# Koppu specification

Koppu is a general product that anyone can install. It is not made for one server or one owner.

## Priorities

If two goals conflict, use this order.

1. No data loss
2. Speed
3. Small size
4. Number of features

## Decisions

| Subject | Decision |
|---|---|
| License | AGPL-3.0 |
| Installation | One Docker image, or one binary. Linux on amd64 and arm64. |
| Images | The standard image includes ffmpeg. The small image does not. |
| Server | Go |
| Interface | Svelte, as an installable web app |
| Storage | Normal folders on the disk. The disk is the source of truth. |
| Folders | The owner configures them. Each folder is read-only, or read and write. |
| Users | Many. Access is set for each folder. The data model supports this from version 0.1. |
| Login | Password or passkey by default. Tailscale identity and OIDC are options. The owner can turn off the login, and then sees a warning. |
| Delete | Files go to a trash folder on the same disk, with undo. The default time is 30 days. |
| Viewers | Read-only |
| Telemetry | None |
| Other products | Koppu does not depend on any other server. It has no code for Jellyfin. |

## Performance targets

The benchmark measures each target. A change that misses a target does not pass.

| Area | Target |
|---|---|
| First load | Less than 100 KB of compressed JavaScript |
| Open a folder | Less than 100 ms with 10,000 files |
| Scroll | No visible delay with 100,000 files on a phone |
| Search | Less than 50 ms across 1 million file names |
| Upload and download | At least 95% of the real network speed |
| Connection drop | Lose 8 MB at most, then continue |
| Video start | Less than 1 second, if the file needs no conversion |
| Idle memory | Less than 50 MB |

## Versions

### 0.1
- Browse, search, sort, list view and grid view
- Create a folder, rename, move, copy, trash and undo
- Upload with parallel parts, resume and a content check
- Download with resume, and a folder as a ZIP stream
- Accounts, sessions and folder access
- Viewers: photos, video that the browser can play, music, PDF, text, code, Markdown
- Login with a password, with the identity header of a trusted proxy, or off
- Share links with a password and an end date, and links to add files
- WebDAV
- Public release as a preview

### 0.2
- Video that the browser cannot play: repackage first, convert only if necessary
- Subtitles in the file, and the resume position

### 0.3
- CSV, Excel, Word, archives, e-books, HEIC and RAW
- Login with a passkey and with OIDC

### 0.4
- Android share menu
- PowerPoint (optional part), 3D models, fonts, JSON, SQLite
- User management screens, documentation

## Not included
- File editing
- S3 and other cloud storage
- File sync
- A native iPhone app

## Security rules
- All file access goes through one path check. A path cannot leave its configured folder, also not through a symbolic link.
- HTML and SVG files open in an isolated frame without scripts.
- The app trusts identity headers only from a configured proxy address.
- An upload has a temporary name until it is complete and checked.
- A share link has its own routes, and opens its folder as a separate root. It has at most the access of the user who made it.
- WebDAV puts the old version of a replaced file in the trash.
