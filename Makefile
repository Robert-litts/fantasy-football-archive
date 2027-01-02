
# ==================================================================================== #
# HELPERS
# ==================================================================================== #

## help: print this help message
.PHONY: help
help:
	@echo 'Usage:'
	@sed -n 's/^##//p' ${MAKEFILE_LIST} | column -t -s ':' |  sed -e 's/^/ /'

.PHONY: confirm
confirm:
	@echo -n 'Are you sure? [y/N] ' && read ans && [ $${ans:-N} = y ]

## run/api: run the cmd/api application
.PHONY: run/api
run/api: assets/build
	go run ./cmd/api

## dev: run the application in development mode with file watching
.PHONY: dev
dev: assets/build
	@echo 'Starting development server...'
	@trap 'kill %1; kill %2' INT; \
	make css/watch & \
	air &  \
	wait

## assets/build: build all static assets
.PHONY: assets/build
assets/build: css/build
	@echo 'Static assets built successfully'

# ==================================================================================== #
# CSS/TAILWIND & STATIC ASSETS
# ==================================================================================== #
## assets/install: install Tailwind CSS and htmx
.PHONY: assets/install
assets/install:
	@echo 'Installing Tailwind CSS...'
	npm ci
	@echo 'Downloading htmx...'
	@mkdir -p ./internal/static/js
	curl -fsSLo ./internal/static/js/htmx.min.js https://unpkg.com/htmx.org@2.0.11/dist/htmx.min.js


## css/build: build CSS from Tailwind
.PHONY: css/build
css/build:
	@echo 'Building CSS...'
	@mkdir -p ./internal/static/css
	npx tailwindcss -i ./assets/css/input.css -o ./internal/static/css/styles.css --minify

## css/watch: watch and rebuild CSS on changes
.PHONY: css/watch
css/watch:
	@echo 'Watching CSS files...'
	npx tailwindcss -i ./assets/css/input.css -o ./internal/static/css/styles.css --watch

## htmx/update: download latest htmx
.PHONY: htmx/update
htmx/update:
	@echo 'Updating htmx...'
	@mkdir -p internal/static/js
	curl -fsSLo internal/static/js/htmx.min.js https://unpkg.com/htmx.org@2.0.11/dist/htmx.min.js



# ==================================================================================== #
# QUALITY CONTROL
# ==================================================================================== #

## tidy: format all .go files and tidy module dependencies
.PHONY: tidy
tidy:
	@echo 'Formatting .go files...'
	go fmt ./...
	@echo 'Tidying module dependencies...'
	go mod tidy

## sqlc/generate: regenerate sqlc database packages
.PHONY: sqlc/generate
sqlc/generate:
	sqlc generate

## audit: run quality control checks
.PHONY: audit
audit: templ/generate
	@echo 'Checking module dependencies'
	GOTOOLCHAIN=go1.27.5 go mod tidy -diff
	GOTOOLCHAIN=go1.27.5 go mod verify
	@echo 'Vetting code...'
	GOTOOLCHAIN=go1.27.5 go vet ./...
	GOTOOLCHAIN=go1.27.5 staticcheck ./...
	@echo 'Running tests...'
	GOTOOLCHAIN=go1.27.5 go test -race -vet=off ./...

## ci: full CI checks (templ generate, sqlc drift, vet, staticcheck, race tests)
.PHONY: ci
ci: templ/generate
	@echo 'Vetting code...'
	GOTOOLCHAIN=go1.27.5 go vet ./...
	GOTOOLCHAIN=go1.27.5 staticcheck ./...
	@echo 'Running tests...'
	GOTOOLCHAIN=go1.27.5 go test -race -vet=off -count=1 ./...
	@echo 'Building native binaries...'
	@VERSION=$${VERSION:-$(shell git describe --tags --always --dirty 2>/dev/null || echo development)}; \
		GOTOOLCHAIN=go1.27.5 go build -trimpath -ldflags="-s -w -X main.version=$$VERSION" -o=./bin/api ./cmd/api && \
		GOTOOLCHAIN=go1.27.5 go build -trimpath -ldflags="-s -w" -o=./bin/sleeper-sync ./cmd/sleeper-sync && \
		GOTOOLCHAIN=go1.27.5 go build -trimpath -ldflags="-s -w" -o=./bin/sleeper-migrate ./cmd/sleeper-migrate

## test/live: run read-only Postgres integration smoke tests (uses LIVE_*_DATABASE_URL or .env)
.PHONY: test/live
test/live: templ/generate
	GOTOOLCHAIN=go1.27.5 go test -tags=live -v -count=1 -run TestLiveDB ./cmd/api

# ==================================================================================== #
# BUILD
# ==================================================================================== #

## build/api: build the cmd/api application
.PHONY: build/api
build/api: templ/generate assets/build
	@echo 'Building cmd/api...'
	@VERSION=$${VERSION:-$(shell git describe --tags --always --dirty 2>/dev/null || echo development)}; \
		GOTOOLCHAIN=go1.27.5 go build -trimpath -ldflags="-s -w -X main.version=$$VERSION" -o=./bin/api ./cmd/api

## build/sleeper-sync: build the cmd/sleeper-sync CLI binary
.PHONY: build/sleeper-sync
build/sleeper-sync:
	@echo 'Building cmd/sleeper-sync...'
	GOTOOLCHAIN=go1.27.5 go build -trimpath -ldflags="-s -w" -o=./bin/sleeper-sync ./cmd/sleeper-sync

## build/sleeper-migrate: build the cmd/sleeper-migrate CLI binary
.PHONY: build/sleeper-migrate
build/sleeper-migrate:
	@echo 'Building cmd/sleeper-migrate...'
	GOTOOLCHAIN=go1.27.5 go build -trimpath -ldflags="-s -w" -o=./bin/sleeper-migrate ./cmd/sleeper-migrate

## run/sleeper-sync: run the cmd/sleeper-sync CLI (override MODE=inspect|report|sync|sync-history|backfill-basic|...)
.PHONY: run/sleeper-sync
run/sleeper-sync:
	GOTOOLCHAIN=go1.27.5 go run ./cmd/sleeper-sync -mode $${MODE:-inspect}

## migrate/sleeper/up: run embedded goose-compatible migrations up for the Sleeper archive database
.PHONY: migrate/sleeper/up
migrate/sleeper/up:
	GOTOOLCHAIN=go1.27.5 go run ./cmd/sleeper-migrate -dsn "$${SLEEPER_MIGRATE_DATABASE_URL:-$${SLEEPER_SYNC_DATABASE_URL:-$$SLEEPER_DATABASE_URL}}"

## migrate/sleeper/down: roll back one goose migration for the Sleeper archive database
.PHONY: migrate/sleeper/down
migrate/sleeper/down:
	goose -dir ./db/sleeper_migrations postgres "$${SLEEPER_SYNC_DATABASE_URL:-$$SLEEPER_DATABASE_URL}" down

.PHONY: templ/generate
templ/generate:
	@echo 'Generating templ templates...'
	templ generate

# ==================================================================================== #
# CLEAN
# ==================================================================================== #
## clean: remove build artifacts and generated files
.PHONY: clean
clean:
	@echo 'Cleaning build artifacts...'
	rm -rf ./bin
	rm -rf ./internal/static/css
	rm -f ./internal/static/js/htmx.min.js
	rm -rf ./node_modules

## clean/css: remove generated CSS files
.PHONY: clean/css
clean/css:
	@echo 'Cleaning CSS files...'
	rm -rf ./internal/static/css

## clean/js: remove downloaded JS files
.PHONY: clean/js
clean/js:
	@echo 'Cleaning JS files...'
	rm -f ./internal/static/js/htmx.min.js
