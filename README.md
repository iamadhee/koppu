# Koppu

Koppu is a fast file browser for your own server. Use it on a phone or a desktop.

The name is the Tamil word for "file" (கோப்பு).

**Status:** version 0.1, for tests. Do not make it available on the internet yet.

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
| `KOPPU_AUTH` | `password`, or `none` to turn the login off | `password` |

Add more users with the command line:

    docker compose exec koppu /koppu user add NAME Files=rw Photos=r

## Develop

    make lint test e2e

- [Specification](docs/spec.md)

## License

AGPL-3.0. The font Anek has the [Open Font License](web/src/fonts/OFL.txt).
