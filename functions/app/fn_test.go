package main

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/go-cmp/cmp"
	"google.golang.org/protobuf/testing/protocmp"

	"github.com/crossplane/function-sdk-go/logging"
	fnv1 "github.com/crossplane/function-sdk-go/proto/v1"
	"github.com/crossplane/function-sdk-go/resource"
)

type object = map[string]any

func mustResource(t *testing.T, v any) *fnv1.Resource {
	t.Helper()
	bs, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return &fnv1.Resource{Resource: resource.MustStructJSON(string(bs))}
}

func xr(t *testing.T, spec object) *fnv1.Resource {
	t.Helper()
	return mustResource(t, object{
		"apiVersion": "platform.upbound.io/v1",
		"kind":       "App",
		"metadata":   object{"name": "orders", "namespace": "team-a"},
		"spec":       spec,
	})
}

func workloads(w object) object {
	return object{"parameters": object{"workloads": w}}
}

// minimal is a workload with only what the function needs.
func minimal() object {
	return object{
		"image":          object{"repository": "nginx"},
		"serviceAccount": object{"create": false},
		"service":        object{"type": "ClusterIP", "port": 80},
		"ingress":        object{"enabled": false},
		"autoscaling": object{
			"enabled":                        false,
			"minReplicas":                    1,
			"maxReplicas":                    5,
			"targetCPUUtilizationPercentage": 80,
		},
	}
}

// with is a minimal workload with a field set.
func with(field string, value any) object {
	w := minimal()
	w[field] = value
	return w
}

// without is a minimal workload that lacks a field: a block, or a field of it.
func without(path ...string) object {
	w := minimal()
	if len(path) == 1 {
		delete(w, path[0])
	} else {
		delete(w[path[0]].(object), path[1])
	}
	return w
}

func run(t *testing.T, req *fnv1.RunFunctionRequest) *fnv1.RunFunctionResponse {
	t.Helper()
	rsp, err := (&Function{log: logging.NewNopLogger()}).RunFunction(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	return rsp
}

// desired returns what an App desires, by composition resource name.
func desired(t *testing.T, spec object) map[string]object {
	t.Helper()
	rsp := run(t, &fnv1.RunFunctionRequest{Observed: &fnv1.State{Composite: xr(t, spec)}})
	if r := rsp.GetResults(); len(r) != 0 {
		t.Fatalf("results: want none, got %v", r)
	}
	got := map[string]object{}
	for name, r := range rsp.GetDesired().GetResources() {
		got[name] = r.GetResource().AsMap()
	}
	return got
}

// at returns the value at a path of an object, nil when there is none. An int
// is an index.
func at(v any, path ...any) any {
	for _, p := range path {
		switch p := p.(type) {
		case string:
			m, _ := v.(object)
			v = m[p]
		case int:
			l, _ := v.([]any)
			if p >= len(l) {
				return nil
			}
			v = l[p]
		}
	}
	return v
}

func wantLabels(name string) object {
	return object{
		"app.kubernetes.io/name":       name,
		"app.kubernetes.io/instance":   name,
		"app.kubernetes.io/version":    "1.16.0",
		"app.kubernetes.io/managed-by": "crossplane",
	}
}

func wantSelector(name string) object {
	return object{"app.kubernetes.io/name": name, "app.kubernetes.io/instance": name}
}

// An App without a workload composes nothing and is no error.
func TestNoWorkload(t *testing.T) {
	for name, spec := range map[string]object{
		"EmptySpec":       {},
		"EmptyParameters": {"parameters": object{}},
		"EmptyWorkloads":  workloads(object{}),
	} {
		t.Run(name, func(t *testing.T) {
			if got := desired(t, spec); len(got) != 0 {
				t.Errorf("composed resources: want none, got %v", got)
			}
		})
	}
}

// Every workload of an App gets its own objects.
func TestTwoWorkloads(t *testing.T) {
	web := minimal()
	web["image"] = object{"repository": "web", "tag": "2"}
	web["service"] = object{"type": "NodePort", "port": 8080}
	web["replicaCount"] = 0
	api := minimal()
	api["image"] = object{"repository": "api", "pullPolicy": "Always"}
	api["serviceAccount"] = object{"create": true, "annotations": object{"example.org/role": "api"}}
	api["ingress"] = object{"enabled": true, "className": "internal", "annotations": object{"example.org/tls": "true"}, "hosts": []any{
		object{"host": "api.example.org", "paths": []any{object{"path": "/"}, object{"path": "/v1", "pathType": "Prefix"}}},
	}}
	api["autoscaling"] = object{"enabled": true, "minReplicas": 2, "maxReplicas": 7, "targetCPUUtilizationPercentage": 65}
	api["replicaCount"] = 3

	metadata := func(name string) object { return object{"name": name, "labels": wantLabels(name)} }
	service := func(name, typ string, port float64) object {
		return object{
			"apiVersion": "v1",
			"kind":       "Service",
			"metadata":   metadata(name),
			"spec": object{
				"type":     typ,
				"selector": wantSelector(name),
				"ports":    []any{object{"name": "http", "port": port, "targetPort": "http", "protocol": "TCP"}},
			},
			"status": object{"loadBalancer": object{}},
		}
	}
	deployment := func(name, image, pullPolicy, serviceAccount string, port float64) object {
		return object{
			"apiVersion": "apps/v1",
			"kind":       "Deployment",
			"metadata":   metadata(name),
			"spec": object{
				"selector": object{"matchLabels": wantSelector(name)},
				"strategy": object{},
				"template": object{
					"metadata": object{"labels": wantSelector(name)},
					"spec": object{
						"serviceAccountName": serviceAccount,
						"containers": []any{object{
							"name":            name,
							"image":           image,
							"imagePullPolicy": pullPolicy,
							"ports":           []any{object{"name": "http", "containerPort": port, "protocol": "TCP"}},
							"resources":       object{},
						}},
					},
				},
			},
			"status": object{},
		}
	}
	path := func(path, pathType string) object {
		return object{
			"path":     path,
			"pathType": pathType,
			"backend":  object{"service": object{"name": "api", "port": object{"number": 80.0}}},
		}
	}
	webDeployment := deployment("web", "web:2", "IfNotPresent", "default", 8080)
	webDeployment["spec"].(object)["replicas"] = 0.0
	want := map[string]object{
		"web-deployment": webDeployment,
		"web-service":    service("web", "NodePort", 8080),
		"api-deployment": deployment("api", "api:latest", "Always", "api", 80),
		"api-service":    service("api", "ClusterIP", 80),
		"api-serviceaccount": {
			"apiVersion":                   "v1",
			"kind":                         "ServiceAccount",
			"metadata":                     object{"name": "api", "labels": wantLabels("api"), "annotations": object{"example.org/role": "api"}},
			"automountServiceAccountToken": true,
		},
		"api-ingress": {
			"apiVersion": "networking.k8s.io/v1",
			"kind":       "Ingress",
			"metadata":   object{"name": "api", "labels": wantLabels("api"), "annotations": object{"example.org/tls": "true"}},
			"spec": object{
				"ingressClassName": "internal",
				"rules": []any{object{"host": "api.example.org", "http": object{"paths": []any{
					path("/", "ImplementationSpecific"), path("/v1", "Prefix"),
				}}}},
			},
			"status": object{"loadBalancer": object{}},
		},
		"api-hpa": {
			"apiVersion": "autoscaling/v2",
			"kind":       "HorizontalPodAutoscaler",
			"metadata":   metadata("api"),
			"spec": object{
				"scaleTargetRef": object{"apiVersion": "apps/v1", "kind": "Deployment", "name": "api"},
				"minReplicas":    2.0,
				"maxReplicas":    7.0,
				"metrics": []any{object{"type": "Resource", "resource": object{
					"name":   "cpu",
					"target": object{"type": "Utilization", "averageUtilization": 65.0},
				}}},
			},
			"status": object{"desiredReplicas": 0.0},
		},
	}
	if diff := cmp.Diff(want, desired(t, workloads(object{"web": web, "api": api}))); diff != "" {
		t.Errorf("composed resources (-want +got):\n%s", diff)
	}
}

// What the Pods get as it is: a false and a 0 are kept. What is empty makes no
// difference to what is unset.
func TestPodSettings(t *testing.T) {
	probe := object{"httpGet": object{"path": "/", "port": "web"}, "initialDelaySeconds": 0.0}
	pod := object{ // by the field of the workload
		"podSecurityContext": object{"fsGroup": 0.0},
		"volumes":            []any{object{"name": "a", "secret": object{"secretName": "b", "optional": false}}},
		"nodeSelector":       object{"disk": ""},
		"affinity": object{"nodeAffinity": object{"requiredDuringSchedulingIgnoredDuringExecution": object{
			"nodeSelectorTerms": []any{object{"matchExpressions": []any{object{"key": "disk", "operator": "In", "values": []any{"ssd"}}}}},
		}}},
		"tolerations": []any{object{"key": "gpu", "operator": "Equal", "value": "", "effect": "NoSchedule"}},
	}
	container := object{
		"securityContext": object{"runAsNonRoot": false, "readOnlyRootFilesystem": false, "runAsUser": 0.0, "capabilities": object{"drop": []any{"ALL"}}},
		"livenessProbe":   probe,
		"readinessProbe":  object{"httpGet": object{"path": "/ready", "port": "http"}, "periodSeconds": 7.0},
		"resources":       object{"limits": object{"cpu": "1.0"}, "requests": object{"memory": "1000Mi"}},
		"volumeMounts":    []any{object{"name": "a", "mountPath": "/a", "readOnly": false}},
	}

	set, empty := minimal(), minimal()
	for _, settings := range []object{pod, container, {"podAnnotations": object{"a": "false"}}} {
		for field, value := range settings {
			set[field] = value
			if _, isList := value.([]any); isList {
				empty[field] = []any{}
			} else {
				empty[field] = object{}
			}
		}
	}
	empty["imagePullSecrets"] = []any{}
	empty["podLabels"] = object{}

	template := func(w object) any {
		return at(desired(t, workloads(object{"app1": w}))["app1-deployment"], "spec", "template")
	}
	if diff := cmp.Diff(template(minimal()), template(empty)); diff != "" {
		t.Errorf("Pod template with empty settings (-without them +got):\n%s", diff)
	}

	got := template(set)
	if diff := cmp.Diff(object{"a": "false"}, at(got, "metadata", "annotations")); diff != "" {
		t.Errorf("annotations (-want +got):\n%s", diff)
	}
	for field, want := range pod {
		inPod := field
		if field == "podSecurityContext" {
			inPod = "securityContext"
		}
		if diff := cmp.Diff(want, at(got, "spec", inPod)); diff != "" {
			t.Errorf("%s (-want +got):\n%s", field, diff)
		}
	}
	for field, want := range container {
		if diff := cmp.Diff(want, at(got, "spec", "containers", 0, field)); diff != "" {
			t.Errorf("%s (-want +got):\n%s", field, diff)
		}
	}
}

// A Secret for the image is named as in the App, in its order.
func TestImagePullSecrets(t *testing.T) {
	names := []any{object{"name": "registry"}, object{"name": "mirror.example.com"}}
	got := desired(t, workloads(object{"app1": with("imagePullSecrets", names)}))["app1-deployment"]
	if diff := cmp.Diff(names, at(got, "spec", "template", "spec", "imagePullSecrets")); diff != "" {
		t.Errorf("imagePullSecrets (-want +got):\n%s", diff)
	}
}

// Kubernetes takes a string only as the name of a port, so one that consists of
// digits becomes a number.
func TestProbePort(t *testing.T) {
	for port, want := range map[string]any{
		"8080":       8080.0,
		"080":        80.0,
		"http":       "http",
		"8080-tcp":   "8080-tcp",
		"+80":        "+80",
		"":           "",
		"2147483648": "2147483648", // more than the field can hold
	} {
		for _, field := range []string{"livenessProbe", "readinessProbe"} {
			t.Run(field+"/"+port, func(t *testing.T) {
				w := with(field, object{"httpGet": object{"port": port}, "periodSeconds": 7})
				got := desired(t, workloads(object{"app1": w}))["app1-deployment"]
				want := object{"httpGet": object{"port": want}, "periodSeconds": 7.0}
				if diff := cmp.Diff(want, at(got, "spec", "template", "spec", "containers", 0, field)); diff != "" {
					t.Errorf("%s (-want +got):\n%s", field, diff)
				}
			})
		}
	}
}

// The labels of the Pods can be added to. One of the function's own is accepted
// with the value it has anyway.
func TestPodLabels(t *testing.T) {
	w := with("podLabels", object{"tier": "web", "app.kubernetes.io/name": "app1", "app.kubernetes.io/version": "2"})
	got := desired(t, workloads(object{"app1": w}))["app1-deployment"]
	want := object{"tier": "web", "app.kubernetes.io/name": "app1", "app.kubernetes.io/instance": "app1", "app.kubernetes.io/version": "2"}
	if diff := cmp.Diff(want, at(got, "spec", "template", "metadata", "labels")); diff != "" {
		t.Errorf("labels of the Pods (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(wantSelector("app1"), at(got, "spec", "selector", "matchLabels")); diff != "" {
		t.Errorf("selector (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(wantLabels("app1"), at(got, "metadata", "labels")); diff != "" {
		t.Errorf("labels of the Deployment (-want +got):\n%s", diff)
	}
}

func TestServiceAccount(t *testing.T) {
	cases := map[string]struct {
		parameters object
		created    any // the name of the ServiceAccount that is created
		automount  any
		used       string // the name of the one the Pods use
	}{
		"Create":           {object{"create": true}, "app1", true, "app1"},
		"CreateNamed":      {object{"create": true, "name": "own", "automount": false}, "own", false, "own"},
		"Existing":         {object{"create": false}, nil, nil, "default"},
		"ExistingNamed":    {object{"create": false, "name": "other", "automount": true}, nil, nil, "other"},
		"CreateUnset":      {object{}, "app1", true, "default"},
		"CreateUnsetNamed": {object{"name": "own"}, "own", true, "own"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got := desired(t, workloads(object{"app1": with("serviceAccount", tc.parameters)}))
			sa := got["app1-serviceaccount"]
			if n := at(sa, "metadata", "name"); n != tc.created {
				t.Errorf("created: want %v, got %v", tc.created, n)
			}
			if a := sa["automountServiceAccountToken"]; a != tc.automount {
				t.Errorf("automountServiceAccountToken: want %v, got %v", tc.automount, a)
			}
			if n := at(got["app1-deployment"], "spec", "template", "spec", "serviceAccountName"); n != tc.used {
				t.Errorf("used by the Pods: want %v, got %v", tc.used, n)
			}
		})
	}
}

// Only what the Ingress sets gets into its spec.
func TestIngressLeavesOutWhatIsEmpty(t *testing.T) {
	for name, tc := range map[string]struct{ parameters, want object }{
		"Unset": {object{"enabled": true}, object{}},
		"Empty": {object{"enabled": true, "className": "", "annotations": object{}, "hosts": []any{}, "tls": []any{}}, object{}},
		"TLS": {
			object{"enabled": true, "tls": []any{object{"hosts": []any{"a"}}, object{"secretName": "b"}}},
			object{"tls": []any{object{"hosts": []any{"a"}}, object{"secretName": "b"}}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			got := desired(t, workloads(object{"app1": with("ingress", tc.parameters)}))["app1-ingress"]
			if diff := cmp.Diff(tc.want, at(got, "spec")); diff != "" {
				t.Errorf("spec (-want +got):\n%s", diff)
			}
			if a := at(got, "metadata", "annotations"); a != nil {
				t.Errorf("annotations: want none, got %v", a)
			}
		})
	}
}

func TestNoMetricForATargetOfZero(t *testing.T) {
	w := with("autoscaling", object{"enabled": true, "minReplicas": 0, "maxReplicas": 5, "targetCPUUtilizationPercentage": 0})
	got := desired(t, workloads(object{"app1": w}))["app1-hpa"]
	if diff := cmp.Diff([]any{}, at(got, "spec", "metrics")); diff != "" {
		t.Errorf("metrics (-want +got):\n%s", diff)
	}
	if n := at(got, "spec", "minReplicas"); n != 0.0 {
		t.Errorf("minReplicas: want 0, got %v", n)
	}
}

// An observed object that is ready is marked so. No other one is marked, as not
// ready either: a later step of the pipeline judges it.
func TestReadiness(t *testing.T) {
	conditions := func(cs ...any) object { return object{"status": object{"conditions": cs}} }
	condition := func(typ, status string) object { return object{"type": typ, "status": status} }
	addresses := func(as ...any) object {
		return object{"status": object{"loadBalancer": object{"ingress": as}}}
	}
	cases := map[string]struct {
		name, kind string
		observed   object
		ready      bool
	}{
		"DeploymentAvailable":      {"app1-deployment", "Deployment", conditions(condition("Progressing", "False"), condition("Available", "True")), true},
		"DeploymentUnavailable":    {"app1-deployment", "Deployment", conditions(condition("Progressing", "True"), condition("Available", "False")), false},
		"DeploymentNew":            {"app1-deployment", "Deployment", object{}, false},
		"ServiceWithIP":            {"app1-service", "Service", object{"spec": object{"clusterIP": "10.0.0.1"}}, true},
		"ServiceWithEmptyIP":       {"app1-service", "Service", object{"spec": object{"clusterIP": ""}}, false},
		"ServiceNew":               {"app1-service", "Service", object{}, false},
		"ServiceAccountWithUID":    {"app1-serviceaccount", "ServiceAccount", object{"metadata": object{"uid": "a"}}, true},
		"ServiceAccountWithoutUID": {"app1-serviceaccount", "ServiceAccount", object{"metadata": object{"name": "app1"}}, false},
		"IngressWithHostname":      {"app1-ingress", "Ingress", addresses(object{"hostname": "a"}), true},
		"IngressWithIP":            {"app1-ingress", "Ingress", addresses(object{"ip": "10.0.0.1"}), true},
		"IngressSecondAddress":     {"app1-ingress", "Ingress", addresses(object{}, object{"ip": "10.0.0.1"}), false},
		"IngressWithoutAddress":    {"app1-ingress", "Ingress", addresses(), false},
		"IngressNew":               {"app1-ingress", "Ingress", object{}, false},
		"HPA":                      {"app1-hpa", "HorizontalPodAutoscaler", conditions(condition("Available", "True"), condition("ScalingActive", "True")), false},
	}
	w := minimal()
	w["serviceAccount"] = object{"create": true}
	w["ingress"] = object{"enabled": true}
	w["autoscaling"].(object)["enabled"] = true
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			observed := object{"apiVersion": "example.org/v1", "kind": tc.kind}
			for k, v := range tc.observed {
				observed[k] = v
			}
			rsp := run(t, &fnv1.RunFunctionRequest{Observed: &fnv1.State{
				Composite: xr(t, workloads(object{"app1": w})),
				Resources: map[string]*fnv1.Resource{tc.name: mustResource(t, observed)},
			}})
			got := rsp.GetDesired().GetResources()
			if len(got) != 5 {
				t.Fatalf("desired resources: want 5, got %d", len(got))
			}
			for n, r := range got {
				want := fnv1.Ready_READY_UNSPECIFIED
				if n == tc.name && tc.ready {
					want = fnv1.Ready_READY_TRUE
				}
				if r.GetReady() != want {
					t.Errorf("%s: want %s, got %s", n, want, r.GetReady())
				}
			}
		})
	}
}

// An App that can't be composed gets one error that names the field. Nothing is
// composed from it, and what earlier steps desire stays as it was.
func TestFatal(t *testing.T) {
	const w = "spec.parameters.workloads.app1."
	host := func(h object) object {
		return with("ingress", object{"enabled": false, "hosts": []any{h}})
	}
	cases := map[string]struct {
		workload object
		want     string
	}{
		"Image":           {without("image"), "required but not set: " + w + "image.repository"},
		"ImageRepository": {without("image", "repository"), "required but not set: " + w + "image.repository"},
		"ServiceAccount":  {without("serviceAccount"), "required but not set: " + w + "serviceAccount"},
		"Service":         {without("service"), "required but not set: " + w + "service.port"},
		"ServiceType":     {without("service", "type"), "required but not set: " + w + "service.type"},
		"ServicePort":     {without("service", "port"), "required but not set: " + w + "service.port"},
		"Ingress":         {without("ingress"), "required but not set: " + w + "ingress"},
		"IngressHost":     {host(object{"paths": []any{}}), "required but not set: " + w + "ingress.hosts[0].host"},
		"IngressPaths":    {host(object{"host": "a"}), "required but not set: " + w + "ingress.hosts[0].paths"},
		"IngressPath": {
			host(object{"host": "a", "paths": []any{object{"path": "/"}, object{"pathType": "Exact"}}}),
			"required but not set: " + w + "ingress.hosts[0].paths[1].path",
		},
		"Autoscaling":            {without("autoscaling"), "required but not set: " + w + "autoscaling.enabled"},
		"AutoscalingEnabled":     {without("autoscaling", "enabled"), "required but not set: " + w + "autoscaling.enabled"},
		"AutoscalingMinReplicas": {without("autoscaling", "minReplicas"), "required but not set: " + w + "autoscaling.minReplicas"},
		"AutoscalingMaxReplicas": {without("autoscaling", "maxReplicas"), "required but not set: " + w + "autoscaling.maxReplicas"},
		"AutoscalingTarget": {
			without("autoscaling", "targetCPUUtilizationPercentage"),
			"required but not set: " + w + "autoscaling.targetCPUUtilizationPercentage",
		},
		"LivenessProbePort": {
			with("livenessProbe", object{"httpGet": object{"path": "/"}}),
			"required but not set: " + w + "livenessProbe.httpGet.port",
		},
		"ReadinessProbePort": {
			with("readinessProbe", object{"httpGet": object{}}),
			"required but not set: " + w + "readinessProbe.httpGet.port",
		},
		"NodeSelectorTerms": {
			with("affinity", object{"nodeAffinity": object{"requiredDuringSchedulingIgnoredDuringExecution": object{}}}),
			"required but not set: " + w + "affinity.nodeAffinity.requiredDuringSchedulingIgnoredDuringExecution.nodeSelectorTerms",
		},
		"ImagePullSecretWithoutName": {
			with("imagePullSecrets", []any{object{"name": "registry"}, object{}}),
			"required but not set: " + w + "imagePullSecrets[1].name",
		},
		"ImagePullSecretWithEmptyName": {
			with("imagePullSecrets", []any{object{"name": ""}}),
			"required but not set: " + w + "imagePullSecrets[0].name",
		},
		"PodLabelName": {
			with("podLabels", object{"app.kubernetes.io/name": "other"}),
			w + `podLabels can't set app.kubernetes.io/name to "other": the Deployment selects its Pods by the value "app1"`,
		},
		"PodLabelInstance": {
			with("podLabels", object{"app.kubernetes.io/instance": "other"}),
			w + `podLabels can't set app.kubernetes.io/instance to "other": the Deployment selects its Pods by the value "app1"`,
		},
		"FractionOfAPort": {
			with("service", object{"type": "ClusterIP", "port": 80.5}),
			"cannot read spec.parameters.workloads.app1: json: cannot unmarshal number 80.5 into Go struct field workload.service.port of type int32",
		},
		"FractionOfAReplica": {
			with("replicaCount", 1.5),
			"cannot read spec.parameters.workloads.app1: json: cannot unmarshal number 1.5 into Go struct field workload.replicaCount of type int32",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			earlier := &fnv1.State{Resources: map[string]*fnv1.Resource{
				"earlier": mustResource(t, object{"apiVersion": "v1", "kind": "ConfigMap"}),
			}}
			rsp := run(t, &fnv1.RunFunctionRequest{
				// The other workload is fine, and isn't composed either.
				Observed: &fnv1.State{Composite: xr(t, workloads(object{"app1": tc.workload, "web": minimal()}))},
				Desired:  earlier,
			})
			var got []string
			for _, r := range rsp.GetResults() {
				got = append(got, r.GetSeverity().String()+" "+r.GetMessage())
			}
			if diff := cmp.Diff([]string{"SEVERITY_FATAL " + tc.want}, got); diff != "" {
				t.Errorf("results (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(earlier, rsp.GetDesired(), protocmp.Transform()); diff != "" {
				t.Errorf("desired state (-want +got):\n%s", diff)
			}
		})
	}
}

// What earlier pipeline steps desire is added to, never replaced.
func TestEarlierStepsAreKept(t *testing.T) {
	rsp := run(t, &fnv1.RunFunctionRequest{
		Observed: &fnv1.State{Composite: xr(t, workloads(object{"app1": minimal()}))},
		Desired: &fnv1.State{
			Composite: mustResource(t, object{"status": object{"earlier": "kept"}}),
			Resources: map[string]*fnv1.Resource{"earlier": mustResource(t, object{"apiVersion": "v1", "kind": "ConfigMap"})},
		},
	})
	for _, n := range []string{"earlier", "app1-deployment", "app1-service"} {
		if _, ok := rsp.GetDesired().GetResources()[n]; !ok {
			t.Errorf("%s isn't desired", n)
		}
	}
	want := object{"earlier": "kept"}
	if diff := cmp.Diff(want, rsp.GetDesired().GetComposite().GetResource().AsMap()["status"]); diff != "" {
		t.Errorf("status (-want +got):\n%s", diff)
	}
}

func TestSameResourceTwiceIsAnError(t *testing.T) {
	in := &input{parameters: &parameters{workloads: []*workload{{name: "app1", ServiceAccount: &serviceAccountParameters{}}}}}
	_, err := compose(in, []component{serviceAccount{}, serviceAccount{}}, nil)
	want := "more than one component builds the resource app1-serviceaccount"
	if err == nil || err.Error() != want {
		t.Errorf("error: want %q, got %v", want, err)
	}
}
