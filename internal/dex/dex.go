// Package dex manages the static user list of the Dex identity provider that runs
// inside the Slipway namespace: accounts created in the dashboard are written into
// Dex's configuration and picked up after a restart.
package dex

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/kubernetes"
	"sigs.k8s.io/yaml"
)

type Manager struct {
	client     kubernetes.Interface
	namespace  string
	configName string
	deployment string
}

func NewManager(client kubernetes.Interface, namespace string) *Manager {
	return &Manager{client: client, namespace: namespace, configName: "slipway-dex", deployment: "slipway-dex"}
}

type User struct {
	Email    string `json:"email"`
	Hash     string `json:"hash"`
	Username string `json:"username"`
	UserID   string `json:"userID"`
}

// read loads the configuration as a generic document so sections the manager does
// not understand (storage, web, connectors) survive its edits.
func (m *Manager) read(ctx context.Context) (map[string]any, error) {
	cm, err := m.client.CoreV1().ConfigMaps(m.namespace).Get(ctx, m.configName, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	raw, ok := cm.Data["config.yaml"]
	if !ok {
		return nil, fmt.Errorf("configmap %s has no config.yaml", m.configName)
	}
	var c map[string]any
	if err := yaml.Unmarshal([]byte(raw), &c); err != nil {
		return nil, fmt.Errorf("decode dex config: %w", err)
	}
	if c == nil {
		c = map[string]any{}
	}
	return c, nil
}

func (m *Manager) passwords(c map[string]any) []User {
	raw, _ := c["staticPasswords"].([]any)
	out := make([]User, 0, len(raw))
	for _, item := range raw {
		b, _ := yaml.Marshal(item)
		var u User
		_ = yaml.Unmarshal(b, &u)
		out = append(out, u)
	}
	return out
}

func (m *Manager) setPasswords(c map[string]any, users []User) {
	items := make([]any, 0, len(users))
	for _, u := range users {
		b, _ := yaml.Marshal(u)
		var item map[string]any
		_ = yaml.Unmarshal(b, &item)
		items = append(items, item)
	}
	c["staticPasswords"] = items
}

func (m *Manager) write(ctx context.Context, c map[string]any) error {
	raw, err := yaml.Marshal(c)
	if err != nil {
		return err
	}
	cm, err := m.client.CoreV1().ConfigMaps(m.namespace).Get(ctx, m.configName, metav1.GetOptions{})
	if err != nil {
		return err
	}
	cm.Data["config.yaml"] = string(raw)
	if _, err := m.client.CoreV1().ConfigMaps(m.namespace).Update(ctx, cm, metav1.UpdateOptions{}); err != nil {
		return err
	}
	// Dex reads its config at start; a restart makes the new users take effect.
	dep, err := m.client.AppsV1().Deployments(m.namespace).Get(ctx, m.deployment, metav1.GetOptions{})
	if err != nil {
		if apierrors.IsNotFound(err) {
			return nil
		}
		return err
	}
	if dep.Spec.Template.Annotations == nil {
		dep.Spec.Template.Annotations = map[string]string{}
	}
	dep.Spec.Template.Annotations["slipway.io/restarted-at"] = time.Now().UTC().Format(time.RFC3339Nano)
	_, err = m.client.AppsV1().Deployments(m.namespace).Update(ctx, dep, metav1.UpdateOptions{})
	return err
}

// WaitForLogin keeps the first sign-in from reaching the old Dex pod, which
// has neither the new account nor the replacement pod's authorization state.
func (m *Manager) WaitForLogin(ctx context.Context) error {
	var stable bool
	return wait.PollUntilContextTimeout(ctx, 2*time.Second, 30*time.Second, true, func(ctx context.Context) (bool, error) {
		dep, err := m.client.AppsV1().Deployments(m.namespace).Get(ctx, m.deployment, metav1.GetOptions{})
		if err != nil {
			return false, err
		}
		status := dep.Status
		ready := status.ObservedGeneration >= dep.Generation && status.Replicas > 0 &&
			status.UpdatedReplicas == status.Replicas && status.AvailableReplicas == status.Replicas
		// Require two consecutive observations so Traefik can drain the old endpoint.
		done := stable && ready
		stable = ready
		return done, nil
	})
}

// Users lists the accounts Dex knows about.
func (m *Manager) Users(ctx context.Context) ([]User, error) {
	c, err := m.read(ctx)
	if err != nil {
		return nil, err
	}
	return m.passwords(c), nil
}

// UpsertUser adds or updates a password entry with a bcrypt hash.
func (m *Manager) UpsertUser(ctx context.Context, email, bcryptHash string) error {
	c, err := m.read(ctx)
	if err != nil {
		return err
	}
	username := email
	if i := strings.Index(email, "@"); i > 0 {
		username = email[:i]
	}
	users := m.passwords(c)
	updated := false
	for i := range users {
		if users[i].Email == email {
			users[i].Hash = bcryptHash
			updated = true
			break
		}
	}
	if !updated {
		users = append(users, User{Email: email, Hash: bcryptHash, Username: username, UserID: newID()})
	}
	m.setPasswords(c, users)
	return m.write(ctx, c)
}

// DeleteUser removes a password entry; a missing user is not an error.
func (m *Manager) DeleteUser(ctx context.Context, email string) error {
	c, err := m.read(ctx)
	if err != nil {
		return err
	}
	var kept []User
	for _, u := range m.passwords(c) {
		if u.Email != email {
			kept = append(kept, u)
		}
	}
	m.setPasswords(c, kept)
	return m.write(ctx, c)
}

// EnsureConfig makes the Dex configuration match what the server expects: issuer,
// storage, listener and the OAuth client. Accounts and connectors that were added
// through the dashboard are preserved. Nothing is written when the configuration
// already matches, so ordinary server restarts do not restart Dex.
func (m *Manager) EnsureConfig(ctx context.Context, issuer, clientID, secret string, redirectURIs []string) error {
	c, err := m.read(ctx)
	if err != nil {
		return err
	}
	before, _ := yaml.Marshal(c)
	if c["issuer"] != issuer {
		c["issuer"] = issuer
	}
	if _, ok := c["storage"]; !ok {
		c["storage"] = map[string]any{"type": "sqlite3", "config": map[string]any{"file": "/data/dex.db"}}
	}
	if _, ok := c["web"]; !ok {
		c["web"] = map[string]any{"http": "0.0.0.0:5556"}
	}
	// Dex otherwise uses its embedded templates and ignores the addon's mounted files.
	// Keep any frontend configuration the operator has supplied.
	if _, ok := c["frontend"]; !ok {
		c["frontend"] = map[string]any{"dir": "/srv/dex/web", "issuer": "Slipway"}
	}
	if _, ok := c["telemetry"]; !ok {
		c["telemetry"] = map[string]any{"http": "0.0.0.0:5558"}
	}
	c["enablePasswordDB"] = true
	clients := make([]map[string]any, 0)
	if raw, ok := c["staticClients"].([]any); ok {
		for _, item := range raw {
			b, _ := yaml.Marshal(item)
			var cl map[string]any
			_ = yaml.Unmarshal(b, &cl)
			clients = append(clients, cl)
		}
	}
	found := false
	for _, cl := range clients {
		if cl["id"] == clientID {
			cl["redirectURIs"] = redirectURIs
			cl["secret"] = secret
			found = true
		}
	}
	if !found {
		clients = append(clients, map[string]any{"id": clientID, "secret": secret, "redirectURIs": redirectURIs, "name": "Slipway"})
	}
	items := make([]any, 0, len(clients))
	for _, cl := range clients {
		items = append(items, cl)
	}
	c["staticClients"] = items
	after, _ := yaml.Marshal(c)
	if string(before) == string(after) {
		return nil
	}
	return m.write(ctx, c)
}

func newID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

// GitHubConnector is the Dex configuration for "Sign in with GitHub"; the secret is
// never returned once stored.
type GitHubConnector struct {
	ClientID    string `json:"clientID"`
	Org         string `json:"org"`
	RedirectURI string `json:"redirectURI"`
}

// SetGitHubConnector installs (or replaces) the GitHub connector and restarts Dex.
func (m *Manager) SetGitHubConnector(ctx context.Context, clientID, clientSecret, redirectURI, org string) error {
	c, err := m.read(ctx)
	if err != nil {
		return err
	}
	kept := make([]any, 0)
	if raw, ok := c["connectors"].([]any); ok {
		for _, item := range raw {
			if cl, ok := item.(map[string]any); ok && cl["type"] == "github" {
				continue
			}
			kept = append(kept, item)
		}
	}
	config := map[string]any{"clientID": clientID, "clientSecret": clientSecret, "redirectURI": redirectURI}
	if org = strings.TrimSpace(org); org != "" {
		config["orgs"] = []any{map[string]any{"name": org}}
	}
	c["connectors"] = append(kept, map[string]any{"type": "github", "id": "github", "name": "GitHub", "config": config})
	return m.write(ctx, c)
}

// RemoveGitHubConnector takes the GitHub connector out; a missing connector is fine.
func (m *Manager) RemoveGitHubConnector(ctx context.Context) error {
	c, err := m.read(ctx)
	if err != nil {
		return err
	}
	kept := make([]any, 0)
	if raw, ok := c["connectors"].([]any); ok {
		for _, item := range raw {
			if cl, ok := item.(map[string]any); ok && cl["type"] == "github" {
				continue
			}
			kept = append(kept, item)
		}
	}
	c["connectors"] = kept
	return m.write(ctx, c)
}

// GitHubConnector reports the installed GitHub connector without its secret.
func (m *Manager) GitHubConnector(ctx context.Context) (GitHubConnector, bool, error) {
	c, err := m.read(ctx)
	if err != nil {
		return GitHubConnector{}, false, err
	}
	raw, _ := c["connectors"].([]any)
	for _, item := range raw {
		cl, ok := item.(map[string]any)
		if !ok || cl["type"] != "github" {
			continue
		}
		cfg, _ := cl["config"].(map[string]any)
		out := GitHubConnector{}
		out.ClientID, _ = cfg["clientID"].(string)
		out.RedirectURI, _ = cfg["redirectURI"].(string)
		if orgs, ok := cfg["orgs"].([]any); ok && len(orgs) > 0 {
			if first, ok := orgs[0].(map[string]any); ok {
				out.Org, _ = first["name"].(string)
			}
		}
		return out, true, nil
	}
	return GitHubConnector{}, false, nil
}
