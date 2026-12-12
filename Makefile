WEB     := internal/ui/web
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X llmflow/internal/app.Version=$(VERSION)

.PHONY: build web backend dev dev-web test check clean

build: web backend ## frontend + single binary in dist/llmflow

web:
	cd $(WEB) && bun install --frozen-lockfile && bun run build

backend:
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/llmflow .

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
