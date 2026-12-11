# Deploying in a Docker Container

Deployment of the pgEdge Postgres MCP Server is easy; you can get up and running in a test environment in minutes. Before deploying the server, you need to install and obtain:

- a Postgres database (with pg_description support)
- Docker
- an MCP client, such as
  [Claude Code](https://docs.anthropic.com/en/docs/claude-code); the
  client supplies the language model.
- optionally, an embedding provider for semantic search, such as
  [OpenAI](https://platform.openai.com/) or a local
  [Ollama](https://ollama.ai/) installation.

In your Postgres database, you'll need to [create a `LOGIN` user](https://www.postgresql.org/docs/18/sql-createrole.html) for this demo; the user name and password will be shared in the configuration file used for deployment.

## Pre-built Container Images

Pre-built container images are available on the
[GitHub Container Registry](https://github.com/orgs/pgEdge/packages?repo_name=pgedge-postgres-mcp).
The following image variants are available:

- `ghcr.io/pgedge/postgres-mcp:latest` - Base server image.
- `ghcr.io/pgedge/postgres-mcp:latest-with-kb` - Server image
  with the built-in knowledgebase.

The
[`examples/docker-compose.production.yml`](https://github.com/pgEdge/pgedge-postgres-mcp/blob/main/examples/docker-compose.production.yml)
file provides a production-ready Docker Compose configuration
that uses these pre-built images.

## Deploying into a Docker Container

After meeting the prerequisites, use the steps that follow to
deploy into a Docker container. This approach builds the images
locally from source.

**Clone the Repository**

Clone the `pgedge-postgres-mcp` repository and navigate into
the repository's `root` directory:

```bash
git clone https://github.com/pgEdge/pgedge-postgres-mcp.git
cd pgedge-postgres-mcp
```

**Create a Configuration File**

The `.env.example` file contains a sample configuration file that we can use for deployment; instead of updating the original, we copy the sample file to `.env`:

```bash
cp .env.example .env
```

Then, edit `.env`, adding deployment details. In the `DATABASE CONNECTION`
section, provide Postgres connection details:

```bash
# ============================================================================
# DATABASE CONNECTION (Single Database)
# ============================================================================
# PostgreSQL connection details for a single database.
PGEDGE_DB_HOST=your-postgres-host
PGEDGE_DB_PORT=5432
PGEDGE_DB_NAME=your-database-name
PGEDGE_DB_USER=your-database-user
PGEDGE_DB_PASSWORD=your-database-password
PGEDGE_DB_SSLMODE=prefer
```

!!! tip "Multiple Databases"
    To configure multiple databases, use numbered environment variables like
    `PGEDGE_DB_1_NAME`, `PGEDGE_DB_1_HOST`, etc. See the `.env.example` file
    or [Environment Variable Configuration](env_variable_config.md) for
    details.

!!! tip "Local-only Claude `mcp-remote` and multi-database switching"
    API tokens are scoped to a single database, so when an HTTP client (such
    as Claude via `mcp-remote`) sends a fixed bearer token on every request,
    it cannot switch between configured databases. For trusted local
    development only, you can disable HTTP authentication so that the server
    falls back to its default database selection and the client can switch
    databases freely:
    ```bash
    PGEDGE_AUTH_ENABLED=false
    ```
    This setting only affects HTTP mode; `stdio` has no auth layer. Do
    **not** disable authentication in shared or production environments.

Specify the name of your embedding provider in the `EMBEDDING PROVIDER CONFIGURATION` section:

```bash
# ============================================================================
# EMBEDDING PROVIDER CONFIGURATION
# ============================================================================
# Provider for text embeddings: voyage, openai, gemini, or ollama
PGEDGE_EMBEDDING_PROVIDER=voyage

# Model to use for embeddings
# Voyage: voyage-3, voyage-3-large (requires API key)
# OpenAI: text-embedding-3-small, text-embedding-3-large (requires API key)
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

When HTTP mode is enabled, the container initializes
authentication during startup. You can specify tokens and
users in the `AUTHENTICATION` section. For a simple test
environment, an API token in the `INIT_TOKENS` property is the
simplest configuration:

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

Users sign in through OAuth, which needs an issuer URL in
`PGEDGE_AUTH_OAUTH_ISSUER`; see
[Authentication - OAuth](auth_oauth.md) for the details.

`INIT_USERS` only adds users that are not in the users file yet; a user
who already exists keeps the password stored for them. To change a
password later, run the server's `-update-user` command against the
users file in the data volume. To remove a user, delete the entry from
`INIT_USERS` and run the `-delete-user` command; otherwise, the next
start adds the user again. The server watches the users file and ends
the OAuth grants of a changed or removed user. If the server logs a
warning that it cannot watch the users file, restart it after each
change.

**Deploy the Server**

After updating the configuration file, you can start the docker container and deploy the server:

```bash
docker-compose up -d
```

**Connect an MCP Client**

When the deployment completes, connect your MCP client to the server at
`http://localhost:8080/mcp/v1`. In the following example, the
`claude mcp add` command adds the server to Claude Code with a token
from `INIT_TOKENS`:

```bash
claude mcp add --transport http pgedge http://localhost:8080/mcp/v1 \
    --header "Authorization: Bearer my-token-1"
```

!!! success "You're ready!"
    Start asking questions about your database in natural language.

## Complete Docker Compose Configuration

The following `docker-compose.yml` file shows all available
services with detailed configuration options. You can use this
file as a starting point for production deployments.

In the following example, the `docker-compose.yml` file defines
the MCP server service:

```yaml
services:
    # MCP Server (HTTP mode with authentication)
    postgres-mcp:
        build:
            context: .
            dockerfile: Dockerfile.server
        ports:
            - "8080:8080"
        environment:
            - PGEDGE_HTTP_ENABLED=true
        env_file:
            - .env
        volumes:
            # Mount API key files (recommended over env vars)
            - ./config/tokens.yaml:/app/postgres-mcp-tokens.yaml:ro
            - ./config/users.yaml:/app/postgres-mcp-users.yaml:ro
            # Mount knowledgebase database (optional)
            - ./data/kb.db:/app/kb.db:ro
        healthcheck:
            test: ["CMD", "wget", "--spider", "-q",
                   "http://localhost:8080/health"]
            interval: 30s
            timeout: 5s
            retries: 3
            start_period: 10s
        restart: unless-stopped

```

The `postgres-mcp` service mounts token and user configuration
files as read-only volumes, and Docker checks the `/health`
endpoint to confirm that the server is ready.

## Complete Environment Variable Reference

The `.env` file controls all server behavior. The following
example shows every available configuration option organized
by section.

In the following example, the `.env` file combines all
configuration sections with explanatory comments:

```bash
# ============================================================
# DATABASE CONNECTION (Single Database)
# ============================================================
PGEDGE_DB_HOST=your-postgres-host
PGEDGE_DB_PORT=5432
PGEDGE_DB_NAME=your-database-name
PGEDGE_DB_USER=your-database-user
PGEDGE_DB_PASSWORD=your-database-password
PGEDGE_DB_SSLMODE=prefer

# Allow write queries (INSERT, UPDATE, DELETE, etc.)
# Default: false - all queries run in read-only transactions
# WARNING: Use with caution. See the Security Guide for details.
# PGEDGE_DB_ALLOW_WRITES=false

# ============================================================
# MULTIPLE DATABASES (Optional)
# ============================================================
# Use numbered variables for additional databases.
# PGEDGE_DB_1_NAME=production
# PGEDGE_DB_1_HOST=prod-db.example.com
# PGEDGE_DB_1_PORT=5432
# PGEDGE_DB_1_DATABASE=myapp
# PGEDGE_DB_1_USER=readonly
# PGEDGE_DB_1_PASSWORD=secret
# PGEDGE_DB_1_SSLMODE=require
#
# PGEDGE_DB_2_NAME=staging
# PGEDGE_DB_2_HOST=staging-db.example.com
# PGEDGE_DB_2_PORT=5432
# PGEDGE_DB_2_DATABASE=myapp_staging
# PGEDGE_DB_2_USER=developer
# PGEDGE_DB_2_PASSWORD=secret
# PGEDGE_DB_2_SSLMODE=prefer

# ============================================================
# EMBEDDING PROVIDER CONFIGURATION
# ============================================================
PGEDGE_EMBEDDING_PROVIDER=voyage
PGEDGE_EMBEDDING_MODEL=voyage-3

# ============================================================
# API KEYS
# ============================================================
PGEDGE_OPENAI_API_KEY=your-openai-api-key
PGEDGE_OLLAMA_URL=http://localhost:11434

# ============================================================
# AUTHENTICATION
# ============================================================
INIT_TOKENS=my-token-1
INIT_USERS=alice:secret123,bob:secret456

# ============================================================
# KNOWLEDGEBASE CONFIGURATION (Optional)
# ============================================================
# PGEDGE_KB_ENABLED=true
# PGEDGE_KB_DATABASE_PATH=/app/kb.db
# PGEDGE_KB_EMBEDDING_PROVIDER=voyage
# PGEDGE_KB_EMBEDDING_MODEL=voyage-3
# PGEDGE_KB_VOYAGE_API_KEY=your-voyage-key
# PGEDGE_KB_GEMINI_API_KEY=your-gemini-key

# ============================================================
# SERVER CONFIGURATION
# ============================================================
# Enable HTTP mode (required for Docker Compose deployments)
PGEDGE_HTTP_ENABLED=true
# PGEDGE_HTTP_ADDRESS=:8080
# PGEDGE_DEBUG=false
# PGEDGE_TRACE_FILE=/app/logs/trace.jsonl
```

Uncomment optional sections as needed for your deployment.
See [Environment Variable Configuration](env_variable_config.md)
for detailed descriptions of each variable.

## Quick Start with Docker

Use the following steps to deploy the MCP server in under
five minutes with a minimal configuration.

1. Clone the repository from GitHub.

    ```bash
    git clone \
        https://github.com/pgEdge/pgedge-postgres-mcp.git
    cd pgedge-postgres-mcp
    ```

2. Copy the example configuration file to `.env`.

    ```bash
    cp .env.example .env
    ```

3. Set the database connection variables in the `.env` file:
   `PGEDGE_DB_HOST`, `PGEDGE_DB_USER`, and
   `PGEDGE_DB_PASSWORD`.

4. Optionally, set `PGEDGE_OPENAI_API_KEY` or
   `PGEDGE_OLLAMA_URL` for embedding generation.

5. Set the `INIT_TOKENS` variable with an API token; for
   example, `my-token-1`.

6. Start the Docker containers in detached mode.

    ```bash
    docker-compose up -d
    ```

7. Connect your MCP client to `http://localhost:8080/mcp/v1`,
   sending the token in an `Authorization: Bearer` header.

The server begins accepting natural language queries after
the containers finish starting.

## Docker Health Checks

The MCP server exposes a `/health` endpoint for monitoring
container status. Docker Compose uses this endpoint to verify
the server is ready before starting dependent services.

You can check the health status of all containers with the
following command:

```bash
docker-compose ps
```

In the following example, the `curl` command queries the
health endpoint directly:

```bash
curl http://localhost:8080/health
```

The server returns a JSON response that confirms the service
status. The following example shows the expected output:

```json
{
    "status": "ok",
    "server": "pgedge-postgres-mcp",
    "version": "..."
}
```

You can view the container logs to diagnose startup issues or
runtime errors. In the following example, the
`docker-compose logs` command displays the MCP server output:

```bash
docker-compose logs postgres-mcp
```

Add the `-f` flag to follow the log output in real time.

## Stdio Mode with Docker

The Docker image defaults to stdio mode when
`PGEDGE_HTTP_ENABLED` is not set. This allows the
image to work with stdio-based MCP clients such as
the Docker Desktop MCP Toolkit, Claude Code, Claude
Desktop, Cursor, Windsurf, and VS Code Copilot.

In the following example, the `docker run` command
starts the server in stdio mode with a database
connection:

```bash
docker run -i --rm \
    --add-host host.docker.internal:host-gateway \
    -e PGEDGE_DB_HOST=host.docker.internal \
    -e PGEDGE_DB_PORT=5432 \
    -e PGEDGE_DB_NAME=mydb \
    -e PGEDGE_DB_USER=myuser \
    -e PGEDGE_DB_PASSWORD=mypass \
    ghcr.io/pgedge/postgres-mcp:latest
```

The `--add-host` flag ensures `host.docker.internal`
resolves correctly on all platforms. See the
[Quick Start](quickstart.md) guide for client-specific
configuration examples.

## See Also

The following resources provide additional configuration and
deployment guidance:

- [Environment Variable Configuration](env_variable_config.md)
  describes all supported environment variables.
- [Multiple Database Configuration](multiple_db_config.md)
  explains how to connect to several databases.
- [Distributed Deployment](../advanced/distributed-deployment.md)
  covers multi-node deployment architectures.
- [Security Guide](security.md) details authentication and
  access control options.