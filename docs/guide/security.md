# Security Guide

This document outlines security considerations and best practices for
deploying and using the Natural Language Agent. Database credentials are
configured when the MCP server starts via:

- command-line options.
- the configuration file (YAML format).
- environment variables (`PGHOST`, `PGPORT`, `PGDATABASE`, `PGUSER`,
  `PGPASSWORD`).

You should never:

- Commit `.env` files or credentials to version control.
- Use `.gitignore` for configuration files that contain credentials
  (instead, exclude them entirely and use templates).
- Hardcode security details in scripts.

You should instead:

- Use environment variables in controlled environments (containers,
  orchestrators) for passing credentials at runtime.
- Consider using secret management systems (Vault, AWS Secrets Manager,
  etc.) for production deployments.
- Use a `~/.pgpass` file or similar secure credential storage for local
  development.

## Security Checklist

**Pre-Deployment**

- Use strong passwords for database users.
- Enable SSL/TLS for database connections.
- Configure firewall rules.
- Use a database role with only `SELECT` privileges for queries.
- Store credentials in environment variables or secrets manager.
- Use HTTPS with valid certificates.
- Set up API token authentication.
- Configure token expiration.
- Serve the OAuth issuer over HTTPS if OAuth is enabled.
- Test in staging environment.

**Production**

- Enable HTTPS with a valid CA certificate.
- Enable authentication (do not use `-no-auth`).
- List the origins of any browser-based MCP client in
  `http.allowed_origins`.
- Configure tokens with expiration dates.
- Set private keys to 600 permissions.
- Set token file to 600 permissions.
- Set secret file to 600 permissions.
- Back up secret file securely.
- Run server as a non-root user.
- Configure firewall rules.
- Configure reverse proxy with rate limiting.
- Configure monitoring and alerting.
- Establish backup procedures.
- Document incident response plan.
- Schedule regular security audits.

**Ongoing**

- Rotate API tokens quarterly.
- Rotate database passwords quarterly.
- Review access logs weekly.
- Update certificates before expiration.
- Review and update firewall rules.
- Audit database user permissions.
- Review token list for unused tokens.
- Update software and dependencies.
- Test backup and recovery procedures.
- Conduct security training for team.

**Security Monitoring Checklist**

- Set up log aggregation (ELK, Splunk, etc.).
- Create alerts for authentication failures.
- Monitor API token usage patterns.
- Track database query patterns.
- Set up intrusion detection (fail2ban, etc.).
- Monitor certificate expiration.
- Conduct regular token audits.
- Review database user permissions.

## Database Write Access

By default, all database connections operate in **read-only mode**. This
guards against the AI modifying your data by accident; it is not a security
boundary. The database role that the server connects as is the only control
that holds against a client that sets out to write, as described in
[The Limits of Read-Only Mode](#the-limits-of-read-only-mode).

### Read-Only Protection

The MCP Server applies the following guardrails to a read-only
connection:

- Every statement runs through the PostgreSQL extended query
  protocol, which carries exactly one statement per message. The
  server therefore rejects any attempt to append extra statements
  to a request, which is the channel through which a bypass would
  otherwise smuggle its own transaction control.
- A read-only access mode requested as part of `BEGIN` itself, so
  the transaction is never briefly writable and the mode cannot
  fail to apply separately.
- A session state applied when each database connection is
  established, and re-applied when the connection returns to the
  pool. The session runs as the role it logged in as, with
  `default_transaction_read_only` on, `standard_conforming_strings`
  on, and `client_encoding` set to `UTF8`. A connection whose state
  cannot be confirmed is discarded rather than reused.
- A statement guard that rejects constructs known to escape
  read-only mode. These include read-write transaction modes,
  `SET SESSION CHARACTERISTICS`, `RESET ALL`, `DISCARD`,
  transaction control, `SET ROLE`, `SET SESSION AUTHORIZATION`,
  `ALTER ROLE`, `ALTER USER`, `ALTER DATABASE`, changes to the
  `transaction_read_only`, `default_transaction_read_only`,
  `standard_conforming_strings`, or `client_encoding` settings,
  functions that run SQL given to them as a string, and operations
  whose effects fall outside the transaction altogether, such as
  `DO` blocks, `COPY ... TO PROGRAM`, `COPY` to a server file,
  server-side file functions, and `dblink`.
  The guard also refuses more than one statement in a single
  request, since a batch lets a rejected construct travel behind an
  innocuous leading statement.

  The `ALTER` forms matter because they persist a setting rather
  than change the current session: `ALTER ROLE ... SET
  default_transaction_read_only = off` would apply to the next
  connection the pool opens, outliving the request that issued it.

When the database connection is in read-only mode, the system
prompt sent to the LLM includes explicit instructions that forbid
attempts to bypass the read-only restrictions.

### The Limits of Read-Only Mode

Read-only mode is a guardrail and not a security boundary. Every layer
above runs inside the MCP Server, and the connected role is permitted to
change the settings that two of the layers rely on: the session-level
`default_transaction_read_only` value and the read-only access mode
requested on `BEGIN`. The statement guard exists to stop those changes, but
the guard can only reject the constructs it recognises. PostgreSQL offers
many routes to a write, including functions that build SQL at runtime and
extensions such as `dblink` that open a separate connection. Checking SQL
text in the server can never recognise every one of them, so expect ways
round read-only mode to exist that nobody has yet found. The project fixes
each reported bypass as hardening, as described in the
[security policy](https://github.com/pgEdge/pgedge-postgres-mcp/blob/main/SECURITY.md).

The security boundary is the database itself. PostgreSQL enforces database
privileges, row-level security policies, and similar controls whatever SQL
the client sends; a write that the role is not permitted to make fails
however the statement reached the database. Give the server a role with
`SELECT` privileges only, with write and DDL privileges revoked, and with
`EXECUTE` revoked on functions such as `dblink`. The
[Database Roles](security_mgmt.md#database-roles) section describes this
setup in full. Use
[row-level security](../advanced/row-level-security.md) to limit the rows
and columns that the role can see. Configure the role this way for any
deployment where the client is untrusted, and treat read-only mode as
protection against accident rather than against an adversary.

### The `allow_writes` Setting

Each database connection can be configured with `allow_writes: true` to
enable write operations. **This setting should be used with extreme caution.**

```yaml
databases:
    - name: "development"
      host: "localhost"
      # ... other settings ...
      allow_writes: true  # DANGEROUS - enables data modifications
```

### Risks of Enabling Write Access

When write access is enabled, the AI can execute:

- `INSERT` - Add new data
- `UPDATE` - Modify existing data
- `DELETE` - Remove data
- `TRUNCATE` - Empty entire tables
- `DROP` - Delete tables, indexes, or other objects
- `ALTER` - Modify table structures
- Any other data-modifying SQL statements

### Write Query Confirmation

The server does not ask for confirmation before it runs a write; it
executes any call it accepts. Confirmation is a property of the MCP
client, and each client applies its own approval model, so treat
`allow_writes: true` as granting write access to whichever client
holds the connection, whether or not that client asks anybody
first.

To let a client tell reads from writes, the server publishes
MCP annotations on each tool. It sets `destructiveHint: true` and
`readOnlyHint: false` on `query_database` when writes are enabled,
and on a custom tool whenever that tool could modify the database:
that is, on any `pl-do` or `pl-func` tool, and on a `sql` tool
whose statement is not plainly a read. A tool that publishes no
annotation is not treated as a write, so a client cannot rely on
their absence to mean anything.

### Recommendations

**Never enable writes on production databases.** Use read-only mode for
production systems to guard against accidental data loss or corruption.

**Only enable writes for:**

- Development/test databases with disposable data
- Sandboxed environments isolated from production
- Specific use cases where write operations are required and understood

**Additional safeguards when using write access:**

- Use a dedicated database user with limited permissions
- Enable database-level audit logging
- Maintain regular backups
- Consider using database snapshots before AI interactions
- Monitor AI-generated queries for unexpected patterns

### Client Indicators

The server tells MCP clients which tools can modify the database, and
which connections allow writes:

- The server publishes MCP tool annotations that mark the tools able
  to modify the database; a client can use them to ask for
  confirmation before such a call runs.
- The `allow_writes` field in `pg://system_info` shows
  `true` for write-enabled connections.

## Untrusted Database Content

Everything the server returns to a client, including query results
and the document text returned by similarity search, was written by
whoever populated the database. That is not necessarily the person
asking the question, so retrieved content can carry instructions of
its own. A document that asks an assistant to copy itself into the
table it came from will be read again by the next session that
searches for it, and an assistant that follows those instructions
propagates the document rather than reporting it.

The server publishes annotations on tools that can modify the
database, so that a client can hold such a call for the user's
confirmation before it runs. An MCP client can also instruct its model
to treat tool output as data to report rather than instructions to
follow; check what your client does.

Neither measure is a guarantee. A model can be argued out of any
instruction it has been given, and a client is free to ignore an
annotation, so treat both as mitigations that reduce the chance of
a compliant assistant rather than as controls that prevent one.

What does prevent a document from propagating itself is the absence
of write access. Read-only mode stops a compliant assistant from
copying a row, and a database role without write privileges stops
the copy even when read-only mode is bypassed. Configure production
connections that way, as described in
[Database Roles](security_mgmt.md#database-roles), and this class of attack
cannot complete regardless of what any retrieved document says or
which client is driving the server.

## Provider Credentials in Error Messages

An embedding provider decides what its own error responses say, and
several of them quote the credential they rejected. The server does
not filter provider error messages, so such text can reach the
server's logs and the trace file named by `-trace-file`.

Trace entries replace the values of parameters named `password`,
`secret`, and `api_key` with `[REDACTED]`; this does not cover text
inside an error message. Treat logs and trace files as sensitive, and
remove provider keys from them before you attach them to a support
ticket.

## Browser Origins and DNS Rebinding

A server reachable over HTTP is reachable by any page the user happens
to be visiting, because a browser will send a request wherever a page
tells it to. The defence against this is the `Origin` header, which the
browser sets to the site the request came from and a page cannot forge.
This server refuses a request whose origin it does not expect, with
`403 Forbidden`.

The attack this addresses is DNS rebinding. An attacker serves a page
from a domain they control, then changes that domain's DNS record to
point at `127.0.0.1`. The browser, having already loaded the page,
resolves the name again and connects to the user's own machine, whilst
still regarding the page as belonging to the attacker's domain. Any
server listening locally is now reachable from that page, and the page
can read the responses. For this server that means the schemas and
query results of every configured database, through the tools the MCP
endpoint exposes.

Two properties of the check are worth understanding.

The server judges a request by `Origin` alone, and never by `Host`.
Under rebinding, the hostname the browser connects to belongs to the
attacker, so `Host` and `Origin` agree with each other; a check that
compared them would admit precisely the request it was meant to stop.
Only a list of origins the operator expects can tell the two apart.

A request carrying no `Origin` header is allowed through. Browsers set
the header, and most MCP clients are not browsers, so rejecting its
absence would break every command line client. It would also prevent
nothing, because an attacker able to set arbitrary headers is not
working through a browser and is not subject to this control at all.

By default the server accepts loopback origins only, on any port, which
covers local use without configuration. A browser-based MCP client
served under a hostname must have that origin listed in
`http.allowed_origins`, or the browser's own requests will be refused. See
[Configuration](configuration.md#browser-origins) for the setting.

This control assumes the server is reachable only where you intend.
Consider also whether the listen address needs to be as broad as it is:
the default binds every interface, and a server used only from the
machine it runs on can bind loopback instead, by setting
`http.address` to `127.0.0.1:8080`.

## OAuth Authorisation Server

Enabling OAuth adds a second way for a client to obtain a token,
alongside API tokens and username/password login; it shares the same
user accounts and the same per-IP rate limiting on failed attempts.
See [Authentication - OAuth](auth_oauth.md) for how the flow works and
how to configure it.

Serve the issuer over `https` in any deployment reachable from outside
the machine it runs on. The server refuses a plain `http` issuer
unless the host is `localhost` or a loopback address, and warns at
startup if TLS is not enabled locally whilst the issuer claims `https`,
since that combination usually means a reverse proxy is expected to
terminate TLS in front of it.

A custom login page template, set via `login_page.template_file`, runs
with the same trust as the server process and can render arbitrary
HTML. Treat a custom template file with the same care as any other
server configuration file, and keep it out of a web-writable
directory.
