# Authentication Guide

The MCP server includes built-in authentication with two
methods: API tokens for machine-to-machine communication, and OAuth
for clients that sign in through a browser with a user account.

- Use an [*API Token*](auth_token.md) for direct
  machine-to-machine access. Tokens are long-lived and
  easily managed by administrators.
- Use [*OAuth*](auth_oauth.md) for Claude Code, Claude
  Desktop, the Claude mobile apps, and other clients that can
  open a browser to sign in; users sign in with a
  [*User Account*](auth_user.md).

Each method can be enabled or disabled independently under
`http.auth.methods`; see
[Authentication - OAuth](auth_oauth.md#method-toggles) for the
setting.

- **API Tokens**: For machine-to-machine communication (direct HTTP/HTTPS access)
- **OAuth**: For clients that sign in with a user account through a
  browser-based login page
- **Enabled by default** in HTTP/HTTPS mode
- **SHA256/Bcrypt hashing** for secure credential storage
- **Token expiration** with automatic cleanup
- **Per-token connection isolation** for multi-user security
- **Bearer token authentication** using HTTP Authorization header
- **Auto-reload** of token and user files without server restart
- **Rate limiting**: Per-IP protection against brute force attacks
- **Account lockout**: Automatic account disabling after failed attempts
- **Not required** for stdio mode (Claude Desktop)

When configuring authentication:

* test your authentication in development, and verify file edits before any production changes.
* monitor your logfiles, watching for reload confirmations and errors.
* use tools that write atomically (most editors do) so you don't lose edits.
* keep backups before making any major changes or bulk edits.
* use `-list-tokens` or `-list-users` to confirm that authentication changes are performing as expected.

Note: The `/mcp/v1` endpoint **requires authentication** (unless `-no-auth` is specified during endpoint configuration):

```bash
# Without token - returns 401 Unauthorized
curl -X POST http://localhost:8080/mcp/v1 \
  -H "Content-Type: application/json" \
  -d '{"jsonrpc": "2.0", "id": 1, "method": "tools/list", "params": {}}'

# Response:
{"error": "Unauthorized"}
```

## Rate Limiting and Account Lockout

The MCP server includes built-in protection against brute force attacks through per-IP rate limiting and automatic account lockout.  When a valid username is provided, the MCP server tracks the number of failed login attempts for the account and locks that account if authentication is not successful.

Automatic lockout disables an account after a specified number of consecutive failed attempts.  The configurable threshold allows you to specify the maximum failed attempts (default: 0 = disabled).  An administrator can** use the `-enable-user` CLI command to re-enable locked accounts.

Failed authentication attempts are tracked per IP address to prevent brute force attacks:

- By default, 10 failed attempts per 15-minute window per IP address invokes a lockout.
- This value is configurable - you can customize both the time window and attempt limit.
- Automatic cleanup ensures that old attempts are automatically removed from memory.
- Lockout is status-blind - rate limiting applies regardless of whether the username exists.
- A login attempt counts against the limit as soon as the attempt starts,
  so concurrent attempts cannot exceed the limit.
- A successful login removes only its own attempt from the count; the
  failed attempts recorded for the IP address expire when they leave the
  time window.

The address a request is counted against comes from the network
connection itself, so a caller cannot choose it. Deployments behind a
reverse proxy see the proxy's address on every connection and must
configure `http.client_ip` to read the real address from a forwarding
header; the server honours that header only on connections from a
trusted proxy. See [Client Address
Resolution](configuration.md#client-address-resolution) for details.

### Configuring Rate Limiting and Lockout

To configure lockout with a configuration file, add these properties to the file:

```yaml
http:
    auth:
        enabled: true
        token_file: "./postgres-mcp-tokens.yaml"
        # Rate limiting settings
        rate_limit_window_minutes: 15  # Time window for rate limiting
        rate_limit_max_attempts: 10  # Max attempts per IP per window
        # Account lockout settings
        max_failed_attempts_before_lockout: 5  # 0 = disabled
```

**Example: Enabling Account Lockout**

```yaml
http:
    auth:
        enabled: true
        token_file: "./postgres-mcp-tokens.yaml"
        max_failed_attempts_before_lockout: 5
        rate_limit_window_minutes: 15
        rate_limit_max_attempts: 10
```

With this configuration:

- After 5 failed login attempts, the account will be automatically disabled.
- IP addresses are limited to 10 failed attempts per 15-minute window.
- The server logs show when rate limiting is enabled.

!!! warning "Lockout is permanent and keyed on the username alone"

    Understand two properties of account lockout before enabling it,
    because together they make it a denial-of-service tool as well as a
    safety feature.

    A lockout never expires on its own. The server clears the account's
    `enabled` flag and leaves it clear; there is no timeout after which
    the account recovers. An administrator must run `-enable-user`, as
    described below, so a lockout during an out-of-hours incident lasts
    until someone with shell access attends to it.

    The counter is keyed on the username and takes no account of who is
    making the attempts. Anyone who can reach the server and who knows
    or guesses a valid username can therefore lock that account
    deliberately, by failing authentication against it the configured
    number of times; the attempts need not come from one address, and
    the real owner's own address is never consulted. This is why the
    setting defaults to `0`, which disables lockout entirely and leaves
    brute-force protection to the per-address rate limiting described
    above.

    Weigh those properties against your threat model. Lockout is worth
    enabling where the accounts are few, the administrators are reachable,
    and the usernames are not widely known; it is a poor fit for a server
    exposed to untrusted callers, where it hands them a way to disable a
    known account at will.

You can also configure lockout with the following environment variables:

```bash
export PGEDGE_AUTH_MAX_FAILED_ATTEMPTS_BEFORE_LOCKOUT=5
export PGEDGE_AUTH_RATE_LIMIT_WINDOW_MINUTES=15
export PGEDGE_AUTH_RATE_LIMIT_MAX_ATTEMPTS=10
```

**Recovering a Locked Account**

The following command enables a locked account:

```bash
# Re-enable a locked account
./bin/pgedge-postgres-mcp -enable-user -username alice

# Reset failed attempts counter
# (automatically reset on successful login)
```


## Automatic File Reloading

The MCP server automatically detects and reloads changes to token
and user files without requiring a server restart. This enables hot updates
to authentication credentials while the server is running.

The server uses file system notifications (via `fsnotify`) to monitor the
token and user files for changes. When a file is modified, the server
automatically reloads the credentials:

- **Instant updates**: Changes take effect within 100ms
- **No downtime**: Server continues running during reload
- **Thread-safe**: Uses read-write locks to prevent race conditions
- **Editor-friendly**: Handles file deletion/recreation during saves
- **Grant preservation**: OAuth grants of users whose accounts are
  unchanged remain valid during reload
- **Debouncing**: Batches rapid file changes to avoid excessive reloads

The server watches the directory containing the auth files (not the files
directly) because many editors delete and recreate files when saving. This
ensures that the watcher continues working after file edits.

During the reload process:

1. File system event detected (Write or Create)
2. Debounce timer (100ms) starts to batch rapid changes
3. Reload function executes with write lock
4. New credentials loaded from disk
5. Old credentials replaced atomically
6. OAuth grants of unchanged users preserved (for user files)
7. Confirmation logged to server output

**Thread Safety**

All reload operations use read-write locks (`sync.RWMutex`) to ensure:

- Multiple concurrent read operations (authentication checks) can proceed
- Write operations (reloads) block all other operations temporarily
- No race conditions between authentication and reload
- Atomic replacement of credential data

**Monitoring Reload Events**

Reload events are added to the server logs as shown below:

```
[AUTH] Reloaded /path/to/postgres-mcp-tokens.yaml
[AUTH] Reloaded /path/to/postgres-mcp-users.yaml
```

Failed reloads are also logged:

```
[AUTH] Failed to reload /path/to/postgres-mcp-tokens.yaml:
permission denied
```

**Auto-Reload Limitations**

- **File must exist**: Deleting the file entirely will cause errors.
- **Valid YAML required**: Syntax errors can prevent files from reloading (old data is retained).
- **Same location**: Moving the file to a different location requires a restart.
- **No cascade**: Changing the token file path in your configuration requires a restart.

### Implementation

The auto-reload feature is implemented using:

- **fsnotify**: Cross-platform file system notifications
- **Watcher goroutine**: Background monitoring in separate thread
- **Debounce timer**: 100ms delay to batch rapid changes
- **RWMutex locks**: Thread-safe data structure access
- **Reload callbacks**: TokenStore.Reload() and UserStore.Reload()

For implementation details, see:

- [internal/auth/watcher.go](https://github.com/pgEdge/pgedge-postgres-mcp/blob/main/internal/auth/watcher.go) - File watching
- [internal/auth/auth.go](https://github.com/pgEdge/pgedge-postgres-mcp/blob/main/internal/auth/auth.go) - Token store reload
- [internal/auth/users.go](https://github.com/pgEdge/pgedge-postgres-mcp/blob/main/internal/auth/users.go) - User store reload


## OAuth State and the auth.db File

When OAuth is active, the server keeps its OAuth state in a SQLite
database named `auth.db`, so that registered clients and issued tokens
survive a restart. The file sits in the data directory; set the data
directory with the `data_dir` configuration option or the
`PGEDGE_DATA_DIR` environment variable. The default is the `data`
directory next to the server binary.

The server opens `auth.db` only when OAuth is active; a server that uses
only API tokens does not need a writable data directory.

The following points describe how the server manages `auth.db`:

- The server creates the file on first start, with mode `0600`.
- The server refuses to start if it cannot open or create the file.
- Deleting the file, with its `auth.db-wal` and `auth.db-shm` files, whilst
  the server is stopped signs every OAuth user out.
- Two servers must never share one data directory; this is unsupported.
- A second server on the same data directory refuses to start.

To reset the file, stop the server, and then delete `auth.db` along with
any `auth.db-wal` and `auth.db-shm` files beside it. Do not run a second
server against the same data directory, because the two servers would
overwrite each other's changes and could restore revoked OAuth tokens.
The running server holds a lock on `auth.db.lock` in the data directory,
and a second server exits with `ERROR: Cannot lock the data directory`.
On a file system without file locks, the server logs a warning instead,
and you must ensure that only one server uses the directory.

If the server cannot open `auth.db`, it exits with an error naming the
file, in the form `ERROR: Failed to open auth database <path>: <reason>`.
Check that the data directory exists and that the server can write to it.

The server ends a user's OAuth grants in the following cases:

- An administrator disables the user.
- An administrator deletes the user, including deleting and re-adding
  the user.
- The user's password changes, whether by `-update-user` or by an edit to
  the users file.

The server detects each change whilst it runs, or at the next start-up if
the change was made whilst the server was stopped.

!!! warning
    The server permanently deletes the OAuth grants of any user who is
    not present and enabled in the users file. It does so at start-up and
    whenever it reloads the users file. If the users file is missing at
    start-up, or emptied whilst the server runs, even temporarily (for
    example, because of a mis-mounted volume), the server signs everyone
    out. Every user must then sign in again.

When the server runs in a container, keep the data directory on a
persistent volume. Otherwise, the OAuth state is lost when the container
is replaced. The Helm chart keeps the data directory on its data volume;
for details, see
[Distributed Deployment](../advanced/distributed-deployment.md#helm-persistence-and-authdb).

## Authorization: Database Access Control

The MCP server enforces authorization through the
`available_to_users` field on each database configuration.
This field restricts which authenticated users can access
each database connection.

### Configuring User Access

The `available_to_users` field accepts a list of usernames.
An empty list grants access to all authenticated users.

In the following example, the configuration defines three
databases with different access levels:

```yaml
databases:
    - name: "production"
      host: "prod-db.example.com"
      port: 5432
      database: "myapp"
      user: "readonly_user"
      sslmode: "require"
      available_to_users: []  # All users

    - name: "staging"
      host: "staging-db.example.com"
      port: 5432
      database: "myapp_staging"
      user: "developer"
      available_to_users:
          - "alice"
          - "bob"

    - name: "development"
      host: "localhost"
      port: 5432
      database: "myapp_dev"
      user: "developer"
      available_to_users:
          - "alice"
          - "bob"
          - "charlie"
```

The following table shows database access for each user
with the configuration above:

| User    | production | staging | development |
|---------|------------|---------|-------------|
| alice   | Yes        | Yes     | Yes         |
| bob     | Yes        | Yes     | Yes         |
| charlie | Yes        | No      | Yes         |
| dave    | Yes        | No      | No          |

### Per-Token Database Binding

API tokens can bind to a specific database using the
`-token-database` flag. A bound token cannot switch to
another database during its lifetime.

In the following example, the `-add-token` command creates
a token bound to the `production` database:

```bash
./bin/pgedge-postgres-mcp -add-token \
    -token-note "Production Monitor" \
    -token-database "production" \
    -token-expiry "90d"
```

### Authorization Model Summary

The server combines authentication and authorization to
control database access:

- User authentication and the `available_to_users` field
  determine which databases a user can access.
- Token authentication and the `-token-database` flag
  determine which database a token can reach.
- An empty `available_to_users` list allows all
  authenticated users to access the database.
- API tokens bound to a database cannot switch to
  another database.

For more information about managing multiple databases,
see the
[Multiple Database Configuration](multiple_db_config.md)
guide.


## Token Lifecycle Management

The MCP server manages tokens through creation, validation,
and expiration. Understanding the token lifecycle helps
clients maintain uninterrupted access.

### Token Creation

The server issues tokens in two ways:

- The `-add-token` command creates long-lived API tokens for
  machine-to-machine access.
- The OAuth endpoints issue access and refresh tokens to clients that
  sign a user in.

### Token Validation

The server validates every token before processing a
request. The validation checks the token format, existence,
and expiration timestamp.

- The server validates the token on every request.
- Expired tokens receive a `401 Unauthorized` response.
- Invalid tokens also receive a `401 Unauthorized`
  response.

### Handling Token Expiration

A client that receives a `401` response holds a token that has expired or
been revoked. An OAuth client refreshes its access token or signs the
user in again; MCP clients such as Claude Code do this for you. A client
that uses an API token needs a new token from an administrator.

### Best Practices for Programmatic Clients

Programmatic clients should follow these security and
reliability practices for token management:

- Never log tokens or include tokens in error messages.
- Use environment variables to store credentials instead
  of hardcoding them.
- Store tokens in memory rather than writing them to disk.
- Implement token rotation for long-lived background
  processes.
- Check the token expiry before each request to avoid
  unnecessary `401` errors.
- Set reasonable timeout values for all API requests.

For working client examples, see the
[Client Examples](../developers/client-examples.md) page.
For token administration commands, see the
[Token Management](auth_token.md) page.


## Updating Passwords and Tokens

You can use the following command to update a user password:

```bash
# Server running with active OAuth sign-ins

# Update user password
./bin/pgedge-postgres-mcp -update-user \
  -username alice \
  -password "NewSecurePassword456!"

# Server reloads user file
# Alice's OAuth grants end
# New password required for next sign-in
```

To perform a bulk update of API tokens, you can edit the token file directly:

```bash
# Edit token file directly for bulk changes
nano postgres-mcp-tokens.yaml

# On save, server automatically detects change:
# [AUTH] Reloaded /path/to/postgres-mcp-tokens.yaml
```


## Error Responses

The following responses may occur as a result of authentication errors:

| Error Type      | JSON Response                          | HTTP Status         |
|-----------------|-----------------------------------------|----------------------|
| Missing Token   | `{ "error": "Unauthorized" }`           | `401 Unauthorized`   |
| Invalid Token   | `{ "error": "Unauthorized" }`           | `401 Unauthorized`   |
| Expired Token   | `{ "error": "Unauthorized" }`           | `401 Unauthorized`   |

**Note:** For security reasons, specific error details are not exposed.


## Endpoints That Skip Authentication

The following endpoints skip authentication, even when authentication
is enabled:

| Endpoint | Why it skips authentication |
|----------|------------------------------|
| `/health` | Load balancers and orchestrators need to probe liveness before they hold any credential. |
| `/.well-known/oauth-authorization-server` | An OAuth client reads the authorisation server metadata before it holds a token. |
| `/.well-known/oauth-protected-resource` | An OAuth client reads the protected resource metadata to find the authorisation server. |

Skipping authentication does not make an endpoint available. When OAuth
is disabled, the two `/.well-known/` paths answer `404 Not Found` rather
than `401 Unauthorized`.

When OAuth is enabled, the authorisation server endpoints also skip
bearer authentication. Most of them check their own client
credentials, codes or tokens instead; the two static paths serve
branding images to anyone. When dynamic registration is enabled,
`/oauth/register` accepts a request with no credentials at all; the
server limits registrations per client IP address using the
`rate_limit_window_minutes` and `rate_limit_max_attempts` settings.
The following paths skip bearer authentication:

- `/oauth/register`
- `/oauth/authorize`
- `/oauth/token`
- `/oauth/device`
- `/oauth/device/verify`
- `/oauth/revoke`
- `/oauth/static/logo`
- `/oauth/static/favicon`

Every request to `/mcp/v1` requires a token.

In the following example, the `/health` endpoint responds without a
token:

```bash
curl http://localhost:8080/health
```

None of the endpoints in the table exposes database contents or accepts
a query; the data they return is limited to the server's own status and
its OAuth metadata.


## To Disable Authentication (Development Only)

!!! warning

     Never disable authentication in production!

The following command disables authentication:

```bash
./bin/pgedge-postgres-mcp -http -no-auth
```


## Security Considerations

See the [Security Guide](security.md) for comprehensive security best practices related to:

- Token storage and protection
- HTTPS requirements
- Network security
- Audit logging
- Incident response
