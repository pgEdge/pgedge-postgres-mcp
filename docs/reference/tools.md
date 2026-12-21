# Using MCP Tools

The MCP server provides various tools that enable SQL database
interaction, advanced semantic search, embedding generation, resource
reading, and more. You can explicitly tell the LLM to invoke a
particular tool, but in most cases the LLM will select tooling based on
what it is trying to achieve and the descriptions of the tools within
the code.

The .yaml snippets on this page demonstrate configurations for each
tool; you can use the configurations in your configuration file or
environment variables (as appropriate) to specify tool behaviors.

You can disable an individual tool via the server configuration to
restrict what the LLM can access. See [Enabling/Disabling Built-in
Features](../guide/feature_config.md) for details.

When a tool is disabled:

* It is not advertised to the LLM in the `tools/list` response.
* Attempts to execute it return an error message.

!!! note

    The `read_resource` tool is always enabled as it's required to list
    resources.

The tools in the following sections are available through the MCP
server component.


## count_rows

The `count_rows` tool returns the number of rows in a table, with an
optional filter. It exists so that an agent can size a table before
querying it, rather than fetching rows to find out how many there are;
the response is a single number, which costs the LLM very few tokens.

**Use Cases**

* **Sizing a query**: Check how large a table is before choosing a
  `LIMIT` for `query_database`.
* **Verifying a filter**: Confirm that a condition matches the expected
  number of rows before acting on it.
* **Checking for data**: Establish that rows exist without transferring
  any of them.

**Parameters**

| Name | Required | Description |
|------|----------|-------------|
| `table` | Required | The name of the table to count rows in. |
| `schema` | Optional | The schema holding the table; defaults to `public`. |
| `where` | Optional | A filter condition, written without the `WHERE` keyword. |

The schema and table names are quoted before use, so a name that needs
quoting, or one chosen to look like SQL, is treated as an identifier
rather than as code.

The filter condition is different, because a condition has to reach the
database as SQL to be of any use. The server therefore screens it with
the same guard it applies to any caller-supplied SQL, rejecting the
constructs described in the [Security
Guide](../guide/security.md#read-only-protection). The count always runs in a
read-only transaction, so that screening applies even on a connection
that permits writes elsewhere.

The condition must also be a simple filter on the named table, so that a
count cannot answer questions about any other table. The server rejects
a subquery, and rejects a function call unless the function is one of a
small set of built-in string, numeric, date and conditional functions.
The permitted functions include `lower`, `upper`, `length`, `trim`,
`substring`, `coalesce`, `nullif`, `round`, `now`, `date_trunc`,
`extract`, and `to_char`. A schema-qualified or quoted function name is
always rejected; casts and type modifiers such as `::varchar(10)` remain
available. PostgreSQL also runs `(expression).name` as a call to the
function `name`, so the server rejects a name after `).` or `].`; this
also rejects a field selection such as `(composite_column).field`. Use
`query_database` for a condition that needs anything else.

**Examples**

In the following example, the `count_rows` tool counts every row in a
table:

```json
{
  "table": "orders"
}
```

The tool returns:

```text
Database: production

SQL Query:
SELECT COUNT(*) FROM "public"."orders"

Count: 15234
```

In the following example, the tool counts only the rows matching a
condition, in a named schema:

```json
{
  "table": "orders",
  "schema": "sales",
  "where": "status = 'pending'"
}
```

The tool returns:

```text
Database: production

SQL Query:
SELECT COUNT(*) FROM "sales"."orders" WHERE status = 'pending'

Count: 412
```


## execute_explain

The `execute_explain` tool executes `EXPLAIN ANALYZE` on a SQL query to
analyze query performance and execution plans.

**Use Cases**

* **Query Optimization**: Identify slow queries and bottlenecks.
* **Index Planning**: Determine which indexes would improve
  performance.
* **Understanding Execution**: Learn how PostgreSQL processes your
  queries.
* **Debugging**: Diagnose why queries are slower than expected.

!!! note "To Ensure Security"

    * The query must be a `SELECT` statement.
    * Queries are executed in read-only transactions.

**Parameters**

| Name | Required | Description |
|------|----------|-------------|
| `query` | Required | The `SELECT` query to analyze. |
| `analyze` | Optional | Run `EXPLAIN ANALYZE` for actual timing (default: `true`). |
| `buffers` | Optional | Include buffer usage statistics (default: `true`). |
| `format` | Optional | Output format - `text` or `json` (default: `text`). |

**Example**

In the following example, the `execute_explain` tool analyzes a query
that searches for users with specific email domains:

```json
{
  "query": "SELECT * FROM users WHERE email LIKE '%@example.com'",
  "analyze": true,
  "buffers": true,
  "format": "text"
}
```

`execute_explain` returns:

```
EXPLAIN ANALYZE Results
=======================

Query: SELECT * FROM users WHERE email LIKE '%@example.com'

Execution Plan:
---------------
Seq Scan on users  (cost=0.00..25.00 rows=6 width=540)
                   (actual time=0.015..0.089 rows=12 loops=1)
  Filter: (email ~~ '%@example.com'::text)
  Rows Removed by Filter: 988
  Buffers: shared hit=15
Planning Time: 0.085 ms
Execution Time: 0.112 ms

Analysis:
---------
- Sequential scan detected on 'users' table
- Consider adding an index if this query runs frequently
- Filter removed 988 rows - WHERE clause selectivity is low
```


## generate_embedding

The `generate_embedding` tool generates vector embeddings from text
using OpenAI, Voyage AI, Google Gemini (cloud), or Ollama (local). This
tool enables converting natural language queries into embedding vectors
for semantic search.

**Use Cases**

* **Semantic Search**: Generate query embeddings for vector similarity
  search.
* **RAG Systems**: Convert questions into embeddings to find relevant
  context.
* **Document Clustering**: Generate embeddings for grouping similar
  documents.
* **Content Recommendation**: Create embeddings for matching similar
  content.

!!! note

    * Your server configuration must enable embedding generation.
    * OpenAI requires a valid API key.
    * Voyage AI requires a valid API key.
    * Google Gemini requires a valid API key.
    * Ollama must be running with an embedding model installed.

Use the following syntax to enable the `generate_embedding` tool in
your server configuration file:

```yaml
embedding:
  enabled: true
  provider: "openai"  # Options: "openai", "voyage", "gemini", or "ollama"
  model: "text-embedding-3-small"
  openai_api_key: ""  # Set via OPENAI_API_KEY environment variable
```

**Parameters**

| Name | Required | Description |
|------|----------|-------------|
| `text` | Required | The text to convert into an embedding vector. |

The generate_embedding tool returns an error if:

* embedding generation is not enabled in configuration.
* the embedding provider is not accessible (Ollama not running, invalid
  API key).
* the `text` property is empty.
* the API request fails (rate limits, network issues).

**Supported Providers and Models**

OpenAI (Cloud):

* `text-embedding-3-small`: 1536 dimensions (recommended, compatible
  with most databases).
* `text-embedding-3-large`: 3072 dimensions (higher quality).
* `text-embedding-ada-002`: 1536 dimensions (legacy).

Voyage AI (Cloud):

* `voyage-3`: 1024 dimensions (recommended).
* `voyage-3-lite`: 512 dimensions (cost-effective).
* `voyage-2`: 1024 dimensions.
* `voyage-2-lite`: 1024 dimensions.

Google Gemini (Cloud):

* `gemini-embedding-001`: 3072 dimensions (recommended, the default).

Ollama (Local):

* `nomic-embed-text`: 768 dimensions (recommended).
* `mxbai-embed-large`: 1024 dimensions.
* `all-minilm`: 384 dimensions.

**Example**

In the following example, the `generate_embedding` tool converts a
query about vector similarity search into an embedding vector:

```json
{
  "text": "What is vector similarity search?"
}
```

The tool returns an embedding vector that can be used for semantic
search operations or stored in a pgvector column:

```
Generated Embedding:
Provider: ollama
Model: nomic-embed-text
Dimensions: 768
Text Length: 33 characters

Embedding Vector (first 10 dimensions):
[0.023, -0.145, 0.089, 0.234, -0.067, 0.178, -0.112, 0.045, 0.198,
-0.156, ...]

Full embedding vector returned with 768 dimensions.
```


## list_database_connections

The `list_database_connections` tool lists available database connections
that the LLM can switch between. This tool is disabled by default and
must be enabled in the server configuration.

**Use Cases**

* **Multi-Database Queries**: Discover available databases before
  querying across different data sources.
* **Database Selection**: Help users find the right database for their
  query.
* **Connection Overview**: Provide visibility into configured database
  connections and their current status.

!!! note

    This tool requires `llm_connection_selection: true` in the
    `builtins.tools` configuration section.

!!! warning "Connection details are returned verbatim"

    This tool and `select_database_connection` both report the `host`
    and `port` recorded in the server configuration, along with the
    full `hosts` array where multi-host failover is configured. These
    are returned exactly as an operator wrote them, so a private
    address that no client could reach, such as a Kubernetes pod IP or
    an internal VPC hostname, is disclosed to whoever can call the
    tool, and to the LLM behind it.

    This is a known exposure rather than an accident: a client that is
    permitted to choose between connections needs enough detail to tell
    them apart. Both tools are nevertheless disabled by default, and
    where the addresses are sensitive you can leave them that way, or
    exclude individual databases with `allow_llm_switching: false`.
    Other tools deliberately avoid the raw address and report the
    configured name instead.

**Configuration**

To enable this tool, add the following to your server configuration:

```yaml
builtins:
    tools:
        llm_connection_selection: true
```

Individual databases can be excluded from LLM switching using the
`allow_llm_switching` option:

```yaml
databases:
    - name: "production"
      host: "prod-db.example.com"
      database: "production"
      allow_llm_switching: false  # Hide from LLM
```

**Parameters**

This tool takes no parameters.

**Example**

In the following example, the `list_database_connections` tool returns
available databases:

```json
{}
```

The tool returns:

```json
{
  "databases": [
    {
      "name": "development",
      "database": "app_dev",
      "host": "localhost",
      "port": 5432,
      "allow_writes": true,
      "status": "connected"
    },
    {
      "name": "staging",
      "database": "app_staging",
      "host": "staging-db.example.com",
      "port": 5432,
      "allow_writes": false,
      "status": "unavailable"
    }
  ],
  "current": "development"
}
```

Databases with status `unavailable` are connected on demand when
selected using `select_database_connection`. The server attempts
the connection at that point and returns an error if the database
is still unreachable.


## select_database_connection

The `select_database_connection` tool switches to a different database
connection for subsequent queries. After switching, all database tools
(`query_database`, `get_schema_info`, etc.) operate on the newly
selected database.

**Use Cases**

* **Cross-Database Analysis**: Switch between databases to compare data.
* **Environment Navigation**: Move between development, staging, and
  other environments.
* **User-Directed Switching**: Allow users to request queries against
  specific databases.

!!! note

    This tool requires `llm_connection_selection: true` in the
    `builtins.tools` configuration section.

!!! warning

    After switching databases, the available schemas, tables, and
    permissions may change. Consider re-examining the schema using
    `get_schema_info` after switching.

!!! warning "Connection details are returned verbatim"

    As the example below shows, the response reports the configured
    `host`. See the note under `list_database_connections` for what that
    discloses.

**Configuration**

See the `list_database_connections` tool for configuration details.

**Parameters**

| Name | Required | Description |
|------|----------|-------------|
| `name` | Required | The database connection name (from `list_database_connections`). |

**Example**

In the following example, the `select_database_connection` tool switches
to the staging database:

```json
{
  "name": "staging"
}
```

The tool returns:

```json
{
  "success": true,
  "message": "Switched to database: staging",
  "current": "staging",
  "database": "app_staging",
  "host": "staging-db.example.com",
  "allow_writes": false
}
```


## get_schema_info

The `get_schema_info` tool is the primary tool for discovering database
tables and schema information. This tool retrieves detailed database
schema information including tables, views, columns, data types,
constraints, indexes, identity columns, default values, and comments
from `pg_description`.

**Use Cases**

* **Discover Tables**: Find what tables exist before querying.
* **Understand Relationships**: Use `fk_ref` to understand table joins.
* **Query Optimization**: Check `is_indexed` to write efficient
  queries.
* **Vector Search Setup**: Use `vector_tables_only` to find tables for
  `similarity_search`.

!!! note

    **ALWAYS** use this tool first when you need to know what tables
    exist in the database.


**Configuration**

You can optionally use the following properties when configuring `get_schema_info`:

| Name | Required | Description |
|------|----------|-------------|
| `schema_name` | Optional | Filter to a specific schema (e.g., `"public"`). |
| `table_name` | Optional | Filter to a specific table. Requires `schema_name` to also be provided. |
| `vector_tables_only` | Optional | If `true`, only return tables with pgvector columns. Reduces output significantly (default: `false`). |
| `compact` | Optional | If `true`, return table names only without column details. Use for quick overview (default: `false`). |
| `include_partitions` | Optional | If `true`, include child partition tables in the output. Child partitions are hidden by default; partitioned parent tables are always shown (default: `false`). |

With the following configuration, the `get_schema_info` tool retrieves
all schema information (returns summary if >10 tables).

```json
{}
```

With the following configuration, the `get_schema_info` tool retrieves details for a specific schema.

```json
{
  "schema_name": "public"
}
```

With the following configuration, the `get_schema_info` tool finds tables with vector columns.

```json
{
  "vector_tables_only": true
}
```

With the following configuration, the `get_schema_info` tool generates
a quick table list without column details.

```json
{
  "compact": true
}
```

With the following configuration, the `get_schema_info` tool includes
child partition tables in the output:

```json
{
  "schema_name": "public",
  "include_partitions": true
}
```

!!! info "Partitioned Tables"

        Partitioned parent tables always appear in results with the type
        `PARTITIONED TABLE`. Child partitions are hidden by default to
        reduce output size on databases with time-based or other
        partitioning schemes. Set `include_partitions` to `true` to
        reveal child partitions.

!!! info "Auto-Summary Mode"

        When called without filters on databases with >10 tables, the
        tool automatically returns a compact summary showing table counts
        per schema and suggested next calls. This prevents overwhelming
        token usage on large databases.

**Result Formats**

Results are returned in TSV (tab-separated values) format for token
efficiency. The columns are:

| Name | Description |
|------|-------------|
| `schema` | Schema name. |
| `table` | Table name. |
| `type` | TABLE, PARTITIONED TABLE, VIEW, or MATERIALIZED VIEW. |
| `table_desc` | Table description from pg_description. |
| `column` | Column name. |
| `data_type` | PostgreSQL data type. |
| `nullable` | YES or NO. |
| `col_desc` | Column description. |
| `is_pk` | true if part of primary key. |
| `is_unique` | true if has unique constraint (excluding PK). |
| `fk_ref` | FK reference(s), "schema.table.column", comma-separated. |
| `is_indexed` | true if column is part of any index. |
| `identity` | "a" for GENERATED ALWAYS, "d" for BY DEFAULT, empty otherwise. |
| `default` | Default value expression if any. |
| `is_vector` | true if pgvector column. |
| `vector_dims` | Number of dimensions for vector columns (0 if not vector). |

**Example**

In the following example, the `get_schema_info` tool retrieves columns for a specific table.

```json
{
  "schema_name": "public",
  "table_name": "users"
}
```

Configured to return information about a single table, the
`get_schema_info` tool returns:

```
Database: postgres://user@localhost/mydb

schema	table	type	table_desc	column	data_type	nullable	col_desc	is_pk	is_unique	fk_ref	is_indexed	identity	default	is_vector	vector_dims
public	users	TABLE	User accounts	id	bigint	NO	Primary key	true	false		true	a		false	0
public	users	TABLE	User accounts	email	text	NO	User email	false	true		true			false	0
public	users	TABLE	User accounts	created_at	timestamptz	YES		false	false		false		now()	false	0
```


## query_database

The `query_database` tool executes a SQL query against the PostgreSQL database.

!!! note

    When using MCP clients like Claude Desktop, the client's LLM can
    translate natural language into SQL queries that are then executed
    by this server.

Unless the connection sets `allow_writes`, queries run read-only, so
`INSERT`, `UPDATE`, `DELETE` and other modifications fail with
`cannot execute ... in a read-only transaction`.

Read-only mode is applied in four layers rather than by one statement.
The server requests read-only access as part of the `BEGIN` that starts
each transaction, so there is no moment at which the transaction is
writable and no separate statement that could fail on its own; it also
applies `default_transaction_read_only` at the session level when a
connection is established and again when the connection returns to the
pool, sends every query through the extended query protocol so that a
request cannot smuggle a second statement past the parser, and screens
each statement for constructs known to escape read-only mode, such as
requesting a read-write transaction or changing the settings that
control it. Earlier releases relied on issuing `SET TRANSACTION READ
ONLY` after the transaction had begun, which the current approach
replaces. These layers are guardrails and not a security boundary; only the
privileges of the database role prevent a determined client from writing.
See [Read-Only Mode](../guide/security.md#read-only-protection) for the
layers in full, and [Database Roles](../guide/security_mgmt.md#database-roles)
for the recommended role setup.

When `allow_writes` is enabled for a database connection, the server
runs a write query without asking for confirmation; any confirmation
comes from the MCP client. See the
[Security Guide](../guide/security.md#write-query-confirmation)
for details on confirmation behavior.

When writes are enabled, the server annotates the `query_database`
tool with `destructiveHint: true` and `readOnlyHint: false` per
the MCP specification. Third-party MCP clients may use these
annotations to display their own confirmation prompts.

**Result Format**:

The tool returns rows in TSV format, writing values as the text format
of the PostgreSQL `COPY` command does:

- A NULL value appears as `\N`, so it differs from an empty string.
- A backslash in a value appears as `\\`, and a tab, newline, or
  carriage return appears as `\t`, `\n`, or `\r`.
- A `date`, `time`, `timestamp`, or `timestamptz` value appears as
  PostgreSQL writes it with `DateStyle` set to `ISO`, such as
  `2026-11-10 14:30:00.123456`, keeping any fractional seconds.
- A BC date ends in `BC`, such as `0044-03-15 BC`.
- A `timestamptz` value carries its offset from UTC, such as `-06`;
  the server writes it in the local time zone of the server process.

**Input Examples**:

In the following example, the `query_database` tool executes a basic
query to retrieve recent users.

```json
{
  "query": "SELECT * FROM users WHERE created_at >= NOW() -
INTERVAL '7 days' ORDER BY created_at DESC"
}
```

The query returns:

```
SQL Query: SELECT * FROM users WHERE created_at >= NOW() -
INTERVAL '7 days' ORDER BY created_at DESC

Results (15 rows):
[
  {
    "id": 123,
    "username": "john_doe",
    "created_at": "2024-10-25T14:30:00Z",
    ...
  },
  ...
]
```


## read_resource

The `read_resource` tool reads MCP resources by their URI. This tool
provides access to system information and statistics.

!!! note

    The `read_resource` tool is always enabled as it's required to list
    resources.


**Available Resource URIs**

* `pg://system_info` - PostgreSQL version, OS, and build architecture.

See [Resources](resources.md) for detailed information.


**Examples**

In the following example, the `read_resource` tool is configured to
list all available resources:

```json
{
  "list": true
}
```

In the following example, the `read_resource` tool is configured to
read a specific resource:

```json
{
  "uri": "pg://system_info"
}
```


## search_knowledgebase

The `search_knowledgebase` tool searches the pre-built documentation
knowledgebase for relevant information about Postgres, pgEdge products,
and other documented technologies.

**Comparison with similarity_search**

| feature | search_knowledgebase | similarity_search |
|---------|---------------------|-------------------|
| **data source** | pre-built documentation | user's postgresql tables |
| **use case** | technical documentation | user's own data |
| **setup** | requires kb database | requires vector columns |
| **updates** | static (rebuild needed) | dynamic (live data) |
| **scope** | curated content | any table data |


**Use Cases**

* **PostgreSQL Reference**: Find syntax and usage for SQL features.
* **Product Documentation**: Search pgEdge or other product documentation.
* **Best Practices**: Find recommendations and guidelines.
* **Troubleshooting**: Search for error messages and solutions.

!!! note

    * The knowledgebase must be enabled in the server configuration.
    * The knowledgebase database (`kb.db`) is produced by the
      standalone
      [pgEdge AI Knowledgebase Builder](https://github.com/pgEdge/pgedge-ai-kb)
      project; download a pre-built release or build your own.

    See [Knowledgebase Configuration](../advanced/knowledgebase.md) for
    details.

**Configuration**

To use the tool, enable the `search_knowledgebase` tool in your server
configuration file:

```yaml
knowledgebase:
  enabled: true
  database_path: "/path/to/knowledgebase.db"
```

**Parameters**

| Name | Required | Description |
|------|----------|-------------|
| `query` | Required unless `list_products` is true | Natural language search query. |
| `project_names` | Optional | Array of project/product names to filter by (e.g., `["PostgreSQL"]`, `["pgEdge", "pgAdmin"]`). |
| `project_versions` | Optional | Array of project/product versions to filter by (e.g., `["17"]`, `["16", "17"]`). |
| `top_n` | Optional | Number of results to return (default: 5, max: 20). |
| `list_products` | Optional | If true, returns only the list of available products and versions in the knowledgebase (ignores other parameters). |

**Examples**

In the following example, the `search_knowledgebase` tool searches
across multiple products and versions:

```json
{
  "query": "backup and restore",
  "project_names": ["PostgreSQL", "pgEdge"],
  "project_versions": ["16", "17"]
}
```

The search returns:

```
Available Products in Knowledgebase
==================================================

Product: PostgreSQL
  - Version 16 (1245 chunks)
  - Version 17 (1312 chunks)

Product: pgEdge
  - Version 5.0 (423 chunks)

==================================================
Total: 2980 chunks across all products
```

In the next example, the `search_knowledgebase` tool searches with a
single product filter:

```json
{
  "query": "PostgreSQL window functions",
  "project_names": ["PostgreSQL"],
  "top_n": 10
}
```
The search returns:

```
Knowledgebase Search Results: "PostgreSQL window functions"
Filter - Projects: PostgreSQL; Versions: 17
================================================================================

Found 5 relevant chunks:

Result 1/5
Project: PostgreSQL 17
Title: SQL Functions
Section: Window Functions
Similarity: 0.892

Window functions provide the ability to perform calculations across sets
of rows that are related to the current query row. Unlike regular aggregate
functions, window functions do not cause rows to become grouped into a
single output row...

--------------------------------------------------------------------------------

Result 2/5
Project: PostgreSQL 17
Title: Tutorial
Section: Window Functions
Similarity: 0.856

A window function performs a calculation across a set of table rows that
are somehow related to the current row. This is comparable to the type of
calculation that can be done with an aggregate function...

--------------------------------------------------------------------------------

================================================================================
Total: 5 results
```


## similarity_search

The `similarity_search` tool provides advanced hybrid search combining
vector similarity with BM25 lexical matching and MMR diversity
filtering. This tool is ideal for searching through large documents like
Wikipedia articles without requiring you to pre-chunk data.

Unlike the previous `semantic_search` and `search_similar` tools, this
implementation provides:

* Automatic chunking of large documents at query time (no pre-chunking
  required).
* Intelligent weighting that automatically identifies title vs content
  columns and weights them appropriately.
* Combined semantic (vector) and lexical (BM25) matching for better
  results.
* Maximal Marginal Relevance (MMR) diversity to prevent returning
  redundant chunks from the same document.
* Automatic token budget management to respect API rate limits.
* Compatibility with any table structure.

**Use Cases**

* **Knowledge Base Search**: Find relevant documentation chunks for RAG
  systems.
* **Wikipedia/Encyclopedia Search**: Search through large articles
  efficiently.
* **Customer Support**: Search through support articles and FAQs.
* **Research**: Find relevant sections in academic papers or reports.
* **Code Search**: Find relevant code snippets (if using code
  embeddings).

!!! tip

    If you don't know the exact table name, call `get_schema_info` first
    to discover available tables with vector columns (use
    `vector_tables_only=true` to reduce output).

**Similarity Search Behavior**

`similarity_search` performs the following steps:

1. Automatically detects pgvector columns in your table and
   corresponding text columns.
2. Analyzes column names, descriptions, and sample data to identify
   title vs content columns, weighting content more heavily (70% vs
   30%).
3. Generates embedding from your search query using the configured
   provider.
4. Performs weighted semantic search across all vector columns.
5. Breaks retrieved documents into overlapping chunks (default: 100
   tokens per chunk, 25 token overlap).
6. Scores chunks using BM25 lexical matching for precision.
7. Applies Maximal Marginal Relevance to avoid returning too many
   chunks from the same document.
8. Returns as many relevant chunks as possible within the token limit
   (default: 1000 tokens).

**Configuration**

When configuring similarity_search:

* Your table must have at least one pgvector column.
* Embedding generation must be enabled in server configuration.
* Corresponding text columns must exist (e.g., `title` for
  `title_embedding`).

**Parameters**

| Name | Required | Description |
|------|----------|-------------|
| `table_name` | Required | Table to search (can include schema: `'schema.table'`). |
| `query_text` | Required | Natural language search query. |
| `top_n` | Optional | Number of rows from vector search (default: 10). |
| `chunk_size_tokens` | Optional | Maximum tokens per chunk (default: 100). |
| `lambda` | Optional | MMR diversity parameter - 0.0=max diversity, 1.0=max relevance (default: 0.6). |
| `max_output_tokens` | Optional | Maximum total tokens to return (default: 1000). |
| `distance_metric` | Optional | `'cosine'`, `'l2'`, or `'inner_product'` (default: `'cosine'`). |

**Performance Tips**

You can improve tool performance by:

* Creating indexes on vector columns for faster search.
* Adjusting `top_n` based on your use case (more rows = better recall
  but slower).
* Using higher `lambda` (0.7-0.8) for focused queries, lower (0.4-0.5)
  for exploratory search.
* Adjusting `chunk_size_tokens` based on your documents (smaller chunks
  for dense content).


**Example - Wikipedia Search**

In the following example, the `similarity_search` tool searches
Wikipedia articles for information about PostgreSQL vector similarity
search. With the configuration:

```json
{
  "table_name": "wikipedia_articles",
  "query_text": "How does PostgreSQL handle vector similarity
search?",
  "top_n": 10,
  "chunk_size_tokens": 150,
  "lambda": 0.6,
  "max_output_tokens": 3000
}
```

Indexed to improve performance:

```sql
CREATE INDEX ON wikipedia_articles USING ivfflat
(content_embedding vector_cosine_ops);
```

The `similarity_search` tool returns:

{% raw %}

```bash
Similarity Search Results: "How does PostgreSQL handle vector
similarity search?"
================================================================================

Configuration:
  - Vector Search: Top 10 rows
  - Chunking: 150 tokens per chunk, 38 token overlap
  - Diversity: λ=0.60 (60% relevance, 40% diversity)
  - Distance Metric: cosine
  - Column Weights:
      title (30.0%) [title]
      content (70.0%) [content]

Result 1/5
Source: wikipedia_articles.content (vector search rank: #1, chunk: 1)
Relevance Score: 8.452
Tokens: ~145

PostgreSQL supports vector similarity search through the pgvector
extension. This extension adds a new data type called 'vector' that can
store embedding vectors of any dimension. The extension provides three
distance operators: <=> for cosine distance, <-> for L2 (Euclidean)
distance, and <#> for inner product (negative). To perform similarity
search, you first generate embeddings for your documents using a model
like OpenAI's text-embedding-ada-002...

--------------------------------------------------------------------------------

Result 2/5
Source: wikipedia_articles.content (vector search rank: #2, chunk: 2)
Relevance Score: 7.921
Tokens: ~138

...indexes can dramatically improve query performance. pgvector supports
two index types: IVFFlat and HNSW. IVFFlat uses inverted file indexes
with product quantization, which divides the vector space into lists
and searches only the nearest lists. HNSW (Hierarchical Navigable Small
World) creates a multi-layer graph structure that enables fast
approximate nearest neighbor search...

--------------------------------------------------------------------------------

Total: 5 chunks, ~687 tokens
```

{% endraw %}

