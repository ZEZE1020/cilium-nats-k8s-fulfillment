package main

import rego.v1

compliant_deployment := {
	"apiVersion": "apps/v1",
	"kind": "Deployment",
	"metadata": {
		"name": "orders-api",
		"namespace": "prod-app",
	},
	"spec": {
		"template": {
			"spec": {
				"automountServiceAccountToken": false,
				"securityContext": {
					"runAsNonRoot": true,
					"seccompProfile": {"type": "RuntimeDefault"},
				},
				"containers": [{
					"name": "orders-api",
					"image": "prod-k8s/orders-api:abc1234",
					"securityContext": {
						"allowPrivilegeEscalation": false,
						"readOnlyRootFilesystem": true,
						"capabilities": {"drop": ["ALL"]},
					},
					"env": [{
						"name": "DATABASE_URL",
						"valueFrom": {"secretKeyRef": {"name": "db-creds", "key": "url"}},
					}],
					"resources": {
						"requests": {"cpu": "50m", "memory": "64Mi"},
						"limits": {"cpu": "250m", "memory": "256Mi"},
					},
					"livenessProbe": {"httpGet": {"path": "/healthz", "port": 8080}},
					"readinessProbe": {"httpGet": {"path": "/readyz", "port": 8080}},
				}],
			},
		},
	},
}

test_compliant_deployment_passes if {
	count(deny) == 0 with input as compliant_deployment
	count(warn) == 0 with input as compliant_deployment
}

test_denies_mcp_demo_namespace if {
	bad := object.union(compliant_deployment, {"metadata": {"name": "orders-api", "namespace": "mcp-demo"}})
	count(deny) > 0 with input as bad
}

test_denies_latest_tag if {
	bad := json.patch(compliant_deployment, [{
		"op": "replace",
		"path": "/spec/template/spec/containers/0/image",
		"value": "prod-k8s/orders-api:latest",
	}])
	count(deny) > 0 with input as bad
}

test_denies_untagged_image if {
	bad := json.patch(compliant_deployment, [{
		"op": "replace",
		"path": "/spec/template/spec/containers/0/image",
		"value": "prod-k8s/orders-api",
	}])
	count(deny) > 0 with input as bad
}

test_denies_host_network if {
	bad := json.patch(compliant_deployment, [{
		"op": "add",
		"path": "/spec/template/spec/hostNetwork",
		"value": true,
	}])
	count(deny) > 0 with input as bad
}

test_denies_missing_run_as_non_root if {
	bad := json.patch(compliant_deployment, [{
		"op": "remove",
		"path": "/spec/template/spec/securityContext/runAsNonRoot",
	}])
	count(deny) > 0 with input as bad
}

test_denies_privilege_escalation if {
	bad := json.patch(compliant_deployment, [{
		"op": "replace",
		"path": "/spec/template/spec/containers/0/securityContext/allowPrivilegeEscalation",
		"value": true,
	}])
	count(deny) > 0 with input as bad
}

test_denies_missing_capabilities_drop_all if {
	bad := json.patch(compliant_deployment, [{
		"op": "replace",
		"path": "/spec/template/spec/containers/0/securityContext/capabilities/drop",
		"value": ["NET_RAW"],
	}])
	count(deny) > 0 with input as bad
}

test_denies_missing_seccomp if {
	bad := json.patch(compliant_deployment, [{
		"op": "remove",
		"path": "/spec/template/spec/securityContext/seccompProfile",
	}])
	count(deny) > 0 with input as bad
}

test_denies_hardcoded_secret_env if {
	bad := json.patch(compliant_deployment, [{
		"op": "replace",
		"path": "/spec/template/spec/containers/0/env/0",
		"value": {"name": "DB_PASSWORD", "value": "supersecret"},
	}])
	count(deny) > 0 with input as bad
}

test_denies_missing_resources if {
	bad := json.patch(compliant_deployment, [{
		"op": "remove",
		"path": "/spec/template/spec/containers/0/resources/limits",
	}])
	count(deny) > 0 with input as bad
}

test_denies_missing_healthz_probe if {
	bad := json.patch(compliant_deployment, [{
		"op": "replace",
		"path": "/spec/template/spec/containers/0/livenessProbe/httpGet/path",
		"value": "/ping",
	}])
	count(deny) > 0 with input as bad
}
