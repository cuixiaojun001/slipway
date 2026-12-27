package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/cuixiaojun001/slipway/internal/auth"
	"github.com/cuixiaojun001/slipway/internal/store"
)

type fakeRuntimeVault struct {
	*fakeDeployer
	writes  []store.RuntimeSecret
	removed []string
}

func (v *fakeRuntimeVault) WriteRuntimeSecret(_ context.Context, id int64, secret store.RuntimeSecret, values map[string]string) (string, error) {
	if secret.Name == "broken" {
		return "", errors.New("sensitive upstream failure")
	}
	v.writes = append(v.writes, secret)
	return fmt.Sprintf("sw-secret-%032x", len(v.writes)), nil
}

func (v *fakeRuntimeVault) DeleteRuntimeSecret(_ context.Context, id int64, ref string) error {
	v.removed = append(v.removed, ref)
	return nil
}

func TestRuntimeDraftAndSecretLifecycle(t *testing.T) {
	ctx := t.Context()
	h := newHarness(t, &fakeDeployer{})
	vault := &fakeRuntimeVault{fakeDeployer: h.deployer}
	h.srv.deployer = vault
	h.createProject("alpha")
	p, err := h.store.GetProject(ctx, "alpha")
	if err != nil {
		t.Fatal(err)
	}
	d, err := h.store.CreateDeployment(ctx, p.ID, store.SourceTarball, "", "node", 3000)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.store.SetDeploymentImage(ctx, d.ID, "local/alpha:3"); err != nil {
		t.Fatal(err)
	}
	if err := h.store.SetDeploymentStatus(ctx, d.ID, store.StatusRunning, ""); err != nil {
		t.Fatal(err)
	}
	if err := h.store.SetEnvBinding(ctx, p.ID, "TOKEN", store.BindingLiteral, "env-plaintext"); err != nil {
		t.Fatal(err)
	}
	const path = "/projects/alpha/runtime"
	call := func(method, body string, status int) runtimeView {
		t.Helper()
		target := path
		if method == "DELETE" {
			target += "-changes"
		}
		rec := h.do(method, target, body, true)
		if rec.Code != status {
			t.Fatalf("%s status=%d %s", method, rec.Code, rec.Body)
		}
		if strings.Contains(rec.Body.String(), "plaintext") || strings.Contains(rec.Body.String(), "sensitive upstream") || rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("sensitive data in runtime response or incorrect cache policy")
		}
		var view runtimeView
		if status == 200 && method != "HEAD" {
			if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
				t.Fatal(err)
			}
		}
		return view
	}
	view := call("GET", "", 200)
	if view.DetectedPort != 3000 || view.Revision != 0 || view.Config.Replicas != 1 || !strings.Contains(view.Manifest, "TOKEN") {
		t.Fatal("unexpected new project view")
	}
	const body = `{"revision":0,"config":{"replicas":2,"port":8080,"secrets":[{"name":"auth","keys":["token"],"path":"/run/auth","ref":"prj-1-db"}]},"secretValues":{"auth":{"token":"secret-plaintext"}}}`
	view = call("PUT", body, 200)
	ref := view.Config.Secrets[0].Ref
	if len(vault.writes) != 1 || vault.writes[0].Ref != "" || !strings.Contains(view.Manifest, ref) || strings.Contains(view.Manifest, "prj-1-db") || !strings.Contains(view.Manifest, "port: 8080") {
		t.Fatal("untrusted secret reference or incorrect manifest")
	}
	if !slices.Equal(view.Pending, []string{"Secret auth", "port", "scaler"}) || view.Applied.Port != 0 || view.Revision != 1 {
		t.Fatalf("unexpected pending changes: %v", view.Pending)
	}
	call("HEAD", "", 200)
	if call("GET", "", 200).Revision != 1 {
		t.Fatal("HEAD changed the draft")
	}
	call("PUT", body, 409)
	call("PUT", `{"revision":1,"config":{"replicas":2,"secrets":[{"name":"auth","path":"/run/auth","keys":["token","missing"]}]}}`, 400)
	view = call("PUT", `{"revision":1,"config":{"replicas":2,"secrets":[{"name":"auth","path":"/credentials","keys":["token"],"ref":"another-project"}]}}`, 200)
	if view.Config.Secrets[0].Ref != ref || len(vault.writes) != 1 {
		t.Fatal("path-only edit should retain current vault reference")
	}
	state, err := h.store.Runtime(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	state.Applied = state.Draft
	if err := h.store.SaveRuntime(ctx, p.ID, state); err != nil {
		t.Fatal(err)
	}
	view = call("PUT", strings.Replace(body, `"revision":0`, `"revision":3`, 1), 200)
	rotated := view.Config.Secrets[0].Ref
	if rotated == ref || vault.writes[1].Ref != ref || len(vault.removed) != 0 {
		t.Fatal("applied secret removed before rollout")
	}
	view = call("DELETE", "", 200)
	if len(view.Pending) != 0 || view.Config.Secrets[0].Ref != ref || !slices.Equal(vault.removed, []string{rotated}) {
		t.Fatal("discard did not restore the applied secret and remove the draft")
	}
	call("PUT", `{"revision":5,"config":{"replicas":1,"secrets":[{"name":"one","path":"/one","keys":["a"]},{"name":"broken","path":"/two","keys":["b"]}]},"secretValues":{"one":{"a":"secret-plaintext"},"broken":{"b":"secret-plaintext"}}}`, 502)
	if len(vault.removed) != 2 || vault.removed[1] == ref || call("GET", "", 200).Revision != 5 {
		t.Fatal("partial vault failure must clean up created references and leave draft unchanged")
	}
}

func TestRuntimeAuthorizationAndValidation(t *testing.T) {
	h := newHarness(t, &fakeDeployer{})
	h.createProject("alpha")
	const path = "/projects/alpha/runtime"
	if rec := h.do("GET", path, "", false); rec.Code != 401 {
		t.Fatalf("unauthenticated code %d", rec.Code)
	}
	p, err := h.store.GetProject(t.Context(), "alpha")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.store.AddProjectMember(t.Context(), p.ID, "user@example.com", ProjectRoleMember); err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{"GET", "PUT", "DELETE"} {
		r := httptest.NewRequest(method, path, nil)
		r.SetPathValue("name", "alpha")
		r = r.WithContext(context.WithValue(r.Context(), identityKey{}, &auth.Identity{Email: "user@example.com"}))
		rec := httptest.NewRecorder()
		h.srv.handleRuntime(rec, r)
		if rec.Code != 403 {
			t.Fatalf("%s as member: %d", method, rec.Code)
		}
	}
	h.srv.cfg.PublicURL = "https://api.example.com"
	for _, field := range []string{
		`"port":65536`, `"domains":["other.apps.test"]`, `"domains":["api.example.com"]`,
		`"domains":["*.example.com"]`, `"domains":["localhost"]`, `"domains":["API.TEST","api.test"]`,
		`"annotations":{"slipway.io/deployment-id":"fake"}`, `"labels":{"app":"other"}`,
		`"traits":[{"type":"hostpath"}]`, `"startupProbe":{"path":"//host","periodSeconds":1,"failureThreshold":3}`,
		`"claims":[{"name":"vol","existing":true,"sizeGi":1,"path":"/data"}]`,
		`"claims":[{"name":"vol","sizeGi":1,"mode":"ReadWriteOncePod","path":"/data"}]`,
		`"configMaps":[{"name":"cfg","data":{"../token":"x"},"path":"/config"}]`,
		`"claims":[{"name":"vol","existing":true,"path":"/data/.."}]`,
		`"configMaps":[{"name":"cfg","path":"/run","data":{"a":"x"}}],"secrets":[{"name":"auth","path":"/run","keys":["a"]}]`,
		`"secrets":[{"name":"auth","ref":"prj-1-db","path":"/run","keys":["token"]}]`,
	} {
		rec := h.do("PUT", path, `{"config":{"replicas":2,`+field+`}}`, true)
		if rec.Code != 400 {
			t.Errorf("expected 400 for %s, got %d", field, rec.Code)
		}
	}
	rec := h.do("PUT", path, `{"config":{"replicas":1,"domains":["DEMO.EXAMPLE.COM"],"labels":{"team":"blue"},"annotations":{"user.slipway.io/tier":"frontend"},"claims":[{"name":"data","path":"/data","mode":"ReadWriteOnce","sizeGi":2}]}}`, true)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "demo.example.com") {
		t.Fatalf("valid config: %d %s", rec.Code, rec.Body)
	}
	if !h.srv.beginDeploy(p.ID) {
		t.Fatal("could not acquire deployment lock")
	}
	defer h.srv.endDeploy(p.ID)
	if rec := h.do("DELETE", path+"-changes", "", true); rec.Code != 409 {
		t.Fatalf("discard during deployment: %d", rec.Code)
	}
}
