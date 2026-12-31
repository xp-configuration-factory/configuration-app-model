package main

import (
	"fmt"
	"maps"
	"slices"

	"k8s.io/utils/ptr"

	"github.com/crossplane/function-sdk-go/errors"
	"github.com/crossplane/function-sdk-go/resource"

	appsv1 "dev.upbound.io/models/io/k8s/apps/v1"
	metav1 "dev.upbound.io/models/io/k8s/core/meta/v1"
	corev1 "dev.upbound.io/models/io/k8s/core/v1"
)

// deployment runs the Pods of a workload.
type deployment struct{}

func (deployment) Validate(in *input) error {
	return validateEach(in, func(w *workload) error {
		invalid := []error{w.required(map[string]bool{
			"image.repository":            w.Image.Repository != nil,
			"livenessProbe.httpGet.port":  hasPort(w.LivenessProbe),
			"readinessProbe.httpGet.port": hasPort(w.ReadinessProbe),
			"affinity.nodeAffinity.requiredDuringSchedulingIgnoredDuringExecution.nodeSelectorTerms": hasTerms(w.Affinity),
		})}
		if len(w.ImagePullSecrets) > 0 {
			invalid = append(invalid, errors.Errorf("%s has to be empty: its entries can't name a Secret", w.path("imagePullSecrets")))
		}
		// The selector has to match the labels of the Pods.
		selector := selectorLabels(w.name)
		for _, label := range slices.Sorted(maps.Keys(selector)) {
			if v, ok := w.PodLabels[label]; ok && v != selector[label] {
				invalid = append(invalid, errors.Errorf("%s can't set %s to %q: the Deployment selects its Pods by the value %q",
					w.path("podLabels"), label, v, selector[label]))
			}
		}
		if err := errors.Join(invalid...); err != nil {
			return err
		}
		return nil
	})
}

// hasPort is false for a probe that asks for a path without saying on which
// port.
func hasPort(p *corev1.Probe) bool {
	return p == nil || p.HTTPGet == nil || p.HTTPGet.Port != nil
}

// hasTerms is false for a required node affinity that doesn't say what it
// requires.
func hasTerms(a *corev1.Affinity) bool {
	if a == nil || a.NodeAffinity == nil {
		return true
	}
	required := a.NodeAffinity.RequiredDuringSchedulingIgnoredDuringExecution
	return required == nil || required.NodeSelectorTerms != nil
}

// Build sets a strategy, a status and resources that have nothing in them as
// well. They are part of what is applied to every Deployment of an App, as the
// empty status of the other objects is.
func (deployment) Build(in *input) (built, error) {
	models := map[resource.Name]any{}
	for _, w := range in.workloads {
		// The autoscaler sets the replicas where there is one.
		replicas := w.ReplicaCount
		if *w.Autoscaling.Enabled {
			replicas = nil
		}
		models[keyDeployment(w.name)] = &appsv1.Deployment{
			APIVersion: ptr.To(appsv1.DeploymentAPIVersionAppsV1),
			Kind:       ptr.To(appsv1.DeploymentKindDeployment),
			Metadata: &metav1.ObjectMeta{
				Name:   &w.name,
				Labels: ptr.To(objectLabels(w.name)),
			},
			Spec: &appsv1.DeploymentSpec{
				Replicas: replicas,
				Selector: &metav1.LabelSelector{MatchLabels: ptr.To(selectorLabels(w.name))},
				Template: podTemplate(w),
				Strategy: &appsv1.DeploymentStrategy{},
			},
			Status: &appsv1.DeploymentStatus{},
		}
	}
	resources, err := toComposedResources(models)
	return built{resources: resources}, err
}

func podTemplate(w *workload) *corev1.PodTemplateSpec {
	labels := selectorLabels(w.name)
	maps.Copy(labels, w.PodLabels)

	tag := w.Image.Tag
	if tag == "" {
		tag = "latest"
	}
	return &corev1.PodTemplateSpec{
		Metadata: &metav1.ObjectMeta{
			Labels:      &labels,
			Annotations: unlessEmpty(w.PodAnnotations),
		},
		Spec: &corev1.PodSpec{
			ServiceAccountName: ptr.To(podServiceAccountName(w)),
			SecurityContext:    unlessEmpty(w.PodSecurityContext),
			Containers: &[]corev1.Container{{
				Name:            &w.name,
				Image:           ptr.To(fmt.Sprintf("%s:%s", *w.Image.Repository, tag)),
				ImagePullPolicy: ptr.To(ptr.Deref(w.Image.PullPolicy, "IfNotPresent")),
				Ports: &[]corev1.ContainerPort{{
					Name:          ptr.To(httpPort),
					ContainerPort: w.Service.Port,
					Protocol:      ptr.To("TCP"),
				}},
				SecurityContext: unlessEmpty(w.SecurityContext),
				LivenessProbe:   unlessEmpty(w.LivenessProbe),
				ReadinessProbe:  unlessEmpty(w.ReadinessProbe),
				Resources:       ptr.To(ptr.Deref(w.Resources, corev1.ResourceRequirements{})),
				VolumeMounts:    unlessEmpty(w.VolumeMounts),
			}},
			Volumes:      unlessEmpty(w.Volumes),
			NodeSelector: unlessEmpty(w.NodeSelector),
			Affinity:     unlessEmpty(w.Affinity),
			Tolerations:  unlessEmpty(w.Tolerations),
		},
	}
}
