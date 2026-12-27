package dex

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
	"sigs.k8s.io/yaml"
)

func newManager(t *testing.T) *Manager {
	t.Helper()
	client := fake.NewSimpleClientset(&corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "slipway-dex", Namespace: "slipway"},
		Data: map[string]string{"config.yaml": "issuer: https://dex.example.com\nstorage:\n  type: sqlite3\nweb:\n  http: 0.0.0.0:5556\nenablePasswordDB: true\nstaticClients: []\nstaticPasswords: []\n"}})
	return NewManager(client, "slipway")
}

func TestWaitForLogin(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		dep := &appsv1.Deployment{
			ObjectMeta: metav1.ObjectMeta{Name: "slipway-dex", Namespace: "slipway", Generation: 2},
			Status: appsv1.DeploymentStatus{
				ObservedGeneration: 1, Replicas: 1, AvailableReplicas: 1, UpdatedReplicas: 1,
			},
		}
		client := fake.NewSimpleClientset(dep)
		m := NewManager(client, "slipway")
		// The previous pod can report Ready while a configuration change is pending.
		if err := m.WaitForLogin(ctx); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("stale deployment: got %v, want timeout", err)
		}
		dep.Status.ObservedGeneration = dep.Generation
		if _, err := client.AppsV1().Deployments("slipway").UpdateStatus(ctx, dep, metav1.UpdateOptions{}); err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		if err := m.WaitForLogin(ctx); err != nil {
			t.Fatal(err)
		}
		if time.Since(start) == 0 {
			t.Fatal("redirected without allowing ingress endpoints to settle")
		}
	})
}

func TestUsersPreserveOtherSections(t *testing.T) {
	ctx := context.Background()
	m := newManager(t)
	if err := m.UpsertUser(ctx, "dev@example.com", "$2a$10$hash"); err != nil {
		t.Fatal(err)
	}
	if err := m.UpsertUser(ctx, "ops@example.com", "$2a$10$other"); err != nil {
		t.Fatal(err)
	}
	if err := m.UpsertUser(ctx, "dev@example.com", "$2a$10$rotated"); err != nil {
		t.Fatal(err)
	}
	users, err := m.Users(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(users) != 2 || users[0].Hash != "$2a$10$rotated" || users[0].Username != "dev" || users[0].UserID == "" {
		t.Fatalf("users = %+v", users)
	}
	if err := m.DeleteUser(ctx, "ops@example.com"); err != nil {
		t.Fatal(err)
	}
	if users, _ = m.Users(ctx); len(users) != 1 {
		t.Fatalf("after delete: %+v", users)
	}
	cm, err := m.client.CoreV1().ConfigMaps("slipway").Get(ctx, "slipway-dex", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var c map[string]any
	if err := yaml.Unmarshal([]byte(cm.Data["config.yaml"]), &c); err != nil {
		t.Fatal(err)
	}
	if c["storage"] == nil || c["issuer"] != "https://dex.example.com" {
		t.Fatalf("edits must preserve storage and issuer: %v", c)
	}
}

func TestEnsureConfig(t *testing.T) {
	ctx := context.Background()
	m := newManager(t)
	if err := m.UpsertUser(ctx, "dev@example.com", "$2a$10$hash"); err != nil {
		t.Fatal(err)
	}
	// A placeholder written by re-enabling the addon is repaired without losing accounts.
	if _, err := m.client.CoreV1().ConfigMaps("slipway").Update(ctx, &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "slipway-dex", Namespace: "slipway"},
		Data: map[string]string{"config.yaml": "issuer: http://dex.localhost\nstorage:\n  type: sqlite3\nweb:\n  http: 0.0.0.0:5556\nstaticClients: []\nstaticPasswords: []\n"}}, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := m.EnsureConfig(ctx, "http://localhost/dex", "slipway", "s3", []string{"http://localhost:8080/auth/callback"}); err != nil {
		t.Fatal(err)
	}
	cm, _ := m.client.CoreV1().ConfigMaps("slipway").Get(ctx, "slipway-dex", metav1.GetOptions{})
	var c map[string]any
	_ = yaml.Unmarshal([]byte(cm.Data["config.yaml"]), &c)
	if c["issuer"] != "http://localhost/dex" || c["telemetry"] == nil {
		t.Fatalf("config not repaired: %v", c)
	}
	if frontend, ok := c["frontend"].(map[string]any); !ok || frontend["dir"] != "/srv/dex/web" || frontend["issuer"] != "Slipway" {
		t.Fatalf("addon templates not enabled: %v", c["frontend"])
	}
	clients := c["staticClients"].([]any)
	if len(clients) != 1 || clients[0].(map[string]any)["secret"] != "s3" {
		t.Fatalf("client not registered: %v", clients)
	}
	dep, _ := m.client.AppsV1().Deployments("slipway").Get(ctx, "slipway-dex", metav1.GetOptions{})
	first := dep.Spec.Template.Annotations["slipway.io/restarted-at"]
	// An unchanged configuration must not trigger another Dex restart.
	_ = m.EnsureConfig(ctx, "http://localhost/dex", "slipway", "s3", []string{"http://localhost:8080/auth/callback"})
	dep, _ = m.client.AppsV1().Deployments("slipway").Get(ctx, "slipway-dex", metav1.GetOptions{})
	if dep.Spec.Template.Annotations["slipway.io/restarted-at"] != first {
		t.Fatal("unchanged config must not restart Dex")
	}
}

func TestEnsureConfigPreservesCustomFrontend(t *testing.T) {
	ctx := context.Background()
	m := newManager(t)
	if err := m.write(ctx, map[string]any{"frontend": map[string]any{"dir": "/custom", "issuer": "Example"}}); err != nil {
		t.Fatal(err)
	}
	if err := m.EnsureConfig(ctx, "http://localhost/dex", "slipway", "secret", []string{"http://localhost:8080/auth/callback"}); err != nil {
		t.Fatal(err)
	}
	c, err := m.read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if frontend, ok := c["frontend"].(map[string]any); !ok || frontend["dir"] != "/custom" || frontend["issuer"] != "Example" {
		t.Fatalf("unexpected frontend: %v", c["frontend"])
	}
}

func TestGitHubConnector(t *testing.T) {
	ctx := context.Background()
	m := newManager(t)
	if _, ok, err := m.GitHubConnector(ctx); err != nil || ok {
		t.Fatalf("unexpected connector: ok=%v err=%v", ok, err)
	}
	if err := m.SetGitHubConnector(ctx, "id-123", "secret-456", "https://dex.example.com/callback", "acme"); err != nil {
		t.Fatal(err)
	}
	// Reopening the same installation must keep GitHub sign-in when the server
	// refreshes the OAuth client and an administrator adds a password account.
	m = NewManager(m.client, "slipway")
	if err := m.EnsureConfig(ctx, "https://dex.example.com", "slipway", "new-secret", []string{"https://slipway.example.com/auth/callback"}); err != nil {
		t.Fatal(err)
	}
	if err := m.UpsertUser(ctx, "dev@example.com", "test-hash"); err != nil {
		t.Fatal(err)
	}
	gc, ok, err := m.GitHubConnector(ctx)
	if err != nil || !ok || gc.ClientID != "id-123" || gc.Org != "acme" || gc.RedirectURI != "https://dex.example.com/callback" {
		t.Fatalf("connector = %+v ok=%v err=%v", gc, ok, err)
	}
	current, err := m.read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	github := current["connectors"].([]any)[0].(map[string]any)
	if github["id"] != "github" || github["config"].(map[string]any)["clientSecret"] != "secret-456" {
		t.Fatal("GitHub sign-in lost its connector ID or secret")
	}
	// Replacing keeps a single GitHub connector.
	if err := m.SetGitHubConnector(ctx, "id-789", "secret-abc", "https://dex.example.com/callback", ""); err != nil {
		t.Fatal(err)
	}
	cm, _ := m.client.CoreV1().ConfigMaps("slipway").Get(ctx, "slipway-dex", metav1.GetOptions{})
	var c map[string]any
	_ = yaml.Unmarshal([]byte(cm.Data["config.yaml"]), &c)
	connectors := c["connectors"].([]any)
	if len(connectors) != 1 {
		t.Fatalf("expected one connector, got %d", len(connectors))
	}
	cfg := connectors[0].(map[string]any)["config"].(map[string]any)
	if cfg["orgs"] != nil || cfg["clientSecret"] != "secret-abc" {
		t.Fatalf("connector config = %v", cfg)
	}
	if err := m.RemoveGitHubConnector(ctx); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := m.GitHubConnector(ctx); ok {
		t.Fatal("connector should be removed")
	}
}
