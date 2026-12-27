package deploy

import (
	"fmt"
	"maps"
	"strconv"

	"github.com/cuixiaojun001/slipway/internal/store"
)

// DeploymentIDAnnotation identifies the exact rollout requested by Slipway.
const DeploymentIDAnnotation = "slipway.io/deployment-id"

type runtimeTrait struct {
	Type       string `json:"type"`
	Properties any    `json:"properties"`
}

func configureRuntime(comp *component, s AppSpec) {
	var r store.RuntimeConfig
	if s.Runtime != nil {
		r = *s.Runtime
	}
	if r.Port > 0 {
		comp.Properties.Ports[0].Port = r.Port
	}
	if r.CPU > 0 {
		comp.Properties.CPU = fmt.Sprintf("%dm", r.CPU)
	}
	if r.Memory > 0 {
		comp.Properties.Memory = fmt.Sprintf("%dMi", r.Memory)
	}
	add := func(t string, p any) { comp.Traits = append(comp.Traits, runtimeTrait{Type: t, Properties: p}) }
	if r.Replicas > 0 {
		add("scaler", map[string]int{"replicas": r.Replicas})
	}
	if len(r.Labels) > 0 {
		add("labels", r.Labels)
	}
	annotations := map[string]string{}
	maps.Copy(annotations, r.Annotations)
	if s.DeploymentID > 0 {
		// This trait also patches the pod template, so same-image redeploys reload env.
		annotations[DeploymentIDAnnotation] = strconv.FormatInt(s.DeploymentID, 10)
	}
	if len(annotations) > 0 {
		add("annotations", annotations)
	}
	if r.Probe != nil {
		add("startup-probe", map[string]any{"httpGet": map[string]any{"path": r.Probe.Path, "port": comp.Properties.Ports[0].Port}, "periodSeconds": r.Probe.Period, "failureThreshold": r.Probe.Failures})
	}
	vols := map[string][]map[string]any{}
	for _, v := range r.ConfigMaps {
		vols["configMap"] = append(vols["configMap"], map[string]any{"name": v.Name, "mountPath": v.Path, "readOnly": true, "data": v.Data})
	}
	for _, v := range r.Secrets {
		vols["secret"] = append(vols["secret"], map[string]any{"name": v.Ref, "mountPath": v.Path, "readOnly": true, "mountOnly": true})
	}
	// Claims are provisioned separately so removing a mount cannot garbage-collect data.
	singlePod := false
	for _, v := range r.Claims {
		singlePod = singlePod || v.SinglePod || v.Mode == "ReadWriteOncePod"
		vols["pvc"] = append(vols["pvc"], map[string]any{"name": v.Name, "mountPath": v.Path, "mountOnly": true})
	}
	// A surge pod cannot attach a claim until the old pod has stopped.
	if singlePod {
		add("k8s-update-strategy", map[string]any{"targetKind": "Deployment", "strategy": map[string]string{"type": "Recreate"}})
	}
	if len(vols) > 0 {
		add("storage", vols)
	}
}
