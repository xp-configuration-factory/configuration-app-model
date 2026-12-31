"""
The App in examples/app/example.yaml: a Deployment, a Service and a ServiceAccount, and nothing of what the example leaves empty.

A key in parentheses is an expression on the object at its level. Expectations ignore fields and map keys they don't name, so these
keys pin what must not be there. The models have no such keys, so the expectations are plain dicts.
"""

import models.io.upbound.dev.meta.v1alpha1 as metav1alpha1

_labels = {
    "app.kubernetes.io/instance": "app1"
    "app.kubernetes.io/managed-by": "crossplane"
    "app.kubernetes.io/name": "app1"
    "app.kubernetes.io/version": "1.16.0"
}

# The Deployment's selector is immutable, so it has these two labels and no others.
_selectorLabels = {
    "(length(keys(@)))": 2
    "app.kubernetes.io/instance": "app1"
    "app.kubernetes.io/name": "app1"
}

# No label and no annotation beyond these; Crossplane's own (crossplane.io/) don't count.
_metadata = lambda resourceName: str -> any {
    {
        name: "app1"
        namespace: "default"
        annotations: { "crossplane.io/composition-resource-name": resourceName }
        labels: _labels
        "(length(keys(annotations)[?!starts_with(@, 'crossplane.io/')]))": 0
        "(length(keys(labels)[?!starts_with(@, 'crossplane.io/')]))": 4
    }
}

_probe = { httpGet: { path: "/", port: "http" } }

_items = [
    metav1alpha1.CompositionTest{
        metadata.name: "test-app-model-simple"
        spec: {
            compositionPath: "apis/apps/composition.yaml"
            xrPath: "examples/app/example.yaml"
            xrdPath: "apis/apps/definition.yaml"
            timeoutSeconds: 60
            validate: False
            assertResources: [
                {
                    apiVersion: "platform.upbound.io/v1"
                    kind: "App"
                    metadata: { name: "example", namespace: "default" }
                    # The App composes exactly these objects: the list has to match in full.
                    spec: { crossplane: { resourceRefs: [
                        { apiVersion: "apps/v1", kind: "Deployment", name: "app1" }
                        { apiVersion: "v1", kind: "ServiceAccount", name: "app1" }
                        { apiVersion: "v1", kind: "Service", name: "app1" }
                    ] } }
                    # Nothing is ready before it exists.
                    status: { "(conditions[?type == 'Ready'] | [0])": {
                        status: "False"
                        message: "Unready resources: app1-deployment, app1-service, and app1-serviceaccount"
                    } }
                }
                {
                    apiVersion: "apps/v1"
                    kind: "Deployment"
                    metadata: _metadata("app1-deployment")
                    spec: {
                        replicas: 1
                        selector: { matchLabels: _selectorLabels }
                        template: {
                            metadata: { "(annotations == null)": True, labels: _selectorLabels }
                            # What is empty in the example is left out, on the Pod and on its container.
                            spec: {
                                "(sort(keys(@)))": ["containers", "serviceAccountName"]
                                serviceAccountName: "app1"
                                containers: [{
                                    "(sort(keys(@)[?@ != 'resources']))": ["image", "imagePullPolicy", "livenessProbe", "name", "ports", "readinessProbe"]
                                    # A render has `resources: {}` in every container, whatever the function sets.
                                    "(length(keys(resources || `{}`)))": 0
                                    name: "app1"
                                    image: "nginx:latest"
                                    imagePullPolicy: "IfNotPresent"
                                    ports: [{ name: "http", containerPort: 80, protocol: "TCP" }]
                                    livenessProbe: _probe
                                    readinessProbe: _probe
                                }]
                            }
                        }
                    }
                }
                {
                    apiVersion: "v1"
                    kind: "Service"
                    metadata: _metadata("app1-service")
                    spec: {
                        type: "ClusterIP"
                        ports: [{ name: "http", port: 80, protocol: "TCP", targetPort: "http" }]
                        selector: _selectorLabels
                    }
                }
                {
                    apiVersion: "v1"
                    kind: "ServiceAccount"
                    metadata: _metadata("app1-serviceaccount")
                    automountServiceAccountToken: True
                }
            ]
        }
    }
]
items = _items
