// Package github talks to the GitHub API as a GitHub App: it signs installation
// requests with the app's private key and lists the repositories it can access.
package github

import (
	"context"
	"crypto"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// APIBase is the GitHub API root; tests point it at a stub server.
var APIBase = "https://api.github.com"

type App struct {
	ID            string
	PrivateKey    []byte
	WebhookSecret string
	Slug          string
	baseURL       string
	http          *http.Client

	mu     sync.Mutex
	tokens map[int64]cachedToken
}

type cachedToken struct {
	token string
	exp   time.Time
}

type Installation struct {
	ID      int64  `json:"id"`
	Account string `json:"account"`
	Repos   []Repo `json:"repositories"`
}

type Repo struct {
	FullName      string `json:"fullName"`
	Private       bool   `json:"private"`
	DefaultBranch string `json:"defaultBranch"`
	Installation  int64  `json:"-"`
}

func New(id string, privateKey []byte, webhookSecret, slug string) *App {
	return &App{ID: id, PrivateKey: privateKey, WebhookSecret: webhookSecret, Slug: slug, baseURL: APIBase, http: &http.Client{Timeout: 30 * time.Second}, tokens: map[int64]cachedToken{}}
}

func (a *App) Configured() bool { return a != nil && a.ID != "" && len(a.PrivateKey) > 0 }

// InstallURL is where users grant the app access to their repositories.
func (a *App) InstallURL() string {
	if a == nil || a.Slug == "" {
		return ""
	}
	return "https://github.com/apps/" + a.Slug + "/installations/new"
}

// JWT signs a short-lived app token (RS256) that authenticates /app/* endpoints.
func (a *App) JWT(now time.Time) (string, error) {
	key, err := parseKey(a.PrivateKey)
	if err != nil {
		return "", err
	}
	enc := func(v any) string {
		b, _ := json.Marshal(v)
		return base64.RawURLEncoding.EncodeToString(b)
	}
	header := enc(map[string]string{"alg": "RS256", "typ": "JWT"})
	claims := enc(map[string]any{"iat": now.Add(-60 * time.Second).Unix(), "exp": now.Add(9 * time.Minute).Unix(), "iss": a.ID})
	signing := header + "." + claims
	digest := sha256.Sum256([]byte(signing))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		return "", err
	}
	return signing + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

func parseKey(pemBytes []byte) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode(pemBytes)
	if block == nil {
		return nil, errors.New("GitHub App private key is not valid PEM")
	}
	if key, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return key, nil
	}
	k, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("GitHub App private key: %w", err)
	}
	key, ok := k.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.New("GitHub App private key must be RSA")
	}
	return key, nil
}

func (a *App) do(ctx context.Context, method, path, token string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, _ := json.Marshal(in)
		body = strings.NewReader(string(b))
	}
	req, err := http.NewRequestWithContext(ctx, method, a.baseURL+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := a.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(data))
		if len(msg) > 300 {
			msg = msg[:300]
		}
		return fmt.Errorf("github %s %s: %d %s", method, path, resp.StatusCode, msg)
	}
	if out != nil {
		return json.Unmarshal(data, out)
	}
	return nil
}

// Installations lists every account that installed the app.
func (a *App) Installations(ctx context.Context) ([]Installation, error) {
	jwt, err := a.JWT(time.Now())
	if err != nil {
		return nil, err
	}
	var raw []struct {
		ID      int64 `json:"id"`
		Account struct {
			Login string `json:"login"`
		} `json:"account"`
	}
	if err := a.do(ctx, http.MethodGet, "/app/installations", jwt, nil, &raw); err != nil {
		return nil, err
	}
	out := make([]Installation, 0, len(raw))
	for _, i := range raw {
		out = append(out, Installation{ID: i.ID, Account: i.Account.Login})
	}
	return out, nil
}

func (a *App) installationToken(ctx context.Context, id int64) (string, error) {
	a.mu.Lock()
	if t, ok := a.tokens[id]; ok && time.Until(t.exp) > 2*time.Minute {
		a.mu.Unlock()
		return t.token, nil
	}
	a.mu.Unlock()

	jwt, err := a.JWT(time.Now())
	if err != nil {
		return "", err
	}
	var out struct {
		Token     string    `json:"token"`
		ExpiresAt time.Time `json:"expires_at"`
	}
	if err := a.do(ctx, http.MethodPost, fmt.Sprintf("/app/installations/%d/access_tokens", id), jwt, struct{}{}, &out); err != nil {
		return "", err
	}
	a.mu.Lock()
	a.tokens[id] = cachedToken{token: out.Token, exp: out.ExpiresAt}
	a.mu.Unlock()
	return out.Token, nil
}

// Repositories lists the repositories of one installation.
func (a *App) Repositories(ctx context.Context, installationID int64) ([]Repo, error) {
	token, err := a.installationToken(ctx, installationID)
	if err != nil {
		return nil, err
	}
	var out struct {
		Repositories []struct {
			FullName      string `json:"full_name"`
			Private       bool   `json:"private"`
			DefaultBranch string `json:"default_branch"`
		} `json:"repositories"`
	}
	if err := a.do(ctx, http.MethodGet, "/installation/repositories?per_page=100", token, nil, &out); err != nil {
		return nil, err
	}
	repos := make([]Repo, 0, len(out.Repositories))
	for _, r := range out.Repositories {
		repos = append(repos, Repo{FullName: r.FullName, Private: r.Private, DefaultBranch: r.DefaultBranch, Installation: installationID})
	}
	return repos, nil
}

// InstallationsWithRepos returns every installation together with its repositories.
func (a *App) InstallationsWithRepos(ctx context.Context) ([]Installation, error) {
	ins, err := a.Installations(ctx)
	if err != nil {
		return nil, err
	}
	for i := range ins {
		repos, err := a.Repositories(ctx, ins[i].ID)
		if err != nil {
			return nil, err
		}
		ins[i].Repos = repos
	}
	return ins, nil
}

// TokenForRepo returns an installation token that can clone the repository, or "" when
// the app is not installed on it.
func (a *App) TokenForRepo(ctx context.Context, fullName string) (string, error) {
	ins, err := a.Installations(ctx)
	if err != nil {
		return "", err
	}
	for _, in := range ins {
		repos, err := a.Repositories(ctx, in.ID)
		if err != nil {
			return "", err
		}
		for _, r := range repos {
			if strings.EqualFold(r.FullName, fullName) {
				return a.installationToken(ctx, in.ID)
			}
		}
	}
	return "", nil
}

// CloneURL builds an HTTPS clone URL. The token is embedded as the password and must
// never be logged; intake redacts it from git's output.
func CloneURL(fullName, token string) string {
	if token == "" {
		return "https://github.com/" + fullName + ".git"
	}
	return "https://x-access-token:" + token + "@github.com/" + fullName + ".git"
}

// VerifyWebhook checks a X-Hub-Signature-256 header against the raw body.
func VerifyWebhook(secret []byte, signature string, body []byte) bool {
	if len(secret) == 0 {
		return false
	}
	sig, err := hex.DecodeString(strings.TrimPrefix(signature, "sha256="))
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, secret)
	mac.Write(body)
	return hmac.Equal(mac.Sum(nil), sig)
}

// Manifest is the prefilled form GitHub accepts at https://github.com/settings/apps/new.
func Manifest(name, homeURL, webhookURL, redirectURL string) map[string]any {
	return map[string]any{
		"name":                name,
		"description":         "Deploy repositories with Slipway, a self-hosted platform for AI-coded apps.",
		"url":                 homeURL,
		"hook_attributes":     map[string]any{"url": webhookURL, "active": true},
		"redirect_url":        redirectURL,
		"public":              false,
		"default_events":      []string{"push"},
		"default_permissions": map[string]string{"contents": "read"},
	}
}

// Credentials are everything a server needs to act as a GitHub App.
type Credentials struct {
	ID            string
	Slug          string
	PrivateKey    []byte
	WebhookSecret string
}

// ExchangeManifestCode trades the one-time code GitHub appended to redirect_url for
// the freshly created app's credentials, including its private key.
func ExchangeManifestCode(ctx context.Context, code string) (*Credentials, error) {
	return exchangeAt(ctx, APIBase, code)
}

func exchangeAt(ctx context.Context, base, code string) (*Credentials, error) {
	var out struct {
		ID   int64  `json:"id"`
		Slug string `json:"slug"`
		Pem  string `json:"pem"`
	}
	if err := postJSON(ctx, base+"/app-manifests/"+code+"/conversions", nil, &out); err != nil {
		return nil, err
	}
	if out.ID == 0 || out.Pem == "" {
		return nil, errors.New("github: manifest exchange returned no app")
	}
	return &Credentials{ID: strconv.FormatInt(out.ID, 10), Slug: out.Slug, PrivateKey: []byte(out.Pem)}, nil
}

// SetWebhookSecret stores the shared secret GitHub uses to sign webhook deliveries.
// The manifest flow cannot carry it, so it is applied right after the app exists.
func (a *App) SetWebhookSecret(ctx context.Context, webhookURL string) error {
	jwt, err := a.JWT(time.Now())
	if err != nil {
		return err
	}
	return a.do(ctx, http.MethodPatch, "/app", jwt, map[string]any{
		"hook_attributes": map[string]any{"url": webhookURL, "active": true},
		"webhook_secret":  a.WebhookSecret,
	}, nil)
}

func postJSON(ctx context.Context, url string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, _ := json.Marshal(in)
		body = strings.NewReader(string(b))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, body)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		return fmt.Errorf("github manifest exchange: %d %s", resp.StatusCode, strings.TrimSpace(string(data)))
	}
	return json.Unmarshal(data, out)
}
