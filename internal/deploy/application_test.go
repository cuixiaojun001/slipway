package deploy

import (
	"strings"
	"testing"

	"sigs.k8s.io/yaml"
)

func fullSpec() AppSpec {
	return AppSpec{
		ProjectID:   7,
		ProjectName: "my-app",
		Image:       "registry.local/slipway/prj-7:d3",
		Port:        3000,
		EnvSecret:   "prj-7-env",
		EnvKeys:     []string{"DATABASE_URL"},
	}
}

func decode(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := yaml.Unmarshal(raw, &m); err != nil {
		t.Fatalf("output is not valid YAML: %v\n%s", err, raw)
	}
	return m
}

func at(t *testing.T, v any, keys ...string) any {
	t.Helper()
	for _, k := range keys {
		m, ok := v.(map[string]any)
		if !ok {
			t.Fatalf("expected a map before %q, got %T", k, v)
		}
		v = m[k]
	}
	return v
}

func atIndex(t *testing.T, v any, i int) any {
	t.Helper()
	arr, ok := v.([]any)
	if !ok || i >= len(arr) {
		t.Fatalf("expected an array with index %d, got %T (%v)", i, v, v)
	}
	return arr[i]
}

func singleComponent(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	comps, ok := at(t, decode(t, raw), "spec", "components").([]any)
	if !ok || len(comps) != 1 {
		t.Fatalf("expected exactly one component, got %v", comps)
	}
	return comps[0].(map[string]any)
}

func TestApplication(t *testing.T) {
	raw, err := Application(fullSpec())
	if err != nil {
		t.Fatal(err)
	}
	m := decode(t, raw)

	if got := at(t, m, "apiVersion"); got != "core.oam.dev/v1beta1" {
		t.Errorf("apiVersion = %v", got)
	}
	if got := at(t, m, "kind"); got != "Application" {
		t.Errorf("kind = %v", got)
	}
	if got := at(t, m, "metadata", "name"); got != "app-my-app" {
		t.Errorf("metadata.name = %v", got)
	}
	if got := at(t, m, "metadata", "namespace"); got != "prj-7" {
		t.Errorf("metadata.namespace = %v", got)
	}

	comp := singleComponent(t, raw)
	if got := comp["name"]; got != "main" {
		t.Errorf("component name = %v", got)
	}
	if got := comp["type"]; got != "webservice" {
		t.Errorf("component type = %v", got)
	}
	if got := at(t, comp, "properties", "image"); got != "registry.local/slipway/prj-7:d3" {
		t.Errorf("image = %v", got)
	}
	if got := atIndex(t, at(t, comp, "properties", "ports"), 0).(map[string]any)["port"]; got != float64(3000) {
		t.Errorf("ports[0].port = %v", got)
	}
	if got := at(t, comp, "properties", "exposeType"); got != "ClusterIP" {
		t.Errorf("exposeType = %v", got)
	}

	env := atIndex(t, at(t, comp, "properties", "env"), 0)
	if got := at(t, env, "name"); got != "DATABASE_URL" {
		t.Errorf("env name = %v", got)
	}
	if got := at(t, env, "valueFrom", "secretKeyRef", "name"); got != "prj-7-env" {
		t.Errorf("env secret name = %v", got)
	}
	if got := at(t, env, "valueFrom", "secretKeyRef", "key"); got != "DATABASE_URL" {
		t.Errorf("env secret key = %v", got)
	}
}

func TestApplicationWithoutEnv(t *testing.T) {
	raw, err := Application(AppSpec{ProjectID: 1, ProjectName: "x", Image: "img", Port: 80})
	if err != nil {
		t.Fatal(err)
	}
	comp := singleComponent(t, raw)
	if _, ok := comp["properties"].(map[string]any)["env"]; ok {
		t.Error("expected no env when no env keys are given")
	}
}

func TestApplicationValidation(t *testing.T) {
	cases := map[string]AppSpec{
		"invalid project name": {ProjectID: 1, ProjectName: "My App", Image: "img", Port: 80},
		"missing image":        {ProjectID: 1, ProjectName: "x", Port: 80},
		"missing port":         {ProjectID: 1, ProjectName: "x", Image: "img"},
		"env without secret":   {ProjectID: 1, ProjectName: "x", Image: "img", Port: 80, EnvKeys: []string{"A"}},
	}
	for name, spec := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Application(spec); err == nil {
				t.Fatal("expected an error")
			} else if !strings.Contains(err.Error(), "deploy:") && !strings.Contains(err.Error(), "project name") {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}
