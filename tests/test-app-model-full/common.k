"""
What the cases of this directory share: the paths, the App under test and the parts of an expectation. All .k files here are one
package: they see each other's names without an import, and a name is declared only once.

A key in parentheses is an expression on the object at its level. Expectations ignore fields and map keys they don't name, so these
keys pin what must not be there. The models have no such keys, so the expectations are plain dicts.
"""

appNamespace = "team-a"

baseSpec = {
    compositionPath: "apis/apps/composition.yaml"
    xrdPath: "apis/apps/definition.yaml"
    timeoutSeconds: 60
    validate: False
}

newApp = lambda name: str, spec: any -> any {
    {
        apiVersion: "platform.upbound.io/v1"
        kind: "App"
        metadata: { name: name, namespace: appNamespace }
        spec: spec
    }
}

# The labels that the selectors use. The Deployment's selector is immutable.
selectorLabels = {
    "app.kubernetes.io/instance": "app1"
    "app.kubernetes.io/name": "app1"
}

# Nothing but the selector labels: a selector with `podLabels` in it, for example, is one that no existing Deployment accepts.
onlySelectorLabels = {
    "(length(keys(@)))": 2
    **selectorLabels
}

# The metadata of a composed object. No label and no annotation beyond these; Crossplane's own (crossplane.io/) don't count.
composedMetadata = lambda resourceName: str, objectName: str, ownAnnotations: any -> any {
    {
        name: objectName
        namespace: appNamespace
        annotations: { "crossplane.io/composition-resource-name": resourceName, **ownAnnotations }
        labels: {
            "app.kubernetes.io/managed-by": "crossplane"
            "app.kubernetes.io/version": "1.16.0"
            **selectorLabels
        }
        "(length(keys(annotations)[?!starts_with(@, 'crossplane.io/')]))": len(ownAnnotations)
        "(length(keys(labels)[?!starts_with(@, 'crossplane.io/')]))": 4
    }
}

# References to composed objects, in the order in which Crossplane sorts them.
deploymentRef = { apiVersion: "apps/v1", kind: "Deployment", name: "app1" }
hpaRef = { apiVersion: "autoscaling/v2", kind: "HorizontalPodAutoscaler", name: "app1" }
ingressRef = { apiVersion: "networking.k8s.io/v1", kind: "Ingress", name: "app1" }
serviceAccountRef = { apiVersion: "v1", kind: "ServiceAccount", name: "app1" }
serviceRef = { apiVersion: "v1", kind: "Service", name: "app1" }

# The App composes exactly these objects: the list has to match in full.
composes = lambda name: str, refs: [any] -> any {
    newApp(name, { crossplane: { resourceRefs: refs } })
}
