package main

import rego.v1

# Require CPU and memory requests and limits on every container.
deny contains msg if {
	spec := pod_spec
	some c in all_containers(spec)
	reqs := object.get(object.get(c, "resources", {}), "requests", {})
	not has_cpu_and_memory(reqs)
	msg := sprintf("%s container %q must define resources.requests.cpu and resources.requests.memory", [resource_name, c.name])
}

deny contains msg if {
	spec := pod_spec
	some c in all_containers(spec)
	limits := object.get(object.get(c, "resources", {}), "limits", {})
	not has_cpu_and_memory(limits)
	msg := sprintf("%s container %q must define resources.limits.cpu and resources.limits.memory", [resource_name, c.name])
}

has_cpu_and_memory(res) if {
	object.get(res, "cpu", "") != ""
	object.get(res, "memory", "") != ""
}

# Require /healthz livenessProbe and /readyz readinessProbe on app Deployments.
deny contains msg if {
	input.kind == "Deployment"
	spec := pod_spec
	some c in object.get(spec, "containers", [])
	not has_http_probe(object.get(c, "livenessProbe", {}), "/healthz")
	msg := sprintf("%s container %q must define an HTTP livenessProbe on /healthz", [resource_name, c.name])
}

deny contains msg if {
	input.kind == "Deployment"
	spec := pod_spec
	some c in object.get(spec, "containers", [])
	not has_http_probe(object.get(c, "readinessProbe", {}), "/readyz")
	msg := sprintf("%s container %q must define an HTTP readinessProbe on /readyz", [resource_name, c.name])
}

has_http_probe(probe, expected_path) if {
	probe.httpGet.path == expected_path
}
