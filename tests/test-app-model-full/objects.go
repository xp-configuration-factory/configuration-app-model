package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"k8s.io/utils/ptr"

	appsv1 "dev.upbound.io/models/io/k8s/apps/v1"
	autoscalingv2 "dev.upbound.io/models/io/k8s/autoscaling/v2"
	coremetav1 "dev.upbound.io/models/io/k8s/core/meta/v1"
	corev1 "dev.upbound.io/models/io/k8s/core/v1"
	metav1 "dev.upbound.io/models/io/k8s/meta/v1"
	networkingv1 "dev.upbound.io/models/io/k8s/networking/v1"
	resourcev1 "dev.upbound.io/models/io/k8s/resource/v1"
	utilv1 "dev.upbound.io/models/io/k8s/util/v1"
	metav1alpha1 "dev.upbound.io/models/io/upbound/dev/meta/v1alpha1"
)

const (
	xrAPIVersion = "platform.upbound.io/v1"
	xrKind       = "App"

	defaultNamespace = "team-a"

	resourceNameAnnotation = "crossplane.io/composition-resource-name"
)

// An object is a resource, or a part of one, as a plain map: unlike the typed models it can carry an expression key.
type object = map[string]any

// References to composed objects. A case lists them in the order in which Crossplane sorts them.
var (
	deploymentRef     = object{"apiVersion": "apps/v1", "kind": "Deployment", "name": "app1"}
	hpaRef            = object{"apiVersion": "autoscaling/v2", "kind": "HorizontalPodAutoscaler", "name": "app1"}
	ingressRef        = object{"apiVersion": "networking.k8s.io/v1", "kind": "Ingress", "name": "app1"}
	serviceAccountRef = object{"apiVersion": "v1", "kind": "ServiceAccount", "name": "app1"}
	serviceRef        = object{"apiVersion": "v1", "kind": "Service", "name": "app1"}
)

// A testCase expects an App to compose exactly the objects in wantRefs, and those in want to be as they are there.
type testCase struct {
	name      string
	example   string // the file with the App; if empty, the App has this spec
	spec      object
	xrName    string
	namespace string // of the App and of all that it composes; defaultNamespace if empty
	observed  []object
	wantRefs  []object
	want      []object
	wantReady object // the App's condition Ready, not checked if empty
}

func (c testCase) build() metav1alpha1.CompositionTest {
	if c.namespace == "" {
		c.namespace = defaultNamespace
	}
	want := []object{c.wantComposite()}
	for _, o := range c.want {
		o["metadata"].(object)["namespace"] = c.namespace
		want = append(want, o)
	}
	spec := &metav1alpha1.CompositionTestSpec{
		CompositionPath: ptr.To("apis/apps/composition.yaml"),
		XrdPath:         ptr.To("apis/apps/definition.yaml"),
		TimeoutSeconds:  ptr.To(60),
		Validate:        ptr.To(true),
		AssertResources: &want,
	}
	if c.example != "" {
		spec.XrPath = &c.example
	} else {
		xr := c.composite()
		xr["spec"] = c.spec
		spec.Xr = &xr
	}
	if len(c.observed) > 0 {
		spec.ObservedResources = &c.observed
	}
	return metav1alpha1.CompositionTest{
		APIVersion: ptr.To(metav1alpha1.CompositionTestAPIVersionmetaDevUpboundIoV1Alpha1),
		Kind:       ptr.To(metav1alpha1.CompositionTestKindCompositionTest),
		Metadata:   &metav1.ObjectMeta{Name: &c.name},
		Spec:       spec,
	}
}

func (c testCase) composite() object {
	return object{
		"apiVersion": xrAPIVersion,
		"kind":       xrKind,
		"metadata":   object{"name": c.xrName, "namespace": c.namespace},
	}
}

// wantComposite is the App with what it composes. A list matches only as a whole, so a surplus object fails.
func (c testCase) wantComposite() object {
	o := c.composite()
	o["spec"] = object{"crossplane": object{"resourceRefs": append([]object{}, c.wantRefs...)}}
	if c.wantReady != nil {
		o["status"] = object{"(conditions[?type == 'Ready'] | [0])": c.wantReady}
	}
	return o
}

// app1 is the spec of an App with this workload.
func app1(workload object) object {
	return object{"parameters": object{"workloads": object{"app1": workload}}}
}

// selectorLabels are the labels that the selectors use. The Deployment's selector is immutable: one with podLabels in it, for
// example, is one that no existing Deployment accepts.
func selectorLabels() map[string]string {
	return map[string]string{
		"app.kubernetes.io/instance": "app1",
		"app.kubernetes.io/name":     "app1",
	}
}

func objectMeta(resourceName, name string, annotations map[string]string) *coremetav1.ObjectMeta {
	a := map[string]string{resourceNameAnnotation: resourceName}
	maps.Copy(a, annotations)
	labels := selectorLabels()
	labels["app.kubernetes.io/managed-by"] = "crossplane"
	labels["app.kubernetes.io/version"] = "1.16.0"
	return &coremetav1.ObjectMeta{Name: &name, Annotations: &a, Labels: &labels}
}

// deployment expects no replicas if they are nil. The function sets its strategy and its status, both empty.
func deployment(replicas *int32, pods *corev1.PodTemplateSpec) object {
	return composed(appsv1.Deployment{
		APIVersion: ptr.To(appsv1.DeploymentAPIVersionAppsV1),
		Kind:       ptr.To(appsv1.DeploymentKindDeployment),
		Metadata:   objectMeta("app1-deployment", "app1", nil),
		Spec: &appsv1.DeploymentSpec{
			Replicas: replicas,
			Selector: &coremetav1.LabelSelector{MatchLabels: ptr.To(selectorLabels())},
			Strategy: &appsv1.DeploymentStrategy{},
			Template: pods,
		},
		Status: &appsv1.DeploymentStatus{},
	})
}

func podTemplate(podLabels map[string]string, spec corev1.PodSpec) *corev1.PodTemplateSpec {
	labels := selectorLabels()
	maps.Copy(labels, podLabels)
	return &corev1.PodTemplateSpec{Metadata: &coremetav1.ObjectMeta{Labels: &labels}, Spec: &spec}
}

// container has what every container has. Its resources are there also when the App sets none.
func container(image, pullPolicy string, port int32) corev1.Container {
	return corev1.Container{
		Name:            ptr.To("app1"),
		Image:           &image,
		ImagePullPolicy: &pullPolicy,
		Ports: &[]corev1.ContainerPort{{
			Name:          ptr.To("http"),
			ContainerPort: &port,
			Protocol:      ptr.To("TCP"),
		}},
		Resources: &corev1.ResourceRequirements{},
	}
}

func httpProbe(path string, initialDelaySeconds int32) *corev1.Probe {
	return &corev1.Probe{
		HTTPGet:             &corev1.HTTPGetAction{Path: &path, Port: portName("http")},
		InitialDelaySeconds: &initialDelaySeconds,
	}
}

func service(serviceType string, port int32) object {
	return composed(corev1.Service{
		APIVersion: ptr.To(corev1.ServiceAPIVersionV1),
		Kind:       ptr.To(corev1.ServiceKindService),
		Metadata:   objectMeta("app1-service", "app1", nil),
		Spec: &corev1.ServiceSpec{
			Type: &serviceType,
			Ports: &[]corev1.ServicePort{{
				Name:       ptr.To("http"),
				Port:       &port,
				Protocol:   ptr.To("TCP"),
				TargetPort: portName("http"),
			}},
			Selector: ptr.To(selectorLabels()),
		},
		Status: &corev1.ServiceStatus{LoadBalancer: &corev1.LoadBalancerStatus{}},
	})
}

func serviceAccount(name string, automount bool, annotations map[string]string) object {
	return composed(corev1.ServiceAccount{
		APIVersion:                   ptr.To(corev1.ServiceAccountAPIVersionV1),
		Kind:                         ptr.To(corev1.ServiceAccountKindServiceAccount),
		Metadata:                     objectMeta("app1-serviceaccount", name, annotations),
		AutomountServiceAccountToken: &automount,
	})
}

func horizontalPodAutoscaler(minReplicas, maxReplicas, cpuPercent int32) object {
	return composed(autoscalingv2.HorizontalPodAutoscaler{
		APIVersion: ptr.To(autoscalingv2.HorizontalPodAutoscalerAPIVersionAutoscalingV2),
		Kind:       ptr.To(autoscalingv2.HorizontalPodAutoscalerKindHorizontalPodAutoscaler),
		Metadata:   objectMeta("app1-hpa", "app1", nil),
		Spec: &autoscalingv2.HorizontalPodAutoscalerSpec{
			ScaleTargetRef: &autoscalingv2.CrossVersionObjectReference{
				APIVersion: ptr.To(string(appsv1.DeploymentAPIVersionAppsV1)),
				Kind:       ptr.To(string(appsv1.DeploymentKindDeployment)),
				Name:       ptr.To("app1"),
			},
			MinReplicas: &minReplicas,
			MaxReplicas: &maxReplicas,
			Metrics: &[]autoscalingv2.MetricSpec{{
				Type: ptr.To("Resource"),
				Resource: &autoscalingv2.ResourceMetricSource{
					Name: ptr.To("cpu"),
					Target: &autoscalingv2.MetricTarget{
						Type:               ptr.To("Utilization"),
						AverageUtilization: &cpuPercent,
					},
				},
			}},
		},
		Status: &autoscalingv2.HorizontalPodAutoscalerStatus{DesiredReplicas: ptr.To[int32](0)},
	})
}

func ingress(annotations map[string]string, spec networkingv1.IngressSpec) object {
	return composed(networkingv1.Ingress{
		APIVersion: ptr.To(networkingv1.IngressAPIVersionNetworkingK8SIoV1),
		Kind:       ptr.To(networkingv1.IngressKindIngress),
		Metadata:   objectMeta("app1-ingress", "app1", annotations),
		Spec:       &spec,
		Status:     &networkingv1.IngressStatus{LoadBalancer: &networkingv1.IngressLoadBalancerStatus{}},
	})
}

// ingressRule sends one path of a host to the Service.
func ingressRule(host, path, pathType string, port int32) networkingv1.IngressRule {
	return networkingv1.IngressRule{
		Host: &host,
		HTTP: &networkingv1.HTTPIngressRuleValue{Paths: &[]networkingv1.HTTPIngressPath{{
			Path:     &path,
			PathType: &pathType,
			Backend: &networkingv1.IngressBackend{Service: &networkingv1.IngressServiceBackend{
				Name: ptr.To("app1"),
				Port: &networkingv1.ServiceBackendPort{Number: &port},
			}},
		}}},
	}
}

func portName(name string) *utilv1.IntOrString {
	p := &utilv1.IntOrString{}
	if err := p.FromString(name); err != nil {
		panic(fmt.Sprintf("port %s: %v", name, err))
	}
	return p
}

func portNumber(number int) *utilv1.IntOrString {
	p := &utilv1.IntOrString{}
	if err := p.FromInt(number); err != nil {
		panic(fmt.Sprintf("port %d: %v", number, err))
	}
	return p
}

func quantity(s string) resourcev1.Quantity {
	var q resourcev1.Quantity
	if err := q.FromIoK8SApimachineryPkgAPIResourceQuantity0(s); err != nil {
		panic(fmt.Sprintf("quantity %s: %v", s, err))
	}
	return q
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
