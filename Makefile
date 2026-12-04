# Build, test, and lint for horizon.
#
# Tools come from mise.toml. Run `mise install` once; the shims put every tool
# used below on PATH.

MODULE  := github.com/steading-ai/horizon
BINARY  := horizon

# Version is the tag when the tree is exactly at a v-prefixed tag and clean,
# and otherwise the nearest tag carrying a development marker: the commits
# since it, the commit, and .dirty for local changes, as build metadata so
# the string stays semver-shaped. Without a tag the nearest is 0.0.0, and
# without git at all the marker is all there is.
#
#   v0.1.0, clean          0.1.0
#   3 commits past v0.1.0  0.1.0+dev.3.g1a2b3c4
#   the same, edited       0.1.0+dev.3.g1a2b3c4.dirty
GIT_DESCRIBE := $(shell git describe --tags --match 'v*' --long --dirty 2>/dev/null || \
  { git rev-parse --verify -q HEAD >/dev/null 2>&1 && \
    echo "v0.0.0-$$(git rev-list --count HEAD)-g$$(git rev-parse --short HEAD)$$(git diff-index --quiet HEAD -- || echo -dirty)"; })
VERSION      ?= $(if $(GIT_DESCRIBE),$(shell echo '$(GIT_DESCRIBE)' | sed -E \
  's/^v//; s/^(.+)-0-g[0-9a-f]+$$/\1/; s/^(.+)-([0-9]+)-g([0-9a-f]+)$$/\1+dev.\2.g\3/; s/^(.+)-([0-9]+)-g([0-9a-f]+)-dirty$$/\1+dev.\2.g\3.dirty/'),0.0.0+dev.unknown)

LDFLAGS := -X $(MODULE)/internal/version.version=$(VERSION)

GINKGO := go tool ginkgo -r -p --randomize-all --fail-on-pending --keep-going

# The packages a test target runs; narrow it to run part of the tree, as in
# `make test-unit PKGS=./internal/cli`.
PKGS ?= ./...

COMPOSE := podman compose
# Silence podman's "executing external compose provider" banner.
export PODMAN_COMPOSE_WARNING_LOGS = false

.PHONY: all build web-build version package release FORCE test test-unit test-db test-acceptance test-web screenshots web-unit lint check-generated generate web-deps clean db-up db-down

all: build

# The binary, with the web UI built and copied into the directory it embeds
# (docs/adrs/005-web-ui-in-the-binary.md). `go build` alone still compiles,
# serving a page that says the UI was not built.
build: web-build
	go build -trimpath -ldflags "$(LDFLAGS)" -o $(BINARY) ./cmd/horizon

web-build: web-deps
	pnpm --dir web exec vite build
	find internal/webui/dist -mindepth 1 ! -name .keep -exec rm -rf {} +
	cp -R web/dist/. internal/webui/dist/

# The version the next build would carry, as horizon version will report it.
version:
	@echo $(VERSION)

# The commit's time, in seconds, which every timestamp in an rpm takes.
# Empty outside a git checkout.
COMMIT_EPOCH := $(shell git log -1 --format=%ct 2>/dev/null)

# The version as rpm spells it: semver's build metadata, +dev.N.gSHA, is
# rpm's ^, which sorts a build after the release it follows and before the
# next one; + would sort the same but means nothing to rpm.
RPM_VERSION := $(subst +,^,$(VERSION))

# The rpm, for each architecture in PACKAGE_ARCHES: a cross-compiled
# horizon with its web UI, and the unit, fragments, and scriptlets under
# packaging/. The interface is skift's, so one deploy script builds either.
PACKAGE_ARCHES ?= amd64 arm64
# Where the finished rpms go, named horizon-<rpm version>-1.<rpm arch>.rpm;
# staging stays under dist/ regardless.
DESTDIR ?= dist

# rpms runs nfpm over packaging/nfpm.yaml for each GOARCH in $(1) and
# writes the packages into $(2). Each packs dist/horizon-linux-<arch>,
# whichever target put it there.
define rpms
mkdir -p $(2)
for arch in $(1); do \
  GOARCH=$$arch VERSION='$(RPM_VERSION)' $(if $(COMMIT_EPOCH),SOURCE_DATE_EPOCH=$(COMMIT_EPOCH)) \
    nfpm package --config packaging/nfpm.yaml --packager rpm --target $(2)/ || exit 1; \
done
endef

package: $(foreach arch,$(PACKAGE_ARCHES),dist/horizon-linux-$(arch)) dist/packaging/preinstall.sh
	$(call rpms,$(PACKAGE_ARCHES),$(DESTDIR))

# The newest migration in the tree, which every binary built from it
# carries: the greatest number before the underscore in goose's
# NNNNN_name.sql files under internal/store/migrations.
SCHEMA_VERSION := $(shell ls internal/store/migrations 2>/dev/null | \
  sed -n 's/^0*\([0-9][0-9]*\)_.*\.sql$$/\1/p' | sort -n | tail -n 1)

# The rpm's pre-install scriptlet with this package's version and schema
# written in, since nfpm takes a scriptlet as a file. FORCE, because
# VERSION is not a file make can compare. The version is rpm's spelling,
# the one dnf reports.
dist/packaging/preinstall.sh: packaging/scripts/preinstall.sh FORCE
	@test -n '$(SCHEMA_VERSION)' || { echo "$@: no migration found under internal/store/migrations" >&2; exit 1; }
	@mkdir -p $(@D)
	sed -e 's/@VERSION@/$(RPM_VERSION)/g' -e 's/@SCHEMA_VERSION@/$(SCHEMA_VERSION)/g' $< > $@.tmp
	@! grep -n '@[A-Z_]*@' $@.tmp || { echo "$@: a placeholder is left unfilled" >&2; rm -f $@.tmp; exit 1; }
	mv $@.tmp $@

# The binary for one linux architecture, static, with the web UI built
# once for all of them.
dist/horizon-linux-%: web-build FORCE
	CGO_ENABLED=0 GOOS=linux GOARCH=$* go build -trimpath -ldflags "$(LDFLAGS)" -o $@ ./cmd/horizon

FORCE:

# What a release uploads, in dist/release/: for each platform an archive
# and its SBOM, an rpm for each linux architecture, and SHA256SUMS over
# them all. goreleaser builds the archives from .goreleaser.yaml, always
# as a snapshot: it publishes nothing and takes its version from here, so
# a rehearsal and a release are the same build. The web UI is built once,
# before it, into the directory every binary embeds. The linux binaries
# are then lifted out of their archives to where packaging/nfpm.yaml reads
# them, so the rpms hold the very bytes the release's archives do.
#
# Every timestamp in an archive and an rpm is the commit's, passed in each
# spelling goreleaser's templates and nfpm take, so one commit always
# builds the same bytes.
RELEASE_DIR := dist/release
# sha256sum's output, from whichever of the two tools this machine has.
SHA256SUM := $(shell command -v sha256sum >/dev/null 2>&1 && echo sha256sum || echo shasum -a 256)

release: web-build dist/packaging/preinstall.sh
	rm -rf $(RELEASE_DIR)
	test -n '$(COMMIT_EPOCH)' || { echo "release: no commit to take the time from" >&2; exit 1; }
	date=$$(TZ=UTC0 git log -1 --date=format-local:%Y-%m-%dT%H:%M:%SZ --format=%cd) && \
	VERSION='$(VERSION)' SOURCE_DATE_EPOCH=$(COMMIT_EPOCH) COMMIT_DATE=$$date goreleaser release --snapshot --clean
	mkdir -p $(RELEASE_DIR)
	cp dist/goreleaser/horizon_$(VERSION)_*.tar.gz dist/goreleaser/horizon_$(VERSION)_*.cdx.json dist/goreleaser/SHA256SUMS $(RELEASE_DIR)/
	for arch in amd64 arm64; do \
	  tar -xzOf $(RELEASE_DIR)/horizon_$(VERSION)_linux_$$arch.tar.gz horizon > dist/horizon-linux-$$arch && \
	  chmod 0755 dist/horizon-linux-$$arch || exit 1; \
	done
	$(call rpms,amd64 arm64,$(RELEASE_DIR))
	cd $(RELEASE_DIR) && $(SHA256SUM) horizon-*.rpm >> SHA256SUMS

# Every spec. Database specs need podman for testcontainers.
test: web-unit
	$(GINKGO) --label-filter='!browser' $(PKGS)

# Specs that run without external services. HORIZON_TEST_UNIT_ONLY makes
# the harness refuse to start PostgreSQL, and no shared server is named,
# so a unit spec that needs it fails here rather than passing on a machine
# whose container runtime answers: testcontainers falls back to the default
# Docker socket whatever DOCKER_HOST says, so pointing that nowhere alone
# does not hide one; it stays as a second layer for any other client.
test-unit:
	env -u HORIZON_TEST_POSTGRES_URL HORIZON_TEST_UNIT_ONLY=1 \
	  DOCKER_HOST=unix:///nonexistent/podman.sock TESTCONTAINERS_RYUK_DISABLED=true \
	  $(GINKGO) --label-filter='!db && !browser' $(PKGS)
	$(MAKE) --no-print-directory web-unit

# Specs that need a real PostgreSQL, labelled "db".
test-db:
	$(GINKGO) --label-filter='db && !browser' $(PKGS)

# The acceptance scenarios end to end: the built binary per scenario,
# driven through the CLI and MCP (tests/acceptance/scenarios.md). make test
# runs them too.
test-acceptance:
	$(GINKGO) --label-filter='db && !browser' ./tests/acceptance

# Every check tool is a step in hk.pkl; hk runs them concurrently.
# HK_FLAGS passes options through, such as --no-fail-fast. hk reports on
# stderr; lint's findings go to stdout, where lint_test.go reads them.
lint:
	hk validate
	hk check --all $(HK_FLAGS) 2>&1

# Generated code is committed, so a consumer needs no proto or SQL toolchain.
# The proto's Go and TypeScript output, the CLI and MCP surface, and the
# descriptor set internal/protodoc reads are regenerated into a scratch directory and
# compared against the tree; sqlc compares its own output in place. Either
# lagging its source fails the build. Specs living beside generated
# packages are hand-written and excluded from the comparison.
check-generated: web-deps
	@tmp=$$(mktemp -d) && trap 'rm -rf "$$tmp"' EXIT && \
	  buf generate -o "$$tmp" && \
	  buf build --as-file-descriptor-set -o "$$tmp/descriptors.binpb" && \
	  if ! diff -r --exclude='*_test.go' "$$tmp/gen" gen || \
	     ! diff -r "$$tmp/web/src/gen" web/src/gen || \
	     ! cmp -s "$$tmp/descriptors.binpb" internal/protodoc/descriptors.binpb; then \
	    echo "lint: generated code is stale relative to proto/; run make generate"; \
	    exit 1; \
	  fi
	@if ! sqlc diff; then \
	  echo "lint: generated code is stale relative to internal/store/queries/; run make generate"; \
	  exit 1; \
	fi

# Code generators. Each is deterministic: running twice leaves the tree
# unchanged, which check-generated relies on. The schema dump starts a
# throwaway PostgreSQL through podman; a db spec fails when it is stale.
generate: web-deps
	go generate ./...
	@find gen web/src/gen -type f ! -name '*_test.go' -delete 2>/dev/null || true
	buf generate
	buf build --as-file-descriptor-set -o internal/protodoc/descriptors.binpb
	sqlc generate
	go run ./internal/tools/schemadump internal/store/schema.sql

# The web UI's own unit specs, which need no browser.
web-unit: web-deps
	pnpm --dir web exec vitest run

# The browser specs: Playwright, in a pinned container run through podman,
# against a real server and database (web/e2e). Each run names its own
# database, ports, and container, so worktrees run them side by side.
test-web: web-build
	$(GINKGO) --label-filter='browser' ./tests/browser

# Screenshots of the principal views, at desktop and narrow widths, from
# the fictional demo, into docs/screenshots.
screenshots: web-build
	rm -rf web/test-results/screenshots
	HORIZON_SCREENSHOTS=1 HORIZON_PLAYWRIGHT_GREP='Screenshots' $(GINKGO) --label-filter='browser' ./tests/browser
	mkdir -p docs/screenshots
	cp web/test-results/screenshots/*.png docs/screenshots/

# The frontend's packages, from its lockfile, including protoc-gen-es.
web-deps:
	pnpm --dir web install --frozen-lockfile --silent

clean:
	rm -f $(BINARY)
	rm -rf dist

# Development database. See compose.yaml.

# .env carries the development credentials and is gitignored. Seed it from the
# example on a fresh clone so db-up works out of the box.
.env:
	cp .env.example .env

# Start PostgreSQL and block until it accepts TCP connections.
db-up: .env
	$(COMPOSE) up -d --wait --wait-timeout 30

# Stop the stack. The data volume survives; `podman compose down -v` removes it.
db-down:
	$(COMPOSE) down
