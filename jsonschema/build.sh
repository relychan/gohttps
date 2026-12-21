#!/bin/bash
set -euo pipefail

# The workspace takes its go version from the modules, so it never goes stale.
go work init ./ ./jsonschema
trap 'rm -f go.work go.work.sum' EXIT

go run ./jsonschema
