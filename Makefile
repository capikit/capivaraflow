WEB     := internal/ui/web
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X capivaraflow/internal/app.Version=$(VERSION)

.PHONY: build web runc backend release sign-release modules sign-modules dev dev-web test cover cover-init limits e2e check clean

build: web backend ## frontend + single binary in dist/capi

web:
	cd $(WEB) && bun install --frozen-lockfile && bun run build
	go run ./scripts/pack $(WEB)/build

# The official runc binaries the build embeds (internal/runc), checked against
# the sums in the repository.
runc:
	scripts/fetch-runc.sh

backend: runc
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/capi .

# Release binaries for Linux (amd64, arm64), named as the installer and the
# updater expect (capi_linux_<arch>), plus SHA256SUMS. Run `make web` first.
# -buildvcs=false: the version's tag is made after GitHub builds it, and Go
# would write in the binary whether the tag is there (make sign-release compares).
# Other targets build too: make release PLATFORMS="darwin/arm64 windows/amd64".
PLATFORMS ?= linux/amd64 linux/arm64
release: runc
	mkdir -p dist/release
	cd dist/release && rm -f capi_* && : > SHA256SUMS
	for p in $(PLATFORMS); do \
		os=$${p%/*}; arch=$${p#*/}; ext=; [ $$os = windows ] && ext=.exe; \
		name=capi_$${os}_$${arch}$$ext; echo "building $$name"; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath -buildvcs=false -ldflags "$(LDFLAGS)" -o dist/release/$$name . || exit 1; \
		(cd dist/release && sha256sum $$name >> SHA256SUMS); \
	done

# Signs a published release after building the same files here (its owner only).
sign-release:
	scripts/sign-release.sh $(VERSION)

# After changing an official module and its version: records the new version.
modules:
	go run ./scripts/modules note

# Signs and publishes the official modules of main (the releases' owner only).
sign-modules:
	scripts/sign-modules.sh

dev: ## backend on :7731 (run `make dev-web` in another terminal for hot reload on :5173)
	@test -n "$$CAPIVARAFLOW_MASTER_KEY$$CAPIVARAFLOW_MASTER_KEY_FILE" || { echo "Set CAPIVARAFLOW_MASTER_KEY first (generate one with: go run . local keygen)"; exit 1; }
	go run . local run

dev-web:
	cd $(WEB) && bun run dev

test: runc
	go test ./...

# The coverage rule (AGENTS.md): 85% of what this branch changes against
# origin/main, and a total not below .coverage-baseline.
cover: runc
	go test -coverpkg=./... -coverprofile=cover.out ./...
	$(MAKE) cover-init
	go run ./scripts/covercheck -profile cover.out,cover-init.out -base origin/main

# What a container's init runs is counted in a second pass (cover-init.out): it
# has processes of its own, which the first does not see.
cover-init: runc
	scripts/cover-init.sh

# Browser tests on a throwaway server built from this tree.
# The container tests that need cgroups (memory, CPU and process limits, pause):
# they run here for real, and fail where a machine cannot run them.
limits: runc
	CAPIVARAFLOW_TEST_REQUIRE="engine limits" go test -count=1 -exec $(CURDIR)/scripts/with-cgroup.sh ./internal/container ./internal/orchestrator -run '^(TestLimitsHoldEachApplication|TestControls|TestLiveLimitsAndPause|TestPackVolumeInUse)$$'

e2e: build
	cd $(WEB) && CAPI_BIN=$(CURDIR)/dist/capi bunx playwright test

check: test
	go vet ./...
	cd $(WEB) && bun run check

clean:
	rm -rf dist $(WEB)/build/_app
