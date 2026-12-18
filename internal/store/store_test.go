package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(context.Background(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestProjectRoundTrip(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	p, err := s.CreateProject(ctx, "my-app")
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	if p.ID == 0 || p.CreatedAt.IsZero() {
		t.Fatalf("expected generated id and timestamp, got %+v", p)
	}

	got, err := s.GetProject(ctx, "my-app")
	if err != nil {
		t.Fatalf("GetProject: %v", err)
	}
	if got.ID != p.ID || got.Name != "my-app" {
		t.Fatalf("got %+v, want %+v", got, p)
	}

	if _, err := s.CreateProject(ctx, "my-app"); err == nil {
		t.Fatal("expected duplicate project name to fail")
	}

	if _, err := s.GetProject(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}

	list, err := s.ListProjects(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("ListProjects = %v, %v; want one project", list, err)
	}
}

func TestDeploymentLifecycle(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	p, err := s.CreateProject(ctx, "my-app")
	if err != nil {
		t.Fatal(err)
	}

	d, err := s.CreateDeployment(ctx, p.ID, SourceTarball, "", "next", 3000)
	if err != nil {
		t.Fatalf("CreateDeployment: %v", err)
	}
	if d.Status != StatusBuilding {
		t.Fatalf("new deployment should be building, got %+v", d)
	}
	if !d.FinishedAt.IsZero() {
		t.Fatalf("new deployment should not have finished_at, got %v", d.FinishedAt)
	}

	if err := s.SetDeploymentImage(ctx, d.ID, "registry.local/slipway/prj-1:d1"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetDeploymentStatus(ctx, d.ID, StatusDeploying, ""); err != nil {
		t.Fatal(err)
	}
	got, _ := s.GetDeployment(ctx, d.ID)
	if got.Status != StatusDeploying || got.Image != "registry.local/slipway/prj-1:d1" || !got.FinishedAt.IsZero() {
		t.Fatalf("mid-flight deployment mismatch: %+v", got)
	}

	if err := s.SetDeploymentStatus(ctx, d.ID, StatusFailed, "build failed: no space left"); err != nil {
		t.Fatal(err)
	}
	got, _ = s.GetDeployment(ctx, d.ID)
	if got.Status != StatusFailed || got.ErrorSummary != "build failed: no space left" || got.FinishedAt.IsZero() {
		t.Fatalf("failed deployment mismatch: %+v", got)
	}

	list, err := s.ListDeployments(ctx, p.ID)
	if err != nil || len(list) != 1 || list[0].ID != d.ID {
		t.Fatalf("ListDeployments = %+v, %v", list, err)
	}
}

func TestDeploymentRequiresProject(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	if _, err := s.CreateDeployment(ctx, 999, SourceTarball, "", "next", 3000); err == nil {
		t.Fatal("expected foreign key violation for unknown project")
	}
}

func TestDomainUpsert(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	p, _ := s.CreateProject(ctx, "my-app")

	if err := s.UpsertDomain(ctx, p.ID, "my-app.127.0.0.1.nip.io", false); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertDomain(ctx, p.ID, "my-app.example.com", true); err != nil {
		t.Fatal(err)
	}
	d, err := s.GetDomain(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if d.Host != "my-app.example.com" || !d.TLS {
		t.Fatalf("upsert should replace host and tls, got %+v", d)
	}
}

func TestServiceAndEnvBindings(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	p, _ := s.CreateProject(ctx, "my-app")

	svc, err := s.CreateService(ctx, p.ID, KindPostgres, "prj_1", "prj_1", "prj-1-db")
	if err != nil {
		t.Fatal(err)
	}
	if svc.ID == 0 || svc.CreatedAt.IsZero() {
		t.Fatalf("expected generated id and timestamp, got %+v", svc)
	}
	got, err := s.GetService(ctx, p.ID)
	if err != nil || got.DBName != "prj_1" || got.SecretRef != "prj-1-db" {
		t.Fatalf("GetService = %+v, %v", got, err)
	}

	if err := s.SetEnvBinding(ctx, p.ID, "DATABASE_URL", BindingService, "secret"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetEnvBinding(ctx, p.ID, "DATABASE_URL", BindingService, "secret-2"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetEnvBinding(ctx, p.ID, "NODE_ENV", BindingLiteral, "production"); err != nil {
		t.Fatal(err)
	}
	binds, err := s.ListEnvBindings(ctx, p.ID)
	if err != nil || len(binds) != 2 {
		t.Fatalf("ListEnvBindings = %+v, %v; want two bindings", binds, err)
	}
	if binds[0].Key != "DATABASE_URL" || binds[0].Value != "secret-2" {
		t.Fatalf("upsert should keep a single DATABASE_URL with the latest value, got %+v", binds)
	}
}
