package main

import (
	"fmt"

	"k8s.io/utils/ptr"

	"github.com/crossplane/function-sdk-go/resource"

	metav1 "dev.upbound.io/models/io/k8s/core/meta/v1"
	networkingv1 "dev.upbound.io/models/io/k8s/networking/v1"
)

// ingress routes requests from outside the cluster to a workload's Service.
type ingress struct{}

// Validate checks an Ingress that isn't enabled as well.
func (ingress) Validate(in *input) error {
	return validateEach(in, func(w *workload) error {
		if w.Ingress == nil {
			return w.required(map[string]bool{"ingress": false})
		}
		isSet := map[string]bool{}
		for i, h := range w.Ingress.Hosts {
			host := fmt.Sprintf("ingress.hosts[%d]", i)
			isSet[host+".host"] = h.Host != nil
			isSet[host+".paths"] = h.Paths != nil
			for j, p := range ptr.Deref(h.Paths, nil) {
				isSet[fmt.Sprintf("%s.paths[%d].path", host, j)] = p.Path != nil
			}
		}
		return w.required(isSet)
	})
}

func (ingress) Build(in *input) (built, error) {
	models := map[resource.Name]any{}
	for _, w := range in.workloads {
		if !w.Ingress.Enabled {
			continue
		}
		models[keyIngress(w.name)] = &networkingv1.Ingress{
			APIVersion: ptr.To(networkingv1.IngressAPIVersionNetworkingK8SIoV1),
			Kind:       ptr.To(networkingv1.IngressKindIngress),
			Metadata: &metav1.ObjectMeta{
				Name:        &w.name,
				Labels:      ptr.To(objectLabels(w.name)),
				Annotations: unlessEmpty(w.Ingress.Annotations),
			},
			Spec: &networkingv1.IngressSpec{
				IngressClassName: unlessEmptyString(w.Ingress.ClassName),
				TLS:              unlessEmpty(ptr.To(ingressTLSOf(w))),
				Rules:            unlessEmpty(ptr.To(ingressRules(w))),
			},
			Status: &networkingv1.IngressStatus{LoadBalancer: &networkingv1.IngressLoadBalancerStatus{}},
		}
	}
	resources, err := toComposedResources(models)
	return built{resources: resources}, err
}

func ingressTLSOf(w *workload) []networkingv1.IngressTLS {
	var out []networkingv1.IngressTLS
	for _, t := range w.Ingress.TLS {
		out = append(out, networkingv1.IngressTLS{Hosts: t.Hosts, SecretName: t.SecretName})
	}
	return out
}

// ingressRules send every path of every host to the workload's Service.
func ingressRules(w *workload) []networkingv1.IngressRule {
	backend := &networkingv1.IngressBackend{Service: &networkingv1.IngressServiceBackend{
		Name: &w.name,
		Port: &networkingv1.ServiceBackendPort{Number: w.Service.Port},
	}}
	var out []networkingv1.IngressRule
	for _, h := range w.Ingress.Hosts {
		paths := make([]networkingv1.HTTPIngressPath, len(*h.Paths))
		for i, p := range *h.Paths {
			paths[i] = networkingv1.HTTPIngressPath{
				Path:     p.Path,
				PathType: ptr.To(ptr.Deref(p.PathType, "ImplementationSpecific")),
				Backend:  backend,
			}
		}
		out = append(out, networkingv1.IngressRule{
			Host: h.Host,
			HTTP: &networkingv1.HTTPIngressRuleValue{Paths: &paths},
		})
	}
	return out
}
