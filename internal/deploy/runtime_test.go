package deploy

import (
	"testing"

	"github.com/cuixiaojun001/slipway/internal/store"
)

func TestRuntimeTraits(t *testing.T) {
	spec := fullSpec()
	spec.DeploymentID = 9
	spec.Runtime = &store.RuntimeConfig{Port: 8080, CPU: 250, Memory: 512, Replicas: 3,
		Labels: map[string]string{"team": "blue"}, Annotations: map[string]string{"build": "demo"},
		Probe:      &store.StartupProbe{Path: "/health", Period: 3, Failures: 4},
		ConfigMaps: []store.RuntimeConfigMap{{Name: "settings", Path: "/etc/app", Data: map[string]string{"app.yaml": "debug: false"}}},
		Secrets:    []store.RuntimeSecret{{Name: "auth", Ref: "sw-secret-xxx", Path: "/etc/secret", Keys: []string{"token"}}},
		Claims:     []store.RuntimeClaim{{Name: "data", Path: "/var/data", SizeGi: 10, Mode: "ReadWriteOnce"}},
	}
	raw, err := Application(spec)
	if err != nil {
		t.Fatal(err)
	}
	comp := singleComponent(t, raw)
	props := at(t, comp, "properties")
	if at(t, props, "cpu") != "250m" || at(t, props, "memory") != "512Mi" || at(t, atIndex(t, at(t, props, "ports"), 0), "port") != float64(8080) {
		t.Fatalf("runtime properties: %+v", props)
	}
	traits := map[string]any{}
	for _, v := range at(t, comp, "traits").([]any) {
		traits[at(t, v, "type").(string)] = at(t, v, "properties")
	}
	if at(t, traits, "scaler", "replicas") != float64(3) || at(t, traits, "annotations", "build") != "demo" || at(t, traits, "annotations", "slipway.io/deployment-id") != "9" || at(t, traits, "labels", "team") != "blue" || at(t, traits, "startup-probe", "httpGet", "port") != float64(8080) {
		t.Fatalf("runtime traits: %+v", traits)
	}
	if _, changed := spec.Runtime.Annotations["slipway.io/deployment-id"]; changed {
		t.Fatal("render mutated user annotations")
	}
	volume := func(k string) any { return atIndex(t, at(t, traits, "storage", k), 0) }
	if at(t, volume("configMap"), "data", "app.yaml") != "debug: false" || at(t, volume("configMap"), "readOnly") != true {
		t.Fatal("missing ConfigMap data")
	}
	if secret := volume("secret"); at(t, secret, "name") != "sw-secret-xxx" || at(t, secret, "data") != nil || at(t, secret, "mountOnly") != true || at(t, secret, "readOnly") != true {
		t.Fatal("secret must be a read-only reference")
	}
	if at(t, volume("pvc"), "mountOnly") != true || at(t, volume("pvc"), "mountPath") != "/var/data" {
		t.Fatal("PVC must outlive the application mount")
	}
}

func TestSinglePodVolumeRequiresRecreate(t *testing.T) {
	for _, tc := range []struct {
		claim store.RuntimeClaim
		want  bool
	}{
		{store.RuntimeClaim{Mode: "ReadWriteOncePod"}, true},
		{store.RuntimeClaim{Existing: true, SinglePod: true}, true},
		{store.RuntimeClaim{Mode: "ReadWriteMany"}, false},
	} {
		spec := fullSpec()
		spec.Runtime = &store.RuntimeConfig{Replicas: 1, Claims: []store.RuntimeClaim{tc.claim}}
		raw, err := Application(spec)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, v := range at(t, singleComponent(t, raw), "traits").([]any) {
			if at(t, v, "type") == "k8s-update-strategy" && at(t, v, "properties", "strategy", "type") == "Recreate" {
				found = true
			}
		}
		if found != tc.want {
			t.Errorf("Recreate on %+v = %v, want %v", tc.claim, found, tc.want)
		}
	}
}
