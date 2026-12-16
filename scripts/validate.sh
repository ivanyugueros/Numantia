#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
unformatted=$(gofmt -l .)
if [ -n "$unformatted" ]; then
  printf 'Run gofmt on\n%s\n' "$unformatted" >&2
  exit 1
fi
go vet ./...
go test -race -count=1 ./...
go run . eval < evals/cases.json
