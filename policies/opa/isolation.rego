package main

import rego.v1

# Protect the existing mcp-demo namespace from accidental modification.
deny contains msg if {
	input.kind == "Namespace"
	input.metadata.name == "mcp-demo"
	msg := "isolation violation: Namespace 'mcp-demo' must never be managed or modified by prod-k8s-eda manifests"
}

deny contains msg if {
	input.metadata.namespace == "mcp-demo"
	msg := sprintf("%s: isolation violation: resource targets protected namespace 'mcp-demo'", [resource_name])
}

# Require immutable image tags (no untagged images or :latest).
deny contains msg if {
	spec := pod_spec
	some c in all_containers(spec)
	image := object.get(c, "image", "")
	image != ""
	not contains(image, "@sha256:")
	endswith(image, ":latest")
	msg := sprintf("%s container %q uses mutable ':latest' tag (%s); pin an immutable SHA or version tag", [resource_name, c.name, image])
}

deny contains msg if {
	spec := pod_spec
	some c in all_containers(spec)
	image := object.get(c, "image", "")
	image != ""
	not contains(image, "@sha256:")
	not has_explicit_tag(image)
	msg := sprintf("%s container %q omits an explicit image tag (%s); pin an immutable SHA or version tag", [resource_name, c.name, image])
}

has_explicit_tag(image) if {
	parts := split(image, "/")
	last := parts[count(parts) - 1]
	contains(last, ":")
}
