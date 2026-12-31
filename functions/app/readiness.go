package main

import (
	"github.com/crossplane/function-sdk-go/resource"
	"github.com/crossplane/function-sdk-go/resource/composed"
)

// markReady marks the objects ready that the cluster reports as ready. It never
// marks one as not ready: a later step of the pipeline judges the others.
func markReady(in *input, desired map[resource.Name]*resource.DesiredComposed, _ []usageEdge) error {
	for name, d := range desired {
		if o, ok := in.observed[name]; ok && isReady(o.Resource) {
			d.Ready = resource.ReadyTrue
		}
	}
	return nil
}

func isReady(o *composed.Unstructured) bool {
	switch o.GetKind() {
	case "Deployment":
		return isAvailable(o)
	case "Service":
		return hasValue(o, "spec.clusterIP")
	case "ServiceAccount":
		return hasValue(o, "metadata.uid")
	case "Ingress":
		return hasValue(o, "status.loadBalancer.ingress[0].hostname") || hasValue(o, "status.loadBalancer.ingress[0].ip")
	default:
		return false
	}
}

func isAvailable(o *composed.Unstructured) bool {
	var conditions []struct {
		Type   string `json:"type"`
		Status string `json:"status"`
	}
	// Without conditions there is nothing to read, and it isn't available.
	_ = o.GetValueInto("status.conditions", &conditions)
	for _, c := range conditions {
		if c.Type == "Available" && c.Status == "True" {
			return true
		}
	}
	return false
}

// hasValue is false for a field that is empty or not there.
func hasValue(o *composed.Unstructured, path string) bool {
	v, err := o.GetString(path)
	return err == nil && v != ""
}
