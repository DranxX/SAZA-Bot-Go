BINARY   := template-go
GO       := go
GOFLAGS  :=

.PHONY: all setup deps build run tidy clean reset-session dev-whatsmeow doctor dist

## Default target
all: build

## One-shot check + dependency download (run this first on a fresh machine)
setup: doctor deps
	@echo "==> setup complete. Next: cp config.json.example config.json && make run"

## Fail early with a readable message instead of a wall of go errors
doctor:
	@command -v $(GO) >/dev/null 2>&1 || { \
		echo "error: Go is not installed."; \
		echo "  Termux : pkg install golang"; \
		echo "  Debian : sudo apt install golang-go (or use https://go.dev/dl)"; \
		echo "  macOS  : brew install go"; \
		exit 1; }; \
	ver=$$($(GO) env GOVERSION | sed 's/^go//'); \
	major=$${ver%%.*}; rest=$${ver#*.}; minor=$${rest%%.*}; \
	if [ "$$major" -lt 1 ] || { [ "$$major" -eq 1 ] && [ "$$minor" -lt 26 ]; }; then \
		echo "error: Go $$ver is too old, this bot needs Go >= 1.26"; \
		echo "  go.mod declares go 1.26.0; upgrade Go (or set GOTOOLCHAIN=auto)"; \
		exit 1; \
	fi; \
	echo "==> go $$ver ok"

## Download every module (incl. the pinned whatsmeow fork) into the module cache
deps:
	$(GO) mod download all

## Download & tidy dependencies, then build
build: tidy
	$(GO) build $(GOFLAGS) -o $(BINARY) .

## Run directly (no binary produced)
run:
	$(GO) run $(GOFLAGS) .

## Tidy + download dependencies
tidy:
	$(GO) mod tidy

## Remove build artifacts
clean:
	rm -f $(BINARY)

## Delete the WhatsApp session (force re-login)
reset-session:
	rm -f db/session/template-session.db db/session/template-session.db-wal db/session/template-session.db-shm
	@echo "Session cleared. Run 'make run' to re-login."

## Local whatsmeow checkout for hacking on the fork (writes git-ignored go.work)
dev-whatsmeow:
	sh scripts/fetch-whatsmeow.sh

## Cross-build release binaries into dist/ (CGO-free, so no NDK or system libs)
DIST_TARGETS := android/arm64 linux/arm64 linux/amd64 darwin/arm64 darwin/amd64
dist:
	@mkdir -p dist
	@for t in $(DIST_TARGETS); do \
		os=$${t%%/*}; arch=$${t##*/}; \
		out=dist/$(BINARY)-$$os-$$arch; \
		echo "==> $$out"; \
		GOOS=$$os GOARCH=$$arch CGO_ENABLED=0 $(GO) build -trimpath -ldflags "-s -w" -o $$out . || exit 1; \
	done
	@ls -lh dist
