package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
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

// SetGitHub enables repository linking and deploy-on-push through a GitHub App.
func (s *Server) SetGitHub(app *github.App) {
	s.github = app
	s.cloneRepo = func(ctx context.Context, url, branch, dest string) error {
		opts := intake.GitOptions{Branch: branch}
		if s.github.Configured() {
			if fullName := intake.RepoFullName(url); fullName != "" {
				if token, err := s.github.TokenForRepo(ctx, fullName); err == nil {
					opts.Token = token
				}
			}
		}
		return intake.FromGit(ctx, url, dest, opts)
	}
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
		InstallURL    string             `json:"installUrl,omitempty"`
		WebhookURL    string             `json:"webhookUrl,omitempty"`
		Installations []installationView `json:"installations"`
	}{Installations: []installationView{}}
	if !s.github.Configured() {
		writeJSON(w, http.StatusOK, out)
		return
	}
	ins, err := s.github.InstallationsWithRepos(r.Context())
	if err != nil {
		writeErr(w, http.StatusBadGateway, "github: %v", err)
		return
	}
	out.Configured = true
	out.InstallURL = s.github.InstallURL()
	scheme := "https"
	if !s.cfg.TLS {
		scheme = "http"
	}
	out.WebhookURL = fmt.Sprintf("%s://api.%s/webhooks/github", scheme, s.cfg.BaseDomain)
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
	project, ok := s.lookupProject(w, r)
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
	project, ok := s.lookupProject(w, r)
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
	if !s.github.Configured() || s.github.WebhookSecret == "" {
		writeErr(w, http.StatusServiceUnavailable, "GitHub integration is not configured")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 10<<20))
	if err != nil {
		writeErr(w, http.StatusRequestEntityTooLarge, "read body: %v", err)
		return
	}
	if !github.VerifyWebhook([]byte(s.github.WebhookSecret), r.Header.Get("X-Hub-Signature-256"), body) {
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
