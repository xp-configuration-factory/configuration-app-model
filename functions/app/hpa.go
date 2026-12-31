package main

import (
	"k8s.io/utils/ptr"

	"github.com/crossplane/function-sdk-go/resource"

	appsv1 "dev.upbound.io/models/io/k8s/apps/v1"
	autoscalingv2 "dev.upbound.io/models/io/k8s/autoscaling/v2"
	metav1 "dev.upbound.io/models/io/k8s/core/meta/v1"
)

// hpa scales a workload's Deployment by its CPU usage.
type hpa struct{}

// Validate checks the settings of autoscaling that isn't enabled as well.
func (hpa) Validate(in *input) error {
	return validateEach(in, func(w *workload) error {
		return w.required(map[string]bool{
			"autoscaling.minReplicas":                    w.Autoscaling.MinReplicas != nil,
			"autoscaling.maxReplicas":                    w.Autoscaling.MaxReplicas != nil,
			"autoscaling.targetCPUUtilizationPercentage": w.Autoscaling.TargetCPUUtilizationPercentage != nil,
		})
	})
}

func (hpa) Build(in *input) (built, error) {
	models := map[resource.Name]any{}
	for _, w := range in.workloads {
		if !*w.Autoscaling.Enabled {
			continue
		}
		// A target of 0 is no metric. Kubernetes then uses its own, 80% of the CPU.
		metrics := []autoscalingv2.MetricSpec{}
		if cpu := w.Autoscaling.TargetCPUUtilizationPercentage; *cpu != 0 {
			metrics = append(metrics, autoscalingv2.MetricSpec{
				Type: ptr.To("Resource"),
				Resource: &autoscalingv2.ResourceMetricSource{
					Name:   ptr.To("cpu"),
					Target: &autoscalingv2.MetricTarget{Type: ptr.To("Utilization"), AverageUtilization: cpu},
				},
			})
		}
		models[keyHPA(w.name)] = &autoscalingv2.HorizontalPodAutoscaler{
			APIVersion: ptr.To(autoscalingv2.HorizontalPodAutoscalerAPIVersionAutoscalingV2),
			Kind:       ptr.To(autoscalingv2.HorizontalPodAutoscalerKindHorizontalPodAutoscaler),
			Metadata: &metav1.ObjectMeta{
				Name:   &w.name,
				Labels: ptr.To(objectLabels(w.name)),
			},
			Spec: &autoscalingv2.HorizontalPodAutoscalerSpec{
				ScaleTargetRef: &autoscalingv2.CrossVersionObjectReference{
					APIVersion: ptr.To(string(appsv1.DeploymentAPIVersionAppsV1)),
					Kind:       ptr.To(string(appsv1.DeploymentKindDeployment)),
					Name:       &w.name,
				},
				MinReplicas: w.Autoscaling.MinReplicas,
				MaxReplicas: w.Autoscaling.MaxReplicas,
				Metrics:     &metrics,
			},
			Status: &autoscalingv2.HorizontalPodAutoscalerStatus{DesiredReplicas: ptr.To[int32](0)},
		}
	}
	resources, err := toComposedResources(models)
	return built{resources: resources}, err
}
