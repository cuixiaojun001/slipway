package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/cuixiaojun001/slipway/internal/detect"
	"github.com/cuixiaojun001/slipway/internal/github"
	"github.com/cuixiaojun001/slipway/internal/intake"
	"github.com/cuixiaojun001/slipway/internal/store"
)

var repoNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*/[A-Za-z0-9][A-Za-z0-9_.-]*$`)

// SetGitHub sets the fallback GitHub App from environment variables; credentials created
// through the dashboard's one-click setup live in the store and take precedence.
func (s *Server) SetGitHub(app *github.App) {
	s.github = app
	if s.exchangeCode == nil {
		s.exchangeCode = github.ExchangeManifestCode
	}
	s.cloneRepo = func(ctx context.Context, url, branch, dest string) error {
		opts := intake.GitOptions{Branch: branch}
		if app := s.githubApp(); app.Configured() {
			if fullName := intake.RepoFullName(url); fullName != "" {
				if token, err := app.TokenForRepo(ctx, fullName); err == nil {
					opts.Token = token
				}
			}
		}
		return intake.FromGit(ctx, url, dest, opts)
	}
}

const (
	settingAppID  = "github.app_id"
	settingSlug   = "github.slug"
	settingKey    = "github.private_key"
	settingSecret = "github.webhook_secret"
	setupStateTTL = 15 * time.Minute
)

// githubApp returns the store-backed app when the one-click setup ran, else the
// environment-backed one.
func (s *Server) githubApp() *github.App {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	id, _ := s.store.GetSetting(ctx, settingAppID)
	key, _ := s.store.GetSetting(ctx, settingKey)
	if id == "" || key == "" {
		return s.github
	}
	slug, _ := s.store.GetSetting(ctx, settingSlug)
	secret, _ := s.store.GetSetting(ctx, settingSecret)
	return github.New(id, []byte(key), secret, slug)
}

// publicOrigin is where GitHub can reach this server's API.
func (s *Server) publicOrigin() string {
	if s.cfg.PublicURL != "" {
		return strings.TrimRight(s.cfg.PublicURL, "/")
	}
	scheme := "https"
	if !s.cfg.TLS {
		scheme = "http"
	}
	return fmt.Sprintf("%s://api.%s", scheme, s.cfg.BaseDomain)
}

func (s *Server) webhookURL() string { return s.publicOrigin() + "/webhooks/github" }

func (s *Server) homeURL() string {
	scheme := "https"
	if !s.cfg.TLS {
		scheme = "http"
	}
	return fmt.Sprintf("%s://slipway.%s", scheme, s.cfg.BaseDomain)
}

type setupState struct {
	secret string
	expiry time.Time
}

// handleGitHubSetupStart prepares a prefilled manifest. The dashboard posts it to
// github.com/settings/apps/new, where the user only confirms the creation.
func (s *Server) handleGitHubSetupStart(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	_ = decodeJSON(w, r, &req)
	name := req.Name
	if name == "" {
		label := regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(strings.ToLower(s.cfg.BaseDomain), "-")
		label = strings.Trim(label, "-")
		if len(label) > 30 {
			label = label[:30]
		}
		name = "slipway-" + label
	}
	secret, err := randomHex(16)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "%v", err)
		return
	}
	s.setupStates.Store(secret, setupState{secret: secret, expiry: time.Now().Add(setupStateTTL)})

	callback := s.publicOrigin() + "/github/setup/callback?state=" + secret
	writeJSON(w, http.StatusOK, map[string]any{
		"postUrl":  "https://github.com/settings/apps/new",
		"state":    secret,
		"manifest": github.Manifest(name, s.homeURL(), s.webhookURL(), callback),
	})
}

// handleGitHubSetupCallback receives the browser back from GitHub with a one-time code,
// stores the new app's credentials and forwards the user to the dashboard.
func (s *Server) handleGitHubSetupCallback(w http.ResponseWriter, r *http.Request) {
	state := r.URL.Query().Get("state")
	code := r.URL.Query().Get("code")
	v, ok := s.setupStates.LoadAndDelete(state)
	if !ok || code == "" || time.Now().After(v.(setupState).expiry) {
		http.Redirect(w, r, "/settings/github?error=invalid-state", http.StatusFound)
		return
	}
	creds, err := s.exchangeCode(r.Context(), code)
	if err != nil {
		http.Redirect(w, r, "/settings/github?error="+url.QueryEscape(err.Error()), http.StatusFound)
		return
	}
	secret, _ := s.store.GetSetting(r.Context(), settingSecret)
	if secret == "" {
		secret = s.github.WebhookSecret
	}
	if secret == "" {
		if secret, err = randomHex(24); err != nil {
			http.Redirect(w, r, "/settings/github?error="+url.QueryEscape(err.Error()), http.StatusFound)
			return
		}
	}
	for k, v := range map[string]string{settingAppID: creds.ID, settingSlug: creds.Slug, settingKey: string(creds.PrivateKey), settingSecret: secret} {
		if err := s.store.SetSetting(r.Context(), k, v); err != nil {
			http.Redirect(w, r, "/settings/github?error="+url.QueryEscape(err.Error()), http.StatusFound)
			return
		}
	}
	if err := s.githubApp().SetWebhookSecret(r.Context(), s.webhookURL()); err != nil {
		slog.Warn("could not set GitHub webhook secret; set it in the app settings", "err", err)
	}
	http.Redirect(w, r, "/settings/github?connected=1", http.StatusFound)
}

// handleGitHubDisconnect forgets the one-click app; the environment fallback, if any, applies again.
func (s *Server) handleGitHubDisconnect(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DeleteSettings(r.Context(), "github."); err != nil {
		writeErr(w, http.StatusInternalServerError, "%v", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

type repoView struct {
	FullName      string `json:"fullName"`
	Private       bool   `json:"private"`
	DefaultBranch string `json:"defaultBranch"`
}

type installationView struct {
	ID           int64      `json:"id"`
	Account      string     `json:"account"`
	Repositories []repoView `json:"repositories"`
}

// handleGitHubStatus reports whether a GitHub App is configured and which repositories
// it can see. The dashboard uses it to offer a repository picker.
func (s *Server) handleGitHubStatus(w http.ResponseWriter, r *http.Request) {
	out := struct {
		Configured    bool               `json:"configured"`
		AppName       string             `json:"appName,omitempty"`
		PublicURL     string             `json:"publicUrl,omitempty"`
		InstallURL    string             `json:"installUrl,omitempty"`
		WebhookURL    string             `json:"webhookUrl,omitempty"`
		Installations []installationView `json:"installations"`
	}{Installations: []installationView{}}
	app := s.githubApp()
	out.PublicURL = s.publicOrigin()
	if !app.Configured() {
		writeJSON(w, http.StatusOK, out)
		return
	}
	ins, err := app.InstallationsWithRepos(r.Context())
	if err != nil {
		writeErr(w, http.StatusBadGateway, "github: %v", err)
		return
	}
	out.Configured = true
	out.AppName = app.Slug
	out.InstallURL = app.InstallURL()
	out.WebhookURL = s.webhookURL()
	for _, in := range ins {
		v := installationView{ID: in.ID, Account: in.Account, Repositories: []repoView{}}
		for _, repo := range in.Repos {
			v.Repositories = append(v.Repositories, repoView{FullName: repo.FullName, Private: repo.Private, DefaultBranch: repo.DefaultBranch})
		}
		out.Installations = append(out.Installations, v)
	}
	writeJSON(w, http.StatusOK, out)
}

// handleLinkRepo links a GitHub repository to a project, stores the branch and
// deploy-on-push preference, and starts a deployment from it right away.
func (s *Server) handleLinkRepo(w http.ResponseWriter, r *http.Request) {
	project, ok := s.lookupProjectFor(w, r, ProjectRoleAdmin)
	if !ok {
		return
	}
	var req struct {
		Repo       string `json:"repo"`
		Branch     string `json:"branch"`
		AutoDeploy bool   `json:"autoDeploy"`
		Deploy     *bool  `json:"deploy"` // false updates the link without starting a build
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "%v", err)
		return
	}
	req.Repo = strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(req.Repo), "https://github.com/"), ".git")
	if !repoNamePattern.MatchString(req.Repo) {
		writeErr(w, http.StatusBadRequest, "repo must look like owner/name")
		return
	}
	if err := s.store.SetProjectRepo(r.Context(), project.ID, req.Repo, strings.TrimSpace(req.Branch), req.AutoDeploy); err != nil {
		writeErr(w, http.StatusInternalServerError, "%v", err)
		return
	}
	project.Repo, project.Branch, project.AutoDeploy = req.Repo, req.Branch, req.AutoDeploy
	if req.Deploy != nil && !*req.Deploy {
		writeJSON(w, http.StatusCreated, map[string]any{"linked": req.Repo, "autoDeploy": req.AutoDeploy})
		return
	}
	d, logs, err := s.startGitDeployment(r.Context(), project, "https://github.com/"+req.Repo, req.Branch)
	if err != nil {
		// The link is saved even if the first build fails; the error is returned for display.
		writeJSON(w, http.StatusCreated, map[string]any{"linked": req.Repo, "error": err.Error()})
		return
	}
	_ = logs
	writeJSON(w, http.StatusAccepted, newDeploymentView(d))
}

func (s *Server) handleUnlinkRepo(w http.ResponseWriter, r *http.Request) {
	project, ok := s.lookupProjectFor(w, r, ProjectRoleAdmin)
	if !ok {
		return
	}
	if err := s.store.SetProjectRepo(r.Context(), project.ID, "", "", false); err != nil {
		writeErr(w, http.StatusInternalServerError, "%v", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleGitHubWebhook accepts push events from the GitHub App and redeploys linked
// projects that opted into deploy-on-push. Requests are verified with the shared secret.
func (s *Server) handleGitHubWebhook(w http.ResponseWriter, r *http.Request) {
	app := s.githubApp()
	if !app.Configured() || app.WebhookSecret == "" {
		writeErr(w, http.StatusServiceUnavailable, "GitHub integration is not configured")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 10<<20))
	if err != nil {
		writeErr(w, http.StatusRequestEntityTooLarge, "read body: %v", err)
		return
	}
	if !github.VerifyWebhook([]byte(app.WebhookSecret), r.Header.Get("X-Hub-Signature-256"), body) {
		writeErr(w, http.StatusUnauthorized, "invalid webhook signature")
		return
	}
	if r.Header.Get("X-GitHub-Event") != "push" {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	var event struct {
		Ref        string `json:"ref"`
		Repository struct {
			FullName string `json:"full_name"`
		} `json:"repository"`
	}
	if err := json.Unmarshal(body, &event); err != nil {
		writeErr(w, http.StatusBadRequest, "decode event: %v", err)
		return
	}
	project, err := s.store.FindProjectByRepo(r.Context(), event.Repository.FullName)
	if errors.Is(err, store.ErrNotFound) {
		w.WriteHeader(http.StatusAccepted)
		return
	} else if err != nil {
		writeErr(w, http.StatusInternalServerError, "%v", err)
		return
	}
	branch := strings.TrimPrefix(event.Ref, "refs/heads/")
	if !project.AutoDeploy || (project.Branch != "" && project.Branch != branch) {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	if !s.beginDeploy(project.ID) {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	if _, _, err := s.startGitDeployment(r.Context(), project, "https://github.com/"+project.Repo, branch); err != nil {
		s.endDeploy(project.ID)
	}
	w.WriteHeader(http.StatusAccepted)
}

// startGitDeployment clones a repository into a temp dir, detects the framework,
// records the deployment and runs the pipeline. Callers hold the in-flight guard.
func (s *Server) startGitDeployment(ctx context.Context, project *store.Project, gitURL, branch string) (*store.Deployment, *LogBuffer, error) {
	dir, err := os.MkdirTemp("", "slipway-src-")
	if err != nil {
		return nil, nil, err
	}
	cloneCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	err = s.cloneRepo(cloneCtx, gitURL, branch, dir)
	cancel()
	if err != nil {
		os.RemoveAll(dir)
		return nil, nil, err
	}
	if err := intake.Normalize(dir); err != nil {
		os.RemoveAll(dir)
		return nil, nil, err
	}
	det, err := detect.Detect(os.DirFS(dir))
	if err != nil {
		os.RemoveAll(dir)
		return nil, nil, fmt.Errorf("%w", err)
	}
	d, err := s.store.CreateDeployment(ctx, project.ID, store.SourceGit, gitURL, string(det.Framework), det.Port)
	if err != nil {
		os.RemoveAll(dir)
		return nil, nil, err
	}
	logs := s.logBuffer(d.ID)
	if branch != "" {
		logs.Printf("cloned %s (%s)", gitURL, branch)
	} else {
		logs.Printf("cloned %s", gitURL)
	}
	logs.Printf("detected %s on port %d", det.Framework, det.Port)
	go s.runPipeline(project, d, dir, det, logs)
	return d, logs, nil
}
