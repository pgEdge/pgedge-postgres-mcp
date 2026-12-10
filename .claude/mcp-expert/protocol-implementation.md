# MCP Protocol Implementation

This document describes how the Model Context Protocol (MCP) is implemented in the pgEdge Postgres MCP Server.

## Overview

The MCP server implements the JSON-RPC 2.0 specification over HTTP/HTTPS with support for both one-off POST requests and Server-Sent Events (SSE) for persistent connections.

**Key Files:**

- `/internal/mcp/types.go` - Core protocol types and constructors
- `/internal/mcp/server.go` - MCP server and method handlers
- `/internal/mcp/http_server.go` - HTTP/HTTPS server with SSE support
- `/cmd/pgedge-pg-mcp-svr/main.go` - Application entry point

## Protocol Version

The server implements MCP protocol version **2024-11-05**.

## JSON-RPC Foundation

### Request Structure

```go
type Request struct {
    JSONRPC string          `json:"jsonrpc"`  // Always "2.0"
    ID      interface{}     `json:"id,omitempty"`
    Method  string          `json:"method"`
    Params  json.RawMessage `json:"params,omitempty"`
}
```

### Response Structure

```go
type Response struct {
    JSONRPC string      `json:"jsonrpc"`  // Always "2.0"
    ID      interface{} `json:"id,omitempty"`
    Result  interface{} `json:"result,omitempty"`
    Error   *Error      `json:"error,omitempty"`
}
```

### Error Structure

```go
type Error struct {
    Code    int         `json:"code"`
    Message string      `json:"message"`
    Data    interface{} `json:"data,omitempty"`
}
```

## Standard Error Codes

- `-32700` - Parse error (invalid JSON)
- `-32600` - Invalid request (not a valid Request object)
- `-32601` - Method not found
- `-32602` - Invalid method parameters
- `-32603` - Internal JSON-RPC error

## Supported MCP Methods

### Protocol Methods

1. **initialize** - Negotiate capabilities and exchange version info
2. **ping** - Health check endpoint

### Resource Methods

3. **resources/list** - List available resources
4. **resources/read** - Read resource contents

### Tool Methods

5. **tools/list** - List available tools
6. **tools/call** - Execute a tool

### Prompt Methods

7. **prompts/list** - List available prompts (currently empty)

## Request Flow

### 1. Request Reception

In HTTP mode the server accepts JSON-RPC requests only as `POST` to
`/mcp/v1` (other methods get 405); `/health` answers health checks. In
`stdio` mode requests arrive one per line on `stdin`. HTTP requests carry
the bearer token in the `Authorization` header:

```
Authorization: Bearer <token>
```

### 2. Request Parsing

```go
func (h *Handler) HandleRequest(data []byte, bearerToken string) (*Response, error)
```

- Unmarshals JSON to `Request` struct
- Validates JSON-RPC version is "2.0"
- Logs request method and ID

### 3. Authentication Check

In HTTP mode with `http.auth.enabled`, `auth.AuthMiddleware` checks every
request before it reaches the MCP handler, so no MCP method (not even
`initialize`) is exempt. Only `/health`, the two `/.well-known` OAuth
documents and, when OAuth is active, the `/oauth/*` endpoints skip it.
The bearer token must be an API token or an OAuth access token; the
session tokens issued by `authenticate_user` were removed in 2.0. See
[authentication.md](authentication.md). `stdio` mode has no
authentication.

### 4. Method Routing

```go
switch req.Method {
case "initialize":
    return h.handleInitialize(req)
case "ping":
    return h.handlePing(req)
case "resources/list":
    return h.handleListResources(req)
case "resources/read":
    return h.handleReadResource(req)
case "tools/list":
    return h.handleListTools(req)
case "tools/call":
    return h.handleCallTool(req)
case "prompts/list":
    return h.handleListPrompts(req)
default:
    return NewErrorResponse(req.ID, MethodNotFound, "Method not found", nil), nil
}
```

### 5. Response Formatting

The `FormatResponse()` function marshals the response to JSON for transmission.

## Initialize Handshake

The `initialize` method is the first call made by MCP clients:

**Request:**
```json
{
    "jsonrpc": "2.0",
    "id": "1",
    "method": "initialize",
    "params": {
        "protocolVersion": "2024-11-05",
        "capabilities": {},
        "clientInfo": {
            "name": "Client Name",
            "version": "1.0.0"
        }
    }
}
```

**Response:**
```json
{
    "jsonrpc": "2.0",
    "id": "1",
    "result": {
        "protocolVersion": "2024-11-05",
        "capabilities": {},
        "serverInfo": {
            "name": "pgEdge Postgres MCP Server",
            "version": "0.1.0"
        }
    }
}
```

The handler tracks initialization state via the `initialized` boolean field.

## Transport Mechanisms

### HTTP POST (/mcp/v1)

1. Client sends a JSON-RPC request as the POST body
2. Server processes the request
3. Server returns the JSON-RPC response synchronously

There is no Server-Sent Events endpoint.

### stdio

The server reads JSON-RPC requests from `stdin` and writes responses to
`stdout`; logs go to `stderr`.

## Token Validation

`Validator.Validate` in `internal/auth/validator.go` checks the bearer
token against the enabled methods in order:

1. **API token** - SHA-256 hash looked up in the token file's store;
   expiry checked.
2. **OAuth access token** - hash looked up by
   `oauth.Server.ValidateAccessToken`; the user must still be active.

The resulting `auth.Identity` (kind, token hash and, for OAuth, the
username) goes into the request context, where `internal/auth/access.go`
uses it to decide which databases the caller may use.

## Error Handling Best Practices

1. **Always validate input parameters** before processing
2. **Use appropriate error codes** from JSON-RPC spec
3. **Include descriptive error messages** in the `message` field
4. **Optionally include error details** in the `data` field
5. **Log errors** with appropriate severity levels
6. **Never expose sensitive information** in error messages

Example error response:
```go
return NewErrorResponse(req.ID, InvalidParams,
    "Invalid parameters", err.Error()), nil
```

## Security Considerations

1. **Token transmission** - Always use HTTPS in production
2. **Token storage** - API and OAuth tokens are stored only as hashes
3. **No session tokens** - Password-login sessions were removed in 2.0
4. **Input validation** - All request parameters are validated
5. **SQL injection protection** - Uses parameterized queries via pgx
6. **Authentication bypass** - Only `/health` and the OAuth discovery and
   sign-in endpoints skip authentication

## Performance Optimizations

1. **Connection pooling** - Uses pgxpool for database connections
2. **Efficient JSON parsing** - Uses json.RawMessage for deferred parsing
3. **Context awareness** - Respects context cancellation for SSE
4. **Read/write timeouts** - Configured on HTTP server

## Testing the Protocol

Basic protocol test example:

```go
func TestHandleInitialize(t *testing.T) {
    handler := NewHandler("TestServer", "1.0.0", nil, nil)

    reqData := []byte(`{
        "jsonrpc": "2.0",
        "id": "test-1",
        "method": "initialize",
        "params": {}
    }`)

    resp, err := handler.HandleRequest(reqData, "")
    if err != nil {
        t.Fatalf("HandleRequest failed: %v", err)
    }

    if resp.Error != nil {
        t.Errorf("Expected no error, got: %v", resp.Error)
    }

    result, ok := resp.Result.(InitializeResult)
    if !ok {
        t.Fatalf("Result is not InitializeResult")
    }

    if result.ProtocolVersion != "2024-11-05" {
        t.Errorf("Wrong protocol version")
    }
}
```

## Extending the Protocol

To add new MCP methods:

1. **Define the method handler** in handler.go
2. **Add routing case** in HandleRequest switch statement
3. **Define request/response types** if complex
4. **Add authentication logic** if required
5. **Register in privilege system** if it's a protected tool
6. **Write unit tests** for the new method
7. **Update this documentation**
