package main

import (
	"k8s.io/utils/ptr"

	appsv1 "dev.upbound.io/models/io/k8s/apps/v1"
	autoscalingv2 "dev.upbound.io/models/io/k8s/autoscaling/v2"
	corev1 "dev.upbound.io/models/io/k8s/core/v1"
	networkingv1 "dev.upbound.io/models/io/k8s/networking/v1"
	metav1alpha1 "dev.upbound.io/models/io/upbound/dev/meta/v1alpha1"
)

// Inputs that change which objects an App has, or that are easy to lose: autoscaling, an Ingress with its defaults, an App
// without a ServiceAccount of its own, missing values, and values that are zero or false.

// autoscalingOff has the settings that an App needs even where autoscaling is off.
func autoscalingOff() object {
	return object{"enabled": false, "minReplicas": 1, "maxReplicas": 100, "targetCPUUtilizationPercentage": 80}
}

func autoscalingIngressNoServiceAccount() metav1alpha1.CompositionTest {
	return testCase{
		name:   "test-app-model-autoscaling-ingress-no-serviceaccount",
		xrName: "autoscaled",
		spec: app1(object{
			"replicaCount":   3, // has no effect while autoscaling is on
			"image":          object{"repository": "ghcr.io/example/web", "tag": "2.3.4", "pullPolicy": "Always"},
			"serviceAccount": object{"create": false},
			"service":        object{"type": "NodePort", "port": 8080},
			"autoscaling": object{
				"enabled": true, "minReplicas": 2, "maxReplicas": 7, "targetCPUUtilizationPercentage": 65,
			},
			"podLabels": object{"tier": "backend"},
			"ingress": object{
				"enabled": true,
				"hosts":   []object{{"host": "web.example.com", "paths": []object{{"path": "/shop"}}}},
			},
		}),
		wantRefs: []object{deploymentRef, hpaRef, ingressRef, serviceRef},
		want: []object{
			composed(autoscalingv2.HorizontalPodAutoscaler{
				APIVersion: ptr.To(autoscalingv2.HorizontalPodAutoscalerAPIVersionAutoscalingV2),
				Kind:       ptr.To(autoscalingv2.HorizontalPodAutoscalerKindHorizontalPodAutoscaler),
				Metadata:   objectMeta("app1-hpa", "app1", nil),
				Spec: &autoscalingv2.HorizontalPodAutoscalerSpec{
					ScaleTargetRef: &autoscalingv2.CrossVersionObjectReference{
						APIVersion: ptr.To(string(appsv1.DeploymentAPIVersionAppsV1)),
						Kind:       ptr.To(string(appsv1.DeploymentKindDeployment)),
						Name:       ptr.To("app1"),
					},
					MinReplicas: ptr.To[int32](2),
					MaxReplicas: ptr.To[int32](7),
					Metrics: &[]autoscalingv2.MetricSpec{{
						Type: ptr.To("Resource"),
						Resource: &autoscalingv2.ResourceMetricSource{
							Name: ptr.To("cpu"),
							Target: &autoscalingv2.MetricTarget{
								Type:               ptr.To("Utilization"),
								AverageUtilization: ptr.To[int32](65),
							},
						},
					}},
				},
				Status: &autoscalingv2.HorizontalPodAutoscalerStatus{DesiredReplicas: ptr.To[int32](0)},
			}),
			// The HorizontalPodAutoscaler owns the number of replicas.
			deployment(nil, podTemplate(map[string]string{"tier": "backend"}, corev1.PodSpec{
				ServiceAccountName: ptr.To("default"),
				Containers:         &[]corev1.Container{container("ghcr.io/example/web:2.3.4", "Always", 8080)},
			})),
			service("NodePort", 8080),
			ingress(nil, networkingv1.IngressSpec{
				Rules: &[]networkingv1.IngressRule{
					ingressRule("web.example.com", "/shop", "ImplementationSpecific", 8080),
				},
			}),
		},
	}.build()
}

// missingValuesExistingServiceAccount has only what the function can't do without, and the name of a ServiceAccount that
// exists already.
func missingValuesExistingServiceAccount() metav1alpha1.CompositionTest {
	return testCase{
		name:   "test-app-model-missing-values-existing-serviceaccount",
		xrName: "missing-values",
		spec: app1(object{
			"image":          object{"repository": "httpd"},
			"serviceAccount": object{"create": false, "name": "shared-account"},
			"service":        object{"type": "ClusterIP", "port": 9090},
			"autoscaling":    autoscalingOff(),
			"ingress":        object{},
		}),
		wantRefs: []object{deploymentRef, serviceRef},
		want: []object{
			deployment(nil, podTemplate(nil, corev1.PodSpec{
				ServiceAccountName: ptr.To("shared-account"),
				Containers:         &[]corev1.Container{container("httpd:latest", "IfNotPresent", 9090)},
			})),
			service("ClusterIP", 9090),
		},
	}.build()
}

// zeroAndFalse: zero and false are values, not missing ones.
func zeroAndFalse() metav1alpha1.CompositionTest {
	web := container("nginx:1.27", "IfNotPresent", 80)
	web.SecurityContext = &corev1.SecurityContext{
		ReadOnlyRootFilesystem: ptr.To(false),
		RunAsNonRoot:           ptr.To(false),
		RunAsUser:              ptr.To[int64](0),
	}
	web.LivenessProbe = httpProbe("/live", 0)
	web.ReadinessProbe = httpProbe("/ready", 0)
	web.VolumeMounts = &[]corev1.VolumeMount{
		{Name: ptr.To("certs"), MountPath: ptr.To("/certs"), ReadOnly: ptr.To(false)},
	}
	return testCase{
		name:   "test-app-model-zero-and-false",
		xrName: "zero-and-false",
		spec: app1(object{
			"replicaCount":       0,
			"image":              object{"repository": "nginx", "tag": "1.27"},
			"serviceAccount":     object{"create": true, "automount": false},
			"service":            object{"type": "ClusterIP", "port": 80},
			"autoscaling":        autoscalingOff(),
			"ingress":            object{"enabled": false},
			"podSecurityContext": object{"fsGroup": 0},
			"securityContext":    object{"readOnlyRootFilesystem": false, "runAsNonRoot": false, "runAsUser": 0},
			"livenessProbe":      object{"httpGet": object{"path": "/live", "port": "http"}, "initialDelaySeconds": 0},
			"readinessProbe":     object{"httpGet": object{"path": "/ready", "port": "http"}, "initialDelaySeconds": 0},
			"volumes":            []object{{"name": "certs", "secret": object{"secretName": "certs", "optional": false}}},
			"volumeMounts":       []object{{"name": "certs", "mountPath": "/certs", "readOnly": false}},
		}),
		wantRefs: []object{deploymentRef, serviceAccountRef, serviceRef},
		want: []object{
			deployment(ptr.To[int32](0), podTemplate(nil, corev1.PodSpec{
				ServiceAccountName: ptr.To("app1"),
				SecurityContext:    &corev1.PodSecurityContext{FsGroup: ptr.To[int64](0)},
				Containers:         &[]corev1.Container{web},
				Volumes: &[]corev1.Volume{{
					Name:   ptr.To("certs"),
					Secret: &corev1.SecretVolumeSource{SecretName: ptr.To("certs"), Optional: ptr.To(false)},
				}},
			})),
			serviceAccount("app1", false, nil),
			service("ClusterIP", 80),
		},
	}.build()
}

// serviceAccountDefaults: without a name the ServiceAccount is called like the workload, and without automount its token is
// mounted.
func serviceAccountDefaults() metav1alpha1.CompositionTest {
	return testCase{
		name:   "test-app-model-serviceaccount-defaults",
		xrName: "serviceaccount-defaults",
		spec: app1(object{
			"image":          object{"repository": "nginx"},
			"serviceAccount": object{"create": true, "annotations": object{"example.com/role": "web"}},
			"service":        object{"type": "ClusterIP", "port": 80},
			"autoscaling":    autoscalingOff(),
			"ingress":        object{},
		}),
		wantRefs: []object{deploymentRef, serviceAccountRef, serviceRef},
		want: []object{
			serviceAccount("app1", true, map[string]string{"example.com/role": "web"}),
			deployment(nil, podTemplate(nil, corev1.PodSpec{
				ServiceAccountName: ptr.To("app1"),
				Containers:         &[]corev1.Container{container("nginx:latest", "IfNotPresent", 80)},
			})),
		},
	}.build()
}

// pullSecretsAndProbePorts: the Pods name every pull Secret, in the order of the App. Kubernetes takes the port of a probe as a
// number or as a name, and a string of digits is a number.
func pullSecretsAndProbePorts() metav1alpha1.CompositionTest {
	web := container("registry.example.com/web:1.0", "IfNotPresent", 9000)
	web.LivenessProbe = &corev1.Probe{HTTPGet: &corev1.HTTPGetAction{Path: ptr.To("/live"), Port: portNumber(8080)}}
	web.ReadinessProbe = &corev1.Probe{HTTPGet: &corev1.HTTPGetAction{Path: ptr.To("/ready"), Port: portName("http")}}
	return testCase{
		name:   "test-app-model-pull-secrets-and-probe-ports",
		xrName: "pull-secrets",
		spec: app1(object{
			"image":            object{"repository": "registry.example.com/web", "tag": "1.0"},
			"imagePullSecrets": []object{{"name": "registry"}, {"name": "mirror.example.com"}},
			"serviceAccount":   object{"create": false},
			"service":          object{"type": "ClusterIP", "port": 9000},
			"autoscaling":      autoscalingOff(),
			"ingress":          object{},
			"livenessProbe":    object{"httpGet": object{"path": "/live", "port": "8080"}},
			"readinessProbe":   object{"httpGet": object{"path": "/ready", "port": "http"}},
		}),
		wantRefs: []object{deploymentRef, serviceRef},
		want: []object{
			deployment(nil, podTemplate(nil, corev1.PodSpec{
				ServiceAccountName: ptr.To("default"),
				ImagePullSecrets: &[]corev1.LocalObjectReference{
					{Name: ptr.To("registry")},
					{Name: ptr.To("mirror.example.com")},
				},
				Containers: &[]corev1.Container{web},
			})),
			service("ClusterIP", 9000),
		},
	}.build()
}

// nothingComposed: an App without a workload is valid and composes nothing.
func nothingComposed() []metav1alpha1.CompositionTest {
	return []metav1alpha1.CompositionTest{
		testCase{
			name:   "test-app-model-empty-parameters",
			xrName: "empty-parameters",
			spec:   object{"parameters": object{}},
		}.build(),
		testCase{
			name:   "test-app-model-empty-workloads",
			xrName: "empty-workloads",
			spec:   object{"parameters": object{"workloads": object{}}},
		}.build(),
		testCase{
			name:   "test-app-model-empty-spec",
			xrName: "empty-spec",
			spec:   object{},
		}.build(),
	}
}
