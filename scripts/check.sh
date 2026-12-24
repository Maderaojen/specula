#!/usr/bin/env bash
# What a pull request must pass: format, vet for every system, tests here.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."

unformatted="$(gofmt -l .)"
[ -z "$unformatted" ] || { printf 'run gofmt on:\n%s\n' "$unformatted" >&2; exit 1; }
for os in linux darwin windows; do
  GOOS=$os go vet ./...
done
go test ./...
