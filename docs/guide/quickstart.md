# Quick Start

Get the pgEdge Postgres MCP Server running with your
preferred MCP client in minutes. The server works with
Claude Code, Codex, OpenCode, Claude Desktop, Cursor, and
other MCP clients; the client supplies the language model.

For the fastest start with Claude Code or Claude Desktop,
run the one-command installer in
[examples/claude-try-it](https://github.com/pgEdge/pgedge-postgres-mcp/tree/main/examples/claude-try-it);
the installer downloads the server, can start a demo
database, and configures both clients.

## Prerequisites

Every setup requires the following:

- A PostgreSQL 14+ database that is running and accessible.
- An MCP client, such as
  [Claude Code](https://docs.anthropic.com/en/docs/claude-code),
  [Codex](https://github.com/openai/codex),
  [OpenCode](https://opencode.ai/),
  [Claude Desktop](https://claude.ai/download), or
  [Cursor](https://cursor.com/).
- The MCP server binary, Docker image, or package (see
  below).

### Obtaining the MCP Server

=== "pgEdge Packages"

    Install the MCP server from the
    [pgEdge Enterprise](https://docs.pgedge.com/enterprise/)
    package repository. First, configure the repository for
    your platform, then install the package.

    **Debian / Ubuntu:**

    ```bash
    sudo apt-get update
    sudo apt-get install -y curl gnupg2 lsb-release

    sudo curl -sSL \
        https://apt.pgedge.com/repodeb/pgedge-release_latest_all.deb \
        -o /tmp/pgedge-release.deb
    sudo dpkg -i /tmp/pgedge-release.deb
    rm -f /tmp/pgedge-release.deb

    sudo apt-get update
    sudo apt-get install -y pgedge-postgres-mcp
    ```

    **RHEL / Rocky / Alma Linux:**

    ```bash
    sudo dnf install -y \
        https://dnf.pgedge.com/reporpm/pgedge-release-latest.noarch.rpm

    sudo dnf install -y pgedge-postgres-mcp
    ```

    The binary is installed at
    `/usr/bin/pgedge-postgres-mcp`. The default
    configuration file is at
    `/etc/pgedge/postgres-mcp.yaml`.

=== "GitHub Release"

    Download the latest release for your platform from the
    [GitHub Releases](https://github.com/pgEdge/pgedge-postgres-mcp/releases)
    page. Extract the archive and note the path to the
    `pgedge-postgres-mcp` binary.

    ```bash
    # Example for Linux amd64
    tar xzf pgedge-postgres-mcp_linux_amd64.tar.gz
    chmod +x pgedge-postgres-mcp
    ```

=== "Docker"

    !!! warning

        Docker Compose deployments use HTTP mode and
        require `PGEDGE_HTTP_ENABLED=true` in the
        `.env` file. For stdio-based clients, you can
        either use a local binary or run the Docker
        image directly with the client-specific
        `docker run -i --rm` examples below.

    Pull the Docker image from the
    [GitHub Container Registry](https://github.com/orgs/pgEdge/packages):

    ```bash
    docker pull ghcr.io/pgedge/postgres-mcp:latest
    ```

=== "Build from Source"

    Clone the
    [repository](https://github.com/pgEdge/pgedge-postgres-mcp)
    and build the binary:

    ```bash
    git clone \
        https://github.com/pgEdge/pgedge-postgres-mcp.git
    cd pgedge-postgres-mcp
    make build
    ```

    The binary is created at `bin/pgedge-postgres-mcp`.

### Creating a Configuration File

The MCP server reads settings from a YAML configuration
file. Create a file named `postgres-mcp.yaml` and place it
in the same directory as the binary, or specify its
location with the `-config` flag. For pgEdge packages, the
default location is `/etc/pgedge/postgres-mcp.yaml`. For
builds from source, place the file at
`bin/postgres-mcp.yaml` alongside the compiled binary.

> **Note:** For pgEdge package installations, edit the
> existing `/etc/pgedge/postgres-mcp.yaml` file. Comment
> out or remove unused options for a quick setup. Set the
> `user_file` path to `/etc/pgedge/postgres-mcp-users.yaml`
> so user credentials are stored in the same directory as
> the configuration.

The following example shows a minimal configuration with
all available sections. Uncomment and edit the sections you
need. For a full reference with detailed comments, see
the [Server Configuration Example](../reference/config-examples/server.md)
and the [Configuration Guide](configuration.md).

```yaml
# Database connections (at least one is required)
databases:
    - name: "mydb"
      host: "localhost"
      port: 5432
      database: "mydb"
      user: "myuser"
      password: "mypass"
      sslmode: "prefer"
      # allow_writes: false
      # allow_llm_switching: true
      # allowed_pl_languages: []
      # available_to_users: []
      # pool_max_conns: 4
      # pool_min_conns: 0
      # pool_max_conn_idle_time: "30m"

# HTTP server (enable for remote or multi-user access)
# http:
#     enabled: true
#     address: ":8080"
#     tls:
#         enabled: false
#         cert_file: ""
#         key_file: ""
#         chain_file: ""
#     auth:
#         enabled: true
#         user_file: "./postgres-mcp-users.yaml"
#         max_failed_attempts_before_lockout: 0
#         rate_limit_window_minutes: 15
#         rate_limit_max_attempts: 10

# Embedding generation (for the generate_embedding tool)
# embedding:
#     enabled: false
#     provider: "ollama"
#     model: "nomic-embed-text"
#     # openai_api_key_file: "~/.openai-api-key"
#     # openai_base_url: ""
#     # voyage_api_key_file: "~/.voyage-api-key"
#     # voyage_base_url: ""
#     # gemini_api_key_file: "~/.gemini-api-key"
#     # gemini_base_url: ""
#     # ollama_url: "http://localhost:11434"

# Knowledgebase search
# knowledgebase:
#     enabled: false
#     database_path: ""
#     embedding_provider: "ollama"
#     embedding_model: "nomic-embed-text"
#     # embedding_voyage_api_key_file: ""
#     # embedding_voyage_base_url: ""
#     # embedding_openai_api_key_file: ""
#     # embedding_openai_base_url: ""
#     # embedding_gemini_api_key_file: ""
#     # embedding_gemini_base_url: ""
#     # embedding_ollama_url: "http://localhost:11434"

# Built-in features (all enabled by default)
# builtins:
#     tools:
#         query_database: true
#         get_schema_info: true
#         similarity_search: true
#         execute_explain: true
#         generate_embedding: true
#         search_knowledgebase: true
#         count_rows: true
#         llm_connection_selection: false
#     resources:
#         system_info: true
#     prompts:
#         explore_database: true
#         setup_semantic_search: true
#         diagnose_query_issue: true
#         design_schema: true

# Other options
# secret_file: ""
# trace_file: ""
# custom_definitions_path: ""
# data_dir: ""
```

## Choosing a Client

Choose a client from the table below and follow the steps
in the corresponding section.

| Client | Transport | Best For |
|--------|-----------|----------|
| [Claude Code](#claude-code) | Stdio | Anthropic CLI agent |
| [Claude Desktop](#claude-desktop) | Stdio | Anthropic desktop app |
| [Cursor](#cursor) | Stdio | AI code editor |
| [Windsurf](#windsurf) | Stdio | Codeium code editor |
| [VS Code Copilot](#vs-code-copilot) | Stdio | GitHub Copilot agent |

Other MCP clients, such as
[Codex](https://github.com/openai/codex) and
[OpenCode](https://opencode.ai/), launch the server in the
same way: the client runs the `pgedge-postgres-mcp` binary
with the `-config` flag and talks to the binary over
`stdio`. Consult the client's own MCP documentation for the
file that holds its server list.

To share one server between several users or machines, run
the server in HTTP mode and point each client at the
`/mcp/v1` endpoint; Claude Code and Claude Desktop can then
sign in with OAuth. See
[Authentication - OAuth](auth_oauth.md) and
[Managing your Services](services_config.md) for the server
side of that setup.

---

## Claude Code

Claude Code connects to the MCP server using the stdio
transport. Create a `.mcp.json` file in your project root.

=== "pgEdge Packages"

    Create `.mcp.json` in your project directory with the
    following content:

    ```json
    {
      "mcpServers": {
        "pgedge": {
          "command": "/usr/bin/pgedge-postgres-mcp",
          "args": [
            "-config",
            "/etc/pgedge/postgres-mcp.yaml"
          ]
        }
      }
    }
    ```

=== "GitHub Release"

    Create `.mcp.json` in your project directory with the
    following content:

    ```json
    {
      "mcpServers": {
        "pgedge": {
          "command": "/path/to/pgedge-postgres-mcp",
          "args": [
            "-config",
            "/path/to/postgres-mcp.yaml"
          ]
        }
      }
    }
    ```

    Replace the paths with the absolute paths to the
    downloaded binary and your configuration file.

=== "Docker"

    The Docker image supports stdio mode by default.
    Use `docker` as the command and pass database
    connection details as environment variables:

    ```json
    {
      "mcpServers": {
        "pgedge": {
          "command": "docker",
          "args": [
            "run", "-i", "--rm",
            "--add-host", "host.docker.internal:host-gateway",
            "-e", "PGEDGE_DB_HOST=host.docker.internal",
            "-e", "PGEDGE_DB_PORT=5432",
            "-e", "PGEDGE_DB_NAME=mydb",
            "-e", "PGEDGE_DB_USER=myuser",
            "-e", "PGEDGE_DB_PASSWORD=mypass",
            "ghcr.io/pgedge/postgres-mcp:latest"
          ]
        }
      }
    }
    ```

    Replace the database connection values with your
    own. Use `host.docker.internal` to connect to a
    database running on the host machine.

=== "Build from Source"

    Build the server and create `.mcp.json` in your project
    directory:

    ```bash
    cd /path/to/pgedge-postgres-mcp
    make build
    ```

    ```json
    {
      "mcpServers": {
        "pgedge": {
          "command": "/path/to/pgedge-postgres-mcp/bin/pgedge-postgres-mcp",
          "args": [
            "-config",
            "/path/to/pgedge-postgres-mcp/bin/postgres-mcp.yaml"
          ]
        }
      }
    }
    ```

    Replace `/path/to/pgedge-postgres-mcp` with the
    absolute path to your cloned repository.

**Verify the setup** by asking Claude Code to list your
database tables. Claude Code detects the `.mcp.json` file
and starts the MCP server automatically.

---

## Claude Desktop

Claude Desktop connects to the MCP server using the stdio
transport. Edit the Claude Desktop configuration file to
add the server.

The configuration file location depends on your operating
system:

- **macOS:**
  `~/Library/Application Support/Claude/claude_desktop_config.json`
- **Linux:**
  `~/.config/Claude/claude_desktop_config.json`
- **Windows:**
  `%APPDATA%\Claude\claude_desktop_config.json`

=== "pgEdge Packages"

    Add the following entry to the `mcpServers` property in
    the configuration file:

    ```json
    {
      "mcpServers": {
        "pgedge": {
          "command": "/usr/bin/pgedge-postgres-mcp",
          "args": [
            "-config",
            "/etc/pgedge/postgres-mcp.yaml"
          ]
        }
      }
    }
    ```

=== "GitHub Release"

    Add the following entry to the `mcpServers` property in
    the configuration file:

    ```json
    {
      "mcpServers": {
        "pgedge": {
          "command": "/path/to/pgedge-postgres-mcp",
          "args": [
            "-config",
            "/path/to/postgres-mcp.yaml"
          ]
        }
      }
    }
    ```

    Replace the paths with the absolute paths to the
    downloaded binary and your configuration file.

=== "Docker"

    The Docker image supports stdio mode by default.
    Use `docker` as the command and pass database
    connection details as environment variables:

    ```json
    {
      "mcpServers": {
        "pgedge": {
          "command": "docker",
          "args": [
            "run", "-i", "--rm",
            "--add-host", "host.docker.internal:host-gateway",
            "-e", "PGEDGE_DB_HOST=host.docker.internal",
            "-e", "PGEDGE_DB_PORT=5432",
            "-e", "PGEDGE_DB_NAME=mydb",
            "-e", "PGEDGE_DB_USER=myuser",
            "-e", "PGEDGE_DB_PASSWORD=mypass",
            "ghcr.io/pgedge/postgres-mcp:latest"
          ]
        }
      }
    }
    ```

    Replace the database connection values with your
    own. Use `host.docker.internal` to connect to a
    database running on the host machine.

=== "Build from Source"

    Build the server binary first:

    ```bash
    cd /path/to/pgedge-postgres-mcp
    make build
    ```

    Add the following entry to the `mcpServers` property:

    ```json
    {
      "mcpServers": {
        "pgedge": {
          "command": "/path/to/pgedge-postgres-mcp/bin/pgedge-postgres-mcp",
          "args": [
            "-config",
            "/path/to/pgedge-postgres-mcp/bin/postgres-mcp.yaml"
          ]
        }
      }
    }
    ```

Restart Claude Desktop after saving the configuration file.

**Verify the setup** by asking Claude "What tables are in
my database?" The MCP server tools should appear in the
Claude Desktop tool list.

For full configuration options, see the
[Claude Desktop Guide](claude_desktop.md).

---

## Cursor

Cursor connects to the MCP server using the stdio
transport. Edit the Cursor MCP configuration file to add
the server.

The configuration file is located at `~/.cursor/mcp.json`.

=== "pgEdge Packages"

    Add the following entry to the `mcpServers` property:

    ```json
    {
      "mcpServers": {
        "pgedge": {
          "command": "/usr/bin/pgedge-postgres-mcp",
          "args": [
            "-config",
            "/etc/pgedge/postgres-mcp.yaml"
          ]
        }
      }
    }
    ```

=== "GitHub Release"

    Add the following entry to the `mcpServers` property:

    ```json
    {
      "mcpServers": {
        "pgedge": {
          "command": "/path/to/pgedge-postgres-mcp",
          "args": [
            "-config",
            "/path/to/postgres-mcp.yaml"
          ]
        }
      }
    }
    ```

    Replace the paths with the absolute paths to the
    downloaded binary and your configuration file.

=== "Docker"

    The Docker image supports stdio mode by default.
    Use `docker` as the command and pass database
    connection details as environment variables:

    ```json
    {
      "mcpServers": {
        "pgedge": {
          "command": "docker",
          "args": [
            "run", "-i", "--rm",
            "--add-host", "host.docker.internal:host-gateway",
            "-e", "PGEDGE_DB_HOST=host.docker.internal",
            "-e", "PGEDGE_DB_PORT=5432",
            "-e", "PGEDGE_DB_NAME=mydb",
            "-e", "PGEDGE_DB_USER=myuser",
            "-e", "PGEDGE_DB_PASSWORD=mypass",
            "ghcr.io/pgedge/postgres-mcp:latest"
          ]
        }
      }
    }
    ```

    Replace the database connection values with your
    own. Use `host.docker.internal` to connect to a
    database running on the host machine.

=== "Build from Source"

    Build the server binary first:

    ```bash
    cd /path/to/pgedge-postgres-mcp
    make build
    ```

    Add the following entry to the `mcpServers` property:

    ```json
    {
      "mcpServers": {
        "pgedge": {
          "command": "/path/to/pgedge-postgres-mcp/bin/pgedge-postgres-mcp",
          "args": [
            "-config",
            "/path/to/pgedge-postgres-mcp/bin/postgres-mcp.yaml"
          ]
        }
      }
    }
    ```

Restart Cursor after saving the configuration file.

**Verify the setup** by asking Cursor to list your
database tables. The pgEdge MCP tools should appear in the
available tools list.

---

## Windsurf

Windsurf connects to the MCP server using the stdio
transport. Edit the Windsurf MCP configuration file to add
the server.

The configuration file is located at
`~/.codeium/windsurf/mcp_config.json`.

=== "pgEdge Packages"

    Add the following entry to the `mcpServers` property:

    ```json
    {
      "mcpServers": {
        "pgedge": {
          "command": "/usr/bin/pgedge-postgres-mcp",
          "args": [
            "-config",
            "/etc/pgedge/postgres-mcp.yaml"
          ]
        }
      }
    }
    ```

=== "GitHub Release"

    Add the following entry to the `mcpServers` property:

    ```json
    {
      "mcpServers": {
        "pgedge": {
          "command": "/path/to/pgedge-postgres-mcp",
          "args": [
            "-config",
            "/path/to/postgres-mcp.yaml"
          ]
        }
      }
    }
    ```

    Replace the paths with the absolute paths to the
    downloaded binary and your configuration file.

=== "Docker"

    The Docker image supports stdio mode by default.
    Use `docker` as the command and pass database
    connection details as environment variables:

    ```json
    {
      "mcpServers": {
        "pgedge": {
          "command": "docker",
          "args": [
            "run", "-i", "--rm",
            "--add-host", "host.docker.internal:host-gateway",
            "-e", "PGEDGE_DB_HOST=host.docker.internal",
            "-e", "PGEDGE_DB_PORT=5432",
            "-e", "PGEDGE_DB_NAME=mydb",
            "-e", "PGEDGE_DB_USER=myuser",
            "-e", "PGEDGE_DB_PASSWORD=mypass",
            "ghcr.io/pgedge/postgres-mcp:latest"
          ]
        }
      }
    }
    ```

    Replace the database connection values with your
    own. Use `host.docker.internal` to connect to a
    database running on the host machine.

=== "Build from Source"

    Build the server binary first:

    ```bash
    cd /path/to/pgedge-postgres-mcp
    make build
    ```

    Add the following entry to the `mcpServers` property:

    ```json
    {
      "mcpServers": {
        "pgedge": {
          "command": "/path/to/pgedge-postgres-mcp/bin/pgedge-postgres-mcp",
          "args": [
            "-config",
            "/path/to/pgedge-postgres-mcp/bin/postgres-mcp.yaml"
          ]
        }
      }
    }
    ```

Restart Windsurf after saving the configuration file.

**Verify the setup** by asking Windsurf to list your
database tables.

---

## VS Code Copilot

VS Code with GitHub Copilot connects to the MCP server
using the stdio transport. Create a `.vscode/mcp.json`
file in your project root.

!!! note

    VS Code uses the `servers` key instead of
    `mcpServers`.

=== "pgEdge Packages"

    Create `.vscode/mcp.json` in your project directory:

    ```json
    {
      "servers": {
        "pgedge": {
          "command": "/usr/bin/pgedge-postgres-mcp",
          "args": [
            "-config",
            "/etc/pgedge/postgres-mcp.yaml"
          ]
        }
      }
    }
    ```

=== "GitHub Release"

    Create `.vscode/mcp.json` in your project directory:

    ```json
    {
      "servers": {
        "pgedge": {
          "command": "/path/to/pgedge-postgres-mcp",
          "args": [
            "-config",
            "/path/to/postgres-mcp.yaml"
          ]
        }
      }
    }
    ```

    Replace the paths with the absolute paths to the
    downloaded binary and your configuration file.

=== "Docker"

    The Docker image supports stdio mode by default.
    Use `docker` as the command and pass database
    connection details as environment variables:

    ```json
    {
      "servers": {
        "pgedge": {
          "command": "docker",
          "args": [
            "run", "-i", "--rm",
            "--add-host", "host.docker.internal:host-gateway",
            "-e", "PGEDGE_DB_HOST=host.docker.internal",
            "-e", "PGEDGE_DB_PORT=5432",
            "-e", "PGEDGE_DB_NAME=mydb",
            "-e", "PGEDGE_DB_USER=myuser",
            "-e", "PGEDGE_DB_PASSWORD=mypass",
            "ghcr.io/pgedge/postgres-mcp:latest"
          ]
        }
      }
    }
    ```

    Replace the database connection values with your
    own. Use `host.docker.internal` to connect to a
    database running on the host machine.

=== "Build from Source"

    Build the server binary first:

    ```bash
    cd /path/to/pgedge-postgres-mcp
    make build
    ```

    Create `.vscode/mcp.json` in your project directory:

    ```json
    {
      "servers": {
        "pgedge": {
          "command": "/path/to/pgedge-postgres-mcp/bin/pgedge-postgres-mcp",
          "args": [
            "-config",
            "/path/to/pgedge-postgres-mcp/bin/postgres-mcp.yaml"
          ]
        }
      }
    }
    ```

Restart VS Code after saving the configuration file.

**Verify the setup** by asking Copilot to list your
database tables. The pgEdge MCP tools should appear in the
Copilot agent tools list.

---

## Next Steps

After verifying your setup, explore the following
resources:

- [Configuration Guide](configuration.md) - All
  configuration options and advanced settings.
- [Authentication Guide](authentication.md) - Set up
  users, tokens, and access control.
- [Security Checklist](security.md) - Best practices for
  production deployments.
- [Tools Reference](../reference/tools.md) - Available
  MCP tools for database interaction.
- [Troubleshooting](troubleshooting.md) - Solutions for
  common issues.
