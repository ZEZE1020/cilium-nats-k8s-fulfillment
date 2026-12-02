# prod-k8s-eda (kind + Cilium + NATS JetStream)

Production-grade **patterns** reference on a local `kind` cluster:
- FE + 3 Go microservices (orders, catalog, notifications) built with Cloud Native Buildpacks
- PostgreSQL
- NATS JetStream (EDA)
- Ingress (NGINX) + metrics-server
- Cilium/Hubble/Tetragon already present in the base cluster (`kind-mcp-demo`)

> **Note:** “Prod-grade” here means prod **patterns** (security contexts, probes, resources, NetworkPolicies, PDB/HPA, rollout discipline). True prod requires managed services, multi-AZ HA, external LB, secret management (Vault/ESO), etc., called out in the blog.

## High-level architecture

```
[Client]
   |
[Ingress (NGINX)]
   |
[frontend]
   \
    +--> [catalog-api] --> [Postgres]
    +--> [orders-api]  --> [Postgres]
                     \--> [NATS JetStream: orders.created]
                               |
                               v
                   [notifications-api] (JetStream consumer) --> [Postgres / logs]
```

## Layout (target)

```
prod-k8s-eda/
  README.md
  docs/
    architecture.md
    blog-outline.md
  services/
    catalog-api/
    orders-api/
    notifications-api/
    frontend/
  platform/
    ingress/
    metrics-server/
  infra/
    postgres/
    nats/
  k8s/
    base/
    overlays/kind/
```

## Current assumptions

- Cluster: `kind-mcp-demo` (2 nodes), Cilium + Hubble + Tetragon installed, `mcp-demo` left running.
- New namespace (e.g. `prod-app`) for this stack.
- Build: Cloud Native Buildpacks (Paketo). Tooling (`pack`) may need installation.
# cilium-nats-k8s-fulfillment
