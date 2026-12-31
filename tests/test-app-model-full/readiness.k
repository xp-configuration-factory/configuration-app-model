"""
When an App is Ready. The function marks an observed object ready by its own rules, and function-auto-ready judges the objects that the
function left unmarked. The observed Deployment and Service are chosen so that the two differ: both are ready by the function's rule only.
An existing ServiceAccount and an Ingress with an address are ready by either. The function has no rule for a HorizontalPodAutoscaler.
"""

import models.io.upbound.dev.meta.v1alpha1 as metav1alpha1

_time = "2026-01-01T00:00:00Z"

_observed = lambda apiVersion: str, kind: str, resourceName: str, fields: any -> any {
    {
        apiVersion: apiVersion
        kind: kind
        metadata: {
            name: "app1"
            namespace: appNamespace
            annotations: { "crossplane.io/composition-resource-name": resourceName }
        }
        **fields
    }
}

_observedDeployment = lambda available: str -> any {
    _observed("apps/v1", "Deployment", "app1-deployment", {
        # Without availableReplicas, which function-auto-ready waits for.
        status: { conditions: [{ type: "Available", status: available, reason: "Test", lastTransitionTime: _time }] }
    })
}

# A load balancer that has no address yet, which function-auto-ready waits for.
_observedService = lambda spec: any -> any {
    _observed("v1", "Service", "app1-service", { spec: { type: "LoadBalancer", **spec }, status: { loadBalancer: {} } })
}

_observedServiceAccount = {
    apiVersion: "v1"
    kind: "ServiceAccount"
    metadata: {
        name: "app1"
        namespace: appNamespace
        uid: "uid-of-the-serviceaccount"
        annotations: { "crossplane.io/composition-resource-name": "app1-serviceaccount" }
    }
}

_observedIngress = lambda addresses: [any] -> any {
    _observed("networking.k8s.io/v1", "Ingress", "app1-ingress", { status: { loadBalancer: { ingress: addresses } } })
}

_observedHpa = lambda status: any -> any {
    _observed("autoscaling/v2", "HorizontalPodAutoscaler", "app1-hpa", { status: status })
}

_clusterIP = { clusterIP: "10.96.0.10" }
_hostname = [{ hostname: "lb.example.com" }]

_cases = [
    {
        name: "ready"
        observed: [_observedDeployment("True"), _observedService(_clusterIP), _observedServiceAccount, _observedIngress(_hostname)]
        unready: ""
    }
    {
        name: "ready-ingress-ip"
        observed: [_observedDeployment("True"), _observedService(_clusterIP), _observedServiceAccount, _observedIngress([{ ip: "203.0.113.10" }])]
        unready: ""
    }
    {
        name: "unready-ingress-without-address"
        observed: [_observedDeployment("True"), _observedService(_clusterIP), _observedServiceAccount, _observedIngress([])]
        unready: "app1-ingress"
    }
    {
        name: "unready-deployment-unavailable"
        observed: [_observedDeployment("False"), _observedService(_clusterIP), _observedServiceAccount, _observedIngress(_hostname)]
        unready: "app1-deployment"
    }
    {
        name: "unready-service-without-clusterip"
        observed: [_observedDeployment("True"), _observedService({}), _observedServiceAccount, _observedIngress(_hostname)]
        unready: "app1-service"
    }
    {
        name: "unready-hpa"
        observed: [_observedDeployment("True"), _observedService(_clusterIP), _observedServiceAccount, _observedIngress(_hostname), _observedHpa({ currentReplicas: 1, desiredReplicas: 1 })]
        unready: "app1-hpa"
    }
    {
        name: "ready-hpa"
        observed: [_observedDeployment("True"), _observedService(_clusterIP), _observedServiceAccount, _observedIngress(_hostname), _observedHpa({
            currentReplicas: 1
            desiredReplicas: 1
            conditions: [
                { type: "AbleToScale", status: "True", reason: "Test", lastTransitionTime: _time }
                { type: "ScalingActive", status: "True", reason: "Test", lastTransitionTime: _time }
            ]
        })]
        unready: ""
    }
]

_autoscaled = lambda case: any -> bool {
    any_true([o.kind == "HorizontalPodAutoscaler" for o in case.observed])
}

readinessTests = [metav1alpha1.CompositionTest {
    metadata.name: "test-app-model-${case.name}"
    spec: {
        **baseSpec
        xr: newApp(case.name, { parameters: { workloads: { app1: {
            image: { repository: "nginx" }
            serviceAccount: { create: True }
            service: { type: "LoadBalancer", port: 80 }
            autoscaling: { enabled: _autoscaled(case), minReplicas: 1, maxReplicas: 5, targetCPUUtilizationPercentage: 80 }
            ingress: { enabled: True, hosts: [{ host: "web.example.com", paths: [{ path: "/" }] }] }
        } } } })
        observedResources: case.observed
        assertResources: [
            composes(case.name, [deploymentRef] + ([hpaRef] if _autoscaled(case) else []) + [ingressRef, serviceAccountRef, serviceRef]) | {
                status: { "(conditions[?type == 'Ready'] | [0])": {
                    status: "False" if case.unready else "True"
                    if case.unready:
                        message: "Unready resources: ${case.unready}"
                } }
            }
        ]
    }
} for case in _cases]
