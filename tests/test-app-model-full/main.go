// Package main generates the composition tests for App: the App in examples/app/example-full.yaml, which sets every parameter that
// has an effect, inputs that change what an App composes (variants.go), and when an App is Ready (readiness.go).
package main

import (
	"fmt"
	"os"

	"k8s.io/utils/ptr"
	"sigs.k8s.io/yaml"

	corev1 "dev.upbound.io/models/io/k8s/core/v1"
	networkingv1 "dev.upbound.io/models/io/k8s/networking/v1"
	resourcev1 "dev.upbound.io/models/io/k8s/resource/v1"
	metav1alpha1 "dev.upbound.io/models/io/upbound/dev/meta/v1alpha1"
)

func main() {
	tests := []metav1alpha1.CompositionTest{
		full(),
		autoscalingIngressNoServiceAccount(),
		missingValuesExistingServiceAccount(),
		zeroAndFalse(),
		serviceAccountDefaults(),
		pullSecretsAndProbePorts(),
		onlyImage(),
		partialBlocks(),
		serviceAccountWithoutCreate(),
	}
	tests = append(tests, nothingComposed()...)
	tests = append(tests, readiness()...)
	out, err := yaml.Marshal(map[string]any{"items": tests})
	if err != nil {
		fmt.Fprintf(os.Stderr, "encoding YAML: %v\n", err)
		os.Exit(1)
	}
	fmt.Print(string(out))
}

func full() metav1alpha1.CompositionTest {
	web := container("nginx:1.21", "IfNotPresent", 80)
	web.LivenessProbe = httpProbe("/healthz", 30)
	web.LivenessProbe.PeriodSeconds = ptr.To[int32](10)
	web.ReadinessProbe = httpProbe("/ready", 5)
	web.ReadinessProbe.PeriodSeconds = ptr.To[int32](5)
	web.Resources = &corev1.ResourceRequirements{
		Limits:   &map[string]resourcev1.Quantity{"cpu": quantity("500m"), "memory": quantity("512Mi")},
		Requests: &map[string]resourcev1.Quantity{"cpu": quantity("100m"), "memory": quantity("128Mi")},
	}
	web.SecurityContext = &corev1.SecurityContext{
		Capabilities:           &corev1.Capabilities{Drop: &[]string{"ALL"}},
		ReadOnlyRootFilesystem: ptr.To(true),
		RunAsNonRoot:           ptr.To(true),
		RunAsUser:              ptr.To[int64](1000),
	}
	web.VolumeMounts = &[]corev1.VolumeMount{
		{Name: ptr.To("config-volume"), MountPath: ptr.To("/etc/config"), ReadOnly: ptr.To(true)},
		{Name: ptr.To("secret-volume"), MountPath: ptr.To("/etc/secrets"), ReadOnly: ptr.To(true)},
	}

	pods := podTemplate(map[string]string{"environment": "production", "tier": "frontend"}, corev1.PodSpec{
		ServiceAccountName: ptr.To("my-service-account"),
		SecurityContext:    &corev1.PodSecurityContext{FsGroup: ptr.To[int64](2000)},
		Containers:         &[]corev1.Container{web},
		Volumes: &[]corev1.Volume{
			{Name: ptr.To("config-volume"), ConfigMap: &corev1.ConfigMapVolumeSource{Name: ptr.To("my-config")}},
			{Name: ptr.To("secret-volume"), Secret: &corev1.SecretVolumeSource{
				SecretName: ptr.To("my-secret"),
				Optional:   ptr.To(false),
			}},
		},
		NodeSelector: &map[string]string{"kubernetes.io/arch": "amd64", "node-type": "compute"},
		Affinity: &corev1.Affinity{NodeAffinity: &corev1.NodeAffinity{
			RequiredDuringSchedulingIgnoredDuringExecution: &corev1.NodeSelector{
				NodeSelectorTerms: &[]corev1.NodeSelectorTerm{{
					MatchExpressions: &[]corev1.NodeSelectorRequirement{{
						Key:      ptr.To("kubernetes.io/arch"),
						Operator: ptr.To("In"),
						Values:   &[]string{"amd64"},
					}},
				}},
			},
		}},
		Tolerations: &[]corev1.Toleration{{
			Key:      ptr.To("dedicated"),
			Operator: ptr.To("Equal"),
			Value:    ptr.To("gpu"),
			Effect:   ptr.To("NoSchedule"),
		}},
	})
	pods.Metadata.Annotations = &map[string]string{"prometheus.io/port": "80", "prometheus.io/scrape": "true"}

	return testCase{
		name:      "test-app-model-full",
		example:   "examples/app/example-full.yaml",
		xrName:    "example-full",
		namespace: "test-namespace",
		wantRefs: []object{
			deploymentRef,
			ingressRef,
			{"apiVersion": "v1", "kind": "ServiceAccount", "name": "my-service-account"},
			serviceRef,
		},
		want: []object{
			deployment(ptr.To[int32](2), pods),
			ingress(
				map[string]string{
					"cert-manager.io/cluster-issuer": "letsencrypt-prod",
					"kubernetes.io/ingress.class":    "nginx",
					"kubernetes.io/tls-acme":         "true",
				},
				networkingv1.IngressSpec{
					IngressClassName: ptr.To("nginx"),
					Rules: &[]networkingv1.IngressRule{
						ingressRule("chart-example.local", "/", "ImplementationSpecific", 80),
						ingressRule("api.example.com", "/api", "Prefix", 80),
					},
					TLS: &[]networkingv1.IngressTLS{
						{Hosts: &[]string{"chart-example.local"}, SecretName: ptr.To("chart-example-tls")},
						{Hosts: &[]string{"api.example.com"}, SecretName: ptr.To("api-example-tls")},
					},
				},
			),
			service("ClusterIP", 80),
			serviceAccount("my-service-account", true, map[string]string{
				"eks.amazonaws.com/role-arn": "arn:aws:iam::123456789012:role/my-role",
			}),
		},
	}.build()
}
