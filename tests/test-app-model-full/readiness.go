package main

import (
	"maps"

	metav1alpha1 "dev.upbound.io/models/io/upbound/dev/meta/v1alpha1"
)

// When an App is Ready. The function marks an observed object ready by its own rules, and function-auto-ready judges the
// objects that the function left unmarked. The observed Deployment and Service are chosen so that the two differ: both are
// ready by the function's rule only. An existing ServiceAccount and an Ingress with an address are ready by either. The
// function has no rule for a HorizontalPodAutoscaler.

const lastTransitionTime = "2026-01-01T00:00:00Z"

func readiness() []metav1alpha1.CompositionTest {
	clusterIP := object{"clusterIP": "10.96.0.10"}
	hostname := object{"hostname": "lb.example.com"}
	notScaling := object{"currentReplicas": 1, "desiredReplicas": 1}
	scaling := object{"currentReplicas": 1, "desiredReplicas": 1, "conditions": []object{
		condition("AbleToScale", "True"),
		condition("ScalingActive", "True"),
	}}

	cases := []struct {
		name     string
		observed []object // besides the ServiceAccount
		hpa      object   // the status of the observed HorizontalPodAutoscaler; without one, autoscaling is off
		unready  string   // the object that the App waits for; the App is Ready if empty
	}{
		{
			name:     "ready",
			observed: []object{observedDeployment("True"), observedService(clusterIP), observedIngress(hostname)},
		},
		{
			name: "ready-ingress-ip",
			observed: []object{
				observedDeployment("True"), observedService(clusterIP), observedIngress(object{"ip": "203.0.113.10"}),
			},
		},
		{
			name:     "unready-ingress-without-address",
			observed: []object{observedDeployment("True"), observedService(clusterIP), observedIngress()},
			unready:  "app1-ingress",
		},
		{
			name:     "unready-deployment-unavailable",
			observed: []object{observedDeployment("False"), observedService(clusterIP), observedIngress(hostname)},
			unready:  "app1-deployment",
		},
		{
			name:     "unready-service-without-clusterip",
			observed: []object{observedDeployment("True"), observedService(nil), observedIngress(hostname)},
			unready:  "app1-service",
		},
		{
			name:     "unready-hpa",
			observed: []object{observedDeployment("True"), observedService(clusterIP), observedIngress(hostname)},
			hpa:      notScaling,
			unready:  "app1-hpa",
		},
		{
			name:     "ready-hpa",
			observed: []object{observedDeployment("True"), observedService(clusterIP), observedIngress(hostname)},
			hpa:      scaling,
		},
	}

	var tests []metav1alpha1.CompositionTest
	for _, c := range cases {
		observed := append(c.observed, observedServiceAccount())
		refs := []object{deploymentRef, ingressRef, serviceAccountRef, serviceRef}
		if c.hpa != nil {
			observed = append(observed, observedObject("autoscaling/v2", "HorizontalPodAutoscaler", "app1-hpa", object{"status": c.hpa}))
			refs = []object{deploymentRef, hpaRef, ingressRef, serviceAccountRef, serviceRef}
		}
		ready := object{"status": "True"}
		if c.unready != "" {
			ready = object{"status": "False", "message": "Unready resources: " + c.unready}
		}
		tests = append(tests, testCase{
			name:   "test-app-model-" + c.name,
			xrName: c.name,
			spec: app1(object{
				"image":          object{"repository": "nginx"},
				"serviceAccount": object{"create": true},
				"service":        object{"type": "LoadBalancer", "port": 80},
				"autoscaling": object{
					"enabled": c.hpa != nil, "minReplicas": 1, "maxReplicas": 5, "targetCPUUtilizationPercentage": 80,
				},
				"ingress": object{
					"enabled": true,
					"hosts":   []object{{"host": "web.example.com", "paths": []object{{"path": "/"}}}},
				},
			}),
			observed:  observed,
			wantRefs:  refs,
			wantReady: ready,
		}.build())
	}
	return tests
}

// observedDeployment has no availableReplicas, which function-auto-ready waits for.
func observedDeployment(available string) object {
	return observedObject("apps/v1", "Deployment", "app1-deployment", object{
		"status": object{"conditions": []object{condition("Available", available)}},
	})
}

// observedService is a load balancer that has no address yet, which function-auto-ready waits for.
func observedService(spec object) object {
	s := object{"type": "LoadBalancer"}
	maps.Copy(s, spec)
	return observedObject("v1", "Service", "app1-service", object{"spec": s, "status": object{"loadBalancer": object{}}})
}

func observedIngress(addresses ...object) object {
	return observedObject("networking.k8s.io/v1", "Ingress", "app1-ingress", object{
		"status": object{"loadBalancer": object{"ingress": append([]object{}, addresses...)}},
	})
}

// observedServiceAccount has a uid, by which the function knows that it exists.
func observedServiceAccount() object {
	o := observedObject("v1", "ServiceAccount", "app1-serviceaccount", nil)
	o["metadata"].(object)["uid"] = "uid-of-the-serviceaccount"
	return o
}

// observedObject is a composed object as it is on the control plane, with these fields besides its metadata.
func observedObject(apiVersion, kind, resourceName string, fields object) object {
	o := object{
		"apiVersion": apiVersion,
		"kind":       kind,
		"metadata": object{
			"name":        "app1",
			"namespace":   defaultNamespace,
			"annotations": object{resourceNameAnnotation: resourceName},
		},
	}
	maps.Copy(o, fields)
	return o
}

func condition(conditionType, status string) object {
	return object{"type": conditionType, "status": status, "reason": "Test", "lastTransitionTime": lastTransitionTime}
}
