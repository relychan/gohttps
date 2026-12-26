# AGENTS.md

Guidance for coding agents working in this repository.

## What this is

`github.com/relychan/gohttps` is a Go library for building HTTP servers on top of [chi](https://github.com/go-chi/chi): a router with default middlewares, a server runner with graceful shutdown, and config types loadable from env, JSON or YAML. The library is pre-1.0: breaking API changes are acceptable when they fix a real problem, but call them out.

| Path | Contents |
|---|---|
| `server.go` | `NewRouter` (middleware chain), `ListenAndServe` (servers, `/healthz`, shutdown), Prometheus server |
| `types.go` | `ServerConfig`, `CORSConfig`, defaults (`Get*` methods) and `Validate` |
| `middlewares/` | `Decompress`, `Compress`, `MaxBodySize`, `ClientIP` |
| `httputils/` | JSON response and error writers, `DecodeRequestBody`, URL param parsing, request logger |
| `jsonschema/` | Separate module that generates `server.schema.json` from `ServerConfig` |
| `example/` | Separate module with a runnable server; uses `replace github.com/relychan/gohttps => ../` |

Sibling libraries from the same org (`relychan/goutils`, `relychan/gocompress`) are dependencies. Bugs in them are fixed upstream, not worked around here.

## Commands

```sh
make test       # go test -race with coverage
make lint       # golangci-lint (config: .golangci.yml, nearly all linters on)
make format     # gofmt -s
make schema     # regenerate jsonschema/server.schema.json
make vulncheck  # govulncheck
make go-tidy    # go mod tidy in all three modules
```

Before finishing a change, run `make format`, `make lint` and `make test`. If you touched `ServerConfig` or its nested types, also run `make schema`. If dependencies changed, run `make go-tidy`. CI fails on untidy `go.mod` files and on an outdated schema.

## Conventions

- Every Go file starts with the Apache 2.0 license header used in the existing files.
- Tests use the standard library only (`testing`, `httptest`) with `t.Run` subtests; no assertion libraries.
- Sentinel errors are unexported `errFoo` package variables; wrap them with `fmt.Errorf("%w: ...")` and test them with `errors.Is`.
- golangci-lint enforces a cyclomatic complexity limit of 15: split long functions into helpers rather than adding `//nolint`.
- Doc comments must describe actual behavior, including defaults and what zero and negative values mean.

## Adding a config field

1. Add the field to `ServerConfig` with `env`, `json` and `yaml` tags and a doc comment.
2. If it has a non-zero default, add a `GetX()` method and use it, rather than reading the field directly.
3. If it can be invalid, check it in `ServerConfig.Validate`.
4. `goutils.Duration` fields need a manual entry in `jsonschema/generate.go` that references `#/$defs/Duration`; otherwise the schema says `integer`.
5. Run `make schema`. Never edit `server.schema.json` by hand.

## Invariants that are easy to break

- **Middleware order in `NewRouter`:** `RequestID` → request logger → `Decompress` → `ClientIP` → `Timeout` → `Compress` → `MaxBodySize` → CORS. `RequestID` comes first so that all logs share one ID. `MaxBodySize` runs after `Decompress`, so the limit applies to the decompressed body (zip-bomb protection).
- **Graceful shutdown:** request contexts derive from `context.WithoutCancel(ctx)`, so cancelling the caller's context doesn't kill in-flight requests. Shutdown is bounded by `ShutdownTimeout`, then remaining connections are closed forcibly.
- **No internal error leaks:** `httputils.WriteResponseError` never sends the message of a non-`HTTPError` error to the client.
- **Encode before writing:** `WriteResponseJSON` encodes the body before calling `WriteHeader`, so an encode failure can still become a 500.
- **Content-Encoding:** multiple values are stacked layers, removed in reverse order (RFC 9110 §8.4), never alternatives. Decoding is delegated to `gocompress`.
- **Logging:** use `httputils.GetRequestLogger(r)` inside handlers and middlewares. It returns the logger passed to `NewRouter`, with the request ID added.

## CI

`.github/workflows/test.yaml` pins every action to a full commit SHA, with the version as a trailing comment (`uses: actions/checkout@<sha> # v7.0.1`). To bump an action, resolve the new release tag to its commit SHA (follow annotated tags through to the commit), update both the SHA and the comment, and validate the file with `go run github.com/rhysd/actionlint/cmd/actionlint@latest`.
