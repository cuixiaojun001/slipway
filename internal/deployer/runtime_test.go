package deployer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cuixiaojun001/slipway/internal/api"
	"github.com/cuixiaojun001/slipway/internal/store"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

func runtimeClient(t *testing.T, handler http.HandlerFunc) *Deployer {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		handler(w, r)
	}))
	t.Cleanup(srv.Close)
	c, err := kubernetes.NewForConfig(&rest.Config{Host: srv.URL, QPS: -1, ContentConfig: rest.ContentConfig{ContentType: "application/json"}})
	if err != nil {
		t.Fatal(err)
	}
	dyn, err := dynamic.NewForConfig(&rest.Config{Host: srv.URL, QPS: -1})
	if err != nil {
		t.Fatal(err)
	}
	return New(Config{TLS: true, BaseDomain: "apps.test"}, nil, &Kube{client: c, dynamic: dyn})
}

func TestRuntimeSecretIsolation(t *testing.T) {
	const ns = "/api/v1/namespaces/prj-7"
	const path = ns + "/secrets"
	prior := "sw-secret-" + strings.Repeat("a", 32)
	foreign := "sw-secret-" + strings.Repeat("b", 32)
	created := make(chan corev1.Secret, 1)
	d := runtimeClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET " + ns:
			fmt.Fprint(w, `{"metadata":{"name":"prj-7"}}`)
		case "GET " + path + "/" + prior:
			fmt.Fprintf(w, `{"metadata":{"name":%q,"uid":"version-1","labels":{"slipway.io/runtime-project":"prj-7"}},"data":{"keep":"YWJj","removed":"eA=="}}`, prior)
		case "GET " + path + "/" + foreign:
			fmt.Fprintf(w, `{"metadata":{"name":%q,"labels":{"slipway.io/runtime-project":"prj-8"}}}`, foreign)
		case "POST " + path:
			var v corev1.Secret
			if err := json.NewDecoder(r.Body).Decode(&v); err != nil {
				t.Error(err)
			}
			created <- v
			json.NewEncoder(w).Encode(v)
		case "DELETE " + path + "/" + prior:
			var opts metav1.DeleteOptions
			if err := json.NewDecoder(r.Body).Decode(&opts); err != nil || opts.Preconditions == nil || opts.Preconditions.UID == nil || *opts.Preconditions.UID != "version-1" {
				t.Error("missing delete precondition")
			}
			fmt.Fprint(w, `{}`)
		default:
			t.Errorf("unexpected API request %s %s", r.Method, r.URL)
			w.WriteHeader(400)
		}
	})
	ctx := t.Context()
	v := store.RuntimeSecret{Name: "auth", Keys: []string{"keep", "new"}, Ref: prior}
	ref, err := d.WriteRuntimeSecret(ctx, 7, v, map[string]string{"new": "xyz", "other": "unused"})
	if err != nil {
		t.Fatal(err)
	}
	secret := <-created
	if !secretRefPattern.MatchString(ref) || ref == prior || ref != secret.Name || secret.Immutable == nil || !*secret.Immutable || secret.Labels[runtimeOwner] != "prj-7" || len(secret.Data) != 2 || string(secret.Data["keep"]) != "abc" || string(secret.Data["new"]) != "xyz" {
		t.Fatal("expected a fresh immutable secret with selected keys")
	}
	if err := d.DeleteRuntimeSecret(ctx, 7, prior); err != nil {
		t.Fatal(err)
	}
	for _, ref := range []string{"prj-7-db", foreign} {
		v.Ref = ref
		if _, err := d.WriteRuntimeSecret(ctx, 7, v, nil); err == nil {
			t.Fatal("untrusted secret was readable")
		}
		if err := d.DeleteRuntimeSecret(ctx, 7, ref); err == nil {
			t.Fatal("untrusted secret was deletable")
		}
	}
}

func TestRuntimeClaims(t *testing.T) {
	const path = "/api/v1/namespaces/prj-7/persistentvolumeclaims"
	created := make(chan corev1.PersistentVolumeClaim, 1)
	d := runtimeClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET " + path + "/data":
			w.WriteHeader(404)
			fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","code":404,"reason":"NotFound"}`)
		case "GET " + path + "/existing":
			fmt.Fprint(w, `{"metadata":{"name":"existing"},"spec":{"volumeMode":"Filesystem","accessModes":["ReadWriteOncePod"]}}`)
		case "POST " + path:
			var v corev1.PersistentVolumeClaim
			if err := json.NewDecoder(r.Body).Decode(&v); err != nil {
				t.Error(err)
			}
			created <- v
			json.NewEncoder(w).Encode(v)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
			w.WriteHeader(400)
		}
	})
	ctx := t.Context()
	claims := []store.RuntimeClaim{{Name: "data", SizeGi: 3, Mode: "ReadWriteOnce", Class: "local-path"}, {Name: "existing", Existing: true}}
	if err := d.CheckRuntimeClaims(ctx, 7, claims, 1); err != nil {
		t.Fatal(err)
	}
	if len(created) != 0 {
		t.Fatal("validation must not create a PVC")
	}
	if err := d.CheckRuntimeClaims(ctx, 7, claims, 2); err == nil {
		t.Fatal("existing ReadWriteOncePod cannot accept multiple replicas")
	}
	if err := d.kube.runtimeClaims(ctx, "prj-7", claims, 1, true); err != nil {
		t.Fatal(err)
	}
	pvc := <-created
	if pvc.Name != "data" || pvc.Labels[runtimeOwner] != "prj-7" || pvc.Spec.Resources.Requests.Storage().String() != "3Gi" || *pvc.Spec.StorageClassName != "local-path" {
		t.Fatal("unexpected PVC")
	}
	claims[0].Existing = true
	if err := d.CheckRuntimeClaims(ctx, 7, claims, 1); err == nil {
		t.Fatal("missing existing claim accepted")
	}
}

func TestRuntimeIngress(t *testing.T) {
	const all = "/apis/networking.k8s.io/v1/ingresses"
	const path = "/apis/networking.k8s.io/v1/namespaces/prj-7/ingresses"
	created := make(chan networkingv1.Ingress, 1)
	d := runtimeClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET " + all:
			fmt.Fprint(w, `{"items":[{"metadata":{"namespace":"other","name":"app"},"spec":{"rules":[{"host":"admin.example.com"},{"host":"*.apps.test"}]}}]}`)
		case "GET " + path + "/" + extraIngress:
			w.WriteHeader(404)
			fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","code":404,"reason":"NotFound"}`)
		case "GET " + path + "/main":
			fmt.Fprint(w, `{"spec":{"ingressClassName":"traefik","rules":[{"host":"a.apps.test","http":{"paths":[{"path":"/","backend":{"service":{"name":"main","port":{"number":8080}}}}]}}]}}`)
		case "POST " + path:
			var v networkingv1.Ingress
			if err := json.NewDecoder(r.Body).Decode(&v); err != nil {
				t.Error(err)
			}
			created <- v
			json.NewEncoder(w).Encode(v)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
			w.WriteHeader(400)
		}
	})
	for _, host := range []string{"admin.example.com", "foo.apps.test"} {
		if err := d.CheckRuntimeHosts(t.Context(), 7, []string{host}); !errors.Is(err, store.ErrDomainTaken) {
			t.Fatalf("%s should conflict: %v", host, err)
		}
	}
	if err := d.ensureAdditionalIngress(t.Context(), "prj-7", []string{"app.example.net", "api.example.net"}); err != nil {
		t.Fatal(err)
	}
	alias := <-created
	if alias.Labels[runtimeOwner] != "prj-7" || alias.Name != extraIngress || len(alias.Spec.Rules) != 2 || alias.Spec.Rules[1].Host != "api.example.net" || alias.Spec.Rules[0].HTTP.Paths[0].Backend.Service.Port.Number != 8080 || len(alias.Spec.TLS[0].Hosts) != 2 || alias.Annotations["cert-manager.io/cluster-issuer"] != "letsencrypt-prod" {
		t.Fatal("custom hosts do not use the project ingress and TLS settings")
	}
}

func TestRuntimeRolloutUsesExpectedSnapshot(t *testing.T) {
	for _, tc := range []struct {
		name           string
		rollback, fail bool
		port           int
		value          string
	}{
		{"redeploy", false, false, 8080, "next"},
		{"rollback", true, false, 3000, "previous"},
		{"failed", false, true, 8080, "next"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			db, err := store.Open(ctx, filepath.Join(t.TempDir(), "runtime.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			p, err := db.CreateProject(ctx, "demo")
			if err != nil {
				t.Fatal(err)
			}
			if err := db.SaveRuntime(ctx, p.ID, store.RuntimeState{Applied: store.RuntimeConfig{Port: 3000, Replicas: 1}, Draft: store.RuntimeConfig{Port: 8080, Replicas: 1}}); err != nil {
				t.Fatal(err)
			}
			if err := db.SetEnvBinding(ctx, p.ID, "VERSION", store.BindingLiteral, "previous"); err != nil {
				t.Fatal(err)
			}
			value := "next"
			if err := db.EditLiteral(ctx, p.ID, "VERSION", "VERSION", &value); err != nil {
				t.Fatal(err)
			}
			const app = "/apis/core.oam.dev/v1beta1/namespaces/prj-1/applications/app-demo"
			const ingress = "/apis/networking.k8s.io/v1/namespaces/prj-1/ingresses/main"
			var generation atomic.Int64
			var applied atomic.Bool
			d := runtimeClient(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.Method + " " + r.URL.Path {
				case "GET /apis/apps/v1/namespaces/prj-1/deployments/main":
					n := generation.Add(1)
					fmt.Fprintf(w, `{"metadata":{"generation":%d},"spec":{"replicas":1,"template":{"metadata":{"annotations":{"slipway.io/deployment-id":"34"}}}},"status":{"observedGeneration":%d,"updatedReplicas":1,"availableReplicas":1,"replicas":1,"readyReplicas":1}}`, n, n)
				case "GET /api/v1/namespaces/prj-1", "GET /api/v1/namespaces/prj-1/secrets/prj-1-env", "GET " + ingress:
					fmt.Fprint(w, `{}`)
				case "PUT /api/v1/namespaces/prj-1/secrets/prj-1-env":
					var v corev1.Secret
					if err := json.NewDecoder(r.Body).Decode(&v); err != nil || string(v.Data["VERSION"]) != tc.value {
						t.Error("incorrect binding snapshot")
					}
					fmt.Fprint(w, `{}`)
				case "PUT " + ingress:
					var v networkingv1.Ingress
					if err := json.NewDecoder(r.Body).Decode(&v); err != nil || int(v.Spec.Rules[0].HTTP.Paths[0].Backend.Service.Port.Number) != tc.port {
						t.Error("incorrect ingress port")
					}
					fmt.Fprint(w, `{}`)
				case "PATCH " + app:
					body, err := io.ReadAll(r.Body)
					if err != nil || !strings.Contains(string(body), fmt.Sprintf(`"port":%d`, tc.port)) || !strings.Contains(string(body), `"slipway.io/deployment-id":"34"`) {
						t.Error("incorrect Application port or deployment annotation")
					}
					applied.Store(true)
					fmt.Fprint(w, `{"kind":"Application","apiVersion":"core.oam.dev/v1beta1","metadata":{"name":"app-demo"}}`)
				case "GET " + app:
					status := "running"
					if tc.fail {
						status = "unhealthy"
					}
					fmt.Fprintf(w, `{"kind":"Application","apiVersion":"core.oam.dev/v1beta1","metadata":{"name":"app-demo"},"status":{"status":%q}}`, status)
				case "GET /apis/discovery.k8s.io/v1/namespaces/prj-1/endpointslices":
					fmt.Fprint(w, `{"items":[{"endpoints":[{"conditions":{"ready":true},"addresses":["10.0.0.1"]}]}]}`)
				default:
					t.Errorf("unexpected request %s %s", r.Method, r.URL)
					w.WriteHeader(400)
				}
			})
			d.store = db
			err = d.Rollback(ctx, api.RollbackRequest{DeploymentID: 34, Project: p, Port: 4567, Image: "image:test", Logs: api.NewLogBuffer(), PreservePending: tc.rollback})
			if (err != nil) != tc.fail || !applied.Load() {
				t.Fatalf("unexpected rollout: %v", err)
			}
			state, err := db.Runtime(ctx, p.ID)
			if err != nil || state.Draft.Port != 8080 || (len(state.Changes()) > 0) != (tc.rollback || tc.fail) {
				t.Fatalf("incorrect runtime state: %+v, %v", state, err)
			}
		})
	}
}

func TestRuntimeRolloutRequiresCurrentPodTemplate(t *testing.T) {
	one := int32(1)
	d := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Generation: 5},
		Spec:       appsv1.DeploymentSpec{Replicas: &one, Template: corev1.PodTemplateSpec{ObjectMeta: metav1.ObjectMeta{Annotations: map[string]string{"slipway.io/deployment-id": "31"}}}},
		Status:     appsv1.DeploymentStatus{ObservedGeneration: 5, Replicas: 1, UpdatedReplicas: 1, AvailableReplicas: 1},
	}
	if rolloutReady(d, 32) {
		t.Fatal("healthy stale deployment considered ready")
	}
	d.Spec.Template.Annotations["slipway.io/deployment-id"] = "32"
	d.Generation = 6
	if rolloutReady(d, 32) {
		t.Fatal("controller has not observed the new generation")
	}
	d.Status.ObservedGeneration = 6
	d.Status.Replicas = 2
	if rolloutReady(d, 32) {
		t.Fatal("previous replica still running")
	}
	d.Status.Replicas = 1
	if !rolloutReady(d, 32) {
		t.Fatal("healthy rollout not recognized")
	}
}
