# Browser Foreman. The Go module lives in src/; every go command runs there (go -C src).
# Binaries land in build/<os>/ with self-describing names; nothing else is written to build/.
BINARY  := browser-foreman
PKG     := github.com/simtabi/browser-foreman/src
# Only the release tags (v0.3.0): the Go module's src/v0.3.0 sits on the same commit and would name the build src/….
VERSION ?= $(shell git describe --tags --match 'v[0-9]*' --always --dirty 2>/dev/null || echo 0.1.0-dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
DATE    ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS := -s -w -X $(PKG)/internal/version.Version=$(VERSION) -X $(PKG)/internal/version.Commit=$(COMMIT) -X $(PKG)/internal/version.Date=$(DATE)
HOST_OS := $(shell go env GOOS | sed 's/darwin/macos/')
# The golangci-lint CI runs (.github/workflows/ci.yml); a test keeps the two equal.
GOLANGCI_VERSION := v2.15.0
# The govulncheck that make vuln and CI run.
GOVULNCHECK_VERSION := v1.10.0
# vet compiles for each of these too: the build-tagged files for other systems are otherwise first compiled when a
# release tag is built, where a mistake burns the tag.
VET_OSES := darwin linux windows freebsd
# The Mac app (make app, and make cross on a Mac): the universal binary wrapped by `browser-foreman app bundle`, then
# signed ad hoc so it opens on this Mac. A guard in internal/version keeps build/ to these names.
APP       := build/macos/Browser Foreman.app
LIPO      = lipo -create -output build/macos/$(BINARY)_macos_universal build/macos/$(BINARY)_macos_arm64 build/macos/$(BINARY)_macos_amd64
APPBUNDLE = build/macos/$(BINARY)_macos_universal app bundle --binary build/macos/$(BINARY)_macos_universal --out "$(APP)" --version $(VERSION) && codesign --force --deep --sign - "$(APP)"

.PHONY: help build test vet fmt lint tidy vuln notices testdb-up testdb-down universal app cross web check screenshots
help:  ## list targets
	@grep -E '^[a-z-]+:.*##' Makefile | sed 's/:.*## /\t/'

build: web  ## this machine: build/<os>/browser-foreman
	mkdir -p build/$(HOST_OS)
	CGO_ENABLED=0 go -C src build -trimpath -ldflags '$(LDFLAGS)' -o ../build/$(HOST_OS)/$(BINARY) ./cmd/$(BINARY)

test:  ## unit tests, under the race detector (CI runs this too), with a throwaway home folder
	@# HOME and the XDG folders point at a new folder under $$TMPDIR (left for the system to clear), so no test can
	@# read or write the real ones; Go's own caches stay where they are. BROFO_REAL_HOME lets internal/version's
	@# guard check that the switch happened.
	@home=$$(mktemp -d) && \
	BROFO_REAL_HOME="$$HOME" HOME="$$home" XDG_CONFIG_HOME="$$home/.config" XDG_STATE_HOME="$$home/.local/state" \
	XDG_DATA_HOME="$$home/.local/share" XDG_CACHE_HOME="$$home/.cache" \
	GOCACHE="$$(go env GOCACHE)" GOMODCACHE="$$(go env GOMODCACHE)" GOPATH="$$(go env GOPATH)" GOENV="$$(go env GOENV)" \
	go -C src test -race -count=1 ./...

vet:  ## go vet, for this system and for every system in VET_OSES
	go -C src vet ./...
	@for os in $(VET_OSES); do echo "go vet (GOOS=$$os)"; GOOS=$$os go -C src vet ./... || exit 1; done

tidy:  ## go.mod and go.sum hold exactly what the code needs (fails when go mod tidy would change them)
	go -C src mod tidy -diff

vuln:  ## known vulnerabilities in code the binary calls (govulncheck at GOVULNCHECK_VERSION)
	cd src && go run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION) ./...

notices:  ## .cache/notices/THIRD_PARTY_NOTICES for the release: licences of the linked Go modules and bundled npm packages (after make web)
	go -C src test -count=1 -run TestThirdPartyNoticesCanBeWritten ./internal/version -notices-out "$(CURDIR)/.cache/notices/THIRD_PARTY_NOTICES"

TESTDB := test/postgres/compose.yaml
testdb-up:  ## start the disposable Postgres the postgres driver's tests use (127.0.0.1:55433; waits until it answers)
	docker compose -f $(TESTDB) up -d --wait
	@echo 'BROFO_TEST_POSTGRES_DSN=postgres://brofo@127.0.0.1:55433/brofo_test?sslmode=disable'

testdb-down:  ## stop it and drop everything in it
	docker compose -f $(TESTDB) down -v

fmt:  ## gofmt check (fails when a file needs formatting)
	@test -z "$$(gofmt -l src)" || (gofmt -l src; exit 1)

lint:  ## golangci-lint at the version CI runs, fetched by go run when not installed
	cd src && go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_VERSION) run ./...

universal: web  ## one macOS binary for Apple silicon and Intel: build/macos/browser-foreman_macos_universal
	mkdir -p build/macos
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go -C src build -trimpath -ldflags '$(LDFLAGS)' -o ../build/macos/$(BINARY)_macos_arm64 ./cmd/$(BINARY)
	CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go -C src build -trimpath -ldflags '$(LDFLAGS)' -o ../build/macos/$(BINARY)_macos_amd64 ./cmd/$(BINARY)
	$(LIPO)

app: universal  ## macOS: build/macos/Browser Foreman.app, which opens the page from Finder or the Dock (signed for this Mac)
	$(APPBUNDLE)

cross: web  ## every target in build/targets.txt; on a Mac also the universal binary and the app; then build/checksums.txt
	@while read os arch; do \
	  case "$$os" in ''|\#*) continue;; esac; \
	  dir=$$(echo $$os | sed 's/darwin/macos/'); ext=; [ "$$os" = windows ] && ext=.exe; \
	  mkdir -p build/$$dir; \
	  CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go -C src build -trimpath -ldflags '$(LDFLAGS)' -o ../build/$$dir/$(BINARY)_$${dir}_$$arch$$ext ./cmd/$(BINARY) || exit 1; \
	done < build/targets.txt
	@if [ "$$(go env GOHOSTOS)" = darwin ]; then $(LIPO) && $(APPBUNDLE); fi
	cd build && find . -mindepth 2 -type f -not -path '*.app/*' -not -name .DS_Store | sed 's|^\./||' | sort | xargs shasum -a 256 > checksums.txt

web:  ## build the web interface (TypeScript) and stage it for embedding in the binary
	cd web && npm install --no-audit --no-fund && npm run build:web
	rm -rf src/internal/webui/dist/assets src/internal/webui/dist/index.html
	mkdir -p src/internal/webui/dist/assets/js
	cp web/src/template.html src/internal/webui/dist/index.html
	cp -R web/assets/css web/assets/fonts src/internal/webui/dist/assets/
	cp web/dist/assets/js/app.js web/dist/assets/js/v1.js web/dist/assets/js/theme.js src/internal/webui/dist/assets/js/

extension:  ## build the browser extension into web/dist/extension/{chromium,firefox,safari}
	cd web && npm install --no-audit --no-fund && npm run build:extension

screenshots: build  ## every feature, grouped and numbered, into docs/screenshots (a throwaway demo store; CHECK=1 checks its links first)
	cd web && npm install --no-audit --no-fund && node src/screenshots/capture.mjs $(if $(CHECK),--check)

extension-safari: extension  ## wrap the Safari build in an Xcode project (needs Xcode; you sign and enable it)
	xcrun safari-web-extension-converter web/dist/extension/safari --project-location web/dist/extension/safari-xcode \
	  --app-name "Browser Foreman" --bundle-identifier com.simtabi.browser-foreman --no-open --force

check: fmt vet tidy lint vuln test  ## what CI runs for Go; then cd web && npm run check:web && npm run test:web
