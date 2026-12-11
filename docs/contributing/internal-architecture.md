# Internal Architecture

This guide covers the internal design of the pgEdge Postgres MCP Server for
contributors. For a package overview, see
[Project Architecture](architecture.md).

## HTTP Request Pipeline

In HTTP mode, the server registers three groups of routes on a single
`http.ServeMux`; `buildHandlerWith` in `internal/mcp/http_server.go`
assembles the mux and the middleware chain.

The server registers the following routes:

- The `/mcp/v1` route handles every MCP JSON-RPC request.
- The `/health` route answers health checks without authentication.
- The `/.well-known/*` and `/oauth/*` routes serve the OAuth authorisation
  server when OAuth is active.

A catch-all handler returns a JSON 404 response for any other path.

The middleware wraps the mux in the following order, from the outermost
layer inwards:

1. The recovery middleware turns a handler panic into a JSON 500 response.
2. The client IP middleware resolves the client address once, so the rate
   limiter and the request log agree on the address.
3. The security headers middleware adds response headers, including HSTS
   when TLS is enabled.
4. The Origin validation middleware rejects requests from origins that are
   not in `http.allowed_origins`; the OAuth issuer's origin is allowed
   automatically.
5. The authentication middleware validates the Bearer token when
   authentication is enabled.

## Authentication and Tokens

The authentication middleware accepts two kinds of Bearer token. An API
token comes from the token file, which stores a SHA-256 hash of each token.
An OAuth access token comes from the built-in authorisation server, which
stores OAuth state in `auth.db`; the server opens `auth.db` only when OAuth
is active.

The middleware skips authentication for `/health`, the two OAuth discovery
documents, and the public OAuth endpoints. For an authenticated request,
the middleware stores the token hash, the username, and the client address
in the request context.

The rate limiter counts failed authentication attempts per client address
within a sliding window. The server watches the token and user files and
reloads each file when the file changes on disk.

## Database Connections per Token

The `ClientManager` in `internal/database/client_manager.go` keeps a
separate set of database clients for each token hash. The structure maps
each token hash to a client per configured database, and records the
current database for each token.

The design provides the following guarantees:

- A token never uses a connection pool that belongs to another token.
- A token bound to a database with `-token-database` can only use that
  database.
- The current database selection lives in memory and resets when the
  server restarts.
- The server connects to a database and loads the schema metadata when a
  token first uses that database.

In `stdio` mode, and in HTTP mode without authentication, the server
connects to the configured databases at startup and shares the connections
between all requests.

## Tool Registries

The `ContextAwareProvider` in `internal/tools/context_aware_provider.go`
builds one tool registry for each database client. The provider registers
the stateless tools, such as `read_resource` and `generate_embedding`, and
the database tools, such as `query_database`, guarded by the
`builtins.tools` configuration. The provider then adds any custom tools
from the definitions file.

The `read_resource` tool is always registered, so clients without native
resource support can still read MCP resources.

## Container Architecture

The `Dockerfile.server` file builds the server image in stages. The final
stage uses an Alpine base image and runs the server as the non-root `mcp`
user (UID 1001).

The container starts `docker/init-server.sh` as root, so the script can
prepare the data directory and the token and user files from `INIT_TOKENS`
and `INIT_USERS`. The script then uses `su-exec` to start the server as the
`mcp` user.

## Debugging

The server writes logs to `stderr`. In the following example, the
environment variables enable debug logging for the server and for database
operations:

```bash
export PGEDGE_MCP_LOG_LEVEL=debug
export PGEDGE_DB_LOG_LEVEL=debug
./bin/pgedge-postgres-mcp -http
```

The following symptoms have common causes:

- A `401 Unauthorized` response means the token is missing, malformed,
  unknown, or expired.
- A `403 Forbidden` response from Origin validation means the browser
  origin is not in `http.allowed_origins`.
- A JSON 404 response means the path does not exist; the server exposes
  only `/mcp/v1`, `/health`, and the OAuth routes.

## See Also

The following pages cover related topics:

- [Development](development.md) describes the development environment.
- [Testing](testing.md) explains how to run the tests.
- [CI/CD](ci-cd.md) describes continuous integration and releases.
- [Project Architecture](architecture.md) gives a high-level overview.
