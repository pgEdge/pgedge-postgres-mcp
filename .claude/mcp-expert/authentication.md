# MCP Authentication and Authorisation

This document describes how the pgEdge Postgres MCP Server authenticates
HTTP requests and decides which databases a caller may use, as of 2.0.

## Overview

The server accepts two credential kinds as a bearer token on HTTP requests:

1. **API tokens** - long-lived random tokens from the token file.
2. **OAuth 2.0 access tokens** - issued by the server's own authorisation
   server (`internal/oauth`) after a user signs in with a username and
   password from the user file.

Version 2.0 removed the `authenticate_user` tool, the `password_login`
method and the session tokens it issued, together with the web and CLI
clients and the REST `/api` endpoints that used them. There is no role,
group or privilege system; access control is per database.

`stdio` mode has no authentication: whoever launches the process has full
access. Authentication applies to HTTP mode only, and only when
`http.auth.enabled` is true.

## Configuration

```yaml
http:
    enabled: true
    auth:
        enabled: true
        token_file: /etc/pgedge/postgres-mcp-tokens.yaml
        user_file: /etc/pgedge/postgres-mcp-users.yaml
        max_failed_attempts_before_lockout: 5
        methods:
            api_tokens: true     # default true
            oauth: true          # default true, but needs an issuer
        oauth:
            issuer: https://mcp.example.com
            allowed_redirect_uris:
                - https://claude.ai/api/mcp/auth_callback
                - http://127.0.0.1/callback
                - http://localhost/callback
```

OAuth is active only when auth is enabled, `methods.oauth` is true and
`oauth.issuer` is set (`AuthConfig.OAuthActive`). `validateAuthConfig` in
`internal/config/config.go` refuses to start when auth is enabled in HTTP
mode but neither method is usable. When the user file holds users but OAuth
is not active, the server starts and logs a warning
(`config.UnusedUsersWarning`), since those users cannot sign in.

## Request Flow

```http
POST /mcp/v1 HTTP/1.1
Host: mcp.example.com
Authorization: Bearer <token>
Content-Type: application/json

{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
 "params": {"name": "query_database", "arguments": {"query": "SELECT 1"}}}
```

1. `auth.AuthMiddleware` (`internal/auth/middleware.go`) lets public paths
   through: `/health`, the two `/.well-known` OAuth documents, and the
   `/oauth/*` endpoints when OAuth is active.
2. Otherwise it parses `Authorization: Bearer <token>` (`ParseBearer`).
3. `Validator.Validate` (`internal/auth/validator.go`) tries an API token
   (SHA-256 hash lookup in the token store, expiry checked), then an
   OAuth access token (`oauth.Server.ValidateAccessToken`).
4. On failure the response is a JSON 401; when OAuth is enabled it carries
   `WWW-Authenticate: Bearer resource_metadata="<issuer>/.well-known/oauth-protected-resource"`
   so that MCP clients can discover the authorisation server.
5. On success the identity (`IdentityAPIToken` or `IdentityOAuth`, the
   token hash and, for OAuth, the username) is stored in the request
   context.

Authentication is per HTTP request; there is no MCP-level exemption for
`initialize` or `ping`.

## API Tokens

- Managed with `-add-token`, `-remove-token` and `-list-tokens`.
- Generated from 32 bytes of `crypto/rand`; stored only as a SHA-256 hash
  with an optional expiry, an annotation and an optional bound database.
- The token file is watched and reloaded on change, so tokens added whilst
  the server runs work immediately.

## OAuth

- Discovery: `/.well-known/oauth-authorization-server` and
  `/.well-known/oauth-protected-resource`.
- Clients register dynamically at `/oauth/register`; there are no
  statically configured clients. Every redirect URI must be on
  `allowed_redirect_uris` at registration and again at each
  `/oauth/authorize` request.
- Authorisation code grant with mandatory PKCE `S256`, plus the device
  grant (`/oauth/device`, `/oauth/device/verify`) for clients without a
  browser. Refresh tokens rotate; a replayed code or refresh token revokes
  the token family. `/oauth/revoke` revokes tokens.
- The login form checks credentials against the user file (bcrypt), with
  per-user lockout and per-IP rate limiting.
- OAuth state persists in `auth.db` in `data_dir`, opened only when OAuth
  is active. Changing, disabling or deleting a user revokes that user's
  OAuth tokens, including changes made whilst the server was stopped.

## Database Access

`internal/auth/access.go` decides which configured databases a request may
use:

| Caller | Accessible databases |
|--------|----------------------|
| `stdio` mode or auth disabled | All |
| API token bound to a database | That database only |
| API token with no binding | All (defaults to the first) |
| OAuth user | Databases whose `available_to_users` is empty or lists the user |

Each token gets its own database connections
(`internal/database/client_manager.go`), so callers never share a
connection or its session state.

## Testing Authentication

- Unit tests: `internal/auth/*_test.go` (tokens, users, validator,
  middleware, rate limits, revocation) and `internal/oauth/*_test.go`
  (registration, authorise, token, device, persistence).
- Integration tests: `test/http_integration_test.go` starts the built
  server with `-no-auth`; no integration test exercises authentication,
  so auth coverage lives in the unit tests above.

## Common Errors

| Response | Cause | Fix |
|----------|-------|-----|
| 401 `Missing Authorization header` | No bearer token | Send `Authorization: Bearer <token>` |
| 401 `Invalid or unknown token` | Unknown, expired or revoked token | Create a token with `-add-token`, or sign in through OAuth again |
| 400 `Invalid client or redirect URI` at `/oauth/authorize` | Unknown client, or redirect URI not registered or no longer allowed | Re-register the client; check `allowed_redirect_uris` |
| Startup error `at least one authentication method must be enabled` | Auth on, API tokens off, OAuth not active | Enable `api_tokens` or configure OAuth |
