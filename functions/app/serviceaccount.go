package main

import (
	"k8s.io/utils/ptr"

	"github.com/crossplane/function-sdk-go/resource"

	metav1 "dev.upbound.io/models/io/k8s/core/meta/v1"
	corev1 "dev.upbound.io/models/io/k8s/core/v1"
)

// serviceAccount is the identity of a workload's Pods, unless they use an
// existing one.
type serviceAccount struct{ noValidate }

func (serviceAccount) Build(in *input) (built, error) {
	models := map[resource.Name]any{}
	for _, w := range in.workloads {
		sa := w.ServiceAccount
		if !ptr.Deref(sa.Create, true) {
			continue
		}
		name := w.name
		if sa.Name != "" {
			name = sa.Name
		}
		models[keyServiceAccount(w.name)] = &corev1.ServiceAccount{
			APIVersion: ptr.To(corev1.ServiceAccountAPIVersionV1),
			Kind:       ptr.To(corev1.ServiceAccountKindServiceAccount),
			Metadata: &metav1.ObjectMeta{
				Name:        &name,
				Labels:      ptr.To(objectLabels(w.name)),
				Annotations: unlessEmpty(sa.Annotations),
			},
			AutomountServiceAccountToken: ptr.To(ptr.Deref(sa.Automount, true)),
		}
	}
	resources, err := toComposedResources(models)
	return built{resources: resources}, err
}

// podServiceAccountName is the ServiceAccount that a workload's Pods use. When
// create isn't set, one is created, but the Pods use it only by its name.
func podServiceAccountName(w *workload) string {
	switch {
	case w.ServiceAccount.Name != "":
		return w.ServiceAccount.Name
	case ptr.Deref(w.ServiceAccount.Create, false):
		return w.name
	default:
		return "default"
	}
}
