package deploy

import (
	"fmt"

	"github.com/cuixiaojun001/slipway/internal/naming"
	"github.com/cuixiaojun001/slipway/internal/store"
	"sigs.k8s.io/yaml"
)

// ComponentName is also the name of the Service that KubeVela's webservice creates.
const ComponentName = "main"

type AppSpec struct {
	DeploymentID int64
	Runtime      *store.RuntimeConfig
	ProjectID    int64
	ProjectName  string
	Image        string
	Port         int
	EnvSecret    string   // Secret holding env values; empty means none
	EnvKeys      []string // keys to inject from EnvSecret, one container env var each
}

// Application renders the KubeVela Application that runs a project.
func Application(s AppSpec) ([]byte, error) {
	if err := naming.ValidateProjectName(s.ProjectName); err != nil {
		return nil, err
	}
	if s.Image == "" || s.Port == 0 {
		return nil, fmt.Errorf("deploy: image and port are required")
	}
	if len(s.EnvKeys) > 0 && s.EnvSecret == "" {
		return nil, fmt.Errorf("deploy: env keys require an env secret")
	}

	comp := component{
		Name: ComponentName,
		Type: "webservice",
		// The webservice only renders a Service when ports is set; the Ingress routes to it.
		Properties: properties{
			Image:      s.Image,
			Ports:      []portSpec{{Port: s.Port, Expose: true}},
			ExposeType: "ClusterIP",
		},
	}
	configureRuntime(&comp, s)
	for _, key := range s.EnvKeys {
		comp.Properties.Env = append(comp.Properties.Env, envVar{
			Name:      key,
			ValueFrom: valueFrom{SecretKeyRef: secretKeyRef{Name: s.EnvSecret, Key: key}},
		})
	}

	app := application{
		APIVersion: "core.oam.dev/v1beta1",
		Kind:       "Application",
		Metadata:   objectMeta{Name: naming.AppName(s.ProjectName), Namespace: naming.Namespace(s.ProjectID)},
		Spec:       spec{Components: []component{comp}},
	}
	return yaml.Marshal(app)
}

type application struct {
	APIVersion string     `json:"apiVersion"`
	Kind       string     `json:"kind"`
	Metadata   objectMeta `json:"metadata"`
	Spec       spec       `json:"spec"`
}

type objectMeta struct {
	Name      string `json:"name"`
	Namespace string `json:"namespace,omitempty"`
}

type spec struct {
	Components []component `json:"components"`
}

type component struct {
	Traits     []runtimeTrait `json:"traits,omitempty"`
	Name       string         `json:"name"`
	Type       string         `json:"type"`
	Properties properties     `json:"properties"`
}

type properties struct {
	CPU        string     `json:"cpu,omitempty"`
	Memory     string     `json:"memory,omitempty"`
	Image      string     `json:"image"`
	Ports      []portSpec `json:"ports"`
	ExposeType string     `json:"exposeType,omitempty"`
	Env        []envVar   `json:"env,omitempty"`
}

type portSpec struct {
	Port   int  `json:"port"`
	Expose bool `json:"expose"`
}

type envVar struct {
	Name      string    `json:"name"`
	ValueFrom valueFrom `json:"valueFrom"`
}

type valueFrom struct {
	SecretKeyRef secretKeyRef `json:"secretKeyRef"`
}

type secretKeyRef struct {
	Name string `json:"name"`
	Key  string `json:"key"`
}
