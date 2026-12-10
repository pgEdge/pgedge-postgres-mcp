# Data Flow

This document describes how data moves through the pgEdge Postgres MCP
Server. Since 2.0 the only callers are external MCP clients (Claude Code,
Claude Desktop, Cursor and others); there is no bundled client, no REST
`/api`, and no password-login session.

## System Overview

```
┌─────────────┐     ┌─────────────┐     ┌─────────────┐
│ MCP client  │────▶│   Server    │────▶│  Database   │
│ (external)  │◀────│   (MCP)     │◀────│ (PostgreSQL)│
└─────────────┘     └─────────────┘     └─────────────┘
```

The server speaks MCP over `stdio` (no authentication) or over HTTP at
`/mcp/v1`.

## HTTP Request Processing

```
HTTP request
     │
     ▼
Client IP middleware        internal/auth/client_ip.go
     │
     ▼
Security headers            internal/mcp/http_server.go
     │
     ▼
Origin check                internal/mcp/origin.go
     │
     ▼
Auth middleware             internal/auth/middleware.go
     │  public: /health, the two /.well-known OAuth documents,
     │          and /oauth/* when OAuth is active
     │  otherwise: Authorization: Bearer <token>
     ▼
Validator                   internal/auth/validator.go
     │  1. API token: SHA-256 hash looked up in the token store
     │  2. OAuth access token: hash looked up in internal/oauth
     │  no match → 401 (WWW-Authenticate when OAuth is on)
     ▼
MCP handler                 internal/mcp/server.go
     │
     ▼
Tool / resource / prompt    internal/tools, resources, prompts
     │  database access checked by internal/auth/access.go
     ▼
Per-token database client   internal/database/client_manager.go
```

## Tool Execution

```
Client                    Server                    Database
  │                         │                          │
  │── tools/call ──────────▶│                          │
  │   {name: "query_database",                         │
  │    arguments: {query: "..."}}                      │
  │                         │── Read-only guard        │
  │                         │── Execute query ────────▶│
  │                         │◀── Rows ─────────────────│
  │◀── Result (TSV) ───────│                          │
```

## OAuth Sign-in (Authorisation Code with PKCE)

```
MCP client              Browser               Server (internal/oauth)
   │                       │                          │
   │── GET /.well-known/oauth-authorization-server ──▶│
   │── POST /oauth/register (redirect_uris) ─────────▶│ checked against
   │◀── client_id ───────────────────────────────────│ allowed_redirect_uris
   │── open /oauth/authorize ─▶│                      │
   │                       │── GET login page ───────▶│ client + redirect URI
   │                       │── POST credentials ─────▶│ checked again; user
   │                       │◀── 302 redirect?code= ──│ store (bcrypt)
   │◀── code ─────────────│                          │
   │── POST /oauth/token (code, verifier) ───────────▶│
   │◀── access + refresh tokens ─────────────────────│ hashes in auth.db
```

## Error Flow

```
Error occurs
      │
      ▼
Wrap with context (fmt.Errorf)
      │
      ▼
Log details internally (never credentials)
      │
      ▼
Return a generic error to the client
```
