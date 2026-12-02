# Security Policy

## Reporting a Vulnerability

Please report security vulnerabilities to
[**security@pgedge.com**](mailto:security@pgedge.com), which reaches the
pgEdge security team.

Please do not open a public issue for a suspected vulnerability.

Tell us the product and version, what the impact is, and how to reproduce
it. You do not need to sign anything or hold a pgEdge contract to report to
us.

We acknowledge reports within five business days, tell you the outcome of
our assessment, and tell you before we publish anything.

## Read-Only Mode Is Not a Security Boundary

Please read this before reporting a way to write through a read-only
connection. Read-only mode, meaning a database connection configured with
`allow_writes: false`, is a guardrail against accidental writes and not a
security boundary. Its checks of the query text, its read-only transactions,
and its `default_transaction_read_only` session setting all run inside the
MCP Server, and the connected database role can change or get round them.
We expect more ways round them to exist, because checking SQL text on the
client side can never recognise them all.

The security boundary is the database itself: a role that holds only the
privileges it needs, as described in
[Database Roles](docs/guide/security_mgmt.md#database-roles). Such a role
has `SELECT` privileges only and holds no write or DDL privileges. It is
not a superuser, not a member of `pg_write_server_files`, and does not own
the tables it reads. PostgreSQL grants `EXECUTE` on functions such as
`dblink` to `PUBLIC` when the extension is installed, so a role is only
correctly configured once that privilege has been revoked. Row-level
security and other controls that PostgreSQL enforces belong to the same
boundary.

We assess reports about read-only mode as follows:

- A bypass of the read-only guardrails is welcome as a report. We fix it as
  an ordinary bug and treat the fix as hardening, so it does not receive a
  security advisory.
- A bypass that gets past correctly configured database privileges is a
  vulnerability, and we handle it under this policy.

## Supported Versions

Security fixes are provided for the latest release of each product. Where a
product has its own published support lifecycle, that lifecycle governs.

## Scope and Safe Harbour

What is in scope, our safe harbour terms, and how we handle coordinated
disclosure and CVE identifiers are all set out in the pgEdge Vulnerability
Disclosure Statement:

[**https://docs.pgedge.com/security**](https://docs.pgedge.com/security)

You may test this software freely in an environment you control. Testing
pgEdge Cloud requires prior written authorisation — see the statement.

## Published Advisories

Advisories are published under the Security tab of the repository for the
affected product.
