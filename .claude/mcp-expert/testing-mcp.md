# Testing the MCP Server

This document describes how the pgEdge Postgres MCP Server is tested as of
2.0. The repository holds the server only; the web and CLI clients, the
REST `/api` endpoints and the `authenticate_user` tool were removed, so
there are no client test suites and no login flow to test.

## Test Organisation

| Location | Kind | Needs |
|----------|------|-------|
| `cmd/**/*_test.go`, `internal/**/*_test.go` | Unit tests, co-located with the code | Nothing; some tests use PostgreSQL if available |
| `test/*_test.go` | Integration tests against the built server binary | `TEST_PGEDGE_POSTGRES_CONNECTION_STRING` |
| `lint_test.go` (repository root) | `TestLint`, which runs golangci-lint | golangci-lint installed |

Tests that need a live database read `TEST_PGEDGE_POSTGRES_CONNECTION_STRING`
and call `t.Skip` when it is unset. The project rule is not to skip
database tests when testing a change, so set it locally.

## Running Tests

```bash
make test               # go test -v ./cmd/... ./internal/...
make test-integration   # go test -v ./test/...
make lint               # golangci-lint over cmd, internal and test
go test ./internal/oauth/ -run TestAuthorize   # one package, some tests
```

In the following example, the integration tests run against a local
PostgreSQL:

```bash
export TEST_PGEDGE_POSTGRES_CONNECTION_STRING="postgres://postgres@localhost/postgres?sslmode=disable"
make test-integration
```

## Unit Testing Patterns

### MCP Handlers and HTTP

`internal/mcp` tests build a server with `NewServer` and drive it with
`net/http/httptest`, for example `TestHandleHealthCheck` in
`http_server_test.go`. Origin and OAuth wiring tests live in
`origin_test.go`.

### Tools

Each tool in `internal/tools` has a `*_test.go` beside it. Pure logic, such
as the read-only guard and `count_rows` filtering, is tested without a
database; tests that execute SQL skip when no database is configured.

### Authentication

`internal/auth` tests cover the token store, the user store, the validator,
the middleware (including `removed_paths_test.go`, which checks that the
removed `/api` paths need a token like any other path), rate limiting and
revocation. They use API tokens and contexts built directly; there is no
session or login tool to call.

### OAuth

`internal/oauth` tests use `newTestServer` (`register_test.go`), which
builds an `oauth.Server` with a fake authenticator and a fixed clock, and
`registerClient` (`authorize_test.go`) for dynamic registration. Persistence
tests use a temporary `auth.db`.

In the following example, a test registers a client and checks that the
login page renders:

```go
ts := newTestServer(t, nil)
cid := registerClient(t, ts, "https://claude.ai/api/mcp/auth_callback")
rec := ts.do("GET", AuthorizePath+"?"+authorizeQuery(cid,
    "https://claude.ai/api/mcp/auth_callback").Encode(), "", "")
if rec.Code != 200 {
    t.Fatal(rec.Code)
}
```

### Configuration

`internal/config` tests cover loading, precedence, validation
(`validateAuthConfig`) and the 2.0 removed-setting warnings
(`removed_test.go`), mostly as table-driven tests.

## Integration Testing

`test/integration_test.go` builds the server (`ensureServerBinary`), starts
it with `StartMCPServer`, and talks JSON-RPC over `stdio` through
`MCPServer.SendRequest`. `test/http_integration_test.go` starts the server
in HTTP mode with `-no-auth`. Other files cover MCP compliance, custom
tools, row limits and read-only behaviour.

In the following example, an integration test calls a tool:

```go
server, err := StartMCPServer(t, connString)
if err != nil {
    t.Fatal(err)
}
defer server.Close()

resp, err := server.SendRequest("tools/call", map[string]interface{}{
    "name":      "get_schema_info",
    "arguments": map[string]interface{}{},
})
```

Tests that create database objects must use generated names (see
`newFixtureTableName` in `custom_tools_integration_test.go`) and drop only
what they created, so that runs from different worktrees do not collide.

## Best Practices

- Prefer table-driven tests, and extend an existing table rather than
  copying a test.
- Mark tests `t.Parallel()` where they share no global state.
- Never wait with a fixed sleep; use a fake clock (the OAuth tests do) or
  poll a condition with a deadline.
- Keep test data obviously fake (`example.com`, `192.0.2.1`).
- Run `gofmt` and `make lint` before committing.

## Checklist for New Tests

- [ ] Unit test at the lowest level that shows the behaviour
- [ ] Error and refusal paths covered, not only success
- [ ] Database tests skip cleanly without
      `TEST_PGEDGE_POSTGRES_CONNECTION_STRING`
- [ ] No fixed ports, paths or table names
- [ ] `read_resource` still registered if tools changed
