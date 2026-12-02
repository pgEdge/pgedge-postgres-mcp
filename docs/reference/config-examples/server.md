# Server Configuration File - Example

```yaml
# Natural Language Agent Configuration File
#
# Configuration Priority (highest to lowest):
#   1. Command line flags
#   2. Environment variables
#   3. Configuration file values (this file)
#   4. Hard-coded defaults
#
# Copy this file to postgres-mcp.yaml and customize as needed.
# By default, the server looks for config in the same directory as the binary.

# ============================================================================
# HTTP/HTTPS SERVER CONFIGURATION (Optional - only needed for API access)
# ============================================================================
# By default, the server runs in stdio mode for Claude Desktop.
# Enable HTTP mode for direct API access or web integrations.
http:
    # Enable HTTP transport mode
    # If false, server runs in stdio mode (for Claude Desktop)
    # Default: false
    # Environment variable: PGEDGE_HTTP_ENABLED
    # Command line flag: -http
    enabled: false

    # HTTP server address
    # Format: host:port or :port
    # Default: :8080
    # Environment variable: PGEDGE_HTTP_ADDRESS
    # Command line flag: -addr
    address: ":8080"

    # -------------------------
    # TLS/HTTPS Configuration
    # -------------------------
    tls:
        # Enable HTTPS (requires http.enabled: true)
        # Default: false
        # Environment variable: PGEDGE_TLS_ENABLED
        # Command line flag: -tls
        enabled: false

        # Path to TLS certificate file
        # Default: ./server.crt
        # Environment variable: PGEDGE_TLS_CERT_FILE
        # Command line flag: -cert
        cert_file: "./server.crt"

        # Path to TLS private key file
        # Default: ./server.key
        # Environment variable: PGEDGE_TLS_KEY_FILE
        # Command line flag: -key
        key_file: "./server.key"

        # Path to TLS certificate chain file (optional)
        # Default: "" (empty)
        # Environment variable: PGEDGE_TLS_CHAIN_FILE
        # Command line flag: -chain
        chain_file: ""

    # -------------------------
    # Authentication
    # -------------------------
    auth:
        # Enable HTTP authentication (requires http.enabled: true)
        # Default: true (authentication is enabled by default)
        # Environment variable: PGEDGE_AUTH_ENABLED
        # Command line flag: -no-auth (to disable)
        enabled: true

        # Path to API token configuration file
        # Default: Same directory as binary (postgres-mcp-tokens.yaml)
        # Environment variable: PGEDGE_AUTH_TOKEN_FILE
        # Command line flag: -token-file
        token_file: ""

        # Path to user authentication file
        # Default: Same directory as binary (postgres-mcp-users.yaml)
        # Environment variable: PGEDGE_AUTH_USER_FILE
        # Command line flag: -user-file
        user_file: ""

        # Rate limiting and account lockout (prevents brute force attacks)
        # Lock account after N failed attempts (0 = disabled)
        # Default: 0 (disabled)
        # Environment variable: PGEDGE_AUTH_MAX_FAILED_ATTEMPTS_BEFORE_LOCKOUT
        max_failed_attempts_before_lockout: 5

        # Time window for rate limiting in minutes
        # Default: 15
        # Environment variable: PGEDGE_AUTH_RATE_LIMIT_WINDOW_MINUTES
        rate_limit_window_minutes: 15

        # Maximum failed attempts per IP per time window
        # Default: 10
        # Environment variable: PGEDGE_AUTH_RATE_LIMIT_MAX_ATTEMPTS
        rate_limit_max_attempts: 10

        # Token management commands (no database connection required):
        # - Create token: ./bin/pgedge-postgres-mcp -add-token
        # - List tokens:  ./bin/pgedge-postgres-mcp -list-tokens
        # - Remove token: ./bin/pgedge-postgres-mcp -remove-token <id>

    # Client address resolution, used for login rate limiting and logging
    client_ip:
        # Where the client address is read from
        # "socket" takes it from the network connection and ignores
        #          forwarding headers; correct when clients connect directly
        # "header" takes it from the header below, but only when the
        #          connection comes from a trusted proxy listed underneath
        # Default: socket
        # Environment variable: PGEDGE_HTTP_CLIENT_IP_SOURCE
        source: socket

        # Forwarding header consulted when source is "header"
        # X-Forwarded-For is also supported and is read from right to left,
        # skipping trusted proxies, because each proxy appends to it
        # Default: X-Real-IP
        # Environment variable: PGEDGE_HTTP_CLIENT_IP_HEADER
        header: X-Real-IP

        # Addresses or CIDR blocks permitted to set that header; the header is
        # ignored on connections from anywhere else. Required when source is
        # "header", as the server otherwise refuses to start
        # Default: empty (no proxy is trusted)
        # Environment variable: PGEDGE_HTTP_CLIENT_IP_TRUSTED_PROXIES
        #                       (comma-separated)
        trusted_proxies: []

# ============================================================================
# ENCRYPTION SECRET FILE (Optional)
# ============================================================================
# Path to encryption secret file used for encrypting database passwords
# Default: postgres-mcp.secret in the same directory as the binary
# If the file does not exist, it will be automatically generated on first run
# IMPORTANT: The secret file must have 0600 permissions (owner read/write only)
#            The server will refuse to start if permissions are incorrect
# Environment variable: PGEDGE_SECRET_FILE
# Command line flag: N/A (not available)
secret_file: ""

# ============================================================================
# DATABASE CONFIGURATION
# ============================================================================
# Database connections are configured at server startup via:
#   1. Config file (database section below)
#   2. Environment variables (PGEDGE_DB_* or PG*)
#   3. Command-line flags (-host, -port, -database, -user, -password)
#
# See the database section below for configuration options.
# Environment variables override config file values.
# Command-line flags override both config file and environment variables.

# ============================================================================
# EXAMPLE CONFIGURATIONS
# ============================================================================

# Example 1: Default stdio mode (Claude Desktop)
# http:
#     enabled: false

# Example 2: Local development with HTTP (no authentication - not recommended)
# http:
#     enabled: true
#     address: "localhost:8080"
#     tls:
#         enabled: false
#     auth:
#         enabled: false

# Example 3: Local development with HTTP and authentication
# http:
#     enabled: true
#     address: "localhost:8080"
#     tls:
#         enabled: false
#     auth:
#         enabled: true
#         token_file: "./postgres-mcp-tokens.yaml"

# Example 4: Production HTTPS deployment with authentication
# http:
#     enabled: true
#     address: ":443"
#     tls:
#         enabled: true
#         cert_file: "/etc/ssl/certs/server.crt"
#         key_file: "/etc/ssl/private/server.key"
#         chain_file: "/etc/ssl/certs/ca-chain.crt"
#     auth:
#         enabled: true
#         token_file: "/etc/pgedge/postgres-mcp-tokens.yaml"
#         user_file: "/etc/pgedge/postgres-mcp-users.yaml"
# secret_file: "/etc/pgedge/postgres-mcp.secret"

# ============================================================================
# DATABASE CONFIGURATION
# ============================================================================
# Configure PostgreSQL database connections.
# Multiple databases can be configured; each must have a unique name.
#
# For single database setups, environment variables and CLI flags apply to the
# first database in the list.
#
# Environment variables (apply to first database):
#   PGEDGE_DB_HOST or PGHOST
#   PGEDGE_DB_PORT or PGPORT
#   PGEDGE_DB_NAME or PGDATABASE
#   PGEDGE_DB_USER or PGUSER
#   PGEDGE_DB_PASSWORD or PGPASSWORD (or use .pgpass file)
#   PGEDGE_DB_SSLMODE or PGSSLMODE
#
# Command line flags (apply to first database):
#   -host, -port, -database, -user, -password, -sslmode
#
# Access Control:
#   - available_to_users: List of usernames that can access this database
#   - Empty list = available to all session users
#   - API tokens are bound to a specific database via the token's database field
#   - In STDIO mode or --no-auth mode, all databases are available (no restrictions)
databases:
    # Primary database connection
    - name: "production"
      # Database host
      # Default: localhost
      host: "localhost"

      # Database port
      # Default: 5432
      port: 5432

      # Database name
      # Default: postgres
      database: "postgres"

      # Database user
      # Default: postgres
      user: "postgres"

      # Database password
      # Leave empty to use .pgpass file
      # Default: ""
      password: ""

      # SSL mode: disable, allow, prefer, require, verify-ca, verify-full
      # Default: prefer
      sslmode: "prefer"

      # Client certificate authentication, used instead of, or alongside,
      # a password. sslcert and sslkey must be set together.
      # sslcert: "/path/to/client.crt"
      # sslkey: "/path/to/client.key"

      # CA certificate used to verify the server. Only consulted when
      # sslmode is require, verify-ca, or verify-full.
      # sslrootcert: "/path/to/ca.crt"

      # Connection pool settings
      # Default: 4 max connections, 0 min connections, 30m idle time
      pool_max_conns: 4
      pool_min_conns: 0
      pool_max_conn_idle_time: "30m"

      # Timeout for the initial database connection (Go duration string)
      # Default: 10s
      # connect_timeout: "10s"

      # How long cached schema metadata remains valid before
      # automatic refresh (Go duration string).
      # Use "0" to refresh on every request.
      # Default: 5m
      # metadata_ttl: "5m"

      # Users who can access this database (empty = all users)
      available_to_users: []

      # Allow LLM to execute write queries (INSERT, UPDATE, DELETE, etc.)
      # Default: false (read-only mode - highly recommended for production)
      # Read-only mode is a guardrail, not a security boundary; also connect
      # as a role with SELECT privileges only (see the Database Roles
      # section of docs/guide/security_mgmt.md).
      # WARNING: Enabling this allows the AI to modify, delete, or corrupt data.
      # Only enable on development/test databases where data loss is acceptable.
      # The AI may execute destructive queries without confirmation.
      allow_writes: false

      # Allow the LLM to discover and switch to this database
      # Only applies when builtins.tools.llm_connection_selection is enabled
      # Default: true (the LLM can see and switch to this database)
      # Set to false to hide the database from LLM switching tools;
      # manual switching via CLI commands or web UI is unaffected.
      # allow_llm_switching: true

      # PL languages allowed for custom tool execution
      # Default: [] (no PL languages allowed)
      # Specify a list of languages: ["plpgsql", "plpython3u"]
      # Use ["*"] to allow all PL languages
      # allowed_pl_languages: ["plpgsql"]

    # Example: Additional database with restricted access
    # - name: "development"
    #   host: "localhost"
    #   port: 5433
    #   database: "devdb"
    #   user: "developer"
    #   password: ""
    #   sslmode: "prefer"
    #   pool_max_conns: 4
    #   pool_min_conns: 0
    #   pool_max_conn_idle_time: "30m"
    #   available_to_users:
    #     - "alice"
    #     - "bob"
    #   allow_writes: false  # Keep read-only for safety
    #   allow_llm_switching: false  # Hidden from LLM switching
    #   allowed_pl_languages: ["plpgsql"]

# ============================================================================
# EMBEDDING GENERATION CONFIGURATION
# ============================================================================
# Enable text-to-vector embedding generation using various providers
# Used by the generate_embedding tool for creating embeddings from text
embedding:
    # Enable embedding generation
    # Default: false
    enabled: true

    # Embedding provider: "openai", "voyage", "gemini", or "ollama"
    # Default: ollama
    provider: "openai"

    # Model name (provider-specific)
    # OpenAI: text-embedding-3-small (1536 dim), text-embedding-3-large (3072 dim)
    # Voyage: voyage-3 (1024 dim), voyage-3-lite (512 dim)
    # Gemini: gemini-embedding-001 (3072 dim)
    # Ollama: nomic-embed-text (768 dim), mxbai-embed-large (1024 dim)
    # Default: nomic-embed-text (ollama), text-embedding-3-small (openai),
    #          voyage-3 (voyage), gemini-embedding-001 (gemini)
    model: "text-embedding-3-small"

    # API key configuration (see notes below for priority)
    # For OpenAI
    openai_api_key_file: "~/.openai-api-key"
    # openai_api_key: ""  # Not recommended - use file or env var

    # Optional: Custom OpenAI API base URL (for proxies)
    # Leave empty to use default (https://api.openai.com/v1)
    # openai_base_url: "https://your-proxy.example.com/v1"

    # For Voyage AI
    voyage_api_key_file: "~/.voyage-api-key"
    # voyage_api_key: ""  # Not recommended - use file or env var

    # Optional: Custom Voyage API base URL (for proxies)
    # Leave empty to use default (https://api.voyageai.com/v1/embeddings)
    # voyage_base_url: "https://your-proxy.example.com/v1/embeddings"

    # For Google Gemini
    # gemini_api_key_file: "~/.gemini-api-key"
    # gemini_api_key: ""  # Not recommended - use file or env var

    # Optional: Custom Gemini API base URL (for proxies)
    # Leave empty to use default (https://generativelanguage.googleapis.com)
    # gemini_base_url: "https://your-proxy.example.com"

    # For Ollama
    ollama_url: "http://localhost:11434"

# ============================================================================
# LLM CONFIGURATION (for web client chat proxy)
# ============================================================================
# This is only needed when running in HTTP mode for the web client
# When running in stdio mode (CLI), this is not used - the CLI client
# manages its own LLM connection
llm:
    # Enable LLM proxy for web clients
    # Default: false (disabled for stdio mode)
    enabled: false

    # LLM provider: "anthropic", "openai", "gemini", or "ollama"
    # Default: anthropic
    provider: "anthropic"

    # Model name (provider-specific)
    # Anthropic: claude-sonnet-5-5, claude-opus-5-5
    # OpenAI: gpt-6-luna, gpt-5-main, gpt-4-turbo
    # Gemini: gemini-2.5-flash, gemini-2.5-pro
    # Ollama: llama3, llama3.1, mistral
    # Default: claude-sonnet-5-5, whatever the provider; set a model
    # explicitly when using any provider other than anthropic
    model: "claude-sonnet-5-5"

    # API key configuration (see notes below for priority)
    # For Anthropic
    anthropic_api_key_file: "~/.anthropic-api-key"
    # anthropic_api_key: ""  # Not recommended - use file or env var

    # Optional: Custom Anthropic API base URL (for proxies)
    # Leave empty to use default (https://api.anthropic.com)
    # anthropic_base_url: "https://your-proxy.example.com"

    # For OpenAI
    openai_api_key_file: "~/.openai-api-key"
    # openai_api_key: ""  # Not recommended - use file or env var

    # Optional: Custom OpenAI API base URL (for proxies)
    # Leave empty to use default (https://api.openai.com)
    # openai_base_url: "https://your-proxy.example.com"

    # For Gemini
    gemini_api_key_file: "~/.gemini-api-key"
    # gemini_api_key: ""  # Not recommended - use file or env var

    # Optional: Custom Gemini API base URL (for proxies)
    # Leave empty to use default
    # (https://generativelanguage.googleapis.com)
    # gemini_base_url: "https://your-proxy.example.com"

    # For Ollama
    ollama_url: "http://localhost:11434"

    # LLM generation settings
    max_tokens: 4096

# ============================================================================
# KNOWLEDGEBASE CONFIGURATION
# ============================================================================
# Enable semantic search over pre-built documentation databases
# Provides the search_knowledgebase tool for querying PostgreSQL and pgEdge
# documentation
knowledgebase:
    # Enable knowledgebase search
    # Default: false
    enabled: true

    # Path to knowledgebase SQLite database
    # Default: ""
    database_path: "./kb.db"

    # Embedding provider for knowledgebase similarity search
    # IMPORTANT: This is INDEPENDENT from the embedding.provider setting above.
    # You can use different providers for semantic search vs. generate_embeddings tool.
    # Must match the provider used to build the knowledgebase
    # Options: "voyage", "openai", "gemini", or "ollama"
    # Default: ollama
    embedding_provider: "voyage"

    # Embedding model (provider-specific)
    # Must match the model used to build the knowledgebase
    # Default: nomic-embed-text (ollama), text-embedding-3-small (openai),
    #          voyage-3 (voyage), gemini-embedding-001 (gemini)
    embedding_model: "voyage-3"

    # API Key Configuration (INDEPENDENT from embedding and LLM sections)
    # Priority: Environment variables > API key files > Direct config values
    #
    # Environment variables:
    #   - PGEDGE_KB_VOYAGE_API_KEY or VOYAGE_API_KEY
    #   - PGEDGE_KB_OPENAI_API_KEY or OPENAI_API_KEY
    #   - PGEDGE_KB_GEMINI_API_KEY or GEMINI_API_KEY
    #   - PGEDGE_KB_OLLAMA_URL

    # Option 1: API key files (RECOMMENDED)
    embedding_voyage_api_key_file: "~/.voyage-api-key"  # For Voyage AI
    # embedding_openai_api_key_file: "~/.openai-api-key"  # For OpenAI
    # embedding_gemini_api_key_file: "~/.gemini-api-key"  # For Gemini

    # Option 2: Direct API keys (NOT RECOMMENDED)
    # embedding_voyage_api_key: ""  # Leave empty - use env var or file instead
    # embedding_openai_api_key: ""  # Leave empty - use env var or file instead
    # embedding_gemini_api_key: ""  # Leave empty - use env var or file instead

    # Optional: Custom base URLs for API proxies
    # embedding_voyage_base_url: "https://your-proxy.example.com/v1/embeddings"
    # embedding_openai_base_url: "https://your-proxy.example.com/v1"
    # embedding_gemini_base_url: "https://your-proxy.example.com"

    # For Ollama (local)
    embedding_ollama_url: "http://localhost:11434"

# ============================================================================
# BUILT-IN FEATURES CONFIGURATION
# ============================================================================
# Enable or disable built-in tools, resources, and prompts.
# All features are enabled by default. Set to false to disable.
# Disabled features are not advertised to the LLM and cannot be used.
# Note: read_resource tool is always enabled (required for resource listing)
# Note: These settings are only configurable via config file, not environment
#       variables.
builtins:
    # -------------------------
    # Tools
    # -------------------------
    tools:
        # Execute SQL queries against the database
        # Default: true
        query_database: true

        # Get detailed schema information (tables, columns, constraints)
        # Default: true
        get_schema_info: true

        # Vector similarity search using pgvector
        # Default: true
        similarity_search: true

        # Execute EXPLAIN ANALYZE on queries
        # Default: true
        execute_explain: true

        # Generate text embeddings (requires embedding.enabled: true)
        # Default: true
        generate_embedding: true

        # Search the documentation knowledgebase (requires knowledgebase.enabled: true)
        # Default: true
        search_knowledgebase: true

        # Count rows in database tables
        # Default: true
        count_rows: true

        # Allow LLM to list and switch database connections
        # Default: false (disabled for security)
        # When enabled, provides list_database_connections and
        # select_database_connection tools
        # Use allow_llm_switching on individual databases to exclude them
        llm_connection_selection: false

    # -------------------------
    # Resources
    # -------------------------
    resources:
        # pg://system_info - PostgreSQL version and system information
        # Default: true
        system_info: true

    # -------------------------
    # Prompts
    # -------------------------
    prompts:
        # explore-database - Systematic database exploration workflow
        # Default: true
        explore_database: true

        # setup-semantic-search - Guided semantic search setup
        # Default: true
        setup_semantic_search: true

        # diagnose-query-issue - Query troubleshooting workflow
        # Default: true
        diagnose_query_issue: true

        # design-schema - Schema design guidance
        # Default: true
        design_schema: true

# ============================================================================
# CUSTOM DEFINITIONS
# ============================================================================
# Path to custom prompts and resources definition file
# Default: "" (no custom definitions)
custom_definitions_path: ""

# ============================================================================
# API KEY CONFIGURATION NOTES
# ============================================================================
# API keys can be configured in three ways (priority order):
#
# 1. Environment variables (HIGHEST PRIORITY):
#    Embedding tool (generate_embeddings):
#      - PGEDGE_OPENAI_API_KEY or OPENAI_API_KEY
#      - PGEDGE_VOYAGE_API_KEY or VOYAGE_API_KEY
#      - PGEDGE_GEMINI_API_KEY or GEMINI_API_KEY
#      - PGEDGE_OLLAMA_URL
#    LLM proxy (web client):
#      - PGEDGE_ANTHROPIC_API_KEY or ANTHROPIC_API_KEY
#      - PGEDGE_OPENAI_API_KEY or OPENAI_API_KEY
#      - PGEDGE_GEMINI_API_KEY or GEMINI_API_KEY
#    Knowledgebase search (INDEPENDENT):
#      - PGEDGE_KB_VOYAGE_API_KEY or VOYAGE_API_KEY
#      - PGEDGE_KB_OPENAI_API_KEY or OPENAI_API_KEY
#      - PGEDGE_KB_GEMINI_API_KEY or GEMINI_API_KEY
#      - PGEDGE_KB_OLLAMA_URL
#
# 2. API key files (RECOMMENDED):
#    - Store API keys in files with appropriate permissions
#    - Example: echo "sk-..." > ~/.openai-api-key && chmod 600 ~/.openai-api-key
#    - Supports ~ expansion for home directory
#
# 3. Direct configuration values (NOT RECOMMENDED):
#    - Store keys directly in this config file
#    - Less secure than environment variables or key files
#
# ============================================================================
# CUSTOM BASE URL CONFIGURATION (for API proxies)
# ============================================================================
# Custom base URLs allow routing API traffic through proxies. This is useful
# for enterprise deployments with security/compliance requirements.
#
# Environment variables:
#   LLM providers:
#     - PGEDGE_ANTHROPIC_BASE_URL (default: https://api.anthropic.com)
#     - PGEDGE_OPENAI_BASE_URL (default: https://api.openai.com)
#     - PGEDGE_GEMINI_BASE_URL
#       (default: https://generativelanguage.googleapis.com)
#   Embedding providers:
#     - PGEDGE_VOYAGE_BASE_URL (default: https://api.voyageai.com/v1/embeddings)
#     - PGEDGE_OPENAI_EMBEDDING_BASE_URL (default: https://api.openai.com/v1)
#     - PGEDGE_GEMINI_EMBEDDING_BASE_URL
#       (default: https://generativelanguage.googleapis.com)
#   Knowledgebase embedding:
#     - PGEDGE_KB_VOYAGE_BASE_URL
#     - PGEDGE_KB_OPENAI_BASE_URL
#     - PGEDGE_KB_GEMINI_BASE_URL
#
# Leave empty to use the default provider URLs.
```