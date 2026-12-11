# Feature Locations

This document maps features to their implementation locations in the
codebase. Since 2.0 the project is the server only: there is no web client,
no CLI client, no REST `/api`, no `authenticate_user` tool and no
password-login session.

## Authentication and Authorisation

### HTTP Authentication

| Feature | Location | Description |
|---------|----------|-------------|
| API tokens | `/internal/auth/auth.go` | Generation, SHA-256 hashing, expiry, file watching |
| Token management flags | `/cmd/pgedge-pg-mcp-svr/tokens.go` | `-add-token`, `-remove-token`, `-list-tokens` |
| User store | `/internal/auth/users.go` | bcrypt passwords, lockout; used by OAuth sign-in only |
| User management flags | `/cmd/pgedge-pg-mcp-svr/users.go` | `-add-user`, `-update-user`, `-delete-user`, and so on |
| Bearer validation | `/internal/auth/validator.go` | API token, then OAuth access token |
| Middleware | `/internal/auth/middleware.go` | 401 challenge, public paths |
| Database access | `/internal/auth/access.go` | Token-bound database, `available_to_users` |
| Client IP and rate limits | `/internal/auth/client_ip.go`, `rate_limiter.go` | Brute force protection |
| Auth config validation | `/internal/config/config.go` (`validateAuthConfig`) | Refuses auth with no usable method |
| Removed-setting warnings | `/internal/config/removed.go` | `llm`, `password_login`, unused users |

### OAuth Authorisation Server

| Feature | Location | Description |
|---------|----------|-------------|
| Metadata | `/internal/oauth/metadata.go` | `/.well-known/*` documents |
| Client registration | `/internal/oauth/register.go` | Dynamic registration (the only kind) |
| Authorisation and login | `/internal/oauth/authorize.go`, `login_page.go` | Login form, redirect URI checks |
| Token endpoint | `/internal/oauth/token.go` | Code and refresh grants, rotation |
| Device grant | `/internal/oauth/device.go` | `/oauth/device`, verification page |
| Revocation | `/internal/oauth/revoke.go` | `/oauth/revoke` |
| Persistence | `/internal/oauth/persist_sqlite.go`, `/internal/authdb/` | `auth.db` |

### auth.db Tables

`auth.db` is SQLite, opened only when OAuth is active.

| Table | Purpose |
|-------|---------|
| `oauth_clients` | Dynamically registered clients |
| `oauth_codes`, `oauth_used_codes` | Authorisation codes and replay detection |
| `oauth_devices` | Device authorisation grants |
| `oauth_tokens`, `oauth_rotated` | Access/refresh tokens and rotated refresh tokens |
| `user_fingerprints` | Password fingerprints for revocation |
| `sessions` | Unused since 2.0; kept so 1.2 can still open the file |

## Database Connections

| Feature | Location | Description |
|---------|----------|-------------|
| Connection settings | `/internal/config/config.go` (`databases:`) | Multiple named databases |
| Per-token clients | `/internal/database/client_manager.go` | Connection isolation per token |
| Connections | `/internal/database/connection.go` | pgx pools |
| Schema metadata | `/internal/database/metadata.go`, `load_metadata.sql` | Tables, columns, vectors |

## MCP Protocol

| Feature | Location | Description |
|---------|----------|-------------|
| JSON-RPC handler | `/internal/mcp/server.go` | `initialize`, `tools/*`, `resources/*`, `prompts/*` |
| HTTP transport | `/internal/mcp/http_server.go` | `/mcp/v1`, `/health` |
| Origin checks | `/internal/mcp/origin.go` | DNS rebinding protection |

### Tools (`/internal/tools/`)

| Tool | File |
|------|------|
| `query_database` | `query_database.go`, `readonly_guard.go` |
| `get_schema_info` | `get_schema_info.go` |
| `execute_explain` | `execute_explain.go` |
| `count_rows` | `count_rows.go` |
| `similarity_search` | `similarity_search.go` |
| `generate_embedding` | `generate_embedding.go`, `embed_client.go` |
| `search_knowledgebase` | `search_knowledgebase.go` |
| `read_resource` | `read_resource.go` |
| `list_database_connections`, `select_database_connection` | `database_switching.go` |
| Custom tools | `custom_tool.go` |

### Resources and Prompts

| Feature | Location |
|---------|----------|
| `pg://system_info` | `/internal/resources/pg_system_info.go` |
| Custom resources | `/internal/resources/custom.go` |
| Prompts | `/internal/prompts/` |
| Custom definitions file | `/internal/definitions/` |

## Configuration

| Setting | Location | Description |
|---------|----------|-------------|
| YAML, env vars, flags | `/internal/config/config.go` | Precedence: flags, env, file, defaults |
| Reload | `/internal/config/reload.go` | SIGHUP in HTTP mode |
| Examples | `/examples/*.yaml*` | Server, users and tokens examples |
