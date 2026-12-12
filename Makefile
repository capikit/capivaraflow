WEB     := internal/ui/web
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X llmflow/internal/app.Version=$(VERSION)

.PHONY: build web backend release dev dev-web test check clean

build: web backend ## frontend + single binary in dist/llmflow

web:
	cd $(WEB) && bun install --frozen-lockfile && bun run build

backend:
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/llmflow .

# Release binaries for Linux (amd64, arm64), named as the installer and the
# updater expect (llmflow_linux_<arch>), plus SHA256SUMS. Run `make web` first.
# Other targets build too: make release PLATFORMS="darwin/arm64 windows/amd64".
PLATFORMS ?= linux/amd64 linux/arm64
release:
	mkdir -p dist/release
	cd dist/release && rm -f llmflow_* && : > SHA256SUMS
	for p in $(PLATFORMS); do \
		os=$${p%/*}; arch=$${p#*/}; ext=; [ $$os = windows ] && ext=.exe; \
		name=llmflow_$${os}_$${arch}$$ext; echo "building $$name"; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath -ldflags "$(LDFLAGS)" -o dist/release/$$name . || exit 1; \
		(cd dist/release && sha256sum $$name >> SHA256SUMS); \
	done

dev: ## backend on :7731 (run `make dev-web` in another terminal for hot reload on :5173)
	@test -n "$$LLMFLOW_MASTER_KEY$$LLMFLOW_MASTER_KEY_FILE" || { echo "Set LLMFLOW_MASTER_KEY first (generate one with: go run . keygen)"; exit 1; }
	go run . serve

dev-web:
	cd $(WEB) && bun run dev

test:
	go test ./...

check: test
	go vet ./...
	cd $(WEB) && bun run check

clean:
	rm -rf dist $(WEB)/build/_app
