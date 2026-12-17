VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)

.PHONY: build web test e2e lint licenses release site

build: web
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=$(VERSION)" -o bin/koppu ./cmd/koppu

web: web/node_modules
	cd web && npm run build

web/node_modules: web/package-lock.json
	cd web && npm ci && touch node_modules

lint:
	test -z "$$(gofmt -l cmd internal web/embed.go)"
	go vet ./...
	cd web && npm run check

test:
	go test -race ./...
	cd web && npm test

e2e: build
	cd web && npx playwright test

# Run this after each change of the packages.
licenses: web/node_modules
	node web/scripts/licenses.mjs >/dev/null

# The programs for a release, with their checksums.
release: web
	rm -rf bin/release && mkdir -p bin/release
	for a in amd64 arm64; do \
	  CGO_ENABLED=0 GOOS=linux GOARCH=$$a go build -trimpath -ldflags="-s -w -X main.version=$(VERSION)" -o bin/release/koppu ./cmd/koppu && \
	  tar -C bin/release -czf bin/release/koppu-$(VERSION)-linux-$$a.tar.gz koppu -C ../.. LICENSE README.md web/public/licenses.txt || exit 1; \
	done
	rm bin/release/koppu
	cd bin/release && (sha256sum *.tar.gz 2>/dev/null || shasum -a 256 *.tar.gz) > checksums.txt

# Publish the website in site/ to the Cloudflare Pages project koppu (koppu.adheeban.com).
# The copy in .wrangler/site leaves out the files of the design checker.
site:
	rm -rf .wrangler/site
	rsync -a --exclude .taste-skill site/ .wrangler/site/
	npx wrangler pages deploy .wrangler/site --project-name koppu --branch main
