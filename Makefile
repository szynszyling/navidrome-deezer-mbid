GO ?= go
TINYGO ?= tinygo
PYTHON ?= python3
DIST ?= dist

.PHONY: build test
build:
	@$(GO) version | grep -q ' go1\.26\.4 '
	@$(TINYGO) version | grep -q '^tinygo version 0\.45\.0 '
	mkdir -p "$(DIST)"
	$(TINYGO) build -target wasip1 -buildmode=c-shared -trimpath -o "$(DIST)/plugin.wasm" .
	$(PYTHON) scripts/package.py manifest.json "$(DIST)/plugin.wasm" "$(DIST)/deezer-mbid.ndp"

test:
	$(GO) test -race ./...
	$(GO) vet ./...
