#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."

export GOENV=off GOWORK=off GOTOOLCHAIN=local
export GOFLAGS="-mod=readonly -buildvcs=false"
unset DATABASE_URL

check_module() {
  (
    cd "$1"
    echo "==> $1: build, vet, test"
    go build ./...
    go vet ./...
    go test -count=1 ./...
  )
}

check_module api
check_module bible/tools
(cd bible/tools && go run ./cmd/bible-integrity -root ../corpus/v1)
check_module tools/vaultlint
(cd tools/vaultlint && go run . -root "../../Obsidian Vault")
