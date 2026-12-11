# Client Examples

This guide provides complete, runnable client examples in
Python and JavaScript for the pgEdge Postgres MCP Server.

## Overview

The MCP server exposes a JSON-RPC 2.0 API over HTTP. All
tool calls use `POST /mcp/v1` with `method: "tools/call"`.
The server requires a Bearer token in the `Authorization`
header for authenticated requests. These examples use an API
token, which an administrator creates with the `-add-token`
command; see [Authentication](../guide/authentication.md).

For interactive use, an AI agent such as
[Claude Code](https://docs.anthropic.com/en/docs/claude-code)
connects to the server without any custom code; see the
[Quick Start](../guide/quickstart.md).

Each request follows the JSON-RPC 2.0 envelope format.
The following fields are required in every request:

- The `jsonrpc` field must contain the string `"2.0"`.
- The `id` field must contain a unique request identifier.
- The `method` field specifies the MCP method to invoke.
- The `params` field contains the tool name and arguments.

In the following example, a `tools/call` request executes
the `query_database` tool:

```json
{
    "jsonrpc": "2.0",
    "id": 1,
    "method": "tools/call",
    "params": {
        "name": "query_database",
        "arguments": {
            "query": "SELECT version()"
        }
    }
}
```

The server returns results in the MCP content format. In
the following example, the response contains a text result:

```json
{
    "jsonrpc": "2.0",
    "id": 1,
    "result": {
        "content": [
            {
                "type": "text",
                "text": "PostgreSQL 17.0 on x86_64"
            }
        ]
    }
}
```

## Python Client

This section provides a complete Python client class and
usage examples for the MCP server.

### Prerequisites

The Python client requires the `requests` library. In the
following command, `pip` installs the dependency:

```bash
pip install requests
```

### Complete Client Class

The following class encapsulates tool invocation and the
Bearer token header. The class handles JSON-RPC formatting
automatically.

```python
import requests
import json


class PgEdgeMCPClient:
    """Client for the pgEdge Postgres MCP Server."""

    def __init__(self, base_url, token):
        self.base_url = base_url
        self.token = token
        self._request_id = 0

    def _next_id(self):
        self._request_id += 1
        return self._request_id

    def _headers(self):
        return {
            "Content-Type": "application/json",
            "Authorization": f"Bearer {self.token}"
        }

    def call_tool(self, tool_name, arguments=None):
        """Call an MCP tool and return the result."""
        if arguments is None:
            arguments = {}

        response = requests.post(
            f"{self.base_url}/mcp/v1",
            headers=self._headers(),
            json={
                "jsonrpc": "2.0",
                "id": self._next_id(),
                "method": "tools/call",
                "params": {
                    "name": tool_name,
                    "arguments": arguments
                }
            }
        )

        if response.status_code == 401:
            raise Exception(
                "Unauthorized: invalid or expired token"
            )

        response.raise_for_status()
        result = response.json()

        if "error" in result:
            raise Exception(
                f"Tool error: {result['error']}"
            )

        text = result["result"]["content"][0]["text"]
        if result["result"].get("isError"):
            raise Exception(f"Tool error: {text}")
        return text

    def query_database(self, query):
        """Execute a SQL query."""
        return self.call_tool(
            "query_database", {"query": query}
        )

    def get_schema(
        self, schema_name=None, table_name=None
    ):
        """Retrieve database schema information."""
        args = {}
        if schema_name:
            args["schema_name"] = schema_name
        if table_name:
            args["table_name"] = table_name
        return self.call_tool(
            "get_schema_info", args
        )

    def list_databases(self):
        """List databases available for switching."""
        return json.loads(self.call_tool(
            "list_database_connections"
        ))

    def select_database(self, name):
        """Switch to a different database."""
        return json.loads(self.call_tool(
            "select_database_connection",
            {"name": name}
        ))

    def search_knowledgebase(
        self, query, project_names=None, top_n=5
    ):
        """Search the documentation knowledgebase."""
        args = {"query": query, "top_n": top_n}
        if project_names:
            args["project_names"] = project_names
        return self.call_tool(
            "search_knowledgebase", args
        )
```

### Creating a Client

The client sends the API token with every request. The
server returns a `401` status code when the token is
invalid or has expired.

In the following example, the script creates a client with
an API token and runs a query:

```python
client = PgEdgeMCPClient(
    "http://localhost:8080", "your-api-token-here"
)
print(client.query_database("SELECT version()"))
```

### Schema Retrieval

The `get_schema_info` tool retrieves database structure
information. The tool supports compact and detailed modes.

In the following example, the client retrieves a compact
overview of all schemas:

```python
schema = client.call_tool(
    "get_schema_info", {"compact": True}
)
print(schema)
```

In the following example, the client retrieves detailed
column information for a specific table:

```python
users = client.get_schema("public", "users")
print(users)
```

### Parsing TSV Results

The `query_database` and `get_schema_info` tools return
results in TSV (tab-separated values) format. The following
helper function parses TSV text into a list of
dictionaries.

In the following example, the `parse_tsv` function converts
raw TSV output into structured Python objects:

```python
def parse_tsv(tsv_text):
    """Parse TSV results into a list of dicts."""
    lines = tsv_text.strip().split("\n")
    data_lines = [
        line for line in lines
        if "\t" in line
    ]
    if not data_lines:
        return []
    headers = data_lines[0].split("\t")
    rows = []
    for line in data_lines[1:]:
        values = line.split("\t")
        rows.append(
            dict(zip(headers, values))
        )
    return rows


result = client.query_database(
    "SELECT id, name FROM users LIMIT 5"
)
rows = parse_tsv(result)
for row in rows:
    print(f"User: {row.get('name', 'N/A')}")
```

### Query Execution with Error Handling

The client should handle HTTP errors and tool errors. The
server returns a `401` status code when the token is
invalid or expired; a new token from an administrator
resolves the error.

In the following example, the client catches an HTTP error
and reports a failed query:

```python
try:
    result = client.query_database(
        "SELECT * FROM users LIMIT 10"
    )
    print(result)
except requests.exceptions.HTTPError as e:
    print(f"HTTP error: {e.response.status_code}")
except Exception as e:
    print(f"Query failed: {e}")
```

### Database Switching

The `list_database_connections` and
`select_database_connection` tools list and switch
databases. The server offers both tools only when the
`builtins.tools.llm_connection_selection` option is
enabled. A token bound to one database cannot switch to
another database.

In the following example, the client lists the databases
available for switching and switches to a different
database:

```python
databases = client.list_databases()
print(f"Current: {databases['current']}")
for db in databases["databases"]:
    print(f"  - {db['name']} ({db['host']})")

result = client.select_database("staging")
print(f"Switched to: {result['current']}")
```

The `list_database_connections` tool returns a JSON object
with the following structure:

```json
{
    "databases": [
        {
            "name": "production",
            "database": "myapp",
            "host": "localhost",
            "port": 5432,
            "allow_writes": false,
            "status": "connected"
        },
        {
            "name": "staging",
            "database": "myapp_staging",
            "host": "staging.example.com",
            "port": 5432,
            "allow_writes": false,
            "status": "unavailable"
        }
    ],
    "current": "production"
}
```

### Knowledgebase Search

The `search_knowledgebase` tool searches pre-built
documentation for relevant information. The tool supports
filtering by project name and version.

In the following example, the client searches for
PostgreSQL documentation about window functions:

```python
results = client.search_knowledgebase(
    "window functions",
    project_names=["PostgreSQL"]
)
print(results)
```

## JavaScript Client

This section provides a complete JavaScript client class
that uses the Fetch API with `async`/`await` syntax.

### Complete Client Class

The following class handles the Bearer token header, tool
calls, and database operations. The class works in both Node.js and
browser environments.

```javascript
class PgEdgeMCPClient {
    constructor(baseUrl, token) {
        this.baseUrl = baseUrl;
        this.token = token;
        this.requestId = 0;
    }

    _nextId() {
        return ++this.requestId;
    }

    _headers() {
        return {
            "Content-Type": "application/json",
            "Authorization": `Bearer ${this.token}`
        };
    }

    async callTool(toolName, args = {}) {
        const response = await fetch(
            `${this.baseUrl}/mcp/v1`,
            {
                method: "POST",
                headers: this._headers(),
                body: JSON.stringify({
                    jsonrpc: "2.0",
                    id: this._nextId(),
                    method: "tools/call",
                    params: {
                        name: toolName,
                        arguments: args
                    }
                })
            }
        );

        if (response.status === 401) {
            throw new Error(
                "Unauthorized: invalid or expired token"
            );
        }

        if (!response.ok) {
            throw new Error(
                `Request failed: `
                + response.status
            );
        }

        const result = await response.json();
        if (result.error) {
            throw new Error(
                result.error.message
            );
        }

        const text = result.result.content[0].text;
        if (result.result.isError) {
            throw new Error(`Tool error: ${text}`);
        }
        return text;
    }

    async queryDatabase(query) {
        return this.callTool(
            "query_database", { query }
        );
    }

    async getSchema(schemaName, tableName) {
        const args = {};
        if (schemaName) {
            args.schema_name = schemaName;
        }
        if (tableName) {
            args.table_name = tableName;
        }
        return this.callTool(
            "get_schema_info", args
        );
    }

    async listDatabases() {
        return JSON.parse(await this.callTool(
            "list_database_connections"
        ));
    }

    async selectDatabase(name) {
        return JSON.parse(await this.callTool(
            "select_database_connection",
            { name }
        ));
    }

    async searchKnowledgebase(
        query, projectNames, topN = 5
    ) {
        const args = {
            query: query,
            top_n: topN
        };
        if (projectNames) {
            args.project_names = projectNames;
        }
        return this.callTool(
            "search_knowledgebase", args
        );
    }
}
```

### JavaScript Usage Examples

The following examples demonstrate common operations with
the JavaScript client. Each example uses `async`/`await`
syntax inside an async function.

In the following example, the client uses an API token and
executes a database query:

```javascript
async function main() {
    const client = new PgEdgeMCPClient(
        "http://localhost:8080",
        "your-api-token-here"
    );

    // Execute a SQL query
    const result = await client.queryDatabase(
        "SELECT id, name FROM users LIMIT 5"
    );
    console.log(result);

    // Retrieve schema information
    const schema = await client.getSchema(
        "public", "users"
    );
    console.log(schema);

    // List available databases
    const databases =
        await client.listDatabases();
    console.log(
        `Current: ${databases.current}`
    );

    // Switch to a different database
    const switched =
        await client.selectDatabase("staging");
    console.log(
        `Switched to: ${switched.current}`
    );

    // Search the knowledgebase
    const docs =
        await client.searchKnowledgebase(
            "window functions",
            ["PostgreSQL"]
        );
    console.log(docs);
}

main().catch(console.error);
```

### Parsing TSV Results in JavaScript

The following function parses TSV output into an array of
objects. The function skips non-TSV header lines that the
server may include before the tabular data.

In the following example, the `parseTsv` function converts
raw TSV text into structured JavaScript objects:

```javascript
function parseTsv(tsvText) {
    const lines = tsvText.trim().split("\n");
    const dataLines = lines.filter(
        line => line.includes("\t")
    );
    if (dataLines.length === 0) return [];

    const headers = dataLines[0].split("\t");
    return dataLines.slice(1).map(line => {
        const values = line.split("\t");
        const row = {};
        headers.forEach((header, index) => {
            row[header] = values[index] || "";
        });
        return row;
    });
}

// Usage with the client
async function queryAndParse(client) {
    const result = await client.queryDatabase(
        "SELECT id, name FROM users LIMIT 5"
    );
    const rows = parseTsv(result);
    for (const row of rows) {
        console.log(`User: ${row.name}`);
    }
}
```

### Error Handling with Retry

The following function wraps tool calls with retry logic
for transient failures. The function does not retry an
authentication failure, because a new token is needed.

In the following example, the `queryWithRetry` function
retries a failed query with exponential backoff:

```javascript
async function queryWithRetry(
    client, query, maxRetries = 3
) {
    for (let attempt = 0;
         attempt < maxRetries;
         attempt++) {
        try {
            return await client.queryDatabase(
                query
            );
        } catch (error) {
            if (error.message.includes(
                "Unauthorized"
            )) {
                throw error;
            }
            if (attempt < maxRetries - 1) {
                const delay = 2 ** attempt;
                await new Promise(
                    r => setTimeout(r,
                        delay * 1000)
                );
                continue;
            }
            throw error;
        }
    }
}
```

An API token expires only if the administrator created the
token with an expiry through the `-token-expiry` option.
The server reloads token files automatically when the file
changes.

## Error Handling Reference

The MCP server returns errors at two levels: HTTP status
codes and JSON-RPC error objects. This section documents
both error types.

### HTTP Status Codes

The server returns the following HTTP status codes:

- `401 Unauthorized` indicates a missing, invalid, or
  expired token. Obtain a new token to resolve this error.
- `400 Bad Request` indicates a malformed JSON-RPC
  payload. Verify the request format matches the spec.
- `404 Not Found` indicates the endpoint does not exist.
  Check that the URL path is correct.
- `500 Internal Error` indicates a server-side failure.
  Check the server logs for diagnostic details.

### JSON-RPC Error Codes

Tool calls may return JSON-RPC errors in the response body
instead of an HTTP error status. The following table lists
common JSON-RPC error codes:

| Code | Message | Cause |
|------|---------|-------|
| -32600 | Invalid Request | The JSON-RPC request is not valid. |
| -32601 | Method not found | The requested method does not exist. |
| -32602 | Invalid params | The tool parameters are missing or wrong. |
| -32603 | Internal error | The tool execution failed on the server. |

In the following example, a JSON-RPC error response
indicates that a tool was not found:

```json
{
    "jsonrpc": "2.0",
    "id": 1,
    "error": {
        "code": -32601,
        "message": "Method not found"
    }
}
```

### Tool Execution Errors

Tool-level errors appear inside the `result` content when
the tool itself fails. The MCP server wraps these errors
in the standard content format.

In the following example, a query tool returns an error
for an invalid SQL statement:

```json
{
    "jsonrpc": "2.0",
    "id": 3,
    "result": {
        "content": [
            {
                "type": "text",
                "text": "Error: relation \"nonexistent\" does not exist"
            }
        ],
        "isError": true
    }
}
```

## See Also

The following resources provide additional information
about the MCP server API and client development:

- The [API Reference](api-reference.md) documents all
  endpoints and response formats.
- The [Authentication Guide](../guide/authentication.md)
  explains token types and security configuration.
- The [MCP Protocol Reference](mcp-protocol.md) describes
  the protocol messages in detail.
- The [Tools Reference](../reference/tools.md) describes
  all available MCP tools and their parameters.
