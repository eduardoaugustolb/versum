#!/usr/bin/env bash
# Runs the same checks CI runs, scoped to what actually changed, so a commit
# that reaches the remote is already known-good.
set -euo pipefail

repo_root="$(git rev-parse --show-toplevel)"
cd "$repo_root"

changed() {
  git diff --cached --name-only --no-renames | grep -E "$1" >/dev/null
}

check_api_lint() (
  # Read the index so unstaged edits cannot hide issues in the commit.
  snapshot="$(mktemp -d)" || return 1
  trap 'rm -rf -- "$snapshot"' EXIT
  git ls-files -z -- api | git checkout-index --stdin -z --prefix="$snapshot/" || return 1
  [[ -f "$snapshot/api/go.mod" ]] || return 0

  unformatted="$(git diff --cached --name-only --no-renames --diff-filter=ACM -z -- api |
    while IFS= read -r -d '' file; do
      if [[ "$file" == *.go && -f "$snapshot/$file" ]]; then
        gofmt -l "$snapshot/$file" || exit 1
      fi
    done)" || return 1
  if [[ -n "$unformatted" ]]; then
    printf 'Run gofmt -w on these files and stage the formatting:\n%s\n' "${unformatted//"$snapshot/"/}"
    return 1
  fi

  # shortcut: check staged lines only, drop the patch filter when the lint backlog is cleared.
  git diff --cached --no-ext-diff --no-color --relative=api -- api > "$snapshot/api.patch" || return 1
  cd "$snapshot/api" || return 1
  go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0 run --new-from-patch="$snapshot/api.patch"
)

status=0

if changed '^api/'; then
  echo "==> api: staged formatting and lint"
  check_api_lint || exit 1
fi

if changed '^api/' && [ -n "$(find api -name '*.go' -print -quit)" ]; then
  echo "==> api: build, vet, test"
  (cd api && go build ./... && go vet ./... && go test ./...) || status=1
fi

if changed '^bible/'; then
  echo "==> bible/tools: build, vet, test, integrity check"
  (cd bible/tools && go build ./... && go vet ./... && go test ./... && go run ./cmd/bible-integrity -root ../corpus/v1) || status=1
fi

if changed '^tools/vaultlint/' || changed '^Obsidian Vault/'; then
  echo "==> vaultlint: test, lint vault"
  (cd tools/vaultlint && go build ./... && go vet ./... && go test ./... && go run . -root "../../Obsidian Vault") || status=1
fi

exit "$status"
