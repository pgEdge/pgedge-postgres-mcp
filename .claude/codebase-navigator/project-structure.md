# Project Structure

This document describes the directory organisation of the pgEdge Postgres MCP
Server. Since 2.0 the repository holds the server only: the CLI client, the
web client, the LLM proxy and the REST `/api` endpoints were removed (see
`docs/guide/upgrading-2.0.md`).

## Top-Level Layout

```
pgedge-postgres-mcp/
├── .claude/              # Claude Code instructions, agents, knowledge bases
├── .github/              # GitHub Actions workflows
├── cmd/
│   └── pgedge-pg-mcp-svr/   # The server (the only command)
├── internal/             # Core packages (private)
├── test/                 # Integration tests (need a built server and PostgreSQL)
├── docs/                 # MkDocs documentation (mkdocs.yml at the root)
├── examples/             # Example configs, Helm chart, OAuth, claude-try-it
├── pkg/                  # RPM and Debian packaging scripts
├── docker/               # Container init script
├── Dockerfile.server     # Server container image
├── lint_test.go          # TestLint: runs golangci-lint from go test
├── Makefile              # Build, test and lint targets
└── README.md             # Project overview
```

## Entry Point (`/cmd/pgedge-pg-mcp-svr`)

```
cmd/pgedge-pg-mcp-svr/
├── main.go               # Flags, config loading, stores, HTTP/stdio startup
├── tokens.go             # -add-token / -remove-token / -list-tokens
└── users.go              # -add-user / -update-user / -delete-user etc.
```

## Internal Packages (`/internal`)

```
internal/
├── auth/                 # API tokens, user store, bearer validation
│   ├── auth.go           # Token store (SHA-256 hashed, file watched)
│   ├── users.go          # User store (bcrypt), lockout
│   ├── validator.go      # API token / OAuth access token validation
│   ├── middleware.go     # HTTP auth middleware and public paths
│   ├── access.go         # Per-token and per-user database access
│   ├── client_ip.go      # Client IP resolution behind trusted proxies
│   ├── rate_limiter.go   # Failed-attempt limits per client IP
│   ├── fingerprints.go   # Revoke OAuth tokens after password changes
│   └── watcher.go        # File watcher for token and user files
├── authdb/               # SQLite auth.db: open, lock, migrations
├── oauth/                # OAuth 2.0 authorisation server
├── config/               # Config loading, validation, reload, removed settings
├── mcp/                  # MCP JSON-RPC server, HTTP transport, origin checks
├── tools/                # MCP tools (query_database, get_schema_info, ...)
├── resources/            # MCP resources (pg://system_info, custom)
├── prompts/              # MCP prompts
├── definitions/          # Custom tool/resource/prompt definition files
├── database/             # pgx connections, per-token client manager, metadata
├── search/               # Knowledgebase search (BM25, MMR, chunking)
├── sqltext/              # SQL scanner used by the read-only guard
├── tracing/              # Request trace file with redaction
├── logging/              # Structured logging
├── httperror/            # HTTP error helpers
└── tsv/                  # TSV result formatting
```

## Tests

Unit tests are co-located with the source (`*_test.go`). Integration tests
live in `/test` and run with `make test-integration`; they build the server
and need a reachable PostgreSQL.

## Documentation (`/docs`)

```
docs/
├── index.md              # Documentation entry point
├── changelog.md          # Notable changes by release
├── guide/                # Installation, configuration, auth, upgrading
├── advanced/             # Custom definitions, knowledgebase, deployment
├── reference/            # Tools, resources, prompts, errors, config examples
├── developers/           # MCP protocol and client integration
└── contributing/         # Architecture, development, testing, CI/CD
```

## Source Code Conventions

- Entry point in `/cmd/<binary>/`.
- Private packages in `/internal/`.
- Tests co-located with source (`*_test.go`).
- Four-space indentation in prose; `gofmt` for Go.
- Documentation in `/docs/`, wrapped at 79 columns.
