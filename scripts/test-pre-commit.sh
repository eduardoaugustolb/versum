#!/usr/bin/env bash
set -euo pipefail

hook="$(cd "$(dirname "$0")/.." && pwd)/.husky/pre-commit"
repo="$(mktemp -d)"
trap 'rm -rf -- "$repo"' EXIT
cd "$repo"

git init -q
mkdir .husky scripts
cp "$hook" .husky/pre-commit
git config --local core.hooksPath .husky
cat > scripts/run-checks.sh <<'SCRIPT'
cd "$(dirname "$0")/.."
test "$(cat fixture)" = valid
SCRIPT

printf 'valid\n' > fixture
git add fixture scripts/run-checks.sh
printf 'invalid\n' > fixture
git hook run pre-commit

git add fixture
printf 'valid\n' > fixture
if git hook run pre-commit; then
  echo "pre-commit accepted an invalid staged file" >&2
  exit 1
fi

mkdir api
printf 'module example.test/fixture\n' > api/go.mod
printf 'package fixture\nfunc f(){}\n' > api/fixture.go
git add api
printf 'valid\n' > fixture
git add fixture
gofmt -w api/fixture.go
if output=$(git hook run pre-commit 2>&1); then
  echo "pre-commit accepted an unformatted staged Go file" >&2
  exit 1
fi
printf '%s\n' "$output" | grep -F 'api/fixture.go'
