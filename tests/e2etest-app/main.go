// Package main generates the E2ETest for the App: apply one, wait until it is Ready, delete it. It is Ready when its
// Deployment is available, so the test needs a control plane that runs the Pod. It needs no cloud and no credentials.
package main

import (
	"encoding/json"
	"fmt"
	"os"

	"k8s.io/utils/ptr"
	"sigs.k8s.io/yaml"

	metav1 "dev.upbound.io/models/io/k8s/meta/v1"
	metav1alpha1 "dev.upbound.io/models/io/upbound/dev/meta/v1alpha1"
	platformv1 "dev.upbound.io/models/io/upbound/platform/v1"
)

func main() {
	test := metav1alpha1.E2ETest{
		APIVersion: ptr.To(metav1alpha1.E2ETestAPIVersionmetaDevUpboundIoV1Alpha1),
		Kind:       ptr.To(metav1alpha1.E2ETestKindE2ETest),
		Metadata:   &metav1.ObjectMeta{Name: ptr.To("app")},
		Spec: &metav1alpha1.E2ETestSpec{
			Crossplane: &metav1alpha1.E2ETestSpecCrossplane{
				AutoUpgrade: &metav1alpha1.E2ETestSpecCrossplaneAutoUpgrade{
					Channel: ptr.To(metav1alpha1.E2ETestSpecCrossplaneAutoUpgradeChannelNone),
				},
				State:   ptr.To(metav1alpha1.E2ETestSpecCrossplaneStateRunning),
				Version: ptr.To("2.5.0-up.2"),
			},
			DefaultConditions:     &[]string{"Ready"},
			Manifests:             &[]metav1alpha1.E2ETestSpecManifestsItem{toMap(app())},
			SkipDelete:            ptr.To(false),
			SetupTimeoutSeconds:   ptr.To(600),
			TimeoutSeconds:        ptr.To(1800),
			CleanupTimeoutSeconds: ptr.To(600),
		},
	}
	out, err := yaml.Marshal(map[string]any{"items": []any{test}})
	if err != nil {
		fmt.Fprintf(os.Stderr, "encoding YAML: %v\n", err)
		os.Exit(1)
	}
	fmt.Print(string(out))
}

// app has no Ingress and no autoscaling: they become Ready only with an ingress controller and a metrics server, which a
// control plane doesn't have.
func app() platformv1.App {
	return platformv1.App{
		APIVersion: ptr.To(platformv1.AppAPIVersionplatformUpboundIoV1),
		Kind:       ptr.To(platformv1.AppKindApp),
		Metadata: &metav1.ObjectMeta{
			Name:      ptr.To("configuration-app-model"),
			Namespace: ptr.To("default"),
		},
		Spec: &platformv1.AppSpec{
			Parameters: &platformv1.AppSpecParameters{
				Workloads: &platformv1.AppSpecParametersWorkloads{
					App1: &platformv1.AppSpecParametersWorkloadsApp1{
						// Upbound's hosted control planes admit a Pod only when its images come from xpkg.upbound.io or
						// xpkg.crossplane.io. This one is public, built for amd64 and arm64, and answers on port 80.
						Image: &platformv1.AppSpecParametersWorkloadsApp1Image{
							Repository: ptr.To("xpkg.upbound.io/solutions/configuration-factory-test-app"),
							Tag:        ptr.To("v1.0.0"),
						},
						// Upbound's hosted control planes also start no container as root, and the image names no user.
						SecurityContext: &platformv1.AppSpecParametersWorkloadsApp1SecurityContext{
							RunAsNonRoot: ptr.To(true),
							RunAsUser:    ptr.To(65532),
						},
						ReplicaCount: ptr.To[float32](1),
						Resources: &platformv1.AppSpecParametersWorkloadsApp1Resources{
							Requests: &map[string]string{"cpu": "10m", "memory": "32Mi"},
							Limits:   &map[string]string{"memory": "64Mi"},
						},
						ReadinessProbe: &platformv1.AppSpecParametersWorkloadsApp1ReadinessProbe{
							HTTPGet: &platformv1.AppSpecParametersWorkloadsApp1ReadinessProbeHTTPGet{
								Path: ptr.To("/"),
								Port: ptr.To("http"),
							},
						},
						ServiceAccount: &platformv1.AppSpecParametersWorkloadsApp1ServiceAccount{
							Create:    ptr.To(true),
							Automount: ptr.To(false),
						},
					},
				},
			},
		},
	}
}

func toMap(model any) map[string]any {
	var out map[string]any
	bs, err := json.Marshal(model)
	if err == nil {
		err = json.Unmarshal(bs, &out)
	}
	if err != nil {
		panic(fmt.Sprintf("converting %T: %v", model, err))
	}
	return out
}
