package main

import rego.v1

workload_kinds := {"Deployment", "StatefulSet", "DaemonSet", "ReplicaSet", "Job"}

is_workload if {
	input.kind in workload_kinds
}

is_workload if {
	input.kind in {"CronJob", "Pod"}
}

pod_spec := spec if {
	input.kind in workload_kinds
	spec := input.spec.template.spec
} else := spec if {
	input.kind == "CronJob"
	spec := input.spec.jobTemplate.spec.template.spec
} else := spec if {
	input.kind == "Pod"
	spec := input.spec
}

all_containers(spec) := cs if {
	regular := object.get(spec, "containers", [])
	init := object.get(spec, "initContainers", [])
	cs := array.concat(regular, init)
}

resource_name := sprintf("%s/%s", [input.kind, name]) if {
	name := object.get(object.get(input, "metadata", {}), "name", "<unnamed>")
}

in_prod_app if {
	object.get(object.get(input, "metadata", {}), "namespace", "") == "prod-app"
}
