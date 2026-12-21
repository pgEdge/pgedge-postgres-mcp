# Credential Handling

This document describes how credentials and secrets are managed in the pgEdge
Postgres MCP Server as of 2.0. The server has no bundled clients, no REST
`/api` endpoints, and no password-login sessions; HTTP requests authenticate
with an API token or an OAuth 2.0 access token only.

## Authentication Methods

`internal/auth/validator.go` checks each bearer token against the enabled
methods, in order (`http.auth.methods`):

| Method | Credential | Where it lives |
|--------|------------|----------------|
| API tokens | Random bearer token | Token file (`http.auth.token_file`) |
| OAuth | Access token issued by `internal/oauth` | `auth.db` in `data_dir` |

`authenticate_user`, `password_login` and session tokens were removed in
2.0. The `sessions` table in `auth.db` is kept only so that a 1.2 server can
still open the file; nothing reads or writes it.

## User Passwords

**Location:** `internal/auth/users.go` (user file,
`http.auth.user_file`, default `postgres-mcp-users.yaml`).

- Hashed with bcrypt at `BcryptCost` (12); never stored in plaintext.
- Used only by the OAuth login and device verification forms
  (`internal/oauth/authenticator.go` wraps `UserStore.VerifyCredentials`).
  Without OAuth active, users in the file cannot sign in at all; the server
  logs a startup warning (`config.UnusedUsersWarning`).
- Unknown and disabled usernames are compared against a dummy bcrypt hash
  so that response time does not reveal which usernames exist.
- Failed attempts are counted per user (automatic lockout via
  `max_failed_attempts_before_lockout`) and per client IP address
  (`rate_limiter.go`).
- `fingerprints.go` records a SHA-256 of each stored bcrypt hash in
  `auth.db`; when a password changes or a user is removed or disabled, the
  user's OAuth tokens are revoked, including changes made whilst the server
  was stopped.
- The file is written with mode `0600`.

## API Tokens

**Location:** `internal/auth/auth.go` (token file, default
`postgres-mcp-tokens.yaml`), managed with the server's `-add-token`,
`-remove-token` and `-list-tokens` flags (`cmd/pgedge-pg-mcp-svr/tokens.go`).

- Generated from 32 bytes of `crypto/rand`, base64url encoded.
- Stored only as a SHA-256 hash; the plaintext is shown once at creation.
- Optional expiry; expired tokens are rejected and cleaned up.
- Optionally bound to a single database (`database` field), enforced by
  `internal/auth/access.go`.
- The file is watched (`watcher.go`) and reloaded on change, so tokens can
  be added without a restart. The file is written with mode `0600`.

## OAuth Tokens

**Location:** `internal/oauth/` with persistence in `persist_sqlite.go`
(`auth.db`, opened by `internal/authdb` only when OAuth is active).

- Authorisation codes, device codes, access tokens and refresh tokens are
  stored as hashes, never in plaintext.
- PKCE with `S256` is mandatory; clients are public (no client secrets).
- Clients come only from dynamic client registration. The redirect URI on
  every authorisation request must match both the client's registered URIs
  and the current `http.auth.oauth.allowed_redirect_uris`.
- Refresh tokens rotate; reuse of a rotated refresh token revokes the
  family.

## Database Connection Credentials

Database passwords come from the configuration file (`databases[].password`),
`PGEDGE_DB_PASSWORD`/`PGPASSWORD`, or `.pgpass`; client certificates come
from `sslcert`/`sslkey`. They are not encrypted at rest by the server, so
protect the configuration file with filesystem permissions. The
`secret_file` key (`internal/secretfile`) only derives, through HKDF,
the HMAC key that signs elicitation `requestState`; it never encrypts
credentials.

**Security requirements:**

- [ ] Never log full connection strings or passwords
- [ ] Sanitise connection errors before returning them to a client
- [ ] Keep secrets out of committed configuration

## Logging Safety

- Startup warnings about removed settings name the setting, never its
  value (`internal/config/removed.go`).
- The trace file (`trace_file`) redacts credentials; `trace_metadata_only`
  drops payloads entirely (`internal/tracing`).
- Never log tokens, passwords, connection strings or request bodies that
  may hold credentials.

## Error Message Safety

- Authentication failures return a generic 401 with a
  `WWW-Authenticate` challenge; they must not reveal whether a token or
  username exists.
- OAuth errors that concern an untrusted client or redirect URI must not
  redirect the browser (`validateAuthorize` in
  `internal/oauth/authorize.go`).

## Security Testing

- `internal/auth/*_test.go` covers token hashing, expiry, user lockout,
  login timing, rate limiting and revocation.
- `internal/oauth/*_test.go` covers PKCE, redirect URI matching,
  CSRF, refresh rotation and persistence.
- `internal/auth/removed_paths_test.go` checks that the removed `/api`
  paths are no longer exempt from authentication.
