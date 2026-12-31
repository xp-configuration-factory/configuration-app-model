package main

import "github.com/crossplane/function-sdk-go/resource"

// The composition resource names of a workload's objects. Renaming one replaces
// the live object: a new Service has another IP, a new Deployment other Pods.
func keyServiceAccount(workload string) resource.Name {
	return resource.Name(workload + "-serviceaccount")
}
func keyService(workload string) resource.Name    { return resource.Name(workload + "-service") }
func keyDeployment(workload string) resource.Name { return resource.Name(workload + "-deployment") }
func keyIngress(workload string) resource.Name    { return resource.Name(workload + "-ingress") }
func keyHPA(workload string) resource.Name        { return resource.Name(workload + "-hpa") }

// httpPort is the name of the container's port, which the Service refers to.
const httpPort = "http"

const (
	labelName      = "app.kubernetes.io/name"
	labelInstance  = "app.kubernetes.io/instance"
	labelVersion   = "app.kubernetes.io/version"
	labelManagedBy = "app.kubernetes.io/managed-by"
)

// selectorLabels select the Pods of a workload. A Deployment's selector is
// immutable, so another label here breaks every existing one.
func selectorLabels(workload string) map[string]string {
	return map[string]string{
		labelName:     workload,
		labelInstance: workload,
	}
}

// objectLabels are the labels of every composed object of a workload.
func objectLabels(workload string) map[string]string {
	labels := selectorLabels(workload)
	labels[labelVersion] = "1.16.0"
	labels[labelManagedBy] = "crossplane"
	return labels
}
