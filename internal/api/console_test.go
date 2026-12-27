package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/cuixiaojun001/slipway/internal/store"
)

func TestConsoleWorkspaceAndEnvVisibility(t *testing.T) {
	h := newAccountHarness(t, &fakeDeployer{})
	h.srv.cfg.PublicURL = "http://localhost:8080"
	for _, name := range []string{"api", "dex", "slipway"} {
		if r := h.do("POST", "/projects", fmt.Sprintf(`{"name":%q}`, name), true); r.Code != http.StatusBadRequest {
			t.Fatalf("reserved route %s: %d", name, r.Code)
		}
	}
	for _, email := range []string{"owner@example.com", "peer@example.com"} {
		if err := h.store.UpsertUser(t.Context(), email, store.RoleMember); err != nil {
			t.Fatal(err)
		}
	}
	owner := sessionCookie(t, h, "owner@example.com")
	peer := sessionCookie(t, h, "peer@example.com")
	const path = "/projects/personal-app"
	r := doWithCookie(h, "POST", "/projects", `{"name":"personal-app","personal":true}`, owner)
	if r.Code != http.StatusCreated || !strings.Contains(r.Body.String(), `"personal":true`) {
		t.Fatalf("create personal app: %d %s", r.Code, r.Body)
	}
	if r = doWithCookie(h, "GET", path, "", peer); r.Code != http.StatusNotFound {
		t.Fatalf("unexpected access before membership: %d", r.Code)
	}
	if r = doWithCookie(h, "POST", path+"/members", `{"email":"peer@example.com","role":"member"}`, owner); r.Code != http.StatusCreated {
		t.Fatalf("grant access: %d %s", r.Code, r.Body)
	}
	if r = doWithCookie(h, "PUT", path+"/env/KEY", `{"value":"test-literal"}`, owner); r.Code != http.StatusNoContent {
		t.Fatalf("set env: %d", r.Code)
	}
	r = doWithCookie(h, "GET", path, "", peer)
	if r.Code != http.StatusOK || !strings.Contains(r.Body.String(), `"personal":false`) || strings.Contains(r.Body.String(), "pendingEnv") {
		t.Fatalf("shared project must not appear as the peer's personal project: %d %s", r.Code, r.Body)
	}
	r = doWithCookie(h, "GET", path+"/env", "", peer)
	if r.Code != http.StatusOK || !strings.Contains(r.Body.String(), `"key":"KEY"`) || strings.Contains(r.Body.String(), "test-literal") {
		t.Fatalf("member may only read variable names: %d %s", r.Code, r.Body)
	}
}

func TestConsoleEnvironmentLifecycle(t *testing.T) {
	ctx := t.Context()
	h := newHarness(t, &fakeDeployer{})
	h.createProject("sample")
	const path = "/projects/sample"
	p, err := h.store.GetProject(ctx, "sample")
	if err != nil {
		t.Fatal(err)
	}
	for key, source := range map[string]string{"OLD": store.BindingLiteral, "USED": store.BindingLiteral, "DB": store.BindingService} {
		if err := h.store.SetEnvBinding(ctx, p.ID, key, source, "original"); err != nil {
			t.Fatal(err)
		}
	}
	check := func(method, suffix, body string, status int) string {
		t.Helper()
		r := h.do(method, path+suffix, body, true)
		if r.Code != status {
			t.Fatalf("%s %s: want %d, got %d %s", method, suffix, status, r.Code, r.Body)
		}
		return r.Body.String()
	}
	pending := func(names ...string) {
		t.Helper()
		got, err := h.store.PendingEnv(ctx, p.ID)
		if err != nil || !slices.Equal(got, names) {
			t.Fatalf("pending = %v, want %v, err %v", got, names, err)
		}
	}
	check("PATCH", "/env/OLD", `{"key":"USED","value":"new"}`, 409)
	check("PATCH", "/env/OLD", `{"key":"DB","value":"new"}`, 409)
	check("DELETE", "/env/DB", "", 409)
	pending()
	check("PATCH", "/env/OLD", `{"key":"NEW","value":"edited"}`, 204)
	check("PUT", "/env/NEW", `{"value":"edited-again"}`, 204)
	pending("NEW", "OLD")
	if s := check("GET", "", "", 200); strings.Contains(s, "edited") || strings.Contains(s, "original") {
		t.Fatal("values exposed by changes summary")
	}
	applied, err := h.store.AppliedEnvBindings(ctx, p.ID)
	if err != nil || len(applied) != 3 || applied[1].Key != "OLD" || applied[1].Value != "original" {
		t.Fatalf("lost active variables: %v %v", applied, err)
	}
	check("DELETE", "/env-changes", "", 204)
	pending()
	if s := check("GET", "/env", "", 200); !strings.Contains(s, `"key":"OLD"`) || strings.Contains(s, `"key":"NEW"`) {
		t.Fatalf("discard did not restore the previous names: %s", s)
	}
	check("PUT", "/env/OLD", `{"value":"edited"}`, 204)
	check("PUT", "/env/OLD", `{"value":"original"}`, 204)
	pending()
	check("PUT", "/env/OLD", `{"value":"edited"}`, 204)
	first := seedRunning(t, h.store, p.ID, "image:first")
	for i := 0; i < 12; i++ {
		seedRunning(t, h.store, p.ID, "image:second")
	}
	check("POST", "/redeploy", fmt.Sprintf(`{"toDeploymentId":%d}`, first.ID), 409)
	id := decodeID(t, check("POST", "/rollback", fmt.Sprintf(`{"toDeploymentId":%d}`, first.ID), 202))
	waitForStatus(t, h.store, id, store.StatusRunning)
	pending("OLD")
	id = decodeID(t, check("POST", "/redeploy", fmt.Sprintf(`{"toDeploymentId":%d}`, id), 202))
	live := waitForStatus(t, h.store, id, store.StatusRunning)
	if live.Image != "image:first" {
		t.Fatalf("redeploy changed image: %s", live.Image)
	}
	pending()
	var v projectView
	if err := json.Unmarshal([]byte(check("GET", "", "", 200)), &v); err != nil || v.Usage.Deployments != 15 || v.Usage.Succeeded != 15 {
		t.Fatalf("usage must include the full window: %v %v", v.Usage, err)
	}
}
