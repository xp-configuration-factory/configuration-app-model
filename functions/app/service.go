package main

import (
	"k8s.io/utils/ptr"

	"github.com/crossplane/function-sdk-go/resource"

	metav1 "dev.upbound.io/models/io/k8s/core/meta/v1"
	corev1 "dev.upbound.io/models/io/k8s/core/v1"
	utilv1 "dev.upbound.io/models/io/k8s/util/v1"
)

// service is the address of a workload. Other applications use its name.
type service struct{}

func (service) Validate(in *input) error {
	return validateEach(in, func(w *workload) error {
		return w.required(map[string]bool{"service.type": w.Service.Type != nil})
	})
}

func (service) Build(in *input) (built, error) {
	targetPort := &utilv1.IntOrString{}
	if err := targetPort.FromString(httpPort); err != nil {
		return built{}, err
	}
	models := map[resource.Name]any{}
	for _, w := range in.workloads {
		models[keyService(w.name)] = &corev1.Service{
			APIVersion: ptr.To(corev1.ServiceAPIVersionV1),
			Kind:       ptr.To(corev1.ServiceKindService),
			Metadata: &metav1.ObjectMeta{
				Name:   &w.name,
				Labels: ptr.To(objectLabels(w.name)),
			},
			Spec: &corev1.ServiceSpec{
				Type: w.Service.Type,
				Ports: &[]corev1.ServicePort{{
					Name:       ptr.To(httpPort),
					Port:       w.Service.Port,
					TargetPort: targetPort,
					Protocol:   ptr.To("TCP"),
				}},
				Selector: ptr.To(selectorLabels(w.name)),
			},
			Status: &corev1.ServiceStatus{LoadBalancer: &corev1.LoadBalancerStatus{}},
		}
	}
	resources, err := toComposedResources(models)
	return built{resources: resources}, err
}
