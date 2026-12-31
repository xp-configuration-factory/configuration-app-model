# Configuration Application Model

This repository contains an Upbound configuration with one API, `App`, that runs a container image on Kubernetes. Its fields are modeled on the values of the default Helm chart that `helm create` makes.

**An `App` runs in the control plane's own cluster**, in the namespace of the `App`. No provider takes part: Crossplane creates the Kubernetes objects itself. So an `App` can't deploy into another cluster, and the field `providerConfigName` has no effect.

## What an App creates

`App` (`platform.upbound.io/v1`) is a namespaced composite resource. Its workload, `spec.parameters.workloads.app1`, becomes these objects:

| Object | Name | Created |
|---|---|---|
| `Deployment` | `app1` | always |
| `Service` | `app1` | always |
| `ServiceAccount` | `app1`, or `serviceAccount.name` | unless `serviceAccount.create` is `false` |
| `Ingress` | `app1` | with `ingress.enabled: true` |
| `HorizontalPodAutoscaler` | `app1` | with `autoscaling.enabled: true` |

The fields of the workload cover:

- **Image and size:** image, pull secrets, number of Pods, CPU and memory
- **Network:** type and port of the Service, hosts, paths and TLS of the Ingress
- **Health:** liveness and readiness probes over HTTP
- **Scaling and placement:** autoscaling by CPU use, node selector, node affinity, tolerations
- **Security:** `fsGroup` for the Pod; `runAsUser`, `runAsNonRoot`, `readOnlyRootFilesystem` and the capabilities to drop for the container
- **Volumes:** files from a ConfigMap or a Secret that already exists in the namespace. There is no persistent storage.

The package creates no roles or role bindings: what the ServiceAccount may do in the cluster is up to you.

The [XRD](apis/apps/definition.yaml) describes every field with its default.

## Before you install

### One App per namespace

The objects are named after the workload, `app1`, not after the `App`. A second `App` in the same namespace wants the same objects: it stays unsynced until the first one is deleted, and then takes the names over. Give each `App` a namespace of its own.

### Not together with configuration-app

This package and [configuration-app](https://github.com/upbound/configuration-app) both define `apps.platform.upbound.io`, for different APIs, so they can't be installed on the same control plane. That also rules out a control plane with [platform-ref-aws](https://github.com/upbound/platform-ref-aws), [platform-ref-azure](https://github.com/upbound/platform-ref-azure) or [platform-ref-gcp](https://github.com/upbound/platform-ref-gcp), which depend on `configuration-app`.

### Prerequisites

- **Crossplane v2.**
- **For `ingress.enabled`, an ingress controller** in the cluster. The `App` becomes Ready only when the Ingress has an address.
- **For `autoscaling.enabled`, a metrics server** in the cluster and a CPU request in `resources.requests`. Without them the application runs, but the `App` doesn't become Ready.
- **The right for Crossplane to manage the objects.** Upbound Crossplane (UXP) has it. Open-source Crossplane has it for Deployments, Services and ServiceAccounts, but not for Ingresses and HorizontalPodAutoscalers. To use those, [grant Crossplane access](https://docs.crossplane.io/latest/composition/compositions/#grant-access-to-composed-resources) with this `ClusterRole`:

  ```yaml
  apiVersion: rbac.authorization.k8s.io/v1
  kind: ClusterRole
  metadata:
    name: configuration-app-model:aggregate-to-crossplane
    labels:
      rbac.crossplane.io/aggregate-to-crossplane: "true"
  rules:
  - apiGroups:
    - networking.k8s.io
    resources:
    - ingresses
    verbs:
    - "*"
  - apiGroups:
    - autoscaling
    resources:
    - horizontalpodautoscalers
    verbs:
    - "*"
  ```

## Deployment

The package has no release yet, only development builds. Run it from source on a local control plane, a kind cluster that `up` creates with Docker:

```bash
up project run --local
```

## Usage

A workload needs only an image:

```yaml
apiVersion: platform.upbound.io/v1
kind: App
metadata:
  name: my-app
  namespace: default
spec:
  parameters:
    workloads:
      app1:
        image:
          repository: nginx
```

This runs one Pod with `nginx:latest`, and a Service that is reachable in the cluster as `app1.default` on port 80. The application has to listen on the port in `service.port`, 80 by default.

More examples:

- [examples/app/example.yaml](examples/app/example.yaml) sets the common fields. Start with this one.
- [examples/app/example-full.yaml](examples/app/example-full.yaml) shows the fields of an `App`. It isn't meant to run as it is: its first lines say what it needs.

## How it is built

- **CompositeResourceDefinition (XRD):** [apis/apps/definition.yaml](apis/apps/definition.yaml) defines the `App` API.
- **Composition:** [apis/apps/composition.yaml](apis/apps/composition.yaml) runs two functions: the embedded one, then `function-auto-ready`, which the package depends on and which marks the `App` ready once its objects are.
- **Embedded function:** [functions/app](functions/app/), written in Go, composes the Kubernetes objects.

## Testing

Test the configuration with the Upbound CLI. Rendering and the composition tests need Docker, but no control plane:

```bash
# Show what an App creates
up composition render --xrd=apis/apps/definition.yaml apis/apps/composition.yaml examples/app/example.yaml

# Run the composition tests
up test run tests/*
```

The end-to-end test, [tests/e2etest-app](tests/e2etest-app/), runs an `App` until its Pod is up and then deletes it, on a control plane that `up` creates for the test. It needs an Upbound login and creates nothing in a cloud account:

```bash
up test run tests/* --e2e
```

## Next Steps

This configuration is a starting point. To build on it:

1. **Change the API** in [apis/apps/definition.yaml](apis/apps/definition.yaml), and the function with it, to match what your applications need.
2. **Add compositions** for other kinds of applications or environments. With more than one composition for `App` installed, an `App` that names none gets a random one, so name it in each `App`:

   ```yaml
   spec:
     crossplane:
       compositionRef:
         name: apps.platform.upbound.io
   ```

3. **Add APIs** for what applications use, such as databases, message queues or monitoring.
4. **Compose more objects** in [functions/app](functions/app/), such as network policies or pod disruption budgets.

To learn more about building application platforms with Upbound, read the documentation at [docs.upbound.io](https://docs.upbound.io/).
