# Building from Source

Deployment of the pgEdge Postgres MCP Server is easy; you can get up and
running in a test environment in minutes.

!!! note

    The MCP server is also available as a supporting component for pgEdge
    Enterprise Postgres. For details, see the platform-specific documentation
    for [Postgres Enterprise Postgres](https://docs.pgedge.com/enterprise/).


Before deploying the server from source, you need to install and obtain:

- a Postgres database (with pg_description support)
- an MCP client, such as
  [Claude Code](https://docs.anthropic.com/en/docs/claude-code) or
  [Claude Desktop](https://claude.ai/download); the client supplies the
  language model.
- optionally, an embedding provider for semantic search:
  [Voyage AI](https://www.voyageai.com/),
  [OpenAI](https://platform.openai.com/),
  [Gemini](https://aistudio.google.com/apikey), or a local
  [Ollama](https://ollama.ai/) installation.

In your Postgres database, you'll [create a `LOGIN` user](https://www.postgresql.org/docs/18/sql-createrole.html); the user name and password will be shared in the configuration file used for deployment.

After meeting the prerequisites, use the steps that follow to build the MCP
server.

**Clone the Repository**

To build from source, first, clone the `pgedge-postgres-mcp` repository and
navigate into the repository's root directory:

```bash
git clone https://github.com/pgEdge/pgedge-postgres-mcp.git
cd pgedge-postgres-mcp
```

Then, build the `pgedge-postgres-mcp` binary; the file is created in the
`bin` directory under your current directory:

```
make build
```

**Create a Configuration File**

The `.env.example` file contains a sample configuration file that we can use
for deployment; instead of updating the original, we copy the sample file to
`bin/postgres-mcp.yaml`:

```bash
cp .env.example bin/postgres-mcp.yaml
```

Then, edit the configuration file, adding deployment details.  In the
`DATABASE CONNECTION` section, provide Postgres connection details:

```bash
# ============================================================================
# DATABASE CONNECTION
# ============================================================================
# PostgreSQL connection details
PGEDGE_DB_HOST=your-postgres-host
PGEDGE_DB_PORT=5432
PGEDGE_DB_NAME=your-database-name
PGEDGE_DB_USER=your-database-user
PGEDGE_DB_PASSWORD=your-database-password
PGEDGE_DB_SSLMODE=prefer
```

Specify the name of your embedding provider in the
`EMBEDDING PROVIDER CONFIGURATION` section:

```bash
# ============================================================================
# EMBEDDING PROVIDER CONFIGURATION
# ============================================================================
# Provider for text embeddings: voyage, openai, gemini, or ollama
PGEDGE_EMBEDDING_PROVIDER=voyage

# Model to use for embeddings
# Voyage: voyage-3, voyage-3-large (requires API key)
# OpenAI: text-embedding-3-small, text-embedding-3-large
#         (requires API key)
# Gemini: gemini-embedding-001 (requires API key)
# Ollama: nomic-embed-text, mxbai-embed-large (requires local Ollama)
PGEDGE_EMBEDDING_MODEL=voyage-3
```

Provide the embedding provider's API key, or the Ollama URL, in the
`API KEYS` section:

```bash
# ============================================================================
# API KEYS
# ============================================================================
# OpenAI: https://platform.openai.com/
PGEDGE_OPENAI_API_KEY=your-openai-api-key-here

# Ollama (for local models)
PGEDGE_OLLAMA_URL=http://localhost:11434
```

During deployment, users and API tokens are created for the deployment;
you can specify them in the `AUTHENTICATION` section. For a simple test
environment, the `INIT_USERS` property is the simplest configuration:

```bash
# ============================================================================
# AUTHENTICATION
# ============================================================================
# Initialize users (username:password pairs, comma-separated)
# Example: INIT_USERS=alice:secret123,bob:secret456
INIT_USERS=

# Initialize API tokens (comma-separated)
# Example: INIT_TOKENS=my-token-1,my-token-2
INIT_TOKENS=
```

`INIT_USERS` only adds users that are not in the users file yet; a user
who already exists keeps the password stored for them. To change a
password later, run the server's `-update-user` command against the
users file in the data volume. To remove a user, delete the entry from
`INIT_USERS` and run the `-delete-user` command; otherwise, the next
start adds the user again. The server watches the users file and ends
the OAuth grants of a changed or removed user. If the server logs a
warning that it cannot watch the users file, restart it after each
change.

**Use the Command Line to Create a User**

In the following example, the `-add-user` command adds a user who can
sign in through OAuth; the command prompts for the password:

```bash
./bin/pgedge-postgres-mcp -add-user -username admin
```

**Deploy the Server**

Then, use the following command to start the `pgedge-postgres-mcp`:

```bash
./bin/pgedge-postgres-mcp
```

**Connect an MCP Client**

Then, connect Claude Code or another MCP client to the server; see the
[Quick Start](quickstart.md) for client configuration, and
[Authentication - OAuth](auth_oauth.md) for signing in over HTTP.

!!! success "You're ready!"
    Start asking questions about your database in natural language.
