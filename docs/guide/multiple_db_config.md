# Configuring the MCP Server for Multiple Databases

The MCP server supports configuring multiple PostgreSQL databases,
allowing users to switch between different database connections at runtime.
This is particularly useful for environments with separate development,
staging, and production databases, or when providing access to multiple
projects.

## Configuring Multiple Databases

Each database must have a unique name that users reference when switching
connections. The name doubles as the label the server shows wherever it
names a database in tool output or an error message, and it is used in
preference to the real address deliberately, so that an internal-only
host is not disclosed to a caller who could not reach it anyway.

!!! note "Always configure a name"

    When a connection has no configured name, the label falls back to
    the connection string with the password masked, which still contains
    the host, port, database and user. Naming every database therefore
    keeps the address out of tool output as well as making the output
    easier to read. A connection built without a name is unusual in a
    normal deployment, arising mainly from a single database supplied
    entirely through command-line flags or environment variables.

In the following example, the configuration file defines three named
databases:

```yaml
databases:
  - name: "production"
    host: "prod-db.example.com"
    port: 5432
    database: "myapp"
    user: "readonly_user"
    sslmode: "require"
    available_to_users: []  # All users can access

  - name: "staging"
    host: "staging-db.example.com"
    port: 5432
    database: "myapp_staging"
    user: "developer"
    sslmode: "prefer"
    available_to_users:
      - "alice"
      - "bob"
      - "qa_team"

  - name: "development"
    host: "localhost"
    port: 5432
    database: "myapp_dev"
    user: "developer"
    sslmode: "disable"
    available_to_users:
      - "alice"
      - "bob"
```

### Client Certificate Authentication

A database entry can authenticate to PostgreSQL with a client
certificate instead of, or alongside, a password. Set `sslcert` and
`sslkey` together to supply the client certificate and its private
key; set `sslrootcert` to verify the server's certificate against a
trusted CA:

```yaml
databases:
  - name: "secure"
    host: "secure-db.example.com"
    port: 5432
    database: "myapp"
    user: "cert_user"
    sslmode: "verify-full"
    sslcert: "/etc/pgedge/certs/client.crt"
    sslkey: "/etc/pgedge/certs/client.key"
    sslrootcert: "/etc/pgedge/certs/ca.crt"
    available_to_users: []
```

The `sslcert` and `sslkey` fields must be set together; providing
only one causes the server to reject the configuration at startup.
The `sslrootcert` field is independent and can be set on its own to
verify the server's certificate without client certificate
authentication, but only takes effect under `sslmode: "require"`,
`"verify-ca"`, or `"verify-full"`; under `"disable"`, `"allow"`, or
`"prefer"` (the default) the server certificate is never checked
against it and the value is silently ignored, matching libpq and
`psql`.

### Access Control

The `available_to_users` field controls which session users can access each
database:

- **Empty list (`[]`)**: All authenticated users can access the database
- **User list**: Only the specified usernames can access the database
- **API tokens**: Bound to a specific database via the token's `database` field
  (see [Authentication Guide](authentication.md))

**Access control is enforced in HTTP mode only.** In STDIO mode or when
authentication is disabled (`--no-auth`), all databases are accessible to
everyone.

### Startup Behavior

In STDIO mode the server attempts to connect to every configured
database at startup. Each connection is attempted independently;
a failure is logged as a warning and does not prevent the server
from starting. Databases that are unreachable at startup are
marked `unavailable` and connected on demand when a tool or user
selects them.

In HTTP mode with authentication enabled, all database connections
are created on demand; no connections are made at startup.

### Default Database Selection

When a user connects, the system automatically selects a default
database using this priority:

1. **Current selection**: If the token previously selected a database
   with `select_database_connection` and the database is still
   accessible, that database is used. The server keeps the selection
   in memory, so a restart clears it.
2. **First accessible database**: Otherwise, the first database in
   the configuration list that the user has access to is selected.
3. **No database**: If no databases are accessible, database
   operations fail with an appropriate error message.

**Example scenarios:**

| User | Accessible Databases | Default Selection |
|------|---------------------|-------------------|
| alice | production, staging, development | production (first) |
| bob | production, staging, development | production (first) |
| qa_team | production, staging | production (first) |
| guest | production | production (only option) |
| unknown | (none) | Error: no accessible databases |

### LLM Database Switching

You can optionally allow the LLM to list and switch databases using MCP
tools. This feature is disabled by default for security reasons.

To enable LLM database switching, add the following to your configuration:

```yaml
builtins:
  tools:
    llm_connection_selection: true
```

When enabled, the LLM has access to two additional tools:

- `list_database_connections`: Lists databases available for switching
- `select_database_connection`: Switches to a specified database

#### Excluding Databases from LLM Switching

You can prevent specific databases from being visible to LLM switching
tools using the `allow_llm_switching` option:

```yaml
databases:
  - name: "production"
    host: "prod-db.example.com"
    database: "myapp"
    allow_llm_switching: false  # Hidden from LLM

  - name: "staging"
    host: "staging-db.example.com"
    database: "myapp_staging"
    # allow_llm_switching defaults to true
```

When `allow_llm_switching: false` is set:

- The database does not appear in `list_database_connections` results
- Attempts to switch to it via `select_database_connection` are denied
- API token bindings and `available_to_users` restrictions still apply

This allows administrators to grant LLM access to development and staging
databases whilst keeping production databases out of the LLM's reach. A
user or token reaches such a database only as the default selection,
for example through a token bound to it.

## Selecting a Database from an MCP Client

An MCP client switches databases by calling the
`select_database_connection` tool, which exists only when
`llm_connection_selection` is enabled. The server records the
selection against the caller's token; each token keeps its own
selection.

In the following example, a client calls the
`select_database_connection` tool over HTTP to switch to the
`staging` database:

```bash
curl -X POST http://localhost:8080/mcp/v1 \
  -H "Authorization: Bearer YOUR_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{
    "jsonrpc": "2.0",
    "id": 1,
    "method": "tools/call",
    "params": {
      "name": "select_database_connection",
      "arguments": {"name": "staging"}
    }
  }'
```

The server refuses the switch when the token cannot access the
database, or when the database sets `allow_llm_switching: false`.

## Configuration Settings Reference

The following table summarizes the settings that control
LLM database switching behavior.

| Setting | Scope | Default | Purpose |
|---|---|---|---|
| `llm_connection_selection` | Global | `false` | Enables the LLM database switching tools. |
| `allow_llm_switching` | Per-database | `true` | Controls whether the LLM can see and switch to the database. |

### Decision Flow

The server evaluates three conditions to determine whether
the LLM can access a database.

1. Check whether `llm_connection_selection` is enabled
   globally. If the setting is disabled, the LLM cannot
   see or switch any databases.
2. Check whether `allow_llm_switching` is `true` for the
   specific database. If the setting is `false`, the LLM
   cannot see or switch to that database.
3. Check whether the authenticated user has access through
   `available_to_users`. If the user lacks access, the
   database remains hidden.

### Example Configuration

The following configuration gives the LLM access to
development and staging but not production:

```yaml
builtins:
    tools:
        llm_connection_selection: true

databases:
    - name: "production"
      host: "prod-db.example.com"
      database: "myapp"
      allow_llm_switching: false

    - name: "staging"
      host: "staging-db.example.com"
      database: "myapp_staging"
      # allow_llm_switching defaults to true

    - name: "development"
      host: "localhost"
      database: "myapp_dev"
      # allow_llm_switching defaults to true
```

With this configuration:

- The LLM can only discover and switch between the
  staging and development databases.
- The production database is protected from
  LLM-initiated switching.

## See Also

The following resources provide additional information:

- The [Authentication Guide](authentication.md) covers
  token management and access control.
- The [API Reference](../developers/api-reference.md)
  documents the MCP endpoints.
- The [Client Examples](../developers/client-examples.md)
  page provides additional integration patterns.
- The [Row-Level Security](../advanced/row-level-security.md)
  guide explains fine-grained data access controls.
