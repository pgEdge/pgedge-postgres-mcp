# pgEdge Postgres MCP Server - Helm Chart

This Helm chart deploys the pgEdge Postgres MCP Server on Kubernetes. The
chart runs the server only; MCP clients connect to it at `/mcp/v1` through
the ingress, which routes every path to the server.

## Upgrading from the pgedge-nla Chart

This chart replaces the `pgedge-nla` chart, which also deployed the web
client. An in-place `helm upgrade` from a `pgedge-nla` release is not
supported, because the chart name, the resource names and the workloads
differ. Install this chart as a new release instead, and set
`server.persistence.existingClaim` to the old release's data claim (named
`<release>-server-data`) to keep its users and tokens. The chart then
mounts that claim and creates none of its own.

The default knowledgebase claim name is now `pgedge-postgres-mcp-kb`,
where `pgedge-nla` used `pgedge-nla-kb`. If the old release mounted the
knowledgebase from a claim, set `server.knowledgebase.existingPvc` to
that claim's name.

## Prerequisites

- Kubernetes 1.21+, which labels each namespace with
  `kubernetes.io/metadata.name` for the network policy to select
- Helm 3.0+
- PostgreSQL database (external or in-cluster)
- Optional: cert-manager for TLS certificates

## Creating the Database Role

The chart connects to an existing PostgreSQL server and does not create
database roles. The database role decides what the server can do, so a
database administrator creates a dedicated role before installation. The
`app` role below can log in, but is not a superuser, cannot create
databases or roles, and owns none of the data it reads.

In the following example, an administrator creates the `app` role and an
`app` database; the administrator, not `app`, owns the database:

```sql
CREATE ROLE app LOGIN PASSWORD 'your-secure-password'
    NOSUPERUSER NOCREATEDB NOCREATEROLE;

CREATE DATABASE app;

REVOKE ALL ON DATABASE app FROM PUBLIC;
GRANT CONNECT ON DATABASE app TO app;
```

In the following example, the administrator connects to the `app` database
and grants the `app` role read access to the tables in the `public` schema:

```sql
REVOKE CREATE ON SCHEMA public FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION lo_create(oid), lo_creat(integer),
    lo_from_bytea(oid, bytea), lo_put(oid, bigint, bytea) FROM PUBLIC;
GRANT USAGE ON SCHEMA public TO app;
GRANT SELECT ON ALL TABLES IN SCHEMA public TO app;
ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT SELECT ON TABLES TO app;
```

`ALTER DEFAULT PRIVILEGES` covers only tables that the administrator
creates later; repeat these grants for each other schema that holds data.
Do not install `dblink`, `postgres_fdw`, or similar extensions in the
database, because they let a query reach other databases and servers. If
such an extension is already installed, revoke `EXECUTE` on its functions
from `PUBLIC`. If you set `server.database.allowWrites` to `true`, grant
`app` only the write privileges you intend, on the specific tables that
need them.

Pass the `app` role's password as `secrets.postgresPassword` in the
installation commands below. For more information, see
[Managing Security](https://github.com/pgEdge/pgedge-postgres-mcp/blob/main/docs/guide/security_mgmt.md).

## Installation

```bash
# Install from local chart
helm install pgedge-postgres-mcp ./pgedge-postgres-mcp \
  --namespace pgedge \
  --create-namespace \
  --set secrets.postgresPassword="your-secure-password"

# Install with production values
helm install pgedge-postgres-mcp ./pgedge-postgres-mcp \
  --namespace pgedge \
  --create-namespace \
  -f values-production.yaml \
  --set secrets.postgresPassword="your-secure-password"

# Upgrade
helm upgrade pgedge-postgres-mcp ./pgedge-postgres-mcp \
  --namespace pgedge \
  -f values-production.yaml \
  --set secrets.postgresPassword="your-secure-password"

# Uninstall
helm uninstall pgedge-postgres-mcp --namespace pgedge
```

`helm uninstall` keeps the server's data volume, so users and tokens
survive a reinstall. Delete the claim yourself to discard them:

```bash
kubectl delete pvc -n pgedge pgedge-postgres-mcp-server-data
```

The chart deploys the server image whose tag matches its `appVersion`,
adding `-with-kb` to the tag when the built-in knowledgebase is enabled.
Set `server.image.tag` only to pin a different build.

## Configuration

See [values.yaml](values.yaml) for all configuration options.

### Key Configuration Options

- `secrets.postgresPassword`: Password of the `app` role (required)
- `server.database`: PostgreSQL host, port, database, user and SSL mode;
  the database and user default to `app`
- `server.allowedOrigins`: Extra origins to accept on requests that carry
  an `Origin` header; each ingress host is allowed already, and any other
  origin except loopback gets 403
- `server.knowledgebase`: The documentation knowledgebase, off by
  default; enabling it needs `server.knowledgebase.embedding.provider`
- `server.oauth.issuer`: The public https URL of the server, such as
  `https://mcp.example.com`; setting it turns on OAuth (default: empty,
  so OAuth is off), and `server.oauth.allowedRedirectUris` optionally
  replaces the default redirect URIs
- `server.persistence`: The data volume for tokens, users and OAuth state;
  `server.persistence.existingClaim` mounts a claim you already have
- `server.clientIp.trustedProxies`: The networks the ingress controller
  connects from, so that rate limiting sees real client addresses; see
  Client Addresses below
- `networkPolicy.enabled`: Restrict which pods may reach the server
  (default: true)
- `ingress.enabled`: Enable ingress for external access

### Users and Tokens

The server starts with no users and no API tokens, and keeps them in
`tokens.json` and `users.json` on its data volume. When you set
`server.oauth.issuer` it also keeps OAuth state in `auth.db` there. An
init container creates both JSON files empty on first install, so the
server watches them and loads changes without a restart. Add users and
tokens with the server binary inside the running pod; `-it` lets it prompt
for the password. Users sign in to OAuth with the accounts in
`users.json`:

```bash
kubectl exec -it -n pgedge deploy/pgedge-postgres-mcp-server -- \
  /app/pgedge-postgres-mcp -add-user -username alice \
  -user-file /var/lib/pgedge/mcp-server/users.json

kubectl exec -it -n pgedge deploy/pgedge-postgres-mcp-server -- \
  /app/pgedge-postgres-mcp -add-token -token-note "reporting service" \
  -token-file /var/lib/pgedge/mcp-server/tokens.json
```

### Single Server Replica

The server always runs as one replica, with the `Recreate` update strategy.
It keeps users, tokens and OAuth state in its data directory, which two
instances must never share, and the data volume is `ReadWriteOnce`.
`Recreate` stops the old pod before its replacement mounts the volume, so
an upgrade causes a brief outage.

### Client Addresses

A request passes through the ingress controller before it reaches the
server, so the server's peer on every connection is the controller. Whilst
`server.clientIp.trustedProxies` is empty the server counts every caller
against that one address, and a single caller failing to authenticate
repeatedly can exhaust the rate limit for everyone.

The ingress controller sets `X-Forwarded-For` to the caller's address,
which the chart has the server read once `trustedProxies` is set. The
server reads the header from the right, skipping each address in a trusted
network, and uses the first address it does not trust as the caller. Set
`trustedProxies` to the network the controller connects from, which is
usually the cluster's pod network:

```bash
helm upgrade pgedge-postgres-mcp ./pgedge-postgres-mcp --namespace pgedge \
  --reuse-values \
  --set 'server.clientIp.trustedProxies[0]=10.244.0.0/16'
```

Replace `10.244.0.0/16` with your cluster's pod CIDR. If the ingress
controller runs with host networking, add the nodes' addresses too, since
it then connects from those rather than from the pod network. Keep the
network policy below enabled whilst you trust the pod network, so that no
other pod can reach the server with a forged header.

If a load balancer that terminates HTTP sits in front of the ingress
controller, the controller sees the load balancer rather than the caller,
and ignores the load balancer's `X-Forwarded-For` by default. For
ingress-nginx, set `use-forwarded-headers: "true"` and `proxy-real-ip-cidr`
to the load balancer's addresses in the controller's ConfigMap, so that it
passes the caller's address on.

### Network Policy

With `networkPolicy.enabled`, the chart admits traffic to the server only
from the ingress controller, so other pods in the cluster cannot reach it
directly. `networkPolicy.ingressController.namespaceSelector` and
`networkPolicy.ingressController.podSelector` select the controller's pods;
the defaults match an `ingress-nginx` install in the `ingress-nginx`
namespace (label `kubernetes.io/metadata.name: ingress-nginx`), so change
them for any other controller. A controller with host networking matches
no pod selector, so replace both selectors with an `ipBlock` covering its
nodes; Helm merges your values into the defaults, so set the selectors to
`null` to remove them:

```yaml
networkPolicy:
  ingressController:
    namespaceSelector: null
    podSelector: null
    ipBlock:
      cidr: 192.0.2.0/24
```

Network policies do not reliably govern traffic from pods that use host
networking, which most plugins treat as traffic from the node itself. Once
`trustedProxies` includes node addresses, any host-network pod on those
nodes could reach the server with a forged `X-Forwarded-For`, so restrict
who can run host-network pods in the cluster.

The policy needs a network plugin that enforces it, and has no effect
otherwise. `kubectl exec` and `kubectl port-forward` still work, because
both reach the pod through the kubelet rather than over the pod network.
Set `networkPolicy.enabled` to `false` if other pods in the cluster need to
reach the server directly.

### Knowledgebase

The knowledgebase is off by default. Searching it embeds each query, so the
server needs the embedding provider and model that built the knowledgebase;
the server's own default is Ollama on localhost, which no pod provides. Set
`server.knowledgebase.embedding.provider` to `voyage`, `openai`, `gemini`
or `ollama`, with its API key in `secrets.voyageApiKey`,
`secrets.openaiApiKey` or `secrets.geminiApiKey`. Ollama needs
`server.knowledgebase.embedding.ollamaUrl` instead of a key.

`server.knowledgebase.useBuiltIn` uses the knowledgebase in the server's
`-with-kb` image; set it to `false` to mount `kb.db` from the claim named
in `server.knowledgebase.existingPvc`.

## Production Deployment

For production deployments, use the provided `values-production.yaml` which
includes:

- Larger server resources and data volume
- Ingress with TLS

See [values-production.yaml](values-production.yaml) for details.
