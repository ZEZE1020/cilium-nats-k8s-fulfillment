# DevOps, Quality, and Policy Plan

## 1. Quality attributes & acceptance criteria

| Attribute | Target | Acceptance check |
|---|---|---|
| Functional | FE can list products, create order, see notifications | End-to-end curl/UI flow passes |
| EDA correctness | Order creation emits event; notification created once | Duplicate publish/replay does not create duplicate notification |
| Security | Default-deny network, least-privilege pods, no secrets in git | NetworkPolicy tests; `kubectl auth`/manifest review; secret scan |
| Reliability | Pods self-heal; rolling deploys; graceful shutdown | Probe failures recover; rollout succeeds; SIGTERM handled |
| Observability | Logs/health/flows visible | `kubectl logs`, `/healthz`, `/readyz`, Hubble flows |
| Reproducibility | Fresh cluster bootstrap documented | Makefile/runbook commands reproduce environment |

## 2. DevOps best practices (target state)

### Source & branching
- Trunk-based or short-lived feature branches; PRs require review/checks.
- Conventional commits optional; changelog/release notes for blog milestones.
- Keep manifests, app code, and docs in same repo for this reference project.

### CI pipeline (recommended)

```text
PR/push
  -> lint/format (go fmt/vet/golangci-lint, yamllint/kubeconform)
  -> unit tests (go test ./...)
  -> build images (pack build, Paketo builder)
  -> generate SBOM/provenance (CNB/buildx)
  -> scan image/fs (Trivy/Grype)
  -> manifest validation (kubeconform/kustomize build)
  -> policy checks (OPA/Conftest/Kyverno CLI) - optional but recommended
  -> push to registry (prod)
  -> GitOps PR / deploy (Argo CD/Flux)
```

**Local kind shortcut**: `make build` (pack) -> `make load` (kind load) -> `make deploy` (kustomize apply) -> `make verify`.

### CD / GitOps
- **Prod recommendation**: Argo CD or Flux watches git; manifests are source of truth; no manual `kubectl apply` outside break-glass.
- **Kind demo**: scripted `kubectl apply -k`/Makefile is acceptable; document GitOps promotion model in blog.

### Image strategy (CNB)
- Builder: `paketobuildpacks/builder-jammy-base` (or `tiny` if compatible) - pin builder version for reproducibility.
- Build: `pack build prod-k8s/orders-api:<sha> --builder ... --path services/orders-api`.
- No Dockerfile required; use `project.toml` for env/buildpacks/process type if needed.
- Emit SBOM: `pack sbom download` / inspect build metadata for blog.
- Tagging: immutable git SHA tag; optional `dev` tag for local iteration.
- Kind loading: `kind load docker-image <image> --name mcp-demo`.

### Configuration & secrets
- ConfigMap: non-sensitive config (NATS URL, DB host/name, log level, feature flags).
- Secret: DB passwords, NATS creds/tokens if used.
- Never commit `.env` with real secrets; provide `.env.example`.
- Prod: External Secrets Operator + Vault/Azure Key Vault/AWS Secrets Manager; rotate regularly.

## 3. Kubernetes policy catalog

### Namespace guardrails
- `Namespace`: `prod-app` with labels `app.kubernetes.io/part-of=prod-k8s-eda`.
- `ResourceQuota`: cap total CPU/memory/pods/PVCs to protect kind cluster.
- `LimitRange`: default requests/limits for containers.

### Pod security baseline
- `securityContext.runAsNonRoot: true`
- `runAsUser: 10001` (or image-compatible non-root)
- `allowPrivilegeEscalation: false`
- `capabilities.drop: ["ALL"]`
- `seccompProfile.type: RuntimeDefault`
- `readOnlyRootFilesystem: true` where possible; mount emptyDir for `/tmp`.
- `automountServiceAccountToken: false` by default.

### NetworkPolicies (Cilium CNI)

**Default posture**: deny ingress/egress for app pods, then add least-privilege allows.

```text
prod-app default-deny-all (ingress+egress) to app pods
  + allow DNS egress to kube-system/kube-dns (53/UDP,TCP)
  + allow ingress-nginx -> frontend/catalog/orders/notifications (8080/TCP)
  + allow catalog-api -> postgres (5432/TCP)
  + allow orders-api -> postgres (5432/TCP) + nats (4222/TCP)
  + allow notifications-api -> postgres (5432/TCP) + nats (4222/TCP)
  + optional frontend -> backend APIs if server-side proxying
```

**Validation**
- `kubectl exec`/test pod should fail to reach disallowed endpoints.
- Hubble UI/CLI should show `DROPPED` for blocked flows, `FORWARDED` for allowed.
- Keep policy manifests in `k8s/base/networkpolicies/`.

### Availability policies
- PDB for `frontend`, `catalog-api`, `orders-api`, `notifications-api`: `minAvailable: 1` (when replicas >=2).
- HPA: CPU target 70%, min 2/max 4 for APIs; frontend min 2/max 3 (sized for kind).
- RollingUpdate: `maxUnavailable: 0`, `maxSurge: 1` for stateless APIs.

## 4. EDA operational quality

| Concern | Control |
|---|---|
| Event schema | Versioned JSON contract; backward-compatible changes |
| Producer reliability | Persist order before/with publish strategy; log publish failures; outbox pattern documented |
| Consumer reliability | Durable consumer, explicit ack, retry/backoff, max deliveries |
| Idempotency | Unique `event_id` in notifications store; dedupe on consume |
| DLQ | Max-deliver exhaustion -> advisory/DLQ subject; alert/runbook |
| Replay | JetStream stream retention allows replay; consumers must handle replays |
| Observability | Log eventId/orderId correlation IDs; expose consumer lag where possible |

## 5. Observability & SRE

- **Logs**: JSON to stdout, fields: `ts`, `level`, `service`, `msg`, `request_id`, `event_id`, `order_id`.
- **Health**: `/healthz` (process alive), `/readyz` (deps ready: DB/NATS as appropriate).
- **Metrics**: optional Prometheus endpoint; minimum metrics-server for HPA.
- **Dashboards**: Hubble for network; Grafana optional extension.
- **Alerts (prod)**: high error rate, consumer lag, DB unavailable, pod restart loops, HPA maxed.

## 6. Release & rollback checklist

- [ ] Image built from commit SHA via CNB
- [ ] Tests/lint pass
- [ ] Manifest validated (`kustomize build`, `kubeconform`)
- [ ] DB migration compatible (expand/contract for prod)
- [ ] Rollout: `kubectl rollout status deploy/<name> -n prod-app`
- [ ] Smoke test: health endpoints + create order + notification visible
- [ ] Rollback: `kubectl rollout undo deploy/<name> -n prod-app`; DB rollback plan documented

## 7. Definition of done for this project

- [ ] All services deploy on kind in `prod-app`.
- [ ] Ingress routes FE/API paths.
- [ ] Postgres stores catalog/orders/notifications.
- [ ] NATS JetStream delivers `orders.created` to notifications-api.
- [ ] NetworkPolicies enforce intended allow/deny matrix.
- [ ] HPA/metrics-server functional.
- [ ] Runbook + blog draft complete.
- [ ] `mcp-demo` remains healthy.
