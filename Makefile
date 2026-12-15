.PHONY: build web test e2e lint

build: web
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/koppu ./cmd/koppu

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
