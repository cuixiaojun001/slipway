package dex

import (
	"context"
	"testing"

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

func TestGitHubConnector(t *testing.T) {
	ctx := context.Background()
	m := newManager(t)
	if _, ok, err := m.GitHubConnector(ctx); err != nil || ok {
		t.Fatalf("unexpected connector: ok=%v err=%v", ok, err)
	}
	if err := m.SetGitHubConnector(ctx, "id-123", "secret-456", "https://dex.example.com/callback", "acme"); err != nil {
		t.Fatal(err)
	}
	gc, ok, err := m.GitHubConnector(ctx)
	if err != nil || !ok || gc.ClientID != "id-123" || gc.Org != "acme" || gc.RedirectURI != "https://dex.example.com/callback" {
		t.Fatalf("connector = %+v ok=%v err=%v", gc, ok, err)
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
