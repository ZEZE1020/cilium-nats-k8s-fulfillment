# Runbook (skeleton)

## Prerequisites

- `kubectl`, `kind`, `docker`, `go`, `pack` (CNB), `helm` (optional).
- Cluster context: `kind-mcp-demo`.
- Existing `mcp-demo` must remain running.

## Build (CNB / Paketo)

> Requires `pack` CLI. Builder pinned in Makefile/project config.

```bash
# Example (to be finalized)
pack build prod-k8s/catalog-api:dev --builder paketobuildpacks/builder-jammy-base --path services/catalog-api
kind load docker-image prod-k8s/catalog-api:dev --name mcp-demo
```

## Deploy

```bash
# Platform baseline (ingress, metrics-server) - to be finalized
# kubectl apply -k platform/...

# App stack
# kubectl apply -k k8s/overlays/kind
```

## Verify

```bash
kubectl get pods -n prod-app
kubectl get svc,ingress -n prod-app
kubectl rollout status deploy/orders-api -n prod-app
# API smoke tests / UI checks - to be added
```

## EDA verification

```bash
# create order -> confirm event published -> confirm notification created
# nats stream/consumer inspection commands - to be added
```

## NetworkPolicy verification

```bash
# Hubble UI: observe allowed/denied flows
# kubectl exec test pod: disallowed egress should fail
```

## Rollback

```bash
kubectl rollout undo deployment/orders-api -n prod-app
kubectl rollout status deployment/orders-api -n prod-app
```

## Incident checks

- Pod crash: `kubectl describe pod`, `kubectl logs --previous`.
- DB unavailable: check postgres pod/PVC, service DNS, creds secret.
- NATS unavailable: check nats pod, stream/consumer state, orders-api publish errors.
- Consumer lag/duplicates: inspect JetStream consumer, dedupe table.
- Network denied: Hubble flow, NetworkPolicy selectors/ports.

## Cleanup (new app only)

```bash
# kubectl delete ns prod-app
# Do NOT delete mcp-demo
```
