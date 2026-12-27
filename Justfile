# Justfile for dotfiles-installer

# Default task
default: test

# Run CLI in interactive human mode
run *args:
    DOTFILES_REPO_ROOT="$PWD" go run ./cmd/dotfiles {{ args }}

# Run CLI against test-project in interactive human mode
test-project *args="state generate":
    DOTFILES_REPO_ROOT="$PWD" go run ./cmd/dotfiles --config test-project/dotfiles.config.ts {{ args }}

# Run CLI against test-project in agent mode (AGENT=1)
run-ai *args="state generate":
    DOTFILES_REPO_ROOT="$PWD" AGENT=1 go run ./cmd/dotfiles --config test-project/dotfiles.config.ts {{ args }}

# Full validation check (lint + typecheck + docs links + tests)
check: lint typecheck unused docs-links test

# Run Go unit, Go E2E and TypeScript tests
test: test-unit test-e2e test-ts

# Run Go unit tests only
test-unit:
    just _test go go test ./pkg/... ./cmd/... ./scripts/...

# Run Go E2E tests only
test-e2e:
    just _test go go test -p 1 ./tests/e2e/...

# Run TypeScript tests only
test-ts:
    just _test bun bun test

# Own test scratch and children even when a suite fails or is interrupted.
[positional-arguments]
[private]
_test runtime +command:
    #!/usr/bin/env bash
    set -euo pipefail
    mkdir -p .cache/test-runner
    candidate=$(mktemp "$PWD/.cache/test-runner/build.XXXXXXXX")
    trap 'rm -f -- "$candidate"' EXIT
    trap 'exit 129' HUP
    trap 'exit 130' INT
    trap 'exit 143' TERM
    # Publish a complete executable atomically; concurrent invocations may rebuild.
    go build -o "$candidate" ./scripts/test-runner
    mv -f -- "$candidate" .cache/test-runner/runner
    exec .cache/test-runner/runner "$@"

# Run the full release build end to end. Kept out of `test-unit` and `check`
# because it rewrites generated sources and .dist, which stops every package that
# loads a TypeScript configuration from reusing a cached test result. CI runs it
# as its own job.
test-build:
    go test -count=1 -tags buildtest -run TestRunBuild ./scripts/build/

# Format and lint check
lint:
    @unformatted="$(gofmt -l cmd pkg scripts tests)"; if [ -n "$unformatted" ]; then echo "gofmt needed:"; echo "$unformatted"; exit 1; fi
    go vet ./...
    go test ./pkg/orchestrator -run '^TestTrackedHookBoundary$'
    bun fmt --no-script --check .
    cd test-project && ../node_modules/.bin/dprint check --config .dprint.json .
    bun lint --no-script --deny-warnings .

# Auto-fix formatting and linting
fix:
    gofmt -w cmd pkg scripts tests
    bun fmt --no-script .
    cd test-project && ../node_modules/.bin/dprint fmt --config .dprint.json .
    bun lint --no-script --fix .

# Report unused TypeScript exports, properties and files
# Run via bun: ts-unused ships ESM with extensionless relative imports, which Node cannot resolve.
unused:
    bun --bun ./packages/dashboard/node_modules/.bin/ts-unused check packages/dashboard/tsconfig.json

# Typecheck TypeScript client, test-project and the docs site, and run the tsd tests
# against the generated declarations in .dist (produced by `just prepare`).
# The docs site syncs content and Astro types in an owned copy before checking them.
typecheck:
    bun check --no-script -p tsconfig.json
    go run scripts/build/main.go --type-tests
    just _test bun bun packages/docs/typecheck.ts

# Check skill documentation links, anchors and page reachability (.agents/skills/dotfiles)
docs-links:
    bun scripts/check-docs-links.ts

# Generate the assets the Go packages embed (dashboard bundle, generated types, skill).
# Required before any Go build, vet or test in a fresh checkout.
prepare:
    go run scripts/build/main.go --assets-only

# Compile native Go binaries and dashboard client assets
compile:
    go run scripts/build/main.go

# Alias for compile
build: compile

# Run dashboard server against fixture project
dashboard *args:
    DOTFILES_REPO_ROOT="$PWD" go run ./cmd/dotfiles --config test-project/dotfiles.config.ts dashboard {{ args }}

# Photograph the dashboard for its visual glossary: all entries, or only the given codes
glossary *args: prepare
    go build -o /dev/null ./cmd/dotfiles
    node glossary/refresh.mjs {{ args }}

# Check that glossary entries, captures, source paths and media agree. Kept out of
# `check` because it needs ffprobe, which the release workflow's runner does not
# install. CI runs it as its own step.
glossary-check:
    node glossary/refresh.mjs --offline

# Compile and deploy local development build into a target dotfiles directory for offline testing
dev-bootstrap target="~/.dotfiles":
    go run ./scripts/dev-bootstrap {{ target }}

# Run release pipeline
release bump="patch":
    bun scripts/release.ts {{ bump }}

# Prepare a fresh clone or worktree: dependencies, the assets the Go packages embed,
# and the fixture's generated declarations that `just typecheck` resolves
setup:
    bun install --frozen-lockfile
    go mod download
    just prepare
    just test-project state generate

# Remove ignored, reinstallable outputs and expired scratch files
clean:
    #!/bin/sh
    set -eu
    git config --no-includes --file .cleanup --list >/dev/null
    targets=$(git config --no-includes --file .cleanup --get-all clean.path) || test "$?" -eq 1
    printf '%s\n' "$targets" | while IFS= read -r target; do
        case "$target" in
            '') continue ;;
            /*|../*|*/../*|*/..|..|.|./*|*/./*) exit 1 ;;
            */) [ -d "$target" ] && [ ! -L "${target%/}" ] || continue ;;
            *) [ -f "$target" ] && [ ! -L "$target" ] || continue ;;
        esac
        git --literal-pathspecs clean -fdX -- "$target"
    done
    if [ -d .tmp ] && [ ! -L .tmp ] && git check-ignore -q -- .tmp/; then
        find .tmp -xdev -mindepth 1 -maxdepth 1 -type f -mtime +0 -ctime +0 \
            -exec git --literal-pathspecs clean -fX -- {} +
    fi
