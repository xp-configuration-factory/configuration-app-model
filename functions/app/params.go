package main

import (
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"strings"

	"k8s.io/utils/ptr"

	"github.com/crossplane/function-sdk-go/errors"

	corev1 "dev.upbound.io/models/io/k8s/core/v1"
)

// parameters are the XR's spec.parameters.
type parameters struct {
	workloads []*workload // by name
}

// workload is an entry of spec.parameters.workloads. A pointer is as the XR has
// it: nil is a field it doesn't set. What the Pods get as it is has the type
// it has there.
type workload struct {
	name string

	ReplicaCount     *int32            `json:"replicaCount"`
	Image            image             `json:"image"`
	ImagePullSecrets []imagePullSecret `json:"imagePullSecrets"`

	ServiceAccount *serviceAccountParameters `json:"serviceAccount"`
	Service        serviceParameters         `json:"service"`
	Ingress        *ingressParameters        `json:"ingress"`
	Autoscaling    autoscaling               `json:"autoscaling"`

	PodAnnotations     *map[string]string           `json:"podAnnotations"`
	PodLabels          map[string]string            `json:"podLabels"`
	PodSecurityContext *corev1.PodSecurityContext   `json:"podSecurityContext"`
	SecurityContext    *corev1.SecurityContext      `json:"securityContext"`
	LivenessProbe      *corev1.Probe                `json:"livenessProbe"`
	ReadinessProbe     *corev1.Probe                `json:"readinessProbe"`
	Resources          *corev1.ResourceRequirements `json:"resources"`
	VolumeMounts       *[]corev1.VolumeMount        `json:"volumeMounts"`
	Volumes            *[]corev1.Volume             `json:"volumes"`
	NodeSelector       *map[string]string           `json:"nodeSelector"`
	Affinity           *corev1.Affinity             `json:"affinity"`
	Tolerations        *[]corev1.Toleration         `json:"tolerations"`
}

type image struct {
	Repository *string `json:"repository"`
	Tag        string  `json:"tag"`
	PullPolicy *string `json:"pullPolicy"`
}

type imagePullSecret struct {
	Name string `json:"name"`
}

type serviceAccountParameters struct {
	Create      *bool              `json:"create"`
	Automount   *bool              `json:"automount"`
	Annotations *map[string]string `json:"annotations"`
	Name        string             `json:"name"`
}

type serviceParameters struct {
	Type *string `json:"type"`
	Port *int32  `json:"port"`
}

type ingressParameters struct {
	Enabled     bool               `json:"enabled"`
	ClassName   string             `json:"className"`
	Annotations *map[string]string `json:"annotations"`
	Hosts       []ingressHost      `json:"hosts"`
	TLS         []ingressTLS       `json:"tls"`
}

type ingressHost struct {
	Host  *string        `json:"host"`
	Paths *[]ingressPath `json:"paths"`
}

type ingressPath struct {
	Path     *string `json:"path"`
	PathType *string `json:"pathType"`
}

type ingressTLS struct {
	Hosts      *[]string `json:"hosts"`
	SecretName *string   `json:"secretName"`
}

type autoscaling struct {
	Enabled                        *bool  `json:"enabled"`
	MinReplicas                    *int32 `json:"minReplicas"`
	MaxReplicas                    *int32 `json:"maxReplicas"`
	TargetCPUUtilizationPercentage *int32 `json:"targetCPUUtilizationPercentage"`
}

// parseParameters reads the workloads of an XR. One without any is no error.
func parseParameters(xr any) (*parameters, error) {
	var app struct {
		Spec struct {
			Parameters struct {
				Workloads map[string]json.RawMessage `json:"workloads"`
			} `json:"parameters"`
		} `json:"spec"`
	}
	if err := convertViaJSON(&app, xr); err != nil {
		return nil, errors.Wrap(err, "cannot read spec.parameters.workloads")
	}

	p := &parameters{}
	var invalid []error
	for _, name := range slices.Sorted(maps.Keys(app.Spec.Parameters.Workloads)) {
		w := &workload{name: name}
		if err := json.Unmarshal(app.Spec.Parameters.Workloads[name], w); err != nil {
			return nil, errors.Wrapf(err, "cannot read %s", w.path(""))
		}
		p.workloads = append(p.workloads, w)
		invalid = append(invalid, w.validate())
	}
	if err := errors.Join(invalid...); err != nil {
		return nil, err
	}
	return p, nil
}

// validate checks what more than one component needs.
func (w *workload) validate() error {
	return w.required(map[string]bool{
		"serviceAccount":      w.ServiceAccount != nil,
		"service.port":        w.Service.Port != nil,
		"autoscaling.enabled": w.Autoscaling.Enabled != nil,
	})
}

// path is where the XR has a field of the workload.
func (w *workload) path(field string) string {
	return strings.TrimSuffix("spec.parameters.workloads."+w.name+"."+field, ".")
}

// required returns an error that names every field of the workload that isn't
// set.
func (w *workload) required(isSet map[string]bool) error {
	var missing []string
	for _, field := range slices.Sorted(maps.Keys(isSet)) {
		if !isSet[field] {
			missing = append(missing, w.path(field))
		}
	}
	if len(missing) > 0 {
		return errors.Errorf("required but not set: %s", strings.Join(missing, ", "))
	}
	return nil
}

// validateEach runs a component's check on every workload.
func validateEach(in *input, validate func(w *workload) error) error {
	var invalid []error
	for _, w := range in.workloads {
		invalid = append(invalid, validate(w))
	}
	if err := errors.Join(invalid...); err != nil {
		return err
	}
	return nil
}

// unlessEmpty leaves out a map, a list or an object that has nothing in it. A
// false or a 0 in it is something.
func unlessEmpty[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := reflect.ValueOf(*p)
	switch v.Kind() {
	case reflect.Map, reflect.Slice:
		if v.Len() == 0 {
			return nil
		}
	default:
		if v.IsZero() {
			return nil
		}
	}
	return p
}

// unlessEmptyString leaves out an empty string.
func unlessEmptyString(s string) *string {
	if s == "" {
		return nil
	}
	return ptr.To(s)
}
