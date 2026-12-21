# MCP Protocol Implementation

This document describes how the Natural Language Agent implements the Model Context Protocol (MCP).

## Protocol Version

This server is **dual-era**: it implements the handshake-based
revisions `2024-11-05`, `2025-03-26`, `2025-06-18` and `2025-11-25` (a
connection-scoped `initialize` handshake) and the current revision,
`2026-07-28` (stateless, per-request negotiation), on both transports at
the same time.

A request whose `params._meta` carries
`io.modelcontextprotocol/protocolVersion` is served under the modern,
`2026-07-28` model. Over HTTP, so is a request whose
`MCP-Protocol-Version` header names anything other than a supported
legacy revision, such as `2026-07-28`; without usable body `_meta`,
such a request fails with `-32602 Invalid params` rather than falling
back to legacy behavior. See [MCP Specification
Compliance](mcp-spec-compliance.md) for the full negotiation rules,
required Streamable HTTP headers, and what was deliberately not adopted
from that revision.

Every other request, including an `initialize` handshake without such
a header, is served under the legacy behavior: the server
negotiates the version during the handshake and never simply echoes the
version a client requests. A client that asks for a revision the server
does not implement receives the newest supported revision older than
the one it asked for, or `2024-11-05` if it asked for something older
than every supported revision, and it should then decide whether to
continue or disconnect. A client that omits `protocolVersion` receives
`2025-11-25`, the server's newest handshake-based revision. An `initialize`
request whose parameters are malformed, such as a `protocolVersion` that
is not a string, fails with a `-32602 Invalid params` error on both
transports.

## Transport Modes

The server supports two transport modes:

### 1. stdio Mode (Default)

**Used by**: Claude Desktop and other MCP clients

**Communication**: JSON-RPC 2.0 over standard input/output

**How it works**:

- Server reads JSON-RPC messages from `stdin`
- Server writes JSON-RPC responses to `stdout`
- Errors and diagnostics written to `stderr`

**Starting in stdio mode**:
```bash
./bin/pgedge-postgres-mcp
```

### 2. HTTP/HTTPS Mode

**Used by**: Web applications, direct API access, custom integrations

**Communication**: JSON-RPC 2.0 over HTTP/HTTPS with streaming support

**Endpoints**:

- `POST /mcp/v1` - JSON-RPC endpoint
- `GET /health` - Health check endpoint

**How it works**:

- Client sends HTTP POST request with JSON-RPC payload
- Server processes request and returns JSON-RPC response
- Supports HTTP/1.1 with keep-alive
- Streaming responses for real-time data

**Starting in HTTP mode**:
```bash
./bin/pgedge-postgres-mcp -http -addr ":8080"
```

## MCP Capabilities

The server advertises these capabilities during initialization:

```json
{
  "capabilities": {
    "tools": {},
    "resources": {},
    "prompts": {}
  }
}
```

### Tools

Five callable functions for database interaction and management:

1. **query_database** - Execute SQL queries against PostgreSQL
2. **get_schema_info** - Get detailed database schema information
3. **similarity_search** - Advanced hybrid search combining vector similarity with BM25 and MMR
4. **generate_embedding** - Generate vector embeddings from text using AI models
5. **read_resource** - Read MCP resources by URI

**Note:** Database connection is configured at server startup via environment variables, config file, or command-line flags. There are no runtime connection management tools.

For detailed tool documentation, see [Tools Documentation](../reference/tools.md).

### Resources

Read-only resources for system information:

- **pg://system_info** - PostgreSQL version and system information

For detailed resource documentation, see [Resources Documentation](../reference/resources.md).

### Prompts

Custom prompts for common database tasks (extensible).

## JSON-RPC Messages

### Request Format

```json
{
  "jsonrpc": "2.0",
  "id": 1,
  "method": "method_name",
  "params": {
    "param1": "value1",
    "param2": "value2"
  }
}
```

### Response Format

**Success**:
```json
{
  "jsonrpc": "2.0",
  "id": 1,
  "result": {
    "data": "..."
  }
}
```

**Error**:
```json
{
  "jsonrpc": "2.0",
  "id": 1,
  "error": {
    "code": -32600,
    "message": "Invalid Request"
  }
}
```

## MCP Methods

### Initialize

Establish connection and negotiate capabilities.

**Request**:
```json
{
  "jsonrpc": "2.0",
  "id": 1,
  "method": "initialize",
  "params": {
    "protocolVersion": "2024-11-05",
    "capabilities": {
      "roots": {
        "listChanged": true
      }
    },
    "clientInfo": {
      "name": "my-client",
      "version": "1.0.0"
    }
  }
}
```

**Response**:
```json
{
  "jsonrpc": "2.0",
  "id": 1,
  "result": {
    "protocolVersion": "2024-11-05",
    "capabilities": {
      "tools": {},
      "resources": {},
      "prompts": {}
    },
    "serverInfo": {
      "name": "pgedge-postgres-mcp",
      "version": "1.0.0-alpha2"
    }
  }
}
```

### List Tools

Get available tools.

**Request**:
```json
{
  "jsonrpc": "2.0",
  "id": 2,
  "method": "tools/list",
  "params": {}
}
```

**Response**:
```json
{
  "jsonrpc": "2.0",
  "id": 2,
  "result": {
    "tools": [
      {
        "name": "query_database",
        "description": "Execute a natural language query...",
        "inputSchema": {
          "type": "object",
          "properties": {
            "query": {
              "type": "string",
              "description": "Natural language question..."
            }
          },
          "required": ["query"]
        }
      }
      // ... more tools
    ]
  }
}
```

### Call Tool

Execute a tool.

**Request**:
```json
{
  "jsonrpc": "2.0",
  "id": 3,
  "method": "tools/call",
  "params": {
    "name": "query_database",
    "arguments": {
      "query": "Show me all active users"
    }
  }
}
```

**Response**:
```json
{
  "jsonrpc": "2.0",
  "id": 3,
  "result": {
    "content": [
      {
        "type": "text",
        "text": "Natural Language Query: Show me all active users\n\nGenerated SQL:\nSELECT * FROM users WHERE status = 'active';\n\nResults:\n..."
      }
    ]
  }
}
```

### List Resources

Get available resources.

**Request**:
```json
{
  "jsonrpc": "2.0",
  "id": 4,
  "method": "resources/list",
  "params": {}
}
```

**Response**:
```json
{
  "jsonrpc": "2.0",
  "id": 4,
  "result": {
    "resources": [
      {
        "uri": "pg://system_info",
        "name": "postgresql_system_info",
        "description": "Returns PostgreSQL version...",
        "mimeType": "application/json"
      }
      // ... more resources
    ]
  }
}
```

### Read Resource

Read a specific resource.

**Request**:
```json
{
  "jsonrpc": "2.0",
  "id": 5,
  "method": "resources/read",
  "params": {
    "uri": "pg://system_info"
  }
}
```

**Response**:
```json
{
  "jsonrpc": "2.0",
  "id": 5,
  "result": {
    "contents": [
      {
        "uri": "pg://system_info",
        "mimeType": "application/json",
        "text": "{\"version\":\"PostgreSQL 16.0\",\"os\":\"Linux\",\"arch\":\"x86_64\"}"
      }
    ]
  }
}
```

## Elicitation

A tool can ask the user for input before the tool completes, using MCP
elicitation. In form mode the client shows the user a form built from a
JSON schema, such as a single confirmation checkbox; in URL mode the
client asks the user to open a web page, such as a sign-in page. The
server never sends an `elicitation/create` request to the client;
instead, the tool call itself returns the request, and the client
retries the call with the user's answer.

How the server asks depends on the protocol era of the request, as
shown in the following table:

| Request | Form mode | URL mode |
|---------|-----------|----------|
| Modern (`2026-07-28`) | Requires the [server secret file](../guide/encryption_secret.md) | Supported |
| Legacy over stdio | Not supported | Requires `2025-11-25` and `elicitation.url` at `initialize` |
| Legacy over HTTP | Not supported | Not supported |

A server only offers a mode that the client declares in its
`elicitation` capability; an empty `elicitation` object declares form
mode only. A legacy HTTP client gets no elicitation, because the HTTP
transport keeps no session and so cannot know what the client declared
at `initialize`. When a tool needs input that the client cannot
provide, the tool call fails with an error.

### Modern Requests

A modern request uses Multi Round-Trip Requests. The server answers a
`tools/call` with an `input_required` result that holds the questions
in `inputRequests`. In the following example, a tool asks the user to
confirm an action:

```json
{
  "jsonrpc": "2.0",
  "id": 4,
  "result": {
    "resultType": "input_required",
    "inputRequests": {
      "confirm": {
        "method": "elicitation/create",
        "params": {
          "mode": "form",
          "message": "Drop the table?",
          "requestedSchema": {
            "type": "object",
            "properties": {"confirm": {"type": "boolean"}},
            "required": ["confirm"]
          }
        }
      }
    },
    "requestState": "v1.eyJwIjoi...",
    "_meta": {"io.modelcontextprotocol/serverInfo": {"...": "..."}}
  }
}
```

The client asks the user, then sends the same `tools/call` again with
the same arguments, the answers in `inputResponses`, and the
`requestState` value unchanged. In the following example, the client
retries the call with the user's answer:

```json
{
  "jsonrpc": "2.0",
  "id": 5,
  "method": "tools/call",
  "params": {
    "name": "drop_table",
    "arguments": {"table": "t1"},
    "inputResponses": {
      "confirm": {"action": "accept", "content": {"confirm": true}}
    },
    "requestState": "v1.eyJwIjoi...",
    "_meta": {"...": "..."}
  }
}
```

The server signs `requestState` with HMAC-SHA256, using a key derived
with HKDF from the server secret file. The signed state binds the
answers to the authenticated user or API token, the tool name, a hash
of the arguments, and a ten-minute expiry. The server rejects a retry
with `-32602 Invalid params` when the state fails any of these checks,
and it reads only the answers to the questions that the state records
as asked. A tool can ask further questions on a retry; the server
carries the earlier answers forward in the new state.

URL mode does not need the secret file, since the user's answer in URL
mode only confirms that the user agreed to open the page. Without the
secret file the server issues no `requestState`, and the tool must
check for itself whether the user completed the interaction.

### Legacy Requests

A legacy stdio client that negotiated `2025-11-25` and declared
`elicitation.url` at `initialize` receives a
`-32042 URLElicitationRequiredError` when a tool needs the user to
visit a URL. In the following example, the error lists the page to
open:

```json
{
  "jsonrpc": "2.0",
  "id": 4,
  "error": {
    "code": -32042,
    "message": "This request requires more information.",
    "data": {
      "elicitations": [
        {
          "mode": "url",
          "elicitationId": "550e8400-e29b-41d4-a716-446655440000",
          "url": "https://example.com/auth",
          "message": "Sign in"
        }
      ]
    }
  }
}
```

The client retries the call after the user visits the page.

### Using Elicitation in a Tool

A tool handler reads the elicitation state of the call from its
context, using the
[`internal/elicitation`](https://github.com/pgEdge/pgedge-postgres-mcp/tree/main/internal/elicitation)
package. In the following example, the handler asks for a confirmation
and returns the `Require` error unchanged when the call carries no
answer:

```go
ex := elicitation.FromContext(ctx)
answer, ok := ex.Response("confirm")
if !ok {
    if !ex.Supports(elicitation.ModeForm) {
        return mcp.NewToolError("this tool needs a client " +
            "that supports form elicitation")
    }
    return mcp.ToolResponse{}, elicitation.Require(ctx,
        elicitation.Form("confirm", "Drop the table?", schema))
}
if !answer.Accepted() {
    return mcp.NewToolSuccess("Cancelled by the user.")
}
```

Treat the `content` of an accepted answer as untrusted input, and
validate the content before the tool acts on it.

## Error Codes

Standard JSON-RPC error codes:

| Code | Message | Meaning |
|------|---------|---------|
| -32700 | Parse error | Invalid JSON |
| -32601 | Method not found | Method doesn't exist |
| -32602 | Invalid params | Invalid method parameters, or (modern requests only) an unknown resource URI in `resources/read` |
| -32603 | Internal error | Server error |

Codes specific to a resource lookup:

| Code | Message | Meaning |
|------|---------|---------|
| -32002 | Resource not found | Unknown resource URI in `resources/read`, on a **legacy** (pre-`2026-07-28`) request |

Codes specific to the modern (`2026-07-28`) protocol, defined by the
spec's reserved range for protocol-level errors; see [MCP Specification
Compliance](mcp-spec-compliance.md):

| Code | Message | Meaning |
|------|---------|---------|
| -32020 | HeaderMismatch | A Streamable HTTP header does not match the request body, or a required one is missing |
| -32021 | MissingRequiredClientCapability | The request needs a client capability not declared in `_meta.clientCapabilities` (not currently reachable: this server requires no client capability for anything it implements) |
| -32022 | UnsupportedProtocolVersion | The requested `_meta.protocolVersion` is not one this server implements |

Codes specific to elicitation on a legacy request:

| Code | Message | Meaning |
|------|---------|---------|
| -32042 | URLElicitationRequiredError | The tool needs the user to visit a URL first; sent only over stdio to a `2025-11-25` client that declared `elicitation.url` |

## Streaming (HTTP Mode)

In HTTP mode, the server supports streaming responses for tools that generate large outputs.

**How it works**:

1. Client sends request to `/mcp/v1`
2. Server processes request
3. Server streams response chunks
4. Client receives progressive updates

**Example - Streaming Query Results**:

The `query_database` tool can stream results as they're generated:

```javascript
const response = await fetch('https://localhost:8080/mcp/v1', {
  method: 'POST',
  headers: {
    'Authorization': 'Bearer YOUR_TOKEN',
    'Content-Type': 'application/json'
  },
  body: JSON.stringify({
    jsonrpc: '2.0',
    id: 1,
    method: 'tools/call',
    params: {
      name: 'query_database',
      arguments: { query: 'Show all users' }
    }
  })
});

// Stream response
const reader = response.body.getReader();
while (true) {
  const { done, value } = await reader.read();
  if (done) break;
  // Process chunk
  console.log(new TextDecoder().decode(value));
}
```

## Authentication (HTTP Mode)

HTTP mode uses Bearer token authentication.

**Request with authentication**:
```bash
curl -X POST https://localhost:8080/mcp/v1 \
  -H "Authorization: Bearer YOUR_TOKEN_HERE" \
  -H "Content-Type: application/json" \
  -d '{...}'
```

**Unauthenticated request returns 401**:
```json
{
  "error": "Unauthorized"
}
```

For token management, see [Authentication Guide](../guide/authentication.md).

## Protocol Extensions

### Multi-Database Support

The `query_database` tool always runs against the session's current
database, and it does not accept a connection string inside the query.
Clients switch between configured databases through the CLI or web
client selector, or the LLM uses `select_database_connection` when
`llm_connection_selection` is enabled. See
[Configuring Multiple Databases](../guide/multiple_db_config.md).

### Read-Only Transactions

Unless the connection sets `allow_writes`, the server executes all queries
via `query_database` in read-only transactions:

```sql
BEGIN READ ONLY;
-- User's query here
COMMIT;
```

A read-only transaction guards against accidental data modification but is
not a security boundary. See
[The Limits of Read-Only Mode](../guide/security.md#the-limits-of-read-only-mode)
for the controls that hold against a determined client.

## Implementation Details

### Server Lifecycle

1. **Startup**:

    - Parse configuration
    - Connect to PostgreSQL
    - Load database metadata (tables, columns, types)
    - Initialize tool and resource registries
    - Start transport (stdio or HTTP)

2. **Request Handling**:

    - Receive JSON-RPC message
    - Validate request format
    - Route to appropriate handler
    - Execute tool/resource
    - Return JSON-RPC response

3. **Shutdown**:

    - Close database connections
    - Clean up resources
    - Exit gracefully

### Metadata Loading

On startup, the server loads:

- All tables and views (excluding system schemas)
- Column names and data types
- Nullability constraints
- Table and column comments from `pg_description`

This metadata is used for:

- Schema information tools
- Natural language to SQL conversion
- Query validation

### Error Handling

The server provides detailed error messages in development:

- Database connection errors
- SQL syntax errors
- Permission errors
- API key errors

In production, errors are logged but sanitized in responses.

## Testing MCP Protocol

### With MCP Inspector

```bash
npx @modelcontextprotocol/inspector /path/to/bin/pgedge-postgres-mcp
```

The MCP Inspector provides a web UI for testing:

- Initialize connection
- List tools and resources
- Call tools interactively
- View request/response JSON

### With curl (HTTP mode)

```bash
# Start server
./bin/pgedge-postgres-mcp -http -no-auth

# Initialize
curl -X POST http://localhost:8080/mcp/v1 \
  -H "Content-Type: application/json" \
  -d '{
    "jsonrpc": "2.0",
    "id": 1,
    "method": "initialize",
    "params": {
      "protocolVersion": "2024-11-05",
      "capabilities": {},
      "clientInfo": {"name": "curl", "version": "1.0"}
    }
  }'

# List tools
curl -X POST http://localhost:8080/mcp/v1 \
  -H "Content-Type": "application/json" \
  -d '{
    "jsonrpc": "2.0",
    "id": 2,
    "method": "tools/list",
    "params": {}
  }'
```

### Integration Tests

The project includes comprehensive integration tests for MCP protocol compliance:

```bash
go test ./test/... -v -run TestMCPCompliance
```

Tests verify:

- Protocol version negotiation
- Tool and resource registration
- Request/response format
- Error handling
- Streaming support (HTTP mode)

For more testing information, see [Testing Guide](../contributing/testing.md).