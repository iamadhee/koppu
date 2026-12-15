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
- **Separates users.** Each user gets access to only the folders that you select.
- **Stays small.** It is one program, and it uses about 10 MB of memory. See the [measurements](docs/performance.md).

Koppu does not change video files. If your browser cannot play a format, Koppu offers the download.

## Start it

With Docker, copy [compose.example.yaml](compose.example.yaml) to `compose.yaml` and set your folders:

    mkdir data
    docker compose up -d
    docker compose logs koppu

Open the address in a browser. The log shows the setup code for the first account.

Without Docker, you need Go 1.27 and Node 26:

    make build
    KOPPU_FOLDERS="Files=/srv/files" ./bin/koppu

Koppu must have HTTPS for the app on the home screen and for long uploads on a phone. Use a proxy such as Caddy or `tailscale serve`.

## Settings

| Variable | Use | Default |
|---|---|---|
| `KOPPU_FOLDERS` | `Name=/path`, with commas between folders. Add `:ro` for read-only. | Docker: `Files=/files` |
| `KOPPU_DATA` | Directory for users, sessions and thumbnails | Docker: `/data` |
| `KOPPU_LISTEN` | Address and port | `:8080` |
| `KOPPU_AUTH` | `password`, or `none` to turn the login off. Read [Security](SECURITY.md) first. | `password` |
| `KOPPU_CONFIG` | Path of a configuration file | `koppu.yaml`, if it exists |

Add more users with the command line:

    docker compose exec koppu /koppu user add NAME Files=rw Photos=r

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
```

## Not in this version

- WebDAV and share links
- A page to manage users (use the command line)
- Conversion of video formats that the browser cannot play

The [specification](docs/spec.md) shows the plan.

## Help

- [Contribute](CONTRIBUTING.md)
- [Report a security problem](SECURITY.md)

## License

[AGPL-3.0](LICENSE). Koppu includes [packages with other licenses](web/public/licenses.txt).
