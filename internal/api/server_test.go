package api

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cuixiaojun001/slipway/internal/store"
)

type fakeDeployer struct {
	mu      sync.Mutex
	gate    chan struct{} // Deploy blocks on it when set
	start   chan struct{} // closed when Deploy first starts
	started bool
	image   string
	err     error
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
	return &harness{t: t, store: st, deployer: d, handler: srv.Handler()}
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

func TestDatabaseNotConfigured(t *testing.T) {
	h := newHarness(t, &fakeDeployer{image: "img"})
	h.createProject("my-app")
	if rec := h.do("POST", "/projects/my-app/db", "", true); rec.Code != http.StatusNotImplemented {
		t.Fatalf("db without provisioner: %d %s", rec.Code, rec.Body)
	}
}
