# Koppu

Koppu is a fast file browser for your own server. Use it on a phone or a desktop.

The name is the Tamil word for "file" (கோப்பு).

**Status:** version 0.1, a preview. Do not make it available on the internet yet. Use it in your home network or through a VPN.

![Koppu on a desktop: folders, a video and a photo as tiles](docs/images/desktop.webp)

<p>
<img src="docs/images/phone-list.webp" width="270" alt="Koppu on a phone: a list of folders and files">
<img src="docs/images/phone-photos.webp" width="270" alt="Koppu on a phone: photos in the dark theme">
</p>

## What it does

- **Opens** photos, video, music, PDF, Markdown, text and code in the browser.
- **Uploads** files and folders of any size. After a connection drop, it continues from the same point.
- **Finds** a file in milliseconds, also with a million files.
- **Deletes** to a trash. You can undo it for 30 days.
- **Shares** a file or a folder with a link. The link can have a password and an end date, and it can let visitors add files.
- **Connects** to the file manager of your computer, and to other programs, with WebDAV.
- **Separates users.** Each user gets access to only the folders that you select.
- **Stays small.** It is one program, and it uses about 10 MB of memory. See the [measurements](docs/performance.md).

Koppu does not change video files. If your browser cannot play a format, Koppu offers the download.

## Start it

With Docker, copy [compose.example.yaml](compose.example.yaml) to `compose.yaml` and set your folders:

    mkdir data
    docker compose up -d
    docker compose logs koppu

Open the address in a browser. The log shows the setup code for the first account.

Without Docker, download the program for Linux from the [releases](https://github.com/iamadhee/koppu/releases):

    KOPPU_FOLDERS="Files=/srv/files" ./koppu

To build it yourself, you need Go 1.27 and Node 26. Then run `make build`.

Koppu must have HTTPS for the app on the home screen and for long uploads on a phone. Use a proxy such as Caddy or `tailscale serve`.

## Settings

| Variable | Use | Default |
|---|---|---|
| `KOPPU_FOLDERS` | `Name=/path`, with commas between folders. Add `:ro` for read-only. | Docker: `Files=/files` |
| `KOPPU_DATA` | Directory for users, sessions and thumbnails | Docker: `/data` |
| `KOPPU_LISTEN` | Address and port | `:8080` |
| `KOPPU_AUTH` | `password`, or `none` to turn the login off. Read [Security](SECURITY.md) first. | `password` |
| `KOPPU_SHARE_LINKS` | `off` to turn off the share links | `on` |
| `KOPPU_WEBDAV` | `off` to turn off WebDAV | `on` |
| `KOPPU_CONFIG` | Path of a configuration file | `koppu.yaml`, if it exists |

Add more users with the command line:

    docker compose exec koppu /koppu user add NAME Files=rw Photos=r

### Share links

Select a file or a folder, and then select **Share**. A link works only for a person who can reach your server. If your server is in a VPN, a person outside the VPN cannot open the link.

A link has the access of the user who made it. It stops if you remove the user, or if the user loses the access to the folder. The page **Shared links** shows all links, and you can stop them there.

### WebDAV

Use the address `https://YOUR-SERVER/dav/` with your name and password.

| Program | How to connect |
|---|---|
| macOS | In the Finder: **Go**, **Connect to Server** |
| Windows | In the Explorer: **Map network drive**. Windows needs HTTPS. |
| rclone | `rclone config`, type `webdav`, vendor `owncloud`. This vendor setting keeps the time of the files. |

If a program replaces or deletes a file, the old version goes to the trash. Large files that change each day can thus use much space.

Tested with the macOS file system, rclone and the litmus test suite. Windows is not tested yet.

### Behind a proxy

Behind a proxy such as Caddy, tell Koppu the address of the proxy. If not, all users have the same address, and the limit for login attempts applies to all of them together. Use a configuration file for this:

```yaml
folders:
  - name: Files
    path: /files
  - name: Photos
    path: /photos
    read_only: true
trash_days: 30
auth:
  proxy:
    trusted: ["172.16.0.0/12"] # The address or the network of the proxy.
share_links: true
webdav: true
```

## Not in this version

- A page to manage users (use the command line)
- Conversion of video formats that the browser cannot play

The [specification](docs/spec.md) shows the plan.

## Help

- [Contribute](CONTRIBUTING.md)
- [Report a security problem](SECURITY.md)

## License

[AGPL-3.0](LICENSE). Koppu includes [packages with other licenses](web/public/licenses.txt).
