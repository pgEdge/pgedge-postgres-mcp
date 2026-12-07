# Project Architecture

The pgEdge Postgres MCP Server is a single Go program that exposes
PostgreSQL to MCP clients. The project does not ship a client; an AI agent
such as Claude Code or Claude Desktop connects to the server over `stdio`
or HTTP.

## Directory Structure

The repository follows the standard Go project layout. The following tree
shows the main directories and packages:

```
pgedge-postgres-mcp/
├── cmd/
│   └── pgedge-pg-mcp-svr/    # Server entry point, user and token commands
├── internal/                 # Private application code
│   ├── auth/                 # API tokens, users, middleware, rate limiting
│   ├── authdb/               # SQLite store (auth.db) for OAuth state
│   ├── config/               # YAML configuration and environment variables
│   ├── database/             # Connection pools and schema metadata
│   ├── definitions/          # Custom prompt, resource, and tool definitions
│   ├── httperror/            # JSON error responses
│   ├── logging/              # Structured logging
│   ├── mcp/                  # MCP protocol and HTTP and stdio transports
│   ├── oauth/                # OAuth 2.0 authorisation server
│   ├── prompts/              # Built-in MCP prompts
│   ├── resources/            # Built-in MCP resources
│   ├── search/               # BM25, chunking, and MMR for similarity search
│   ├── sqltext/              # SQL text helpers
│   ├── tools/                # Built-in and custom MCP tools
│   ├── tracing/              # Request tracing
│   └── tsv/                  # Tab-separated result formatting
├── test/                     # Integration tests against a real server
├── docker/                   # Container initialisation script
├── examples/                 # Example configuration, Helm chart, installers
├── pkg/                      # RPM and Debian packaging
├── docs/                     # Documentation
├── Dockerfile.server         # Server container image
├── docker-compose.yml        # Local container deployment
├── go.mod                    # Go module definition
└── Makefile                  # Build, test, and lint targets
```

## System Overview

The server runs in one of two transport modes. In `stdio` mode, an MCP
client starts the server as a child process; in HTTP mode, clients send
JSON-RPC requests to `/mcp/v1`.

The following diagram shows a typical HTTP deployment:

```
┌──────────────────────┐
│  MCP client          │
│  (Claude Code, etc.) │
└──────────┬───────────┘
           │ JSON-RPC over HTTP (/mcp/v1)
           ▼
┌──────────────────────┐        ┌────────────────────────┐
│  pgedge-postgres-mcp │───────▶│  Embedding provider    │
│  Port 8080           │        │  (optional: Voyage AI, │
└──────────┬───────────┘        │  OpenAI, Gemini,       │
           │                    │  Ollama)               │
           ▼                    └────────────────────────┘
┌──────────────────────┐
│  PostgreSQL          │
└──────────────────────┘
```

The MCP client supplies the language model. The server calls an embedding
provider only for the `generate_embedding` and `similarity_search` tools and
for knowledgebase search.

## Component Overview

This section describes the purpose of each main package.

### cmd/pgedge-pg-mcp-svr

The entry point parses the command-line flags, loads the configuration,
and starts the server. The same binary manages users and API tokens through
the `-add-user`, `-add-token`, and related commands.

### internal/mcp

The `mcp` package implements the JSON-RPC 2.0 protocol, protocol version
negotiation, and method routing. The package provides both transports and
assembles the HTTP middleware chain; see
[Internal Architecture](internal-architecture.md) for details.

### internal/auth and internal/oauth

The `auth` package validates API tokens and OAuth access tokens, manages
user accounts, and applies rate limiting. The `oauth` package implements
the OAuth 2.0 authorisation server, including the sign-in page, dynamic
client registration, and token revocation. The `authdb` package stores OAuth
state in the `auth.db` SQLite file.

### internal/database

The `database` package manages connection pools and loads schema metadata
from `pg_catalog`. The `ClientManager` keeps a separate set of database
clients for each token hash, so connections are never shared between tokens.

### internal/tools, internal/resources, and internal/prompts

These packages implement the MCP tools, resources, and prompts. The
`ContextAwareProvider` in `internal/tools` builds a tool registry for each
database client; a tool appears in `tools/list` only when the
`builtins.tools` configuration enables the tool.

### Embedding Providers

The server generates embeddings through the
[pgedge-go-llm-lib](https://github.com/pgEdge/pgedge-go-llm-lib) library.
The library supports Voyage AI, OpenAI, Gemini, and Ollama.

## Request Flow

The following outline shows how the server handles a tool call over HTTP:

```
MCP client sends tools/call to /mcp/v1
  ↓
Middleware: panic recovery, client IP, security headers,
            Origin validation, authentication
  ↓
JSON-RPC handler routes the method
  ↓
Registry for the token's current database runs the tool
  ↓
Tool executes SQL in a read-only transaction (unless writes are allowed)
  ↓
Server returns the JSON-RPC response
```

## Adding New Tools

A new built-in tool needs an implementation and a registration. Follow
these steps to add a tool:

1. Create a file in `internal/tools/` with a function that returns a
   `Tool`. In the following example, the `MyNewTool` function defines a
   tool with one string parameter:

    ```go
    func MyNewTool(dbClient *database.Client) Tool {
        return Tool{
            Definition: mcp.Tool{
                Name:        "my_new_tool",
                Annotations: readOnlyAnnotations(false),
                Description: "Description of what the tool does",
                InputSchema: mcp.InputSchema{
                    Type: "object",
                    Properties: map[string]interface{}{
                        "param1": map[string]interface{}{
                            "type":        "string",
                            "description": "Parameter description",
                        },
                    },
                    Required: []string{"param1"},
                },
            },
            Handler: func(args map[string]interface{}) (mcp.ToolResponse, error) {
                return mcp.NewToolSuccess("Result")
            },
        }
    }
    ```

2. Register the tool in `registerDatabaseTools` or
   `registerStatelessTools` in `internal/tools/context_aware_provider.go`,
   guarded by `IsToolEnabled`.

3. Add a field to `ToolsConfig` and a case to `IsToolEnabled` in
   `internal/config/config.go`, so that operators can disable the tool.

4. Add unit tests, then run `make test` and `make lint`.

5. Document the tool in [Tools](../reference/tools.md).

Operators can also add tools without changing the code; see
[Custom Definitions](../advanced/custom-definitions.md).

## Design Principles

The codebase follows these principles:

- Each package has a single, well-defined responsibility.
- Each token has its own database connections and current database.
- The server enforces read-only transactions unless a database allows
  writes.
- The server connects to a database and loads the schema metadata when a
  token first uses that database.
- Shared state uses locks so that concurrent requests are safe.

## See Also

The following pages provide more detail:

- [Internal Architecture](internal-architecture.md) describes the request
  pipeline and connection management.
- [Development](development.md) covers building and debugging the server.
- [Testing](testing.md) explains how to run the test suites.
