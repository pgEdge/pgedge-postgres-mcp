# Upgrading to 2.0.0

Version 2.0.0 of the pgEdge Postgres MCP Server removes the bundled
clients; the server now does MCP and nothing else. Use Claude Code, Codex,
OpenCode, Claude Desktop, Cursor, or another MCP client to work with the
server. This page lists what was removed and what you need to change in an
existing installation.

The 1.x releases, including the web client and the command-line client,
remain available on the
[v1.2_STABLE branch](https://github.com/pgEdge/pgedge-postgres-mcp/tree/v1.2_STABLE)
of the GitHub repository.

## What Still Works

An upgraded server keeps every MCP feature that 1.x offered; the upgrade
removes only the components that served the bundled clients.

The 2.0.0 server continues to provide:

- The server speaks MCP over `stdio` and over HTTP at `/mcp/v1`.
- The `/health` endpoint reports the server's status.
- OAuth sign-in works through the `/.well-known/*` and `/oauth/*`
  endpoints.
- Bearer token authentication accepts the API tokens in `tokens.json`.
- The user store in `users.json` and the user management flags remain.
- Every tool, resource, and prompt remains, including `read_resource`.
- Knowledgebase search supports the Voyage AI, OpenAI, Gemini, and Ollama
  embedding providers.

## Removed Components

The 2.0.0 release no longer builds, packages, or publishes any client
software.

The following components were removed:

- The web client, previously packaged as `pgedge-nla-web`.
- The Go command-line chat client, previously packaged as
  `pgedge-nla-cli`.
- The `ghcr.io/pgedge/nla-web` and `ghcr.io/pgedge/nla-cli` container
  images; existing tags remain, but no new tags are published.
- The quickstart demo, the Codespaces demo, and the Python chatbot
  examples for `stdio` with Anthropic and HTTP with Ollama.

The [examples/claude-try-it](https://github.com/pgEdge/pgedge-postgres-mcp/tree/main/examples/claude-try-it)
installer replaces the demos; the installer configures Claude Code and
Claude Desktop to use the server.

## Removed Endpoints and Methods

The server no longer serves the REST endpoints that existed only for the
bundled clients.

The following HTTP endpoints were removed:

- `/api/chat/compact`, which compacted chat history.
- `/api/user/info` and `/api/user/logout`, which served the web client's
  login session.
- `/api/databases` and `/api/databases/select`, which listed and selected
  databases for a client session.
- `/api/conversations` and `/api/conversations/{id}`, which stored chat
  history.
- `/api/llm/*`, the LLM proxy that relayed chat requests to a language
  model provider.
- `/api/openapi.json`, the OpenAPI specification for these endpoints.

The `-openapi` command-line flag, which printed the same specification, was
also removed.

The server also drops the `pgedge/listDatabases` and
`pgedge/selectDatabase` JSON-RPC methods, which only the command-line
client called. An MCP client can use the `list_database_connections` and
`select_database_connection` tools instead, once
`builtins.tools.llm_connection_selection` enables them; see
[Configuring the Agent for Multiple Databases](multiple_db_config.md).

The OAuth server no longer accepts `/oauth/callback` on the issuer or on
each `http.allowed_origins` entry as an automatic redirect URI; the web
client was the only user of that address. MCP clients use the redirect
URIs in `http.auth.oauth.allowed_redirect_uris`, as described in
[Authentication - OAuth](auth_oauth.md).

The 1.x web client registered an OAuth client with an `/oauth/callback`
redirect URI each time a user signed in, and `auth.db` keeps those
registrations. The 2.0.0 server checks every authorisation request
against the current `allowed_redirect_uris` list as well as the client's
registered URIs. The server refuses any previously registered client
whose redirect URI is no longer on the list, including the web client's
registrations.

## Password Login and authenticate_user

Version 2.0.0 removes the `authenticate_user` tool and the session tokens
that the tool issued. The web client and the command-line client used this
password login; standard MCP clients do not.

Authenticate with one of the remaining methods instead:

- OAuth, which signs users in against `users.json` through a browser;
  Claude Code and Claude Desktop support this method.
- API tokens, which a client sends as a bearer token in the
  `Authorization` header.

The `http.auth.methods.password_login` setting and the
`PGEDGE_AUTH_METHOD_PASSWORD_LOGIN` environment variable have no effect.
User accounts in `users.json` still work; OAuth uses them to sign users
in.

The `sessions` table in `auth.db` stays in place but is no longer used;
a 1.2 server can still open an `auth.db` file that 2.0.0 has used. The
server now opens `auth.db` only when OAuth is active.

## Updating the Configuration

An existing configuration file normally continues to load, with a warning
for each setting that no longer has any effect; you should still remove
those settings. The one exception is a configuration that disables API
tokens and is left with no usable authentication method; see
[When the Server Refuses to Start](#when-the-server-refuses-to-start).
A configuration that relied on password login but keeps API tokens
enabled still starts; check the warnings, because the users in
`users.json` cannot sign in until you configure OAuth.

Make the following changes to the configuration file:

- Remove the `llm:` section; the server no longer talks to a language
  model.
- Remove `password_login` from `http.auth.methods`.
- Keep the `embedding:` section if you use semantic search; the embedding
  providers have not changed.
- Delete `conversations.db`, and any `conversations.db-wal` and
  `conversations.db-shm` files, from the data directory (`data_dir`);
  the server no longer creates or reads them.

The server no longer reads the following environment variables:

- `PGEDGE_ANTHROPIC_API_KEY`.
- `PGEDGE_ANTHROPIC_BASE_URL`, `PGEDGE_OPENAI_BASE_URL`, and
  `PGEDGE_GEMINI_BASE_URL`.
- `PGEDGE_LLM_ENABLED`, `PGEDGE_LLM_PROVIDER`, and `PGEDGE_LLM_MODEL`.
- `PGEDGE_LLM_MAX_TOKENS`, `PGEDGE_LLM_TEMPERATURE`,
  `PGEDGE_LLM_PER_ATTEMPT_TIMEOUT`, and `PGEDGE_LLM_LOG_LEVEL`.
- `PGEDGE_AUTH_METHOD_PASSWORD_LOGIN`.

The embedding providers still read `PGEDGE_OPENAI_API_KEY`,
`OPENAI_API_KEY`, `PGEDGE_GEMINI_API_KEY`, `GEMINI_API_KEY`, and
`PGEDGE_OLLAMA_URL`; keep those variables if you use the providers. The
server ignores `ANTHROPIC_API_KEY` without a warning, since other tools,
such as Claude Code, commonly set that variable. The
Docker image still maps `PGEDGE_LLM_DB_SWITCHING` to the
`builtins.tools.llm_connection_selection` setting.

## Startup Warnings

The server logs a warning to `stderr` for each removed setting it finds,
then starts normally.

The server checks for:

- The server checks for an `llm:` section in the configuration file.
- The server checks for `http.auth.methods.password_login` in the
  configuration file.
- The server checks for each removed environment variable listed above
  that is set.
- The server checks for users in `users.json` when OAuth is not active;
  see [Users Without a Sign-in Method](#users-without-a-sign-in-method).

In the following example, the server reports an `llm:` section and a
removed environment variable:

```text
WARNING: the llm configuration section is no longer supported as of 2.0.0 and is ignored; see https://docs.pgedge.com/pgedge-postgres-mcp-server/v2-0-0/guide/upgrading-2.0/
WARNING: environment variable PGEDGE_LLM_PROVIDER is no longer supported as of 2.0.0 and is ignored; see https://docs.pgedge.com/pgedge-postgres-mcp-server/v2-0-0/guide/upgrading-2.0/
```

A warning names the setting but never prints the value, so API keys do not
appear in the log.

### Users Without a Sign-in Method

Password login was on by default in 1.x, so a typical 1.x configuration
enables authentication, keeps users in `users.json`, and never mentions
`password_login`. In 2.0.0, only OAuth signs users in from `users.json`.
Without OAuth, the server starts but answers every request without a
valid API token with HTTP status 401.

The server cannot refuse to start in this case; API tokens are still
enabled, and the server watches `tokens.json`, so you can add a token
whilst the server runs. Instead, the server logs a warning when HTTP mode
and authentication are enabled, `users.json` holds at least one user, and
OAuth is not active.

In the following example, the server reports two users that cannot sign
in:

```text
WARNING: the user file holds 2 user(s), but password login was removed in 2.0.0 and users can now sign in only through OAuth, which is not active; configure http.auth.oauth or use API tokens, see https://docs.pgedge.com/pgedge-postgres-mcp-server/v2-0-0/guide/upgrading-2.0/
```

To resolve the warning, configure OAuth so the users can sign in, or
create API tokens for your clients and remove the users.

## When the Server Refuses to Start

The server refuses to start when authentication is enabled but no
remaining method can authenticate anyone. This happens when
`http.auth.methods.api_tokens` is `false` and OAuth is not active, which
needs `http.auth.methods.oauth` and an `http.auth.oauth.issuer`. Password
login was on by default in 1.x, so a 1.x configuration that set
`api_tokens: false` without configuring OAuth reaches this state, whether
or not the configuration also set `password_login`. The check applies only
when `http.enabled` is true.

A configuration that leaves `api_tokens` enabled is not refused, even when
the configuration set `password_login: true` and has no tokens yet. The
server starts, logs the removed setting, and warns about any users that
cannot sign in; see
[Users Without a Sign-in Method](#users-without-a-sign-in-method).

In the following example, the server stops with an error that names the
removed method, whether or not the configuration mentions it:

```text
ERROR: invalid configuration: http.auth.methods: at least one authentication method must be enabled (oauth also needs http.auth.oauth.issuer); password_login, which was on by default in 1.x, was removed in 2.0.0, so enable api_tokens or configure oauth, see https://docs.pgedge.com/pgedge-postgres-mcp-server/v2-0-0/guide/upgrading-2.0/
```

To fix the error, enable API tokens or configure OAuth; see
[Authentication](authentication.md). The server never starts with
authentication enabled but effectively open.

## TLS 1.3 Required

When the server terminates TLS itself (`http.tls.enabled`), it now accepts
only TLS 1.3 connections; 1.x also accepted TLS 1.2. TLS 1.3 is needed
for hybrid post-quantum key exchange (`X25519MLKEM768`), which the server
offers by default. A client limited to TLS 1.2 or earlier fails the
handshake with a protocol version error. A reverse proxy in front of the
server applies its own protocol settings; see
[Security Management](security_mgmt.md#configuring-tls) and
[Configuring a Reverse Proxy](services_config.md#configuring-a-reverse-proxy).

## Upgrading the Packages

The `pgedge-postgres-mcp` RPM and Debian packages replace the old client
packages. The RPM package declares `Obsoletes` for `pgedge-nla-cli` and
`pgedge-nla-web` below 2.0.0; the Debian package declares `Replaces` and
`Breaks` for both.

On Rocky Linux, AlmaLinux, RHEL, and Fedora, `dnf upgrade` removes the
client packages when the server package is upgraded. An nginx
configuration you edited in `/etc/nginx/conf.d/pgedge-nla-web.conf` is
kept as a `.rpmsave` file.

On Debian and Ubuntu, `apt upgrade` holds the server package back whilst
the old client packages are installed. In the following example, the
`apt install` command upgrades the server and removes the client packages:

```bash
sudo apt update
sudo apt install pgedge-postgres-mcp
```

The `apt full-upgrade` command has the same effect. The
`/etc/nginx/sites-available/pgedge-nla-web` site configuration remains
until you purge the `pgedge-nla-web` package. A plain `dpkg -i` of the
server package refuses to install whilst the client packages are present;
remove the client packages first with `sudo apt remove pgedge-nla-cli
pgedge-nla-web`.

Removing the web package also removes the nginx site that served the web
client. Reconfigure nginx if you still need a reverse proxy in front of
the server; see
[Managing your Services](services_config.md).

## Upgrading a Helm Deployment

The example Helm chart moved from `examples/helm/pgedge-nla` to
[examples/helm/pgedge-postgres-mcp](https://github.com/pgEdge/pgedge-postgres-mcp/tree/main/examples/helm/pgedge-postgres-mcp)
and deploys the server alone.

The renamed chart changes the deployment in the following ways:

- The chart no longer deploys the web client, and the `web:` and
  `server.llm` values are gone.
- The ingress routes every path straight to the server service.
- The network policy admits traffic from the ingress controller; the
  defaults match an `ingress-nginx` install.
- The `server.clientIp.trustedProxies` value lists the networks the
  ingress controller connects from.
- The `server.oauth.issuer` value turns on OAuth; it is empty by default,
  so a deployment that used OAuth must set it to the public https URL of
  the server, and may list `server.oauth.allowedRedirectUris`.

An in-place `helm upgrade` from a `pgedge-nla` release is not supported,
because the chart name and the resource labels differ. Instead, install
the new chart as a new release and reuse the old data volume, which holds
the users, tokens, and OAuth state.

The old chart keeps the data claim when you uninstall the release. To move
to the new chart, perform the following steps:

1. Find the old release's data claim, which is named
   `<fullname>-server-data`, for example `pgedge-nla-server-data`:

    ```bash
    kubectl get pvc -n pgedge
    ```

2. Uninstall the old release; the data claim stays in place:

    ```bash
    helm uninstall pgedge-nla --namespace pgedge
    ```

3. Install the new chart and point the chart at the old claim:

    ```bash
    helm install pgedge-postgres-mcp ./pgedge-postgres-mcp \
      --namespace pgedge \
      -f values-production.yaml \
      --set server.persistence.existingClaim=pgedge-nla-server-data \
      --set secrets.postgresPassword="your-secure-password"
    ```

Replace the release name, namespace, and claim name with your own values.
The chart README describes the remaining values.

## Next Steps

The following pages cover the tasks that most often follow an upgrade:

- The [Quick Start](quickstart.md) guide describes how to connect Claude
  Code and other MCP clients to the server.
- The [Authentication](authentication.md) guide explains how to set up
  OAuth and API tokens.
- The [Configuration](configuration.md) guide describes every remaining
  configuration option.
