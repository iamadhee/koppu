# Contribute

Thank you for your help. Open an issue before a large change, so that we agree on the idea first. The [specification](docs/spec.md) shows the plan and the things that Koppu does not do.

## Start

You need Go 1.27, Node 26 and ffmpeg.

    make build
    mkdir -p /tmp/files && KOPPU_AUTH=none KOPPU_DATA=/tmp/koppu KOPPU_FOLDERS=Files=/tmp/files ./bin/koppu

For work on the web app, keep this server on and run `npm run dev` in `web`.

## Before you send a change

    cd web && npx playwright install chromium firefox webkit && cd ..
    make lint test e2e

- Add a test for each change of the behavior.
- Run `make licenses` if you change a package.
- Keep the first page below 100 KB of JavaScript. The build checks this.
- If two goals conflict, use this order: no data loss, speed, small size, number of features.
- Write short sentences and simple words in the interface and in the documents.

Your change gets the license of Koppu, AGPL-3.0.
