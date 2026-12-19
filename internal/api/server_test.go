package api

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cuixiaojun001/slipway/internal/auth"
	"github.com/cuixiaojun001/slipway/internal/github"
	"github.com/cuixiaojun001/slipway/internal/store"
)

type fakeDeployer struct {
	mu      sync.Mutex
	gate    chan struct{} // Deploy blocks on it when set
	start   chan struct{} // closed when Deploy first starts
	started bool
	image   string
	err     error
	deleted []string
}

func (f *fakeDeployer) Rollback(ctx context.Context, req RollbackRequest) error {
	if req.MarkDeploying != nil {
		req.MarkDeploying()
	}
	req.Logs.Printf("fake rollback to %s", req.Image)
	return f.err
}

func (f *fakeDeployer) Delete(ctx context.Context, project *store.Project) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deleted = append(f.deleted, project.Name)
	return nil
}

func (f *fakeDeployer) Deploy(ctx context.Context, req DeployRequest) (string, error) {
	f.mu.Lock()
	if f.start != nil && !f.started {
		f.started = true
		close(f.start)
	}
	f.mu.Unlock()
	if f.gate != nil {
		<-f.gate
	}
	req.Logs.Printf("building with fake deployer")
	if req.MarkDeploying != nil {
		req.MarkDeploying()
	}
	return f.image, f.err
}

type harness struct {
	t        *testing.T
	store    *store.Store
	deployer *fakeDeployer
	srv      *Server
	handler  http.Handler
}

func newHarness(t *testing.T, d *fakeDeployer) *harness {
	t.Helper()
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	srv := New(st, Config{Token: "secret", BaseDomain: "apps.test"}, d, nil)
	return &harness{t: t, store: st, deployer: d, srv: srv, handler: srv.Handler()}
}

func (h *harness) do(method, path, body string, authenticated bool) *httptest.ResponseRecorder {
	h.t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, rd)
	if authenticated {
		req.Header.Set("Authorization", "Bearer secret")
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.handler.ServeHTTP(rec, req)
	return rec
}

func (h *harness) createProject(name string) {
	h.t.Helper()
	if rec := h.do("POST", "/projects", `{"name":"`+name+`"}`, true); rec.Code != http.StatusCreated {
		h.t.Fatalf("create project: %d %s", rec.Code, rec.Body)
	}
}

func (h *harness) upload(name string, archive []byte) *httptest.ResponseRecorder {
	h.t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("source", "app.tar.gz")
	if err != nil {
		h.t.Fatal(err)
	}
	if _, err := fw.Write(archive); err != nil {
		h.t.Fatal(err)
	}
	mw.Close()
	req := httptest.NewRequest("POST", "/projects/"+name+"/deploy", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer secret")
	rec := httptest.NewRecorder()
	h.handler.ServeHTTP(rec, req)
	return rec
}

func tarGZ(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

var nextApp = map[string]string{
	"package.json": `{"dependencies":{"next":"15"},"scripts":{"build":"next build","start":"next start"}}`,
}

func decodeID(t *testing.T, body string) int64 {
	t.Helper()
	var v struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal([]byte(body), &v); err != nil || v.ID == 0 {
		t.Fatalf("unexpected body: %s", body)
	}
	return v.ID
}

func waitForStatus(t *testing.T, st *store.Store, id int64, want string) *store.Deployment {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		d, err := st.GetDeployment(context.Background(), id)
		if err == nil && d.Status == want {
			return d
		}
		time.Sleep(20 * time.Millisecond)
	}
	d, _ := st.GetDeployment(context.Background(), id)
	t.Fatalf("deployment %d never reached %q (now %q)", id, want, d.Status)
	return nil
}

func TestAuth(t *testing.T) {
	h := newHarness(t, &fakeDeployer{image: "img"})
	if rec := h.do("GET", "/projects", "", false); rec.Code != http.StatusUnauthorized {
		t.Fatalf("without token: %d", rec.Code)
	}
	if rec := h.do("GET", "/projects", "", true); rec.Code != http.StatusOK {
		t.Fatalf("with token: %d %s", rec.Code, rec.Body)
	}
}

func TestCreateProject(t *testing.T) {
	h := newHarness(t, &fakeDeployer{image: "img"})
	if rec := h.do("POST", "/projects", `{"name":"Bad Name"}`, true); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid name: %d %s", rec.Code, rec.Body)
	}
	rec := h.do("POST", "/projects", `{"name":"my-app"}`, true)
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"host":"my-app.apps.test"`) {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	if rec := h.do("POST", "/projects", `{"name":"my-app"}`, true); rec.Code != http.StatusConflict {
		t.Fatalf("duplicate: %d", rec.Code)
	}
	if rec := h.do("GET", "/projects", "", true); !strings.Contains(rec.Body.String(), `"status":"empty"`) {
		t.Fatalf("list: %s", rec.Body)
	}
}

func TestDeployFromTarball(t *testing.T) {
	h := newHarness(t, &fakeDeployer{image: "registry.local/slipway/prj-1:d1"})
	h.createProject("my-app")

	rec := h.upload("my-app", tarGZ(t, nextApp))
	if rec.Code != http.StatusAccepted || !strings.Contains(rec.Body.String(), `"status":"building"`) {
		t.Fatalf("deploy: %d %s", rec.Code, rec.Body)
	}
	id := decodeID(t, rec.Body.String())

	d := waitForStatus(t, h.store, id, store.StatusRunning)
	if d.Image != "registry.local/slipway/prj-1:d1" || d.Framework != "next" || d.Source != store.SourceTarball {
		t.Fatalf("deployment = %+v", d)
	}

	rec = h.do("GET", fmt.Sprintf("/deployments/%d/logs", id), "", true)
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("logs content type = %q", ct)
	}
	for _, want := range []string{"detected next on port 3000", "building with fake deployer", "live at http://my-app.apps.test", "event: end"} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("logs missing %q:\n%s", want, rec.Body)
		}
	}

	if rec := h.do("GET", "/projects/my-app", "", true); !strings.Contains(rec.Body.String(), `"status":"running"`) {
		t.Fatalf("project after deploy: %s", rec.Body)
	}
}

func TestDeployRejectsUnsupportedAndConcurrent(t *testing.T) {
	d := &fakeDeployer{image: "img", gate: make(chan struct{}), start: make(chan struct{})}
	h := newHarness(t, d)
	h.createProject("my-app")

	if rec := h.upload("my-app", tarGZ(t, map[string]string{"README.md": "hi"})); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unsupported project: %d %s", rec.Code, rec.Body)
	}
	p, _ := h.store.GetProject(context.Background(), "my-app")
	if ds, _ := h.store.ListDeployments(context.Background(), p.ID); len(ds) != 0 {
		t.Fatalf("unsupported upload must not create a deployment, got %+v", ds)
	}

	first := h.upload("my-app", tarGZ(t, nextApp))
	if first.Code != http.StatusAccepted {
		t.Fatalf("first deploy: %d %s", first.Code, first.Body)
	}
	<-d.start
	if rec := h.upload("my-app", tarGZ(t, nextApp)); rec.Code != http.StatusConflict {
		t.Fatalf("concurrent deploy: %d %s", rec.Code, rec.Body)
	}
	close(d.gate)
	waitForStatus(t, h.store, decodeID(t, first.Body.String()), store.StatusRunning)

	// The in-flight guard is released, so a new deploy is accepted again.
	if rec := h.upload("my-app", tarGZ(t, nextApp)); rec.Code != http.StatusAccepted {
		t.Fatalf("deploy after completion: %d %s", rec.Code, rec.Body)
	}
}

func TestDeployFailureIsReported(t *testing.T) {
	h := newHarness(t, &fakeDeployer{err: errors.New("build failed: boom")})
	h.createProject("my-app")
	rec := h.upload("my-app", tarGZ(t, nextApp))
	id := decodeID(t, rec.Body.String())

	d := waitForStatus(t, h.store, id, store.StatusFailed)
	if !strings.Contains(d.ErrorSummary, "boom") || d.FinishedAt.IsZero() {
		t.Fatalf("failed deployment = %+v", d)
	}
	if rec := h.do("GET", "/projects/my-app", "", true); !strings.Contains(rec.Body.String(), `"status":"failed"`) {
		t.Fatalf("project after failure: %s", rec.Body)
	}
}

func TestGitDeployValidation(t *testing.T) {
	h := newHarness(t, &fakeDeployer{image: "img"})
	h.createProject("my-app")
	for _, body := range []string{`{"gitUrl":"git@github.com:team/app.git"}`, `{"gitUrl":""}`, `not json`} {
		if rec := h.do("POST", "/projects/my-app/deploy", body, true); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", body, rec.Code, rec.Body)
		}
	}
}

func TestEnvEndpoints(t *testing.T) {
	h := newHarness(t, &fakeDeployer{image: "img"})
	h.createProject("my-app")

	if rec := h.do("PUT", "/projects/my-app/env/OPENAI_API_KEY", `{"value":"sk-test"}`, true); rec.Code != http.StatusNoContent {
		t.Fatalf("set env: %d %s", rec.Code, rec.Body)
	}
	if rec := h.do("PUT", "/projects/my-app/env/bad-key", `{"value":"x"}`, true); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid key: %d", rec.Code)
	}
	rec := h.do("GET", "/projects/my-app/env", "", true)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"key":"OPENAI_API_KEY","source":"literal","value":"sk-test"`) {
		t.Fatalf("list env: %d %s", rec.Code, rec.Body)
	}
	if rec := h.do("DELETE", "/projects/my-app/env/OPENAI_API_KEY", "", true); rec.Code != http.StatusNoContent {
		t.Fatalf("delete env: %d", rec.Code)
	}
	if rec := h.do("GET", "/projects/my-app/env", "", true); strings.Contains(rec.Body.String(), "OPENAI_API_KEY") {
		t.Fatalf("env should be empty after delete: %s", rec.Body)
	}
}

func seedRunning(t *testing.T, st *store.Store, projectID int64, image string) *store.Deployment {
	return seedRunningAt(t, st, projectID, image, 3000)
}

func seedRunningAt(t *testing.T, st *store.Store, projectID int64, image string, port int) *store.Deployment {
	t.Helper()
	d, err := st.CreateDeployment(context.Background(), projectID, store.SourceTarball, "", "next", port)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetDeploymentImage(context.Background(), d.ID, image); err != nil {
		t.Fatal(err)
	}
	if err := st.SetDeploymentStatus(context.Background(), d.ID, store.StatusRunning, ""); err != nil {
		t.Fatal(err)
	}
	return d
}

func TestRollback(t *testing.T) {
	h := newHarness(t, &fakeDeployer{image: "img"})
	h.createProject("my-app")
	p, _ := h.store.GetProject(context.Background(), "my-app")

	if rec := h.do("POST", "/projects/my-app/rollback", "", true); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("rollback without history: %d %s", rec.Code, rec.Body)
	}
	// Records from before ports were stored only carry the framework.
	older := seedRunningAt(t, h.store, p.ID, "registry.local/slipway/prj-1:d1", 0)
	seedRunning(t, h.store, p.ID, "registry/local/slipway/prj-1:d2")

	rec := h.do("POST", "/projects/my-app/rollback", "", true)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("rollback: %d %s", rec.Code, rec.Body)
	}
	d := waitForStatus(t, h.store, decodeID(t, rec.Body.String()), store.StatusRunning)
	if d.Image != "registry.local/slipway/prj-1:d1" {
		t.Fatalf("rollback should pick the previous image, got %s", d.Image)
	}

	// A failed newest attempt rolls forward to the latest running image again.
	failed, _ := h.store.CreateDeployment(context.Background(), p.ID, store.SourceTarball, "", "next", 3000)
	if err := h.store.SetDeploymentStatus(context.Background(), failed.ID, store.StatusFailed, "boom"); err != nil {
		t.Fatal(err)
	}
	rec = h.do("POST", "/projects/my-app/rollback", "", true)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("rollback after failure: %d %s", rec.Code, rec.Body)
	}
	d = waitForStatus(t, h.store, decodeID(t, rec.Body.String()), store.StatusRunning)
	if d.Image != "registry.local/slipway/prj-1:d1" {
		t.Fatalf("rollback after failure should restore the latest running image, got %s", d.Image)
	}

	rec = h.do("POST", "/projects/my-app/rollback", fmt.Sprintf(`{"toDeploymentId":%d}`, older.ID), true)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("rollback to id: %d %s", rec.Code, rec.Body)
	}
	d = waitForStatus(t, h.store, decodeID(t, rec.Body.String()), store.StatusRunning)
	if d.Image != "registry.local/slipway/prj-1:d1" || d.Port != 3000 {
		t.Fatalf("rollback to id mismatch: %+v", d)
	}
}

func TestDeleteProject(t *testing.T) {
	fake := &fakeDeployer{image: "img"}
	h := newHarness(t, fake)
	h.createProject("my-app")

	if rec := h.do("DELETE", "/projects/my-app", "", true); rec.Code != http.StatusBadRequest {
		t.Fatalf("delete without confirm: %d", rec.Code)
	}
	if rec := h.do("DELETE", "/projects/my-app?confirm=true", "", true); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	if _, err := h.store.GetProject(context.Background(), "my-app"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("project should be gone, got %v", err)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.deleted) != 1 || fake.deleted[0] != "my-app" {
		t.Fatalf("workload delete not requested: %v", fake.deleted)
	}
}

// fakeClone writes a minimal Next.js project instead of touching the network.
func fakeClone(ctx context.Context, url, branch, dest string) error {
	if err := os.WriteFile(filepath.Join(dest, "package.json"), []byte(`{"dependencies":{"next":"15"},"scripts":{"build":"next build","start":"next start"}}`), 0o644); err != nil {
		return err
	}
	if _, err := os.Create(filepath.Join(dest, "src", "app", "page.tsx")); err != nil && !os.IsExist(err) {
		if err := os.MkdirAll(filepath.Join(dest, "src", "app"), 0o755); err != nil {
			return err
		}
	}
	return nil
}

func TestLinkRepoDeploys(t *testing.T) {
	h := newHarness(t, &fakeDeployer{image: "img"})
	h.srv.cloneRepo = fakeClone
	h.createProject("my-app")

	if rec := h.do("POST", "/projects/my-app/repo", `{"repo":"not a repo"}`, true); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid repo: %d %s", rec.Code, rec.Body)
	}
	rec := h.do("POST", "/projects/my-app/repo", `{"repo":"https://github.com/octo/app.git","branch":"main","autoDeploy":true}`, true)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("link: %d %s", rec.Code, rec.Body)
	}
	d := waitForStatus(t, h.store, decodeID(t, rec.Body.String()), store.StatusRunning)
	if d.Source != store.SourceGit || d.GitURL != "https://github.com/octo/app" {
		t.Fatalf("deployment = %+v", d)
	}
	rec = h.do("GET", "/projects/my-app", "", true)
	for _, want := range []string{`"repo":"octo/app"`, `"branch":"main"`, `"autoDeploy":true`} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("project view missing %s: %s", want, rec.Body)
		}
	}
	if rec := h.do("DELETE", "/projects/my-app/repo", "", true); rec.Code != http.StatusNoContent {
		t.Fatalf("unlink: %d", rec.Code)
	}
	rec = h.do("GET", "/projects/my-app", "", true)
	if strings.Contains(rec.Body.String(), `"repo":"octo/app"`) || !strings.Contains(rec.Body.String(), `"autoDeploy":false`) {
		t.Fatalf("project after unlink: %s", rec.Body)
	}
}

func signedBody(t *testing.T, secret string, event string, payload []byte) *http.Request {
	t.Helper()
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(payload)
	req := httptest.NewRequest(http.MethodPost, "/webhooks/github", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-GitHub-Event", event)
	req.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	return req
}

func TestGitHubWebhook(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, &fakeDeployer{image: "img"})
	h.srv.SetGitHub(github.New("1", pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}), "whsec", "slipway-test"))
	h.srv.cloneRepo = fakeClone
	h.createProject("my-app")
	rec := h.do("POST", "/projects/my-app/repo", `{"repo":"octo/app","branch":"main","autoDeploy":true}`, true)
	waitForStatus(t, h.store, decodeID(t, rec.Body.String()), store.StatusRunning)

	push := func(branch string) []byte {
		return []byte(fmt.Sprintf(`{"ref":"refs/heads/%s","repository":{"full_name":"octo/app"},"sender":{"login":"octo"}}`, branch))
	}
	// Bad signature is rejected.
	bad := signedBody(t, "wrong", "push", push("main"))
	if rec := httptest.NewRecorder(); func() bool { h.handler.ServeHTTP(rec, bad); return rec.Code != http.StatusUnauthorized }() {
		t.Fatalf("bad signature accepted: %d", rec.Code)
	}
	// Another branch does not trigger a deploy.
	other := httptest.NewRecorder()
	h.handler.ServeHTTP(other, signedBody(t, "whsec", "push", push("develop")))
	if other.Code != http.StatusAccepted {
		t.Fatalf("other branch: %d %s", other.Code, other.Body)
	}
	p, _ := h.store.GetProject(context.Background(), "my-app")
	if ds, _ := h.store.ListDeployments(context.Background(), p.ID); len(ds) != 1 {
		t.Fatalf("push to another branch must not deploy, got %d deployments", len(ds))
	}
	// A push to the linked branch deploys again.
	ok := httptest.NewRecorder()
	h.handler.ServeHTTP(ok, signedBody(t, "whsec", "push", push("main")))
	if ok.Code != http.StatusAccepted {
		t.Fatalf("push: %d %s", ok.Code, ok.Body)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if ds, _ := h.store.ListDeployments(context.Background(), p.ID); len(ds) == 2 && ds[0].Status == store.StatusRunning {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	ds, _ := h.store.ListDeployments(context.Background(), p.ID)
	t.Fatalf("expected a second running deployment after the push, got %+v", ds)
}

func githubUseBase(base string) func() {
	prev := github.APIBase
	github.APIBase = base
	return func() { github.APIBase = prev }
}

func TestGitHubOneClickSetup(t *testing.T) {
	h := newHarness(t, &fakeDeployer{image: "img"})
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	pemKey := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	h.srv.exchangeCode = func(ctx context.Context, code string) (*github.Credentials, error) {
		if code != "good-code" {
			return nil, errors.New("bad code")
		}
		return &github.Credentials{ID: "42", Slug: "slipway-test", PrivateKey: pemKey}, nil
	}
	// The SetWebhookSecret call after setup goes to github.com; point the app at a stub.
	calls := 0
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		switch {
		case r.URL.Path == "/app" && r.Method == http.MethodPatch:
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["webhook_secret"] == nil {
				t.Errorf("PATCH /app must carry the webhook secret")
			}
			_, _ = w.Write([]byte(`{}`))
		case r.URL.Path == "/app/installations":
			_, _ = w.Write([]byte(`[{"id":7,"account":{"login":"octo"}}]`))
		case r.URL.Path == "/app/installations/7/access_tokens":
			_, _ = w.Write([]byte(`{"token":"ghs_stub","expires_at":"` + time.Now().Add(time.Hour).UTC().Format(time.RFC3339) + `"}`))
		case r.URL.Path == "/installation/repositories":
			_, _ = w.Write([]byte(`{"repositories":[{"full_name":"octo/app","private":true,"default_branch":"main"}]}`))
		default:
			t.Errorf("unexpected GitHub stub call %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer stub.Close()
	h.srv.SetGitHub(github.New("", nil, "whsec", ""))
	// Route the newly created app's API calls to the stub for the duration of the callback.
	defer githubUseBase(stub.URL)()

	rec := h.do("POST", "/github/setup/start", `{"name":"slipway-test"}`, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("start: %d %s", rec.Code, rec.Body)
	}
	var start struct {
		PostUrl  string         `json:"postUrl"`
		State    string         `json:"state"`
		Manifest map[string]any `json:"manifest"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &start); err != nil {
		t.Fatal(err)
	}
	hooks := start.Manifest["hook_attributes"].(map[string]any)
	redirect, _ := start.Manifest["redirect_url"].(string)
	if start.PostUrl != "https://github.com/settings/apps/new" || start.State == "" || start.Manifest["default_events"].([]any)[0] != "push" {
		t.Fatalf("start = %+v", start)
	}
	if redirect != "http://api.apps.test/github/setup/callback?state="+start.State || hooks["url"] != "http://api.apps.test/webhooks/github" {
		t.Fatalf("redirect/webhook must use the public origin and the callback route: %q %q", redirect, hooks["url"])
	}

	// A forged or expired state is rejected.
	if rec := h.do("GET", "/github/setup/callback?state=bogus&code=good-code", "", false); rec.Code != http.StatusFound || !strings.Contains(rec.Header().Get("Location"), "error=invalid-state") {
		t.Fatalf("bogus state: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	// The real round trip stores the credentials and lands on the dashboard.
	rec = h.do("GET", "/github/setup/callback?state="+start.State+"&code=good-code", "", false)
	if rec.Code != http.StatusFound || !strings.Contains(rec.Header().Get("Location"), "connected=1") {
		t.Fatalf("callback: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	if !h.srv.githubApp().Configured() || h.srv.githubApp().ID != "42" {
		t.Fatalf("app should be configured from the store, got %+v", h.srv.githubApp())
	}
	if h.srv.githubApp().WebhookSecret == "" {
		t.Fatal("webhook secret must be generated and stored")
	}
	// The dashboard status now reports the app and lists installations from the stub.
	if rec := h.do("GET", "/github/status", "", true); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"configured":true`) || !strings.Contains(rec.Body.String(), `"appName":"slipway-test"`) {
		t.Fatalf("status after setup: %d %s", rec.Code, rec.Body)
	}
	if calls == 0 {
		t.Fatal("expected API calls against GitHub after setup")
	}
	if rec := h.do("DELETE", "/github/setup", "", true); rec.Code != http.StatusNoContent {
		t.Fatalf("disconnect: %d", rec.Code)
	}
	if h.srv.githubApp().Configured() {
		t.Fatal("app should be forgotten after disconnect")
	}
}

// newAccountHarness wires a provider with sessions and tokens but no OIDC discovery;
// the static token keeps the token-based helpers of this file working.
func newAccountHarness(t *testing.T, d *fakeDeployer) *harness {
	t.Helper()
	h := newHarness(t, d)
	h.srv.SetAuth(auth.NewWithoutDiscovery(auth.Config{StaticToken: "secret"}, h.store), nil)
	return h
}

func sessionCookie(t *testing.T, h *harness, email string) *http.Cookie {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	w := httptest.NewRecorder()
	if err := h.srv.authn.StartSession(w, r, email); err != nil {
		t.Fatal(err)
	}
	for _, c := range w.Result().Cookies() {
		if c.Name == auth.SessionCookie {
			return c
		}
	}
	t.Fatal("no session cookie set")
	return nil
}

func doWithCookie(h *harness, method, path, body string, c *http.Cookie) *httptest.ResponseRecorder {
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, rd)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	req.AddCookie(c)
	rec := httptest.NewRecorder()
	h.handler.ServeHTTP(rec, req)
	return rec
}

func TestAccountSetupAndSessions(t *testing.T) {
	h := newAccountHarness(t, &fakeDeployer{image: "img"})
	if rec := h.do("GET", "/auth/status", "", false); !strings.Contains(rec.Body.String(), `"login":true,"needsSetup":true`) {
		t.Fatalf("fresh status: %s", rec.Body)
	}
	if rec := h.do("POST", "/auth/setup", `{"email":"root@example.com","password":"short"}`, false); rec.Code != http.StatusBadRequest {
		t.Fatalf("weak password accepted: %d", rec.Code)
	}
	if rec := h.do("POST", "/auth/setup", `{"email":"root@example.com","password":"a-long-password"}`, false); rec.Code != http.StatusCreated {
		t.Fatalf("setup: %d %s", rec.Code, rec.Body)
	}
	if rec := h.do("POST", "/auth/setup", `{"email":"evil@example.com","password":"a-long-password"}`, false); rec.Code != http.StatusForbidden {
		t.Fatalf("second setup must be refused: %d", rec.Code)
	}
	if rec := h.do("GET", "/auth/status", "", false); !strings.Contains(rec.Body.String(), `"needsSetup":false`) {
		t.Fatalf("status after setup: %s", rec.Body)
	}

	// A session authenticates like a token and reports the signed-in user.
	admin := sessionCookie(t, h, "root@example.com")
	if rec := doWithCookie(h, "GET", "/auth/status", "", admin); !strings.Contains(rec.Body.String(), `"admin":true`) {
		t.Fatalf("status with admin session: %s", rec.Body)
	}
	if rec := doWithCookie(h, "GET", "/projects", "", admin); rec.Code != http.StatusOK {
		t.Fatalf("session must admit API calls: %d", rec.Code)
	}
	if rec := doWithCookie(h, "POST", "/users", `{"email":"dev@example.com","password":"member-pass"}`, admin); rec.Code != http.StatusCreated {
		t.Fatalf("admin invites: %d %s", rec.Code, rec.Body)
	}
	member := sessionCookie(t, h, "dev@example.com")
	if rec := doWithCookie(h, "GET", "/users", "", member); rec.Code != http.StatusForbidden {
		t.Fatalf("members must not list users: %d", rec.Code)
	}
	if rec := doWithCookie(h, "GET", "/auth/status", "", member); !strings.Contains(rec.Body.String(), `"admin":false`) {
		t.Fatalf("member status: %s", rec.Body)
	}
	// Sessions expire server-side on logout.
	if rec := doWithCookie(h, "POST", "/auth/logout", "", member); rec.Code != http.StatusNoContent {
		t.Fatalf("logout: %d", rec.Code)
	}
	if rec := doWithCookie(h, "GET", "/projects", "", member); rec.Code != http.StatusUnauthorized {
		t.Fatalf("session must be invalid after logout: %d", rec.Code)
	}
}

func TestPersonalTokensAndDeviceLogin(t *testing.T) {
	h := newAccountHarness(t, &fakeDeployer{image: "img"})
	if err := h.store.UpsertUser(context.Background(), "dev@example.com", store.RoleMember); err != nil {
		t.Fatal(err)
	}
	member := sessionCookie(t, h, "dev@example.com")
	rec := doWithCookie(h, "POST", "/tokens", `{"name":"laptop"}`, member)
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"token":"slw_`) {
		t.Fatalf("create token: %d %s", rec.Code, rec.Body)
	}
	var created struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &created)
	req := httptest.NewRequest(http.MethodGet, "/auth/status", nil)
	req.Header.Set("Authorization", "Bearer "+created.Token)
	rec = httptest.NewRecorder()
	h.handler.ServeHTTP(rec, req)
	if !strings.Contains(rec.Body.String(), `"email":"dev@example.com"`) {
		t.Fatalf("personal token must identify its owner: %s", rec.Body)
	}
	if rec := doWithCookie(h, "GET", "/tokens", "", member); !strings.Contains(rec.Body.String(), `"name":"laptop"`) {
		t.Fatalf("tokens are listed per owner: %s", rec.Body)
	}

	// Device flow: start, approve from the member's browser, poll from the CLI.
	start := h.do("POST", "/auth/device/start", "{}", false)
	var dev struct {
		DeviceCode string `json:"deviceCode"`
		UserCode   string `json:"userCode"`
	}
	_ = json.Unmarshal(start.Body.Bytes(), &dev)
	if dev.DeviceCode == "" || len(dev.UserCode) != 9 {
		t.Fatalf("device start: %s", start.Body)
	}
	poll := func() *httptest.ResponseRecorder {
		return h.do("POST", "/auth/device/token", fmt.Sprintf(`{"deviceCode":%q}`, dev.DeviceCode), false)
	}
	if rec := poll(); rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("pending poll must be 428, got %d", rec.Code)
	}
	if rec := doWithCookie(h, "POST", "/auth/device/authorize", fmt.Sprintf(`{"userCode":%q}`, strings.ToLower(dev.UserCode)), member); rec.Code != http.StatusNoContent {
		t.Fatalf("authorize: %d %s", rec.Code, rec.Body)
	}
	rec = poll()
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"token":"slw_`) || !strings.Contains(rec.Body.String(), `"email":"dev@example.com"`) {
		t.Fatalf("authorized poll: %d %s", rec.Code, rec.Body)
	}
	if rec := poll(); rec.Code != http.StatusBadRequest {
		t.Fatalf("a device code is single use: %d", rec.Code)
	}
}

func TestProjectMembership(t *testing.T) {
	h := newAccountHarness(t, &fakeDeployer{image: "img"})
	ctx := context.Background()
	for _, e := range []string{"owner@example.com", "peer@example.com", "outsider@example.com"} {
		if err := h.store.UpsertUser(ctx, e, store.RoleMember); err != nil {
			t.Fatal(err)
		}
	}
	owner := sessionCookie(t, h, "owner@example.com")
	peer := sessionCookie(t, h, "peer@example.com")
	outsider := sessionCookie(t, h, "outsider@example.com")

	// The creator becomes the project's administrator.
	if rec := doWithCookie(h, "POST", "/projects", `{"name":"private-app"}`, owner); rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"role":"admin"`) {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	// Non-members cannot see or reach the project; site administrators can.
	if rec := doWithCookie(h, "GET", "/projects/private-app", "", outsider); rec.Code != http.StatusNotFound {
		t.Fatalf("outsider must get 404, got %d", rec.Code)
	}
	if rec := doWithCookie(h, "GET", "/projects", "", outsider); strings.Contains(rec.Body.String(), "private-app") {
		t.Fatalf("outsider must not list the project: %s", rec.Body)
	}
	if rec := h.do("GET", "/projects/private-app", "", true); rec.Code != http.StatusOK {
		t.Fatalf("site admin must see every project: %d", rec.Code)
	}
	// Only project administrators manage members, and only team members can be added.
	if rec := doWithCookie(h, "POST", "/projects/private-app/members", `{"email":"peer@example.com"}`, peer); rec.Code != http.StatusNotFound {
		t.Fatalf("non-member adding members: %d", rec.Code)
	}
	if rec := doWithCookie(h, "POST", "/projects/private-app/members", `{"email":"stranger@example.com"}`, owner); rec.Code != http.StatusNotFound {
		t.Fatalf("adding a non-team email: %d", rec.Code)
	}
	if rec := doWithCookie(h, "POST", "/projects/private-app/members", `{"email":"peer@example.com","role":"member"}`, owner); rec.Code != http.StatusCreated {
		t.Fatalf("owner adds peer: %d %s", rec.Code, rec.Body)
	}
	if rec := doWithCookie(h, "GET", "/projects/private-app", "", peer); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"role":"member"`) {
		t.Fatalf("peer must now see the project as member: %d %s", rec.Code, rec.Body)
	}
	// Members can deploy but not change settings, members or delete the project.
	if rec := doWithCookie(h, "PUT", "/projects/private-app/env/SECRET", `{"value":"x"}`, peer); rec.Code != http.StatusForbidden {
		t.Fatalf("member setting env: %d", rec.Code)
	}
	if rec := doWithCookie(h, "POST", "/projects/private-app/db", "", peer); rec.Code != http.StatusForbidden {
		t.Fatalf("member creating db: %d", rec.Code)
	}
	if rec := doWithCookie(h, "DELETE", "/projects/private-app?confirm=true", "", peer); rec.Code != http.StatusForbidden {
		t.Fatalf("member deleting project: %d", rec.Code)
	}
	if rec := doWithCookie(h, "POST", "/projects/private-app/members", `{"email":"peer@example.com","role":"admin"}`, peer); rec.Code != http.StatusForbidden {
		t.Fatalf("member promoting someone: %d", rec.Code)
	}
	// Members can deploy (tarball upload through the API).
	if rec := doWithCookie(h, "POST", "/projects/private-app/deploy", "", peer); rec.Code != http.StatusBadRequest && rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("member deploy should be admitted and fail on the missing body, got %d", rec.Code)
	}
	// The owner promotes then removes the peer, who loses access again.
	if rec := doWithCookie(h, "PATCH", "/projects/private-app/members/peer@example.com", `{"role":"admin"}`, owner); rec.Code != http.StatusNoContent {
		t.Fatalf("promote: %d", rec.Code)
	}
	if rec := doWithCookie(h, "DELETE", "/projects/private-app/members/peer@example.com", "", owner); rec.Code != http.StatusNoContent {
		t.Fatalf("remove: %d", rec.Code)
	}
	if rec := doWithCookie(h, "GET", "/projects/private-app", "", peer); rec.Code != http.StatusNotFound {
		t.Fatalf("removed member must lose access: %d", rec.Code)
	}
}

func TestDatabaseNotConfigured(t *testing.T) {
	h := newHarness(t, &fakeDeployer{image: "img"})
	h.createProject("my-app")
	if rec := h.do("POST", "/projects/my-app/db", "", true); rec.Code != http.StatusNotImplemented {
		t.Fatalf("db without provisioner: %d %s", rec.Code, rec.Body)
	}
}
