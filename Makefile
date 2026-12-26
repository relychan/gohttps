.PHONY: format
format:
	gofmt -w -s .

.PHONY: test
test:
	go test -v -race -timeout 3m -coverpkg=./... -coverprofile=coverage.out ./...

# Install golangci-lint tool to run lint locally
# https://golangci-lint.run/usage/install
.PHONY: lint
lint:
	golangci-lint run

.PHONY: lint-fix
lint-fix:
	golangci-lint run --fix

.PHONY: vulncheck
vulncheck:
	go run golang.org/x/vuln/cmd/govulncheck@latest ./...

# Regenerate jsonschema/server.schema.json after changing ServerConfig
.PHONY: schema
schema:
	bash jsonschema/build.sh

.PHONY: go-tidy
go-tidy:
	go mod tidy
	cd jsonschema && go mod tidy
	cd example && go mod tidy

