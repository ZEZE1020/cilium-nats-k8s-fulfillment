package main

import rego.v1

# Disallow host namespace sharing.
deny contains msg if {
	spec := pod_spec
	object.get(spec, "hostNetwork", false) == true
	msg := sprintf("%s: hostNetwork must not be true", [resource_name])
}

deny contains msg if {
	spec := pod_spec
	object.get(spec, "hostPID", false) == true
	msg := sprintf("%s: hostPID must not be true", [resource_name])
}

deny contains msg if {
	spec := pod_spec
	object.get(spec, "hostIPC", false) == true
	msg := sprintf("%s: hostIPC must not be true", [resource_name])
}

# Disallow privileged containers.
deny contains msg if {
	spec := pod_spec
	some c in all_containers(spec)
	object.get(object.get(c, "securityContext", {}), "privileged", false) == true
	msg := sprintf("%s container %q must not run as privileged", [resource_name, c.name])
}

# Require runAsNonRoot: true (either at pod or container level, with container not overriding to false).
deny contains msg if {
	spec := pod_spec
	pod_non_root := object.get(object.get(spec, "securityContext", {}), "runAsNonRoot", null)
	some c in all_containers(spec)
	c_non_root := object.get(object.get(c, "securityContext", {}), "runAsNonRoot", null)
	not effective_true(c_non_root, pod_non_root)
	msg := sprintf("%s container %q must enforce securityContext.runAsNonRoot: true", [resource_name, c.name])
}

effective_true(child, _) if {
	child == true
}

effective_true(null, parent) if {
	parent == true
}

# Require allowPrivilegeEscalation: false on every container.
deny contains msg if {
	spec := pod_spec
	some c in all_containers(spec)
	object.get(object.get(c, "securityContext", {}), "allowPrivilegeEscalation", true) != false
	msg := sprintf("%s container %q must set securityContext.allowPrivilegeEscalation: false", [resource_name, c.name])
}

# Require capabilities.drop to include ALL on every container.
deny contains msg if {
	spec := pod_spec
	some c in all_containers(spec)
	caps := object.get(object.get(c, "securityContext", {}), "capabilities", {})
	drops := object.get(caps, "drop", [])
	not "ALL" in drops
	msg := sprintf("%s container %q must drop ALL capabilities (capabilities.drop: [\"ALL\"])", [resource_name, c.name])
}

# Require seccompProfile.type == RuntimeDefault (pod or container level).
deny contains msg if {
	spec := pod_spec
	pod_seccomp := object.get(object.get(object.get(spec, "securityContext", {}), "seccompProfile", {}), "type", "")
	some c in all_containers(spec)
	c_seccomp := object.get(object.get(object.get(c, "securityContext", {}), "seccompProfile", {}), "type", "")
	effective_seccomp := seccomp_type(c_seccomp, pod_seccomp)
	effective_seccomp != "RuntimeDefault"
	msg := sprintf("%s container %q must use seccompProfile.type: RuntimeDefault (got %q)", [resource_name, c.name, effective_seccomp])
}

seccomp_type("", parent) := parent

seccomp_type(child, _) := child if {
	child != ""
}

# Disallow hardcoded secret-like environment variables in pod specs (require valueFrom).
deny contains msg if {
	spec := pod_spec
	some c in all_containers(spec)
	some env in object.get(c, "env", [])
	has_literal_secret_env(env)
	msg := sprintf("%s container %q env %q uses a literal value for a sensitive variable; use valueFrom.secretKeyRef instead", [resource_name, c.name, env.name])
}

has_literal_secret_env(env) if {
	object.get(env, "value", "") != ""
	not env.valueFrom
	regex.match(`(?i)(password|passwd|secret|token|api_?key|private_?key|dsn|database_url|pgpassword)`, env.name)
}

# Best-practice warnings (informational unless --fail-on-warn is enabled).
warn contains msg if {
	spec := pod_spec
	object.get(spec, "automountServiceAccountToken", true) == true
	msg := sprintf("%s: consider setting automountServiceAccountToken: false unless Kubernetes API access is required", [resource_name])
}

warn contains msg if {
	spec := pod_spec
	some c in object.get(spec, "containers", [])
	object.get(object.get(c, "securityContext", {}), "readOnlyRootFilesystem", false) != true
	msg := sprintf("%s container %q: consider setting readOnlyRootFilesystem: true with an emptyDir /tmp mount", [resource_name, c.name])
}
