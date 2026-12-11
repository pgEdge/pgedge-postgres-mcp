# Key Files

This document identifies critical files in the pgEdge Postgres MCP Server
codebase and their purposes. Since 2.0 there are no bundled clients, no REST
`/api` endpoints and no password-login sessions.

## Entry Point

| File | Purpose |
|------|---------|
| `/cmd/pgedge-pg-mcp-svr/main.go` | Server startup: flags, config, stores, HTTP or `stdio` |
| `/cmd/pgedge-pg-mcp-svr/tokens.go` | API token management flags |
| `/cmd/pgedge-pg-mcp-svr/users.go` | User management flags |

## Build and Quality

| File | Purpose |
|------|---------|
| `/Makefile` | `build`, `test`, `test-integration`, `lint` targets |
| `/go.mod` | Go module dependencies |
| `/.golangci.yml` | Go linter configuration |
| `/lint_test.go` | `TestLint`, which runs golangci-lint from `go test` |

## Configuration

| File | Purpose |
|------|---------|
| `/internal/config/config.go` | Loading, defaults, env vars, flags, validation |
| `/internal/config/removed.go` | Warnings for settings removed in 2.0 |
| `/internal/config/reload.go` | SIGHUP reload |

## Authentication and Authorisation

| File | Purpose |
|------|---------|
| `/internal/auth/auth.go` | API token store (hashed, file watched) |
| `/internal/auth/users.go` | User store (bcrypt), lockout |
| `/internal/auth/validator.go` | Bearer token validation (API token, OAuth) |
| `/internal/auth/middleware.go` | Auth HTTP middleware and public paths |
| `/internal/auth/access.go` | Database access per token or user |
| `/internal/auth/fingerprints.go` | OAuth revocation after password changes |
| `/internal/authdb/schema.go` | `auth.db` SQLite schema and migrations |

## OAuth Authorisation Server

| File | Purpose |
|------|---------|
| `/internal/oauth/server.go` | Server options, routes, access token validation |
| `/internal/oauth/authorize.go` | `/oauth/authorize`, login form |
| `/internal/oauth/redirect.go` | Redirect URI matching |
| `/internal/oauth/register.go` | Dynamic client registration |
| `/internal/oauth/token.go` | `/oauth/token`, code and refresh grants |
| `/internal/oauth/device.go` | Device authorisation grant |
| `/internal/oauth/store.go` | In-memory state with limits |
| `/internal/oauth/persist_sqlite.go` | Persistence to `auth.db` |

## MCP Protocol

| File | Purpose |
|------|---------|
| `/internal/mcp/server.go` | JSON-RPC handler, `ServerVersion` |
| `/internal/mcp/http_server.go` | HTTP transport, `/mcp/v1`, `/health` |
| `/internal/mcp/origin.go` | Origin checks |
| `/internal/mcp/types.go` | Protocol types |
| `/internal/tools/registry.go` | Tool registration |
| `/internal/tools/read_resource.go` | `read_resource` tool (must always exist) |
| `/internal/resources/registry.go` | Resource registration |
| `/internal/prompts/registry.go` | Prompt registration |

## Database Operations

| File | Purpose |
|------|---------|
| `/internal/database/client_manager.go` | Per-token connection isolation |
| `/internal/database/connection.go` | pgx connections |
| `/internal/database/metadata.go` | Schema metadata loading |
| `/internal/tools/readonly_guard.go` | Read-only enforcement |

## Tests

| File | Purpose |
|------|---------|
| `/test/integration_test.go` | Server integration tests against PostgreSQL |
| `/test/http_integration_test.go` | HTTP transport and auth tests |
| `/test/mcp_compliance_test.go` | MCP specification compliance |

## Documentation

| File | Purpose |
|------|---------|
| `/.claude/CLAUDE.md` | Claude Code project instructions |
| `/README.md` | Project overview |
| `/mkdocs.yml` | Documentation navigation |
| `/docs/index.md` | Documentation entry point |
| `/docs/changelog.md` | Notable changes by release |
| `/docs/guide/upgrading-2.0.md` | What 2.0 removed and how to upgrade |

## Files to Check When...

### Adding a New MCP Tool

1. `/internal/tools/` - Add the tool and register it in `registry.go`.
2. `/docs/reference/tools.md` - Document the tool.
3. `/.claude/mcp-expert/tools-catalog.md` - Update the catalogue.

### Changing the auth.db Schema

1. `/internal/authdb/schema.go` - Add a migration.
2. `/internal/oauth/persist_sqlite.go` - Read and write the new columns.

### Modifying Authentication

1. `/internal/auth/` - Tokens, users, validation, middleware.
2. `/internal/oauth/` - OAuth flows.
3. `/internal/config/config.go` - `validateAuthConfig`.
4. `/.claude/golang-expert/authentication-flow.md` - Update the notes.
5. `/docs/guide/authentication.md` and related pages.
