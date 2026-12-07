# Application Development Overview

This section helps developers build applications that use the pgEdge
Postgres MCP Server.

## What You Can Build

The MCP server speaks the Model Context Protocol, so any MCP client can
use the server:

- An AI agent such as Claude Code or Claude Desktop can connect to the
  server and use its tools without any custom code.
- A custom MCP client can implement its own agentic loop, using the
  server's tools and resources with an LLM of your choice.
- A script or automation can call the server's tools directly over
  JSON-RPC, with no LLM involved.

## Getting Started with the MCP Server

This section gives a concise path to start developing with the MCP
server.

**Understanding the Architecture**

The MCP server exposes two main interfaces:

- The MCP endpoint at `/mcp/v1` serves JSON-RPC 2.0 requests over HTTP;
  the server also speaks the same protocol over `stdio`.
- The `/health` endpoint reports the server's status for monitoring.

See [Architecture](../contributing/architecture.md) for the complete
system overview.

**Choosing Your Approach**

Choose from the following options when evaluating your approach:

**Option A: Use an Existing MCP Client**

Best for: Interactive use with an AI agent.

- An agent such as Claude Code provides the LLM and the agentic loop.
- The server needs only a client configuration entry.

See: [Client Examples](client-examples.md) and the
[Quick Start](../guide/quickstart.md).

**Option B: Build an MCP Protocol Client**

Best for: Applications that embed their own agentic loop.

- The client implements the Model Context Protocol (JSON-RPC 2.0).
- The client provides direct access to MCP tools and resources.
- The client gives full control over the LLM and the agentic loop.

See: [MCP Protocol Reference](mcp-protocol.md)

**Option C: Direct API Integration**

Best for: Custom integrations and automation.

- The integration offers direct JSON-RPC access to tools.
- The approach requires no LLM for some workflows.
- The integration is scriptable and automation-friendly.

See: [API Reference](api-reference.md)

## Core Concepts

This section describes key MCP concepts: tools, resources, and
authentication.

**Using MCP Tools**

MCP tools are functions that can be called via the protocol; the
following table lists some of the built-in tools:

| Tool | Description |
|---|---|
| `query_database` | The `query_database` tool runs a SQL query against the database. |
| `get_schema_info` | The `get_schema_info` tool returns database schema information. |
| `similarity_search` | The `similarity_search` tool performs a semantic search over vector columns. |
| `generate_embedding` | The `generate_embedding` tool creates vector embeddings. |

For more information, see: [Tools Documentation](../reference/tools.md)

**Using MCP Resources**

MCP resources provide read-only access to system information:

| Resource | Description |
|---|---|
| `pg://system_info` | The `pg://system_info` resource provides PostgreSQL server information. |

For more information, see:
[Resources Documentation](../reference/resources.md)

### Authentication

The server supports two authentication methods over HTTP:

* API tokens suit automation and scripts.
* OAuth lets users of an MCP client sign in with a username and
  password.

For more information, see: [Authentication](../guide/authentication.md)


## Example: Building a Simple Client

In the following example, a Python script initializes a session and
calls the `query_database` tool with an API token:

```python
import requests

# MCP server endpoint
MCP_URL = "http://localhost:8080/mcp/v1"
API_TOKEN = "your-token-here"
HEADERS = {"Authorization": f"Bearer {API_TOKEN}"}

# Initialize connection
response = requests.post(MCP_URL, json={
    "jsonrpc": "2.0",
    "id": 1,
    "method": "initialize",
    "params": {
        "protocolVersion": "2024-11-05",
        "capabilities": {},
        "clientInfo": {
            "name": "my-client",
            "version": "1.0.0"
        }
    }
}, headers=HEADERS)

# Call a tool
response = requests.post(MCP_URL, json={
    "jsonrpc": "2.0",
    "id": 2,
    "method": "tools/call",
    "params": {
        "name": "query_database",
        "arguments": {
            "query": "SELECT count(*) FROM pg_tables;"
        }
    }
}, headers=HEADERS)

result = response.json()
print(result)
```

## Development Resources

As a developer, you can find answers to common questions in the
following documentation and example links.

**MCP Server Documentation**

- [MCP Protocol Reference](mcp-protocol.md) - Complete protocol
  specification
- [API Reference](api-reference.md) - All available endpoints
- [Architecture](../contributing/architecture.md) - System design and
  components

**Implementation Examples**

- [Client Examples](client-examples.md) - Sample Python and JavaScript
  clients
- [Claude Code installer](https://github.com/pgEdge/pgedge-postgres-mcp/tree/main/examples/claude-try-it) -
  Scripts that install the server and configure Claude Code or Claude
  Desktop to use the server

**Configuration Examples**

- [Server Configuration](../guide/configuration.md) - Configuring the
  MCP server
- [Deploying the MCP Server with Docker](../guide/deploy_docker.md) -
  Deploying the MCP server with Docker.
- [Deploying the MCP Server from Source](../guide/deploy_source.md) -
  Deploying the server from source code.
- [Best Practices for Querying the Server](../guide/querying.md) -
  Helpful hints that will improve your server queries.

## Support

If you still have questions after reviewing the development resources
listed above, review the Troubleshooting page. If you run into a
problem that you suspect is coming from an issue in the server, log a
bug report at the GitHub site.

- **Questions?** See [Troubleshooting](../guide/troubleshooting.md)
- **Bug reports:**
  [GitHub Issues](https://github.com/pgEdge/pgedge-postgres-mcp/issues)
