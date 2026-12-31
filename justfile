# Ox justfile — front door for local dev. Run `just` to list recipes.
# All recipes run from the repo root.

# Run ox in debug mode, passing flags through (e.g. `just run --models`).
run *args: generate
    go run -tags debug ./cmd/ox {{args}}

# Run ox in debug mode with an optional prompt.
ox *prompt: generate
    go run -tags debug ./cmd/ox {{prompt}}

# Restore the embed copies go:embed needs beside each package.
# The copies are generated and ignored, so every recipe that compiles runs this first or a
# fresh clone fails on a missing embed pattern. What to copy is not restated here: each
# package's //go:generate directive decides that, and this only invokes it.
generate:
    go generate ./...

# Generate protobuf and ttrpc bindings on demand. The plugins are built from
# the go.mod tool versions, so the host needs no protoc-gen-* installed.
# Usage: just proto internal/protobuf/ox.proto
proto *files:
    protoc -I . \
        --plugin=protoc-gen-go="$(go tool -n google.golang.org/protobuf/cmd/protoc-gen-go)" \
        --plugin=protoc-gen-go-ttrpc="$(go tool -n github.com/containerd/ttrpc/cmd/protoc-gen-go-ttrpc)" \
        --go_out=. --go_opt=paths=source_relative \
        --go-ttrpc_out=. --go-ttrpc_opt=paths=source_relative \
        {{files}}

# Compile every package without writing binaries.
compile: generate
    go build ./...

# Run the full test suite.
test: generate
    go test ./...

# Run the full test suite with the race detector.
race: generate
    go test -race ./...

# Run the required static check.
check: generate
    go vet ./...

# Run golangci-lint with the repo rules.
lint: generate
    golangci-lint run ./...

# Verify formatting; fail and list files when any are unformatted.
format:
    #!/usr/bin/env bash
    set -euo pipefail
    dirs=()
    for d in cmd internal; do
        [ -d "$d" ] && dirs+=("$d")
    done
    if [ "${#dirs[@]}" -eq 0 ]; then
        echo "ok: no Go source directories yet"
        exit 0
    fi
    unformatted="$(gofmt -l "${dirs[@]}")"
    if [ -n "$unformatted" ]; then
        printf '%s\n' "$unformatted"
        exit 1
    fi

# Rewrite files in place to fix formatting.
fmt:
    #!/usr/bin/env bash
    set -euo pipefail
    for d in cmd internal; do
        [ -d "$d" ] && gofmt -w "$d"
    done

# Check the 600-line per-file ceiling.
# Exits 1 listing every offender, so a god file fails instead of being tolerated.
lines:
    #!/usr/bin/env bash
    set -uo pipefail
    dirs=()
    for d in cmd internal; do
        [ -d "$d" ] && dirs+=("$d")
    done
    if [ "${#dirs[@]}" -eq 0 ]; then
        echo "ok: every Go file is within 600 lines"
        exit 0
    fi
    over="$(find "${dirs[@]}" -name '*.go' -exec wc -l {} + | awk '$2 != "total" && $1 > 600' | sort -rn)"
    if [ -z "$over" ]; then
        echo "ok: every Go file is within 600 lines"
        exit 0
    fi
    printf '%s\n' "$over"
    echo
    printf '%s file(s) past the 600-line ceiling; split each by context.\n' "$(printf '%s\n' "$over" | wc -l)"
    exit 1

# Run benchmarks across all packages.
bench: generate
    go test -bench=. -benchmem -run=^$ ./...

# Release metadata injected into the binary via -X main.version=...
# Falls back to "dev" outside a git checkout.
version := `git describe --tags --always --dirty 2>/dev/null || echo dev`
ldflags := "-s -w -buildid= -X main.version=" + version

# Build a fully optimized production binary into ./build/ox.
# General arch: no GOAMD64 pin, uses Go baseline so it runs on any amd64 CPU.
# Flags, from most to least impact:
#   CGO_ENABLED=0      : static binary, no libc, portable across distros.
#   -trimpath          : strip local paths, reproducible + smaller.
#   -buildvcs=false    : drop VCS stamping, reproducible builds.
#   -pgo=auto          : use default.pgo when present, otherwise standard optimization.
#   -tags osusergo,netgo : pure-Go resolver/user lookup, pairs with CGO=0.
#   -ldflags "-s -w"  : strip symbol table (-s) and DWARF (-w), smaller.
#   -X main.version=.. : stamp version without extra debug bloat.
build: generate
    mkdir -p build
    CGO_ENABLED=0 go build -trimpath -buildvcs=false -pgo=auto -tags "osusergo netgo" -ldflags "{{ldflags}}" -o build/ox ./cmd/ox
    objcopy --remove-section=.go.buildinfo --remove-section=.note.go.buildid build/ox

# Build a debug binary into ./build/ox-debug.
build-debug: generate
    mkdir -p build
    go build -tags debug -o build/ox-debug ./cmd/ox

# Release gate: optimized build plus version, size, and checksum.
release: build
    ./build/ox --version
    ls -lh build/ox
    sha256sum build/ox

# Install the built binary into ~/.local/bin.
install: build
    mkdir -p ~/.local/bin
    install -m 0755 build/ox ~/.local/bin/ox

# Build and install in one step.
build-install: install

# Compare binary sizes across build modes.
size: build build-debug
    ls -lh build/

# Scan for reachable vulnerabilities.
vuln: generate
    govulncheck ./...

# Full gate: format check, vet, vuln scan, then tests. Must be green before merge.
audit: format check lint vuln test
