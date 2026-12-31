// Package main generates the composition test for the App in examples/app/example.yaml: a Deployment, a Service and a
// ServiceAccount, and nothing of what the example leaves empty.
package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"k8s.io/utils/ptr"
	"sigs.k8s.io/yaml"

	appsv1 "dev.upbound.io/models/io/k8s/apps/v1"
	coremetav1 "dev.upbound.io/models/io/k8s/core/meta/v1"
	corev1 "dev.upbound.io/models/io/k8s/core/v1"
	metav1 "dev.upbound.io/models/io/k8s/meta/v1"
	utilv1 "dev.upbound.io/models/io/k8s/util/v1"
	metav1alpha1 "dev.upbound.io/models/io/upbound/dev/meta/v1alpha1"
)

// An object is a resource, or a part of one, as a plain map: unlike the typed models it can carry an expression key.
type object = map[string]any

func main() {
	test := metav1alpha1.CompositionTest{
		APIVersion: ptr.To(metav1alpha1.CompositionTestAPIVersionmetaDevUpboundIoV1Alpha1),
		Kind:       ptr.To(metav1alpha1.CompositionTestKindCompositionTest),
		Metadata:   &metav1.ObjectMeta{Name: ptr.To("test-app-model-simple")},
		Spec: &metav1alpha1.CompositionTestSpec{
			CompositionPath: ptr.To("apis/apps/composition.yaml"),
			XrdPath:         ptr.To("apis/apps/definition.yaml"),
			XrPath:          ptr.To("examples/app/example.yaml"),
			TimeoutSeconds:  ptr.To(60),
			Validate:        ptr.To(true),
			AssertResources: &[]object{
				composite(),
				composed(deployment()),
				composed(service()),
				composed(serviceAccount()),
			},
		},
	}
	out, err := yaml.Marshal(map[string]any{"items": []any{test}})
	if err != nil {
		fmt.Fprintf(os.Stderr, "encoding YAML: %v\n", err)
		os.Exit(1)
	}
	fmt.Print(string(out))
}

// composite is the App with what it composes. A list matches only as a whole, so a surplus object fails.
func composite() object {
	return object{
		"apiVersion": "platform.upbound.io/v1",
		"kind":       "App",
		"metadata":   object{"name": "example", "namespace": "default"},
		"spec": object{"crossplane": object{"resourceRefs": []object{
			{"apiVersion": "apps/v1", "kind": "Deployment", "name": "app1"},
			{"apiVersion": "v1", "kind": "ServiceAccount", "name": "app1"},
			{"apiVersion": "v1", "kind": "Service", "name": "app1"},
		}}},
		// Nothing is ready before it exists.
		"status": object{"(conditions[?type == 'Ready'] | [0])": object{
			"status":  "False",
			"message": "Unready resources: app1-deployment, app1-service, and app1-serviceaccount",
		}},
	}
}

// deployment has nothing of what is empty in the example, neither on the Pods nor on their container, except for the
// container's resources. The function sets the strategy and the status, both empty.
func deployment() appsv1.Deployment {
	probe := &corev1.Probe{HTTPGet: &corev1.HTTPGetAction{Path: ptr.To("/"), Port: portName("http")}}
	return appsv1.Deployment{
		APIVersion: ptr.To(appsv1.DeploymentAPIVersionAppsV1),
		Kind:       ptr.To(appsv1.DeploymentKindDeployment),
		Metadata:   objectMeta("app1-deployment"),
		Spec: &appsv1.DeploymentSpec{
			Replicas: ptr.To[int32](1),
			Selector: &coremetav1.LabelSelector{MatchLabels: ptr.To(selectorLabels())},
			Strategy: &appsv1.DeploymentStrategy{},
			Template: &corev1.PodTemplateSpec{
				Metadata: &coremetav1.ObjectMeta{Labels: ptr.To(selectorLabels())},
				Spec: &corev1.PodSpec{
					ServiceAccountName: ptr.To("app1"),
					Containers: &[]corev1.Container{{
						Name:            ptr.To("app1"),
						Image:           ptr.To("nginx:latest"),
						ImagePullPolicy: ptr.To("IfNotPresent"),
						Ports: &[]corev1.ContainerPort{{
							Name:          ptr.To("http"),
							ContainerPort: ptr.To[int32](80),
							Protocol:      ptr.To("TCP"),
						}},
						LivenessProbe:  probe,
						ReadinessProbe: probe,
						Resources:      &corev1.ResourceRequirements{},
					}},
				},
			},
		},
		Status: &appsv1.DeploymentStatus{},
	}
}

func service() corev1.Service {
	return corev1.Service{
		APIVersion: ptr.To(corev1.ServiceAPIVersionV1),
		Kind:       ptr.To(corev1.ServiceKindService),
		Metadata:   objectMeta("app1-service"),
		Spec: &corev1.ServiceSpec{
			Type: ptr.To("ClusterIP"),
			Ports: &[]corev1.ServicePort{{
				Name:       ptr.To("http"),
				Port:       ptr.To[int32](80),
				Protocol:   ptr.To("TCP"),
				TargetPort: portName("http"),
			}},
			Selector: ptr.To(selectorLabels()),
		},
		Status: &corev1.ServiceStatus{LoadBalancer: &corev1.LoadBalancerStatus{}},
	}
}

func serviceAccount() corev1.ServiceAccount {
	return corev1.ServiceAccount{
		APIVersion:                   ptr.To(corev1.ServiceAccountAPIVersionV1),
		Kind:                         ptr.To(corev1.ServiceAccountKindServiceAccount),
		Metadata:                     objectMeta("app1-serviceaccount"),
		AutomountServiceAccountToken: ptr.To(true),
	}
}

// selectorLabels are the labels that the selectors use. The Deployment's selector is immutable, so it has these two and no
// others.
func selectorLabels() map[string]string {
	return map[string]string{
		"app.kubernetes.io/instance": "app1",
		"app.kubernetes.io/name":     "app1",
	}
}

func objectMeta(resourceName string) *coremetav1.ObjectMeta {
	labels := selectorLabels()
	labels["app.kubernetes.io/managed-by"] = "crossplane"
	labels["app.kubernetes.io/version"] = "1.16.0"
	return &coremetav1.ObjectMeta{
		Name:        ptr.To("app1"),
		Namespace:   ptr.To("default"),
		Annotations: &map[string]string{"crossplane.io/composition-resource-name": resourceName},
		Labels:      &labels,
	}
}

func portName(name string) *utilv1.IntOrString {
	p := &utilv1.IntOrString{}
	if err := p.FromString(name); err != nil {
		panic(fmt.Sprintf("port %s: %v", name, err))
	}
	return p
}

// composed expects a composed object to be as the model, whole. Of its metadata, only what the model has is compared, and that
// there is no other label or annotation, except for Crossplane's own (crossplane.io/).
func composed(model any) object {
	o := toObject(model)
	metadata := o["metadata"].(object)
	for _, field := range []string{"annotations", "labels"} {
		own := []string{}
		for key := range metadata[field].(object) {
			if !strings.HasPrefix(key, "crossplane.io/") {
				own = append(own, key)
			}
		}
		slices.Sort(own)
		metadata[fmt.Sprintf("(sort(keys(%s)[?!starts_with(@, 'crossplane.io/')]))", field)] = own
	}
	want := exact(o).(object)
	want["metadata"] = metadata
	return want
}

// exact is v with the complete set of keys pinned on every map in it. assertResources matches maps as subsets, so a surplus key
// would pass otherwise. The key in parentheses is an expression on the map that it is in.
func exact(v any) any {
	switch v := v.(type) {
	case object:
		keys := slices.AppendSeq([]string{}, maps.Keys(v))
		slices.Sort(keys)
		out := object{"(sort(keys(@)))": keys}
		for k, e := range v {
			out[k] = exact(e)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, e := range v {
			out[i] = exact(e)
		}
		return out
	default:
		return v
	}
}

// toObject converts a model through JSON, which leaves out the fields that aren't set.
func toObject(model any) object {
	var o object
	bs, err := json.Marshal(model)
	if err == nil {
		err = json.Unmarshal(bs, &o)
	}
	if err != nil {
		panic(fmt.Sprintf("converting %T: %v", model, err))
	}
	return o
}
