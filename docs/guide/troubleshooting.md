# Troubleshooting Guide

Before seeking additional help, confirm that the following items are
installed and configured correctly:

- PostgreSQL is running on the system.
- You can connect to the Postgres server with psql using the expected
  connection string.
- The database connection is configured at server startup using
  environment variables, a config file, or command-line flags.
- The path to the binary is absolute and not relative.
- Claude Desktop has been restarted after any configuration changes.
- You have checked the Claude Desktop logs for errors.
- The server logs show the `Starting stdio server loop...` message.
- The database has at least one user table.
- Your user has permissions to read the `pg_catalog` schema.

If you are still experiencing issues after trying the solutions on this
page, you should follow these steps to gather diagnostic information:

- Check the logs with timestamps and error messages to understand what
  is failing.
- Test the database connection independently using psql or another
  tool.
- Verify that all environment variables are set correctly in your
  configuration.
- Try running the test script using the command `./test-connection.sh`.
- Check the PostgreSQL logs for connection attempts and errors.

The following sections address common problems, sorted by related
topics.

## Troubleshooting Build Issues

When building and deploying the MCP server and agent, you may encounter
several common issues. This section provides solutions that help you
check version requirements, port conflicts, database connectivity
problems, Docker networking, and certificate validation.

### Checking Go Version Requirements

The project requires Go version 1.26.11 or higher. If you're building from
source, you can check your Go version using the following command:

```bash
go version
```

### Resolving Dependency Issues

If you encounter dependency problems when building from source, you can
resolve them by updating and downloading the required modules. In the
following example, the commands tidy the module dependencies and
download all required packages.

```bash
go mod tidy
go mod download
```

### Removing Build Artifacts and Performing a Clean Build from Source

If the build fails or produces unexpected results, you can perform a
clean build. In the following example, the commands remove previous
build artifacts and rebuild the project from scratch.

```bash
make clean
make build
# or
go clean
go build -o bin/pgedge-postgres-mcp ./cmd/pgedge-pg-mcp-svr
```

### Port Already in Use

If the server fails to start because the port is already in use, you can
identify the process with the `lsof` command; the `lsof` command shows
which process is using the port so you can kill off the process, or use
a different port with the `-addr` flag.

```bash
lsof -i :8080
# Kill the process or use a different port with -addr
```

### Testing Failed Database Connections

If the database connection fails during the build or deployment process,
you can test the connection independently with a Postgres client. In the
following example, the `psql` command tests a direct connection to the
database, and the `env` command displays PostgreSQL-related environment
variables.

```bash
# Test connection directly
psql -h localhost -U postgres -d mydb -c "SELECT 1"

# Check environment variables
env | grep PG
```

### Testing a Failed Database Connection on Docker

If Docker containers cannot reach the host database, the connection
string may be the issue. The Docker connection string is operating
system-specific.

* On macOS and Windows, you should use `host.docker.internal` as the
  hostname.
* On Linux, you should use `172.17.0.1` or configure a Docker network
  bridge.

## Troubleshooting Configuration Issues

This section provides solutions for common configuration file issues.

### Verifying the Configuration File

If the configuration file is not loading properly, you can verify the
file exists and check permissions. In the following example, the `ls`
command checks for the configuration file, the server is started with an
explicit path, and the `chmod` command verifies that the file has the
correct permissions.

```bash
# Check if config file exists
ls -la bin/postgres-mcp.yaml

# Use explicit path
./bin/pgedge-postgres-mcp -config /full/path/to/config.yaml

# Check file permissions
chmod 600 bin/postgres-mcp.yaml  # Should be readable
```

### Method not found

This error indicates that an unknown MCP method was called. The
following issues may cause this error:

- The method name is unknown to the server.
- The protocol version may not be compatible with the server
  version.
- You should update the server if you are using an old version.

## Troubleshooting Database Connection Issues

Database connection problems are a common cause of server exits. If you
have a connection issue, you should check the log files for connection
errors.

### Failed to connect to database: authentication failed

This error indicates that authentication to the database failed. The
following issues may cause this error:

- The username or password in the connection string is incorrect.
- The `pg_hba.conf` file has authentication rules that prevent the
  connection.
- You should try a different authentication method such as trust, md5,
  or scram-sha-256.

### Failed to connect to database: database does not exist

This error indicates that the specified database does not exist. The
following issues may cause this error:

- The database name in the connection string is wrong.
- The database has not been created yet.
- You can check the available databases using the command `psql -l`.

### Failed to connect to database: connection refused

This error indicates that the database connection was refused. The
following issues may cause this error:

- PostgreSQL is not running on the target system.
- The host or port in the connection string is incorrect.
- A firewall is blocking the connection to the database.

If you see an error message like `[pgedge-postgres-mcp] ERROR: Failed to
connect to database: ...`, you should investigate the following issues:

**Test the PostgreSQL Connection Directly**

You can verify that the connection string works by testing the
connection with psql. In the following example, the `psql` commands test
the connection using the full connection string.

```bash
# Using psql
psql "postgres://username:password@localhost:5432/database"

# Or test connection string directly
psql "postgres://user:pass@localhost:5432/db?sslmode=disable"
```

**Verify the Connection String Format**

The connection string must follow the correct PostgreSQL format. In the
following example, the comments show the correct format and provide
sample connection strings for different authentication scenarios.

```bash
# Correct format:
postgres://username:password@host:port/database?sslmode=disable

# Examples:
postgres://postgres:mypassword@localhost:5432/mydb?sslmode=disable
postgres://user@localhost/dbname?sslmode=disable  # local trusted
auth
```

**Check for common connection string issues**

The following items are common problems with connection strings:

- The `?sslmode=disable` parameter is missing for local development.
- The port is wrong; the default PostgreSQL port is 5432.
- The database name is incorrect.
- The username or password is invalid.
- The database is not running.

**Verify that PostgreSQL is running**

You can check if the PostgreSQL service is running on your system. In
the following example, the commands check the service status on macOS
using Homebrew, on Linux using systemd, and verify that port 5432 is
listening.

```bash
# macOS (Homebrew)
brew services list | grep postgresql

# Linux (systemd)
systemctl status postgresql

# Check if port 5432 is listening
lsof -i :5432
# or
netstat -an | grep 5432
```

### Verify the Existence of Required Environment Variables

If environment variables are missing, the server may fail to start or
lack some functionality. The following environment variables are
required depending on your configuration:

- The database connection variables, such as `PGEDGE_DB_HOST` and
  `PGEDGE_DB_USER`, are required unless a configuration file supplies
  the connection.
- An embedding provider key, such as `PGEDGE_OPENAI_API_KEY`, or an
  Ollama URL in `PGEDGE_OLLAMA_URL`, is required only when embedding
  generation is enabled.

You should check your MCP configuration file to ensure the environment
variables are set correctly. On macOS, the configuration file is located
at `~/Library/Application Support/Claude/claude_desktop_config.json`. In
the following example, the JSON configuration shows how to set the
database connection and specify the server command using an absolute
path.

```json
{
  "mcpServers": {
    "pgedge": {
      "command": "/absolute/path/to/bin/pgedge-postgres-mcp",
      "env": {
        "PGEDGE_DB_HOST": "localhost",
        "PGEDGE_DB_USER": "postgres"
      }
    }
  }
}
```

When configuring the environment, keep the following points in mind:

- You must use absolute paths; relative paths and the `~` shortcut are
  not supported.
- You should check for typos in environment variable names.
- You must restart Claude Desktop after making configuration changes.
- Database connections are configured at server startup via environment
  variables, a config file, or command-line flags.

### Database Metadata Loading Issues

If the server fails to load database metadata, you should check the logs
for error messages. An error message like `[pgedge-postgres-mcp] ERROR:
Failed to load database metadata: ...` indicates a metadata loading
problem.

You should verify the following items to resolve metadata loading
issues:

**Check Database Permissions**

Your user account needs permission to read the system catalogs. In the
following example, SQL queries test whether you can read from the
`pg_class` and `pg_namespace` system tables.

```sql
-- Your user needs permission to read system catalogs
SELECT * FROM pg_class LIMIT 1;
SELECT * FROM pg_namespace LIMIT 1;
```

**Verify that the Database has Tables**

If your database is empty and contains no user tables, the server will
still start but will not have any metadata. This behavior is expected;
you will need to add tables to the database before the metadata becomes
available. Create the user tables in non-system schemas.

You can use the following SQL query to retrieve a list of tables from
non-system schemas:

```sql
-- Check for tables in non-system schemas
SELECT schemaname, tablename
FROM pg_tables
WHERE schemaname NOT IN ('pg_catalog', 'information_schema');
```

## Troubleshooting Authentication Errors

This section describes common authentication error responses and their
solutions.

### OAuth Sign-in Fails with Invalid Username or Password

If the server's sign-in page reports "Invalid username or password",
the credentials do not match an enabled user. The page shows the same
message for an unknown username and for a disabled account. A disabled
account includes one locked after too many failed sign-in attempts; the
page does not reveal which case applies. If the credentials are
correct, ask an administrator to check whether the account is disabled.
An administrator can re-enable the account with the `-enable-user`
command.

### Server Won't Start with Authentication Enabled

If authentication is enabled but no token file exists, the server will
not start. In the following example, you can either create a token file
or disable authentication temporarily.

```bash
# Option 1: Create a token file
./bin/pgedge-postgres-mcp -add-token

# Option 2: Disable auth temporarily
./bin/pgedge-postgres-mcp -http -no-auth
```

### SSL Certificate Issues

If you encounter SSL certificate errors during connection, you should
verify that the certificate matches the key. In the following example,
the `openssl` commands generate an MD5 hash for both the certificate and
the key; those hashes should match. The second command checks the
certificate expiration date.

```bash
# Verify certificate matches key
openssl x509 -noout -modulus -in server.crt | openssl md5
openssl rsa -noout -modulus -in server.key | openssl md5
# Both should match

# Check expiration
openssl x509 -in server.crt -noout -dates
```

## Troubleshooting Token Management

This section addresses issues related to authentication tokens and token
file management.

### Token Authentication Fails

If token authentication fails, you should verify that the token file
exists, has the correct permissions, and is valid. In the following
example, the commands check the token file permissions, list available
tokens, and identify expired tokens.

```bash
# Check token file exists and has correct permissions
ls -la postgres-mcp-tokens.yaml  # Should show -rw------- (600)

# List tokens to verify token exists
./bin/pgedge-postgres-mcp -list-tokens

# Check for expired tokens
./bin/pgedge-postgres-mcp -list-tokens | grep "Status: Expired"
```

### Token File Not Found

If the server cannot find the token file, you will see an error message
indicating the file path and suggesting solutions. In the following
example, the error message shows the expected token file path and
provides commands to create a token or disable authentication.

```bash
# Error message:
ERROR: Token file not found: /path/to/postgres-mcp-tokens.yaml
Create tokens with: ./pgedge-postgres-mcp -add-token
Or disable authentication with: -no-auth
```

You can create a new token file with the following command:

```bash
# Create first token
./bin/pgedge-postgres-mcp -add-token
```

### Expired Token

If an API token or an OAuth access token has expired, the server
returns HTTP status 401. In the following example, the JSON response
shows the error message.

```json
{
  "error": "Invalid or unknown token"
}
```

Create a new API token with the `-add-token` command; an MCP client
that uses OAuth obtains a new access token by signing in again.

### Cannot Remove Token

If you cannot remove a token because the hash is not found, you need to
use at least 8 characters of the hash. In the following example, the
commands list the available tokens to get the full hash, then remove the
token using at least 8 characters from the hash.

```bash
# Error: Token not found
# Solution: Use at least 8 characters of the hash
./bin/pgedge-postgres-mcp -list-tokens  # Get the hash
./bin/pgedge-postgres-mcp -remove-token b3f805a4  # Use 8+ chars
```


## Troubleshooting SQL Generation Issues

The following symptoms indicate issues with SQL generation:

- A query returns wrong results that do not match your expectations.
- The generated SQL does not match your expectations or intent.
- The generated SQL contains syntax errors.

Claude can help by displaying the generated SQL to help diagnose
unexpected results; include a request for the SQL with your query
request:

```
"Show me users created today and display the SQL query"
```

If you find your queries are taking too long:

1. Check and refresh database indexes.
2. Use read replicas when performing analytics.
3. Limit result sets to a finite set: `Show me top 100 users`

Use the following solutions to improve SQL generation quality:

**Add Database Comments to Improve SQL Generation**

The quality of generated SQL depends heavily on the presence of schema
comments. In the following example, the SQL commands add comments to a
table and a column to provide context for the LLM.

```sql
COMMENT ON TABLE customers IS 'Customer accounts and contact information';
COMMENT ON COLUMN customers.status IS 'Account status: active,
    inactive, or suspended';
```

You can see more examples of effective comments in the
`example_comments.sql` file.

**Check the Schema Information**

You can ask Claude to show you the database schema by sending the
message "Show me the database schema". This command will reveal what
information the LLM has about your database structure.

**Be More Specific in your Queries**

Vague requests may produce incorrect results. Instead of asking "Show me
recent data", you should try a more specific request like "Show me all
orders from the last 7 days ordered by date".

**Review the Generated SQL and Provide Feedback**

The response includes the generated SQL query. If the SQL is wrong, you
have several options:

- You can provide feedback in your next message to refine the query.
- You can add more schema comments to provide additional context.
- You can rephrase your question to be more specific.

## Troubleshooting Knowledgebase Issues

Common Knowledgebase issues and their solutions are listed below.

### No Results Found

**Cause**: Query may be too specific or use terminology not in the
documentation.

**Solution**: Try broader search terms or rephrase the query.

### Wrong Project Results

**Cause**: Not filtering by project name.

**Solution**: Add `project_name` parameter to filter results.

### Embedding Provider Mismatch

**Cause**: Server embedding provider differs from the one used to build the
database.

**Solution**: Configure the server to use the same embedding provider. The
database contains embeddings from multiple providers - the server will
automatically use the one that matches its configuration.

### Knowledgebase Not Available

**Cause**: Knowledgebase not enabled in configuration or database file
missing.

**Solution**: Check server configuration and verify `database_path` points
to a valid knowledgebase database file.

## Troubleshooting Custom Definitions

Common issues and their solutions are listed below.

### File Not Loading

If the server logs an error about a missing file, check that the:

- File path is absolute or relative to server working directory.
- File exists and is readable.
- File extension is `.json`, `.yaml`, or `.yml`.

### Validation Errors

If the server exits with validation error:

- Check the error message for a specific issue.
- Verify all required fields are present.
- Ensure names/URIs are unique.
- Confirm template placeholders reference defined arguments.

### SQL Errors

If a resource returns SQL error:

- Test the query directly in psql.
- Check table and column names.
- Verify the user has necessary permissions.
- Ensure query syntax is valid for your PostgreSQL version.

### Template Not Interpolating

If you are seeing a literal `{{arg_name}}` in output:

- Verify the argument is declared in `arguments` section.
- Check the argument name matches exactly (case-sensitive).
- Ensure you passed the argument when calling the prompt.



## Troubleshooting Tool Issues

This section provides solutions for issues where the server connects but
the tools do not appear in the Claude interface. Look for the following
symptoms:

- The server connects but the tools do not appear in the Claude UI.
- The `query_database` or `get_schema_info` tools are not available.

You should try the following solutions to resolve this issue:

**Verify that the Server is Connected**

You should check the Claude Desktop logs for connection status. Look for
a message like `[pgedge] [info] Server started and connected
successfully` to confirm the connection.

**Restart Claude Desktop**

Changes to the MCP configuration require a full restart of the
application. You should quit Claude Desktop completely rather than just
closing the window, then reopen the application.

**Check the MCP Configuration Syntax**

The configuration file must be valid JSON. A parse error indicates that
the JSON in a request is invalid. You should check the Claude Desktop
logs to see the actual request that was sent to the server.

In the following example, the JSON configuration shows the required
format with the server command and environment variables.

```json
{
    "mcpServers": {
        "pgedge": {
            "command": "/full/path/to/bin/pgedge-postgres-mcp",
            "env": {
                "PGEDGE_DB_HOST": "localhost"
            }
        }
    }
}
```

You should verify the following items in your configuration:

- The configuration must be valid JSON; you can use a JSON validator to check.
- There should be no trailing commas in the JSON structure.
- All strings must be quoted properly.

**Test the Server Manually**

You can test the server manually to verify that the tools are available.
In the following example, the commands configure the database
connection and send a JSON-RPC request to list available tools.

```bash
# Configure database connection via environment variables or config file
# before running
echo '{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}' | \
    ./bin/pgedge-postgres-mcp
```



## Troubleshooting Embedding Generation Issues

This section addresses problems with the embedding generation feature.
The following symptoms indicate issues with embedding generation:

- The `generate_embedding` tool is not available.
- Embedding generation returns errors when called.
- You receive rate limit errors from the embedding provider.
- You are experiencing high embedding API costs.

### Embedding Generation Not Enabled

If you see the error "Embedding generation is not enabled", you need to
enable the feature in the configuration file. In the following example,
the YAML configuration enables embedding generation and specifies the
provider and model.

```yaml
embedding:
  enabled: true
  provider: "ollama"  # or "voyage", "openai", or "gemini"
  model: "nomic-embed-text"
```

### Ollama Connection Issues

If you see the error "Failed to connect to Ollama", you should verify
that Ollama is running and the model is available. In the following
example, the commands check if Ollama is running, start the service if
needed, and pull the embedding model.

```bash
# Verify Ollama is running
curl http://localhost:11434/api/tags

# Start Ollama if not running
ollama serve

# Pull embedding model if needed
ollama pull nomic-embed-text
```

### Embedding Provider Rate Limit Errors

If you see the error "API error 429: rate_limit_error", you are
exceeding the API rate limits. You can resolve this issue in several
ways:

**Check your API usage.** You should review your rate limits and
current usage levels in your embedding provider's console.

**Switch to Ollama for development.** Ollama provides free local
embeddings with no rate limits. In the following example, the YAML
configuration switches the embedding provider to Ollama.

```yaml
embedding:
  enabled: true
  provider: "ollama"  # Free, local, no rate limits
  model: "nomic-embed-text"
  ollama_url: "http://localhost:11434"
```

### Invalid API Key

If you see the error "API request failed with status 401", the API key
is invalid or missing. You should verify that the API key is correct and
properly configured.

You can set the API key using an environment variable as shown in the
following example:

```bash
export PGEDGE_OPENAI_API_KEY="your-openai-api-key-here"
```

You can also set the API key in the configuration file as shown in the
following example:

```yaml
embedding:
  openai_api_key: "your-openai-api-key-here"
```

### Model Not Found

If you see the Ollama error "Model not found", you need to pull the
required model. In the following example, the commands list available
models and pull the required embedding model.

```bash
# List available models
ollama list

# Pull the required model
ollama pull nomic-embed-text
```

If you see the Voyage AI error "Unknown model", you should check the
model name in your configuration. The following models are supported:

- The `voyage-3-lite` model provides 512 dimensions.
- The `voyage-3` model provides 1024 dimensions.
- The `voyage-2` model provides 1024 dimensions.
- The `voyage-2-lite` model provides 1024 dimensions.

### Dimension Mismatch in Semantic Search

If you see the error "Query vector dimensions (768) don't match column dimensions (1536)", you are using different embedding models for document storage and query generation. You should use the same embedding model and dimensions for both operations.

You should check your document embeddings dimensions first. In the following example, the YAML configuration specifies the Ollama provider with the nomic-embed-text model that produces 768 dimensions.

```yaml
# Match the model used for your documents
embedding:
  enabled: true
  provider: "ollama"
  model: "nomic-embed-text"  # 768 dimensions
```

## Troubleshooting Prompt Issues

### Prompt not found

**Error**: `prompt "prompt-name" not found. Available prompts: [...]`

**Solutions**:

* Check the prompt name against the list in the error message, or send
  a `prompts/list` request.
* Check for typos in the prompt name.
* Check whether the prompt is disabled in the `builtins.prompts`
  configuration.

### Rate limit reached for

**Error**: "Rate limit reached for ..."

**Solutions**:

* Wait 60 seconds before retrying.
* Use more targeted queries with WHERE clauses.
* Reduce `max_output_tokens` in similarity_search.
* Use `limit` parameter in queries.
