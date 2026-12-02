# Architecture, Goals, and Quality Plan

## 1. Purpose

Design and implement a **production-patterned** reference platform on the existing `kind-mcp-demo` cluster, then use it as the basis for a technical blog.

**Scope**
- Keep existing `mcp-demo` running.
- New isolated namespace: `prod-app`.
- FE + 3 Go microservices: `frontend`, `catalog-api`, `orders-api`, `notifications-api`.
- PostgreSQL for persistent state.
- NATS JetStream for event-driven architecture (EDA).
- NGINX Ingress + metrics-server for platform baseline.
- Cloud Native Buildpacks (Paketo) for image builds.
- Cilium NetworkPolicies for CNI-level enforcement; Hubble for flow visibility; Tetragon already present for runtime security story.

## 2. Architecture Goals

| Goal | What it means here | How we verify |
|---|---|---|
| **Isolation** | New app does not disturb `mcp-demo`; workloads isolated by namespace, SA, NetworkPolicy | `mcp-demo` still healthy; default-deny + explicit allow policies |
| **Reliability** | Services recover from restarts; async flow handles retries/idempotency | Probes, restart tests, duplicate event test, rollout/rollback |
| **Security** | Least privilege at network, identity, and runtime | Cilium policies, non-root, drop caps, RO FS where possible, no secrets in git |
| **Observability** | Operators can see health, logs, flows, and events | Structured logs, /healthz/readyz, Hubble, metrics-server/HPA signals |
| **Operability** | Predictable deploys and rollbacks | Kustomize overlays, immutable images, migration jobs, runbook |
| **Portability** | Patterns map to real prod | Document kind deltas vs managed K8s/cloud services |
| **Developer experience** | Simple local build/deploy loop | Makefile/tasks, CNB builds, kind image load, clear docs |

## 3. High-Level Architecture

```text
                                  +----------------------+
                                  |      User/Browser    |
                                  +----------+-----------+
                                             |
                                     HTTP/HTTPS
                                             |
                                  +----------v-----------+
                                  |   NGINX Ingress      |
                                  |   /        /api/...  |
                                  +----+-----------+-----+
                                       |           |
                            +----------v--+     +--v-----------+     +----------------+
                            |  frontend   |     | catalog-api  |---->|   PostgreSQL   |
                            | Go + SPA    |     |   Go         |     | catalog schema |
                            +-------------+     +--------------+     +-------+--------+
                                       |                                    |
                                       |            +--------------+        |
                                       +----------->| orders-api   |--------+
                                                    |   Go         |        |
                                                    +------+-------+        |
                                                           |                |
                                              publish orders.created        |
                                                           |                |
                                                    +------v-------+        |
                                                    | NATS         |        |
                                                    | JetStream    |        | read/write
                                                    | stream/cons  |        |
                                                    +------+-------+        |
                                                           |                |
                                              durable consume (push/pull)   |
                                                           |                |
                                                    +------v----------+-----v--+
                                                    | notifications-api        |
                                                    | Go consumer + API        |
                                                    | notifications table      |
                                                    +--------------------------+
```

## 4. Component Responsibilities

| Component | Type | Responsibilities | Interfaces |
|---|---|---|---|
| `frontend` | Deployment + Service | Serves SPA assets; proxies or calls APIs; simple UI for catalog/orders/notifications | Ingress `/`, calls `/api/catalog`, `/api/orders`, `/api/notifications` |
| `catalog-api` | Deployment + Service | Product/inventory read API; seed/demo data | `GET /api/products`, `GET /healthz`, `GET /readyz`; Postgres |
| `orders-api` | Deployment + Service | Accept/create orders; persist order; publish event | `POST /api/orders`, `GET /api/orders`; Postgres; NATS JS publish |
| `notifications-api` | Deployment + Service | Consume order events; idempotent notification creation; query API | NATS durable consumer; Postgres; `GET /api/notifications` |
| `postgres` | StatefulSet + Service + PVC | Persistent relational store | TCP 5432; per-service schema/user preferred (minimal: shared DB, separate schemas/users) |
| `nats` | StatefulSet/Deployment (JS enabled) + Service | Event bus, stream persistence, consumer state | TCP 4222 client, 8222 monitoring (internal only) |
| `ingress-nginx` | Platform | L7 routing, TLS termination pattern | 80/443 NodePort or kind port mapping |
| `metrics-server` | Platform | CPU/memory metrics for HPA | metrics.k8s.io API |

## 5. EDA Design (NATS JetStream)

### Event contract

**Subject**: `orders.created`  
**Stream**: `ORDERS` (subjects `orders.*`)  
**Consumer**: `notifications-api` durable consumer, explicit ack, max deliver/retry policy.

```json
{
  "eventId": "uuid-v4",
  "eventType": "orders.created",
  "eventVersion": 1,
  "occurredAt": "2026-12-02T00:00:00Z",
  "producer": "orders-api",
  "orderId": "uuid-v4",
  "customerEmail": "customer@example.com",
  "items": [{"sku": "SKU-1", "qty": 2, "unitPriceCents": 1200}],
  "totalCents": 2400
}
```

### Delivery & quality rules

| Concern | Decision |
|---|---|
| Delivery semantics | **At-least-once** from broker; application-level idempotency required |
| Idempotency | `notifications` table unique on `event_id`; duplicate events become no-op |
| Ordering | Per-subject ordering acceptable for demo; document key-based ordering/partition strategy for prod |
| Ack policy | Explicit ack after successful DB write; nack/redeliver on transient failure |
| Retry/DLQ | Max deliver + backoff; dead-letter/advisory subject `orders.dlq` or manual inspect for demo; document real DLQ pattern |
| Schema evolution | `eventVersion` field; additive changes preferred; consumers ignore unknown fields |
| Outbox pattern | **Blog callout**: ideal prod pattern for DB+publish atomicity; minimal demo may use "DB commit then publish with warning" or simple outbox table if time permits |

## 6. Data Design

### Postgres

- One Postgres instance for kind simplicity; **logical separation** by schema/table ownership.
- Credentials per service (or at minimum separate users) stored in K8s Secrets.
- Migration strategy: init Job / startup migration with lock; for prod, versioned migrations (Flyway/goose/atlas).

**Tables (minimal)**
- `catalog.products(id, sku, name, price_cents, stock, created_at)`
- `orders.orders(id, customer_email, total_cents, status, created_at)`
- `orders.order_items(id, order_id, sku, qty, unit_price_cents)`
- `notifications.notifications(id, event_id unique, order_id, customer_email, message, status, created_at)`

## 7. Network / CNI Policy Design (Cilium)

Principle: **default deny** per namespace/workload, then allow only required flows. Hubble used to validate.

### Policy matrix (intended)

| Source | Destination | Port | Purpose | Allow |
|---|---|---:|---|---:|
| ingress-nginx controller | frontend | 8080 | web traffic | Yes |
| ingress-nginx controller | catalog-api | 8080 | /api/catalog | Yes |
| ingress-nginx controller | orders-api | 8080 | /api/orders | Yes |
| ingress-nginx controller | notifications-api | 8080 | /api/notifications | Yes |
| frontend | catalog-api/orders-api/notifications-api | 8080 | server-side proxy calls, if used | Yes (only if needed) |
| catalog-api | postgres | 5432 | DB | Yes |
| orders-api | postgres | 5432 | DB | Yes |
| notifications-api | postgres | 5432 | DB | Yes |
| orders-api | nats | 4222 | publish events | Yes |
| notifications-api | nats | 4222 | consume events | Yes |
| all pods | kube-dns/CoreDNS | 53 UDP/TCP | DNS | Yes |
| any | internet | * | default egress | No (except explicit needs) |

### Cilium policy artifacts

- `default-deny-ingress` and `default-deny-egress` (or combined) for `prod-app` workloads.
- Per-workload `CiliumNetworkPolicy` or standard `NetworkPolicy` (prefer standard where possible; Cilium for L7/Hubble enhancements if useful).
- Explicit DNS egress rule.
- Explicit DB and NATS egress from only required services.
- No direct external egress for backend services unless required.

## 8. Security Baseline

| Control | Implementation |
|---|---|
| Pod security | `runAsNonRoot`, `runAsUser` non-zero, `allowPrivilegeEscalation=false`, `capabilities.drop=[ALL]`, `seccompProfile=RuntimeDefault`, read-only root FS where feasible |
| Identity | Dedicated ServiceAccount per app; `automountServiceAccountToken=false` unless needed |
| Secrets | K8s Secrets for DB/NATS creds; never committed; `.env.example` only; document ESO/Vault for prod |
| Images | CNB-built immutable images; pin by tag+digest in prod; scan in CI (Trivy/Grype) as best practice |
| Supply chain | SBOM/provenance from CNB/build platform; document Cosign/SLSA for prod |
| Network | Default-deny NetworkPolicies; ingress only through Ingress controller |
| Runtime | Tetragon already installed - optional demo policy for unexpected execs; document policy-as-code |
| Admission/policy | Document Kyverno/Gatekeeper/PSA for prod; kind demo keeps it lightweight |

## 9. Reliability / SRE Quality

| Practice | Target |
|---|---|
| Health probes | `/healthz` liveness, `/readyz` readiness, startup probe for slow init where needed |
| Resources | Requests/limits on every container; LimitRange defaults |
| Availability | 2 replicas for stateless APIs/frontend where feasible; PDB `minAvailable: 1` |
| Scaling | HPA on CPU (and custom metrics in prod); metrics-server installed |
| Rollouts | `RollingUpdate`, `maxSurge`, `maxUnavailable=0` for APIs; readiness gates via probes |
| Graceful shutdown | Handle SIGTERM, stop accepting new work, drain in-flight requests/consumer |
| Data durability | Postgres PVC; NATS JetStream file storage/PVC; backup/restore documented |
| Failure modes | DB down, NATS down, duplicate event, slow consumer - test and document |

## 10. DevOps / Delivery Practices

| Area | Practice |
|---|---|
| IaC/manifests | All K8s resources declarative in git; Kustomize base + overlays (`kind`) |
| Build | Cloud Native Buildpacks (Paketo) via `pack`; no bespoke Dockerfiles required for app images; `project.toml` for build config |
| Image naming | `prod-k8s/<service>:<git-sha>` or semantic tag; load into kind with `kind load docker-image --name mcp-demo ...` |
| Config | ConfigMaps for non-secret config; Secrets for credentials; env-specific overlay patches |
| CI (blog/best practice) | lint/test -> build CNB image -> scan -> push -> deploy via GitOps; local demo uses Makefile tasks |
| CD/GitOps | Document Argo CD/Flux for prod; local demo applies manifests directly/scripted |
| Environments | `k8s/overlays/kind` now; structure allows `dev/stage/prod` overlays later |
| Runbook | Deploy, verify, rollback, debug, rotate secret, restore DB - in `docs/runbook.md` |

## 11. Observability

| Signal | Implementation |
|---|---|
| Logs | Structured JSON logs to stdout; include request/event IDs |
| Metrics | Basic app metrics optional (`/metrics`); metrics-server for HPA; document Prometheus scrape pattern |
| Traces | Optional OpenTelemetry hooks; document for prod |
| Network flows | Cilium Hubble UI/CLI for allow/deny flow verification |
| Events | K8s events, NATS stream/consumer info, app audit logs for order lifecycle |

## 12. Implementation Phases

1. **Plan/spec (current)** - architecture, quality, policies, event contracts, runbook skeleton.
2. **Platform baseline** - `prod-app` namespace, quota/limits, NGINX ingress, metrics-server, base kustomize.
3. **Data + EDA** - Postgres + secrets + migration/init; NATS JetStream + stream/consumer bootstrap.
4. **App services** - Go services with SPA assets, DB/NATS integration, CNB config, local build/load.
5. **Hardening** - NetworkPolicies, PDB/HPA, security contexts, rollout tests, failure drills.
6. **Blog** - draft with architecture diagram, tradeoffs, commands, lessons learned.

## 13. Known kind/local deltas (to call out in blog)

- Single Postgres/NATS instance, not HA.
- Local-path storage; no backup automation.
- No external LB/cloud DNS/TLS cert manager by default.
- `pack` builds + `kind load` instead of registry+GitOps.
- Metrics-server needs kind-specific TLS args.
- Resource limits sized for small kind cluster, not production traffic.
