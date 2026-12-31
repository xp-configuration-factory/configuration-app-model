"""
Inputs that change which objects an App has, or that are easy to lose: autoscaling, an Ingress with its defaults, an App without a
ServiceAccount of its own, missing values, and values that are zero or false.
"""

import models.io.upbound.dev.meta.v1alpha1 as metav1alpha1

_autoscalingOff = { enabled: False, minReplicas: 1, maxReplicas: 100, targetCPUUtilizationPercentage: 80 }

_expectedService = lambda type: str, port: int -> any {
    {
        apiVersion: "v1"
        kind: "Service"
        metadata: composedMetadata("app1-service", "app1", {})
        spec: {
            type: type
            ports: [{ name: "http", port: port, protocol: "TCP", targetPort: "http" }]
            selector: onlySelectorLabels
        }
    }
}

_autoscaling = metav1alpha1.CompositionTest {
    metadata.name: "test-app-model-autoscaling-ingress-no-serviceaccount"
    spec: {
        **baseSpec
        xr: newApp("autoscaled", { parameters: { workloads: { app1: {
            replicaCount: 3    # has no effect while autoscaling is on
            image: { repository: "ghcr.io/example/web", tag: "2.3.4", pullPolicy: "Always" }
            serviceAccount: { create: False }
            service: { type: "NodePort", port: 8080 }
            autoscaling: { enabled: True, minReplicas: 2, maxReplicas: 7, targetCPUUtilizationPercentage: 65 }
            podLabels: { tier: "backend" }
            ingress: {
                enabled: True
                hosts: [{ host: "web.example.com", paths: [{ path: "/shop" }] }]
            }
        } } } })
        assertResources: [
            composes("autoscaled", [deploymentRef, hpaRef, ingressRef, serviceRef])
            {
                apiVersion: "autoscaling/v2"
                kind: "HorizontalPodAutoscaler"
                metadata: composedMetadata("app1-hpa", "app1", {})
                spec: {
                    scaleTargetRef: { apiVersion: "apps/v1", kind: "Deployment", name: "app1" }
                    minReplicas: 2
                    maxReplicas: 7
                    metrics: [{
                        type: "Resource"
                        resource: { name: "cpu", target: { type: "Utilization", averageUtilization: 65 } }
                    }]
                }
            }
            {
                apiVersion: "apps/v1"
                kind: "Deployment"
                metadata: composedMetadata("app1-deployment", "app1", {})
                spec: {
                    # The HorizontalPodAutoscaler owns the number of replicas.
                    "(replicas == null)": True
                    selector: { matchLabels: onlySelectorLabels }
                    template: {
                        metadata: { labels: { "(length(keys(@)))": 3, tier: "backend", **selectorLabels } }
                        spec: {
                            serviceAccountName: "default"
                            containers: [{
                                name: "app1"
                                image: "ghcr.io/example/web:2.3.4"
                                imagePullPolicy: "Always"
                                ports: [{ name: "http", containerPort: 8080, protocol: "TCP" }]
                            }]
                        }
                    }
                }
            }
            _expectedService("NodePort", 8080)
            {
                apiVersion: "networking.k8s.io/v1"
                kind: "Ingress"
                metadata: composedMetadata("app1-ingress", "app1", {})
                spec: {
                    "(ingressClassName == null)": True
                    "(tls == null)": True
                    rules: [{
                        host: "web.example.com"
                        http: { paths: [{
                            path: "/shop"
                            pathType: "ImplementationSpecific"
                            backend: { service: { name: "app1", port: { number: 8080 } } }
                        }] }
                    }]
                }
            }
        ]
    }
}

# Only what the function can't do without, and the name of a ServiceAccount that exists already.
_missingValues = metav1alpha1.CompositionTest {
    metadata.name: "test-app-model-missing-values-existing-serviceaccount"
    spec: {
        **baseSpec
        xr: newApp("missing-values", { parameters: { workloads: { app1: {
            image: { repository: "httpd" }
            serviceAccount: { create: False, name: "shared-account" }
            service: { type: "ClusterIP", port: 9090 }
            autoscaling: _autoscalingOff
            ingress: {}
        } } } })
        assertResources: [
            composes("missing-values", [deploymentRef, serviceRef])
            {
                apiVersion: "apps/v1"
                kind: "Deployment"
                metadata: composedMetadata("app1-deployment", "app1", {})
                spec: {
                    "(replicas == null)": True
                    selector: { matchLabels: onlySelectorLabels }
                    template: {
                        metadata: { "(annotations == null)": True, labels: onlySelectorLabels }
                        spec: {
                            "(sort(keys(@)))": ["containers", "serviceAccountName"]
                            serviceAccountName: "shared-account"
                            containers: [{
                                "(sort(keys(@)[?@ != 'resources']))": ["image", "imagePullPolicy", "name", "ports"]
                                # A render has `resources: {}` in every container, whatever the function sets.
                                "(length(keys(resources || `{}`)))": 0
                                name: "app1"
                                image: "httpd:latest"
                                imagePullPolicy: "IfNotPresent"
                                ports: [{ name: "http", containerPort: 9090, protocol: "TCP" }]
                            }]
                        }
                    }
                }
            }
            _expectedService("ClusterIP", 9090)
        ]
    }
}

# Zero and false are values, not missing ones.
_zeroAndFalse = metav1alpha1.CompositionTest {
    metadata.name: "test-app-model-zero-and-false"
    spec: {
        **baseSpec
        xr: newApp("zero-and-false", { parameters: { workloads: { app1: {
            replicaCount: 0
            image: { repository: "nginx", tag: "1.27" }
            serviceAccount: { create: True, automount: False }
            service: { type: "ClusterIP", port: 80 }
            autoscaling: _autoscalingOff
            ingress: { enabled: False }
            podSecurityContext: { fsGroup: 0 }
            securityContext: { readOnlyRootFilesystem: False, runAsNonRoot: False, runAsUser: 0 }
            livenessProbe: { httpGet: { path: "/live", port: "http" }, initialDelaySeconds: 0 }
            readinessProbe: { httpGet: { path: "/ready", port: "http" }, initialDelaySeconds: 0 }
            volumes: [{ name: "certs", secret: { secretName: "certs", optional: False } }]
            volumeMounts: [{ name: "certs", mountPath: "/certs", readOnly: False }]
        } } } })
        assertResources: [
            composes("zero-and-false", [deploymentRef, serviceAccountRef, serviceRef])
            {
                apiVersion: "apps/v1"
                kind: "Deployment"
                metadata: composedMetadata("app1-deployment", "app1", {})
                spec: {
                    replicas: 0
                    selector: { matchLabels: onlySelectorLabels }
                    template: {
                        metadata: { labels: onlySelectorLabels }
                        spec: {
                            serviceAccountName: "app1"
                            securityContext: { fsGroup: 0 }
                            containers: [{
                                name: "app1"
                                image: "nginx:1.27"
                                imagePullPolicy: "IfNotPresent"
                                ports: [{ name: "http", containerPort: 80, protocol: "TCP" }]
                                securityContext: { readOnlyRootFilesystem: False, runAsNonRoot: False, runAsUser: 0 }
                                livenessProbe: { httpGet: { path: "/live", port: "http" }, initialDelaySeconds: 0 }
                                readinessProbe: { httpGet: { path: "/ready", port: "http" }, initialDelaySeconds: 0 }
                                volumeMounts: [{ name: "certs", mountPath: "/certs", readOnly: False }]
                            }]
                            volumes: [{ name: "certs", secret: { secretName: "certs", optional: False } }]
                        }
                    }
                }
            }
            {
                apiVersion: "v1"
                kind: "ServiceAccount"
                metadata: composedMetadata("app1-serviceaccount", "app1", {})
                automountServiceAccountToken: False
            }
            _expectedService("ClusterIP", 80)
        ]
    }
}

# Without a name the ServiceAccount is called like the workload, and without `automount` its token is mounted.
_serviceAccountDefaults = metav1alpha1.CompositionTest {
    metadata.name: "test-app-model-serviceaccount-defaults"
    spec: {
        **baseSpec
        xr: newApp("serviceaccount-defaults", { parameters: { workloads: { app1: {
            image: { repository: "nginx" }
            serviceAccount: { create: True, annotations: { "example.com/role": "web" } }
            service: { type: "ClusterIP", port: 80 }
            autoscaling: _autoscalingOff
            ingress: {}
        } } } })
        assertResources: [
            composes("serviceaccount-defaults", [deploymentRef, serviceAccountRef, serviceRef])
            {
                apiVersion: "v1"
                kind: "ServiceAccount"
                metadata: composedMetadata("app1-serviceaccount", "app1", { "example.com/role": "web" })
                automountServiceAccountToken: True
            }
            {
                apiVersion: "apps/v1"
                kind: "Deployment"
                metadata: composedMetadata("app1-deployment", "app1", {})
                spec: { template: { spec: { serviceAccountName: "app1" } } }
            }
        ]
    }
}

# An App without a workload is valid and composes nothing.
_nothing = [metav1alpha1.CompositionTest {
    metadata.name: "test-app-model-${case.name}"
    spec: {
        **baseSpec
        xr: newApp(case.name, case.spec)
        assertResources: [composes(case.name, [])]
    }
} for case in [
    { name: "empty-parameters", spec: { parameters: {} } }
    { name: "empty-workloads", spec: { parameters: { workloads: {} } } }
    { name: "empty-spec", spec: {} }
]]

variantTests = [_autoscaling, _missingValues, _zeroAndFalse, _serviceAccountDefaults] + _nothing
