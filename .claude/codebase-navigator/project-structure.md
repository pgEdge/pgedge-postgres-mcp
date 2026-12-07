# Project Structure

This document describes the directory organization of the pgEdge Postgres MCP
Server.

## Top-Level Layout

```
pgedge-postgres-mcp/
├── .claude/              # Claude Code agent definitions and knowledge bases
├── .github/              # GitHub Actions workflows
├── cmd/                  # Entry points
│   └── pgedge-pg-mcp-svr/   # MCP server (the only command)
├── internal/             # Core packages (private)
├── docs/                 # Project documentation
├── tests/                # Integration tests
├── CLAUDE.md             # Claude Code instructions
├── Makefile              # Top-level build commands
└── README.md             # Project overview
```

## Entry Points (`/cmd`)

Each binary has its own subdirectory under cmd/.

```
cmd/
└── pgedge-pg-mcp-svr/
    └── main.go           # MCP server entry point
```

## Internal Packages (`/internal`)

Core implementation following Go standard layout.

```
internal/
├── api/                  # HTTP API handlers
├── auth/                 # Authentication and authorization
│   ├── tokens.go         # Token management
│   ├── rbac.go           # Role-based access control
│   └── sessions.go       # Session management
├── database/             # Database operations
│   ├── schema.go         # Migration definitions
│   └── pool.go           # Connection pooling
├── mcp/                  # MCP protocol implementation
│   ├── server.go         # MCP server and handlers
│   ├── http_server.go    # HTTP/SSE server
│   └── types.go          # Protocol types
├── tools/                # MCP tool implementations
├── resources/            # MCP resource implementations
├── prompts/              # MCP prompt implementations
├── config/               # Configuration loading
└── *_test.go             # Unit tests (co-located)
```

## Tests Structure (`/tests`)

Integration tests spanning multiple components.

```
tests/
├── integration/          # Integration test files
├── testutil/             # Test utilities
│   ├── database.go       # Database test helpers
│   ├── services.go       # Service management helpers
│   ├── config.go         # Configuration helpers
│   └── common.go         # Common utilities
├── logs/                 # Test execution logs
├── Makefile              # Test execution commands
└── README.md             # Test documentation
```

## Documentation Structure (`/docs`)

Project documentation.

```
docs/
├── index.md              # Documentation entry point
├── quickstart/           # Getting started guides
├── configuration/        # Configuration reference
├── api/                  # API documentation
└── LICENSE.md            # Project license
```

## Configuration Files

Key configuration files and their locations:

| File | Location | Purpose |
|------|----------|---------|
| `Makefile` | Root | Build, test, lint commands |
| `go.mod` | Root | Go module dependencies |
| `.golangci.yml` | Root | Linter configuration |

## Source Code Conventions

The project follows these conventions:

- Entry points in `/cmd/<binary>/`
- Private packages in `/internal/`
- Tests co-located with source (`*_test.go`)
- Four-space indentation
- Documentation in `/docs/`
