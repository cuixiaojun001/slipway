package api

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cuixiaojun001/slipway/internal/auth"
	"github.com/cuixiaojun001/slipway/internal/detect"
	"github.com/cuixiaojun001/slipway/internal/github"
	"github.com/cuixiaojun001/slipway/internal/intake"
	"github.com/cuixiaojun001/slipway/internal/naming"
	"github.com/cuixiaojun001/slipway/internal/store"
	"github.com/cuixiaojun001/slipway/internal/ui"
)

const maxUploadSize = 200 << 20

type Config struct {
	Token      string
	BaseDomain string
	TLS        bool
	// PublicURL is the origin GitHub must call back on, e.g. https://api.example.com
	// or http://localhost during development. Empty derives it from BaseDomain and TLS.
	PublicURL string
}

// DeployRequest is one build-and-rollout run for a deployment.
type DeployRequest struct {
	Project       *store.Project
	DeploymentID  int64
	Dir           string
	Detect        detect.Result
	Logs          *LogBuffer
	MarkDeploying func()
}

type Deployer interface {
	Deploy(ctx context.Context, req DeployRequest) (image string, err error)
}

type DBProvisioner interface {
	Provision(ctx context.Context, project *store.Project) (*store.Service, error)
}

type Server struct {
	store      *store.Store
	cfg        Config
	deployer   Deployer
	db         DBProvisioner
	github     *github.App
	authn      *auth.Provider
	users      dexUsers
	oidcStates sync.Map // pending OIDC login states

	// cloneRepo is swappable so tests never touch the network.
	cloneRepo    func(ctx context.Context, url, branch, dest string) error
	exchangeCode func(ctx context.Context, code string) (*github.Credentials, error)
	setupStates  sync.Map // one-time state values for the GitHub App setup redirect

	mu       sync.Mutex
	logs     map[int64]*LogBuffer
	inflight map[int64]bool
}

func New(st *store.Store, cfg Config, d Deployer, db DBProvisioner) *Server {
	s := &Server{
		store:    st,
		cfg:      cfg,
		deployer: d,
		db:       db,
		logs:     map[int64]*LogBuffer{},
		inflight: map[int64]bool{},
	}
	s.SetGitHub(nil)
	return s
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("GET /projects", s.auth(s.handleListProjects))
	mux.HandleFunc("POST /projects", s.auth(s.handleCreateProject))
	mux.HandleFunc("GET /projects/{name}", s.auth(s.handleGetProject))
	mux.HandleFunc("POST /projects/{name}/deploy", s.auth(s.handleDeploy))
	mux.HandleFunc("POST /projects/{name}/db", s.auth(s.handleCreateDB))
	mux.HandleFunc("POST /projects/{name}/redeploy", s.auth(s.handleRollback))
	mux.HandleFunc("POST /projects/{name}/rollback", s.auth(s.handleRollback))
	mux.HandleFunc("GET /projects/{name}/members", s.auth(s.handleListMembers))
	mux.HandleFunc("POST /projects/{name}/members", s.auth(s.handleAddMember))
	mux.HandleFunc("PATCH /projects/{name}/members/{email}", s.auth(s.handleUpdateMember))
	mux.HandleFunc("DELETE /projects/{name}/members/{email}", s.auth(s.handleRemoveMember))
	mux.HandleFunc("DELETE /projects/{name}", s.auth(s.handleDeleteProject))
	mux.HandleFunc("GET /projects/{name}/runtime", s.auth(s.handleRuntime))
	mux.HandleFunc("PUT /projects/{name}/runtime", s.auth(s.handleRuntime))
	mux.HandleFunc("DELETE /projects/{name}/runtime-changes", s.auth(s.handleRuntime))
	mux.HandleFunc("GET /projects/{name}/env", s.auth(s.handleListEnv))
	mux.HandleFunc("PATCH /projects/{name}/env/{key}", s.auth(s.handleSetEnv))
	mux.HandleFunc("DELETE /projects/{name}/env-changes", s.auth(s.handleDiscardEnv))
	mux.HandleFunc("PUT /projects/{name}/env/{key}", s.auth(s.handleSetEnv))
	mux.HandleFunc("DELETE /projects/{name}/env/{key}", s.auth(s.handleDeleteEnv))
	mux.HandleFunc("GET /projects/{name}/deployments", s.auth(s.handleListDeployments))
	mux.HandleFunc("GET /projects/{name}/runtime-logs", s.auth(s.handleRuntimeLogs))
	mux.HandleFunc("GET /auth/status", s.handleAuthStatus)
	mux.HandleFunc("GET /auth/login", s.handleLogin)
	mux.HandleFunc("GET /auth/callback", s.handleLoginCallback)
	mux.HandleFunc("POST /auth/logout", s.auth(s.handleLogout))
	mux.HandleFunc("POST /auth/setup", s.handleSetup)
	mux.HandleFunc("POST /auth/device/start", s.handleDeviceStart)
	mux.HandleFunc("POST /auth/device/token", s.handleDeviceToken)
	mux.HandleFunc("GET /deployments", s.auth(s.handleRecentDeployments))
	mux.HandleFunc("GET /auth/sources/github", s.auth(s.requireAdmin(s.handleGitHubSource)))
	mux.HandleFunc("PUT /auth/sources/github", s.auth(s.requireAdmin(s.handleSetGitHubSource)))
	mux.HandleFunc("DELETE /auth/sources/github", s.auth(s.requireAdmin(s.handleRemoveGitHubSource)))
	mux.HandleFunc("GET /users", s.auth(s.requireAdmin(s.handleListUsers)))
	mux.HandleFunc("POST /users", s.auth(s.requireAdmin(s.handleCreateUser)))
	mux.HandleFunc("PATCH /users/{email}", s.auth(s.requireAdmin(s.handleUpdateUserRole)))
	mux.HandleFunc("DELETE /users/{email}", s.auth(s.requireAdmin(s.handleDeleteUser)))
	mux.HandleFunc("GET /tokens", s.auth(s.handleListTokens))
	mux.HandleFunc("POST /tokens", s.auth(s.handleCreateToken))
	mux.HandleFunc("DELETE /tokens/{id}", s.auth(s.handleDeleteToken))
	mux.HandleFunc("POST /auth/device/authorize", s.auth(s.handleDeviceAuthorize))
	mux.HandleFunc("GET /github/status", s.auth(s.handleGitHubStatus))
	mux.HandleFunc("POST /github/setup/start", s.auth(s.handleGitHubSetupStart))
	mux.HandleFunc("GET /github/setup/callback", s.handleGitHubSetupCallback)
	mux.HandleFunc("DELETE /github/setup", s.auth(s.handleGitHubDisconnect))
	mux.HandleFunc("POST /projects/{name}/repo", s.auth(s.handleLinkRepo))
	mux.HandleFunc("DELETE /projects/{name}/repo", s.auth(s.handleUnlinkRepo))
	mux.HandleFunc("POST /webhooks/github", s.handleGitHubWebhook)
	mux.HandleFunc("GET /deployments/{id}", s.auth(s.handleGetDeployment))
	mux.HandleFunc("GET /deployments/{id}/logs", s.auth(s.handleLogs))
	mux.Handle("GET /", ui.Handler())
	return withCORS(mux)
}

// withCORS lets the web UI, served from another origin during development, call the API.
func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if origin := r.Header.Get("Origin"); origin != "" {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// auth admits requests that carry a browser session, a personal token or, when
// account sign-in is not configured, the single static token.
func (s *Server) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.authn.Enabled() {
			id, ok := s.authn.Identity(r)
			if !ok {
				w.Header().Set("WWW-Authenticate", `Bearer realm="slipway"`)
				writeErr(w, http.StatusUnauthorized, "sign in or provide a personal token")
				return
			}
			next(w, r.WithContext(context.WithValue(r.Context(), identityKey{}, id)))
			return
		}
		got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if s.cfg.Token == "" || subtle.ConstantTimeCompare([]byte(got), []byte(s.cfg.Token)) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="slipway"`)
			writeErr(w, http.StatusUnauthorized, "missing or invalid token")
			return
		}
		next(w, r)
	}
}

type deploymentUsage struct {
	Deployments int   `json:"deployments"`
	Succeeded   int   `json:"succeeded"`
	Failed      int   `json:"failed"`
	Seconds     int64 `json:"seconds"`
}

type projectView struct {
	Usage          deploymentUsage `json:"usage"`
	PendingRuntime []string        `json:"pendingRuntime,omitempty"`
	Personal       bool            `json:"personal"`
	GitURL         string          `json:"gitUrl,omitempty"`
	PendingEnv     []string        `json:"pendingEnv,omitempty"`
	ID             int64           `json:"id"`
	Name           string          `json:"name"`
	Host           string          `json:"host"`
	URL            string          `json:"url"`
	Status         string          `json:"status"`
	TLS            bool            `json:"tls"`
	HasDB          bool            `json:"hasDatabase"`
	CreatedAt      string          `json:"createdAt"`
	// Facts about the newest deployment, so lists can show them without extra requests.
	Framework  string `json:"framework,omitempty"`
	DeployedAt string `json:"deployedAt,omitempty"`
	Repo       string `json:"repo,omitempty"`
	Branch     string `json:"branch,omitempty"`
	AutoDeploy bool   `json:"autoDeploy"`
	Role       string `json:"role"`
}

func (s *Server) hostFor(p *store.Project) string { return p.Name + "." + s.cfg.BaseDomain }

func (s *Server) urlFor(p *store.Project) string {
	scheme := "http"
	if d, err := s.store.GetDomain(context.Background(), p.ID); err == nil && d.TLS {
		scheme = "https"
	}
	return scheme + "://" + s.hostFor(p)
}

// projectViewFor is projectView with the caller's role filled in.
func (s *Server) projectViewFor(r *http.Request, p *store.Project) (projectView, error) {
	v, err := s.projectView(r.Context(), p)
	if err != nil {
		return v, err
	}
	v.Role = s.projectRole(r, p)
	if id := s.identity(r); id != nil && id.Email != "" {
		v.Personal = p.PersonalOwner == id.Email
	}
	if v.Role == ProjectRoleAdmin {
		v.PendingEnv, err = s.store.PendingEnv(r.Context(), p.ID)
		if err == nil {
			v.PendingRuntime, err = s.store.PendingRuntime(r.Context(), p.ID)
		}
	}
	return v, err
}

func (s *Server) projectView(ctx context.Context, p *store.Project) (projectView, error) {
	status := "empty"
	ds, err := s.store.ListDeployments(ctx, p.ID)
	if err != nil {
		return projectView{}, err
	}
	if len(ds) > 0 {
		status = ds[0].Status
	}
	v := projectView{
		ID:         p.ID,
		Name:       p.Name,
		Host:       s.hostFor(p),
		Status:     status,
		CreatedAt:  p.CreatedAt.UTC().Format(time.RFC3339),
		Repo:       p.Repo,
		Branch:     p.Branch,
		AutoDeploy: p.AutoDeploy,
	}
	// Count the whole window, independently of the recent activity feed's limit.
	since := time.Now().Add(-30 * 24 * time.Hour)
	var duration time.Duration
	for _, d := range ds {
		if d.CreatedAt.Before(since) {
			continue
		}
		v.Usage.Deployments++
		switch d.Status {
		case store.StatusRunning:
			v.Usage.Succeeded++
		case store.StatusFailed:
			v.Usage.Failed++
		}
		if d.FinishedAt.After(d.CreatedAt) {
			duration += d.FinishedAt.Sub(d.CreatedAt)
		}
	}
	v.Usage.Seconds = int64(duration / time.Second)
	if len(ds) > 0 {
		v.Framework = ds[0].Framework
		v.GitURL = ds[0].GitURL
		v.DeployedAt = ds[0].CreatedAt.UTC().Format(time.RFC3339)
	}
	if d, err := s.store.GetDomain(ctx, p.ID); err == nil {
		v.TLS = d.TLS
	} else if !errors.Is(err, store.ErrNotFound) {
		return projectView{}, err
	}
	if _, err := s.store.GetService(ctx, p.ID); err == nil {
		v.HasDB = true
	} else if !errors.Is(err, store.ErrNotFound) {
		return projectView{}, err
	}
	v.URL = s.urlFor(p)
	return v, nil
}

func (s *Server) handleListProjects(w http.ResponseWriter, r *http.Request) {
	projects, err := s.store.ListProjects(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "list projects: %v", err)
		return
	}
	projects = s.visibleProjects(r, projects)
	out := make([]projectView, 0, len(projects))
	for i := range projects {
		v, err := s.projectViewFor(r, &projects[i])
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "%v", err)
			return
		}
		out = append(out, v)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCreateProject(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name     string `json:"name"`
		Personal bool   `json:"personal"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "%v", err)
		return
	}
	if err := naming.ValidateProjectName(req.Name); err != nil {
		writeErr(w, http.StatusBadRequest, "%v", err)
		return
	}
	// The installer publishes these hosts alongside the project ingress.
	if u, err := url.Parse(s.cfg.PublicURL); err == nil && u.Hostname() != "" {
		host := req.Name + "." + s.cfg.BaseDomain
		if req.Name == "api" || req.Name == "dex" || req.Name == "slipway" || strings.EqualFold(host, u.Hostname()) {
			writeErr(w, http.StatusBadRequest, "This domain is reserved by the platform.")
			return
		}
	}
	if _, err := s.store.GetProject(r.Context(), req.Name); err == nil {
		writeErr(w, http.StatusConflict, "project %q already exists", req.Name)
		return
	} else if !errors.Is(err, store.ErrNotFound) {
		writeErr(w, http.StatusInternalServerError, "%v", err)
		return
	}
	var owner string
	if req.Personal {
		id := s.identity(r)
		if id == nil || id.Email == "automation" || id.Email == "" {
			writeErr(w, http.StatusForbidden, "sign in to use a personal workspace")
			return
		}
		owner = id.Email
	}
	p, err := s.store.CreateProjectInWorkspace(r.Context(), req.Name, owner)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "create project: %v", err)
		return
	}
	if id := s.identity(r); id != nil {
		s.grantCreator(r.Context(), p, id.Email)
	}
	if err := s.store.UpsertDomain(r.Context(), p.ID, s.hostFor(p), false); err != nil {
		writeErr(w, http.StatusInternalServerError, "record domain: %v", err)
		return
	}
	v, err := s.projectViewFor(r, p)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "%v", err)
		return
	}
	writeJSON(w, http.StatusCreated, v)
}

func (s *Server) handleGetProject(w http.ResponseWriter, r *http.Request) {
	p, ok := s.lookupProject(w, r)
	if !ok {
		return
	}
	v, err := s.projectViewFor(r, p)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "%v", err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// lookupProject resolves the project in the path and hides it from non-members.
func (s *Server) lookupProject(w http.ResponseWriter, r *http.Request) (*store.Project, bool) {
	return s.lookupProjectFor(w, r, ProjectRoleMember)
}

// lookupProjectFor additionally requires a minimum role.
func (s *Server) lookupProjectFor(w http.ResponseWriter, r *http.Request, min string) (*store.Project, bool) {
	p, err := s.store.GetProject(r.Context(), r.PathValue("name"))
	if errors.Is(err, store.ErrNotFound) || (err == nil && s.projectRole(r, p) == "") {
		writeErr(w, http.StatusNotFound, "project %q not found", r.PathValue("name"))
		return nil, false
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "%v", err)
		return nil, false
	}
	if !s.requireProjectRole(w, r, p, min) {
		return nil, false
	}
	return p, true
}

func (s *Server) handleDeploy(w http.ResponseWriter, r *http.Request) {
	if s.deployer == nil {
		writeErr(w, http.StatusServiceUnavailable, "no deployer configured")
		return
	}
	project, ok := s.lookupProject(w, r)
	if !ok {
		return
	}
	if !s.beginDeploy(project.ID) {
		writeErr(w, http.StatusConflict, "a deployment for %q is already in progress", project.Name)
		return
	}
	dir, err := os.MkdirTemp("", "slipway-src-")
	if err != nil {
		s.endDeploy(project.ID)
		writeErr(w, http.StatusInternalServerError, "create temp dir: %v", err)
		return
	}

	source, gitURL := store.SourceTarball, ""
	switch {
	case strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data"):
		r.Body = http.MaxBytesReader(w, r.Body, maxUploadSize)
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			s.abortDeploy(w, dir, project.ID, http.StatusRequestEntityTooLarge, "upload rejected: %v", err)
			return
		}
		file, header, err := r.FormFile("source")
		if err != nil {
			s.abortDeploy(w, dir, project.ID, http.StatusBadRequest, "multipart field %q is required", "source")
			return
		}
		defer file.Close()
		if err := intake.Extract(file, header.Filename, dir); err != nil {
			s.abortDeploy(w, dir, project.ID, http.StatusBadRequest, "%v", err)
			return
		}
	default:
		var req struct {
			GitURL string `json:"gitUrl"`
			Branch string `json:"branch"`
		}
		if err := decodeJSON(w, r, &req); err != nil {
			s.abortDeploy(w, dir, project.ID, http.StatusBadRequest, "%v", err)
			return
		}
		if err := intake.ValidateGitURL(req.GitURL); err != nil {
			s.abortDeploy(w, dir, project.ID, http.StatusBadRequest, "%v", err)
			return
		}
		os.RemoveAll(dir)
		d, logs, err := s.startGitDeployment(r.Context(), project, req.GitURL, req.Branch)
		if err != nil {
			s.endDeploy(project.ID)
			writeErr(w, http.StatusBadGateway, "%v", err)
			return
		}
		_ = logs
		writeJSON(w, http.StatusAccepted, newDeploymentView(d))
		return
	}

	if err := intake.Normalize(dir); err != nil {
		s.abortDeploy(w, dir, project.ID, http.StatusInternalServerError, "normalise source: %v", err)
		return
	}
	det, err := detect.Detect(os.DirFS(dir))
	if err != nil {
		s.abortDeploy(w, dir, project.ID, http.StatusUnprocessableEntity, "%v", err)
		return
	}

	d, err := s.store.CreateDeployment(r.Context(), project.ID, source, gitURL, string(det.Framework), det.Port)
	if err != nil {
		s.abortDeploy(w, dir, project.ID, http.StatusInternalServerError, "create deployment: %v", err)
		return
	}
	logs := s.logBuffer(d.ID)
	logs.Printf("detected %s on port %d", det.Framework, det.Port)

	go s.runPipeline(project, d, dir, det, logs)
	writeJSON(w, http.StatusAccepted, newDeploymentView(d))
}

func (s *Server) abortDeploy(w http.ResponseWriter, dir string, projectID int64, status int, format string, args ...any) {
	os.RemoveAll(dir)
	s.endDeploy(projectID)
	writeErr(w, status, format, args...)
}

func (s *Server) runPipeline(project *store.Project, d *store.Deployment, dir string, det detect.Result, logs *LogBuffer) {
	defer os.RemoveAll(dir)
	defer s.endDeploy(project.ID)
	defer logs.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()

	image, err := s.deployer.Deploy(ctx, DeployRequest{
		Project:       project,
		DeploymentID:  d.ID,
		Dir:           dir,
		Detect:        det,
		Logs:          logs,
		MarkDeploying: func() { s.store.SetDeploymentStatus(ctx, d.ID, store.StatusDeploying, "") },
	})
	if err != nil {
		slog.Error("deploy failed", "deployment", d.ID, "project", project.Name, "err", err)
		logs.Printf("failed: %v", err)
		s.store.SetDeploymentStatus(ctx, d.ID, store.StatusFailed, summarize(err))
		return
	}
	s.store.SetDeploymentImage(ctx, d.ID, image)
	s.markEnvApplied(ctx, project.ID, logs)
	s.store.SetDeploymentStatus(ctx, d.ID, store.StatusRunning, "")
	logs.Printf("live at http://%s", s.hostFor(project))
}

func summarize(err error) string {
	s := err.Error()
	if len(s) > 500 {
		return s[:500] + "…"
	}
	return s
}

func (s *Server) beginDeploy(projectID int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.inflight[projectID] {
		return false
	}
	s.inflight[projectID] = true
	return true
}

func (s *Server) endDeploy(projectID int64) {
	s.mu.Lock()
	delete(s.inflight, projectID)
	s.mu.Unlock()
}

func (s *Server) logBuffer(deploymentID int64) *LogBuffer {
	s.mu.Lock()
	defer s.mu.Unlock()
	b := s.logs[deploymentID]
	if b == nil {
		b = NewLogBuffer()
		s.logs[deploymentID] = b
	}
	return b
}

type deploymentView struct {
	ID          int64  `json:"id"`
	ProjectID   int64  `json:"projectId"`
	ProjectName string `json:"projectName,omitempty"`
	Status      string `json:"status"`
	Source      string `json:"source"`
	GitURL      string `json:"gitUrl,omitempty"`
	Image       string `json:"image,omitempty"`
	Framework   string `json:"framework"`
	Error       string `json:"error,omitempty"`
	CreatedAt   string `json:"createdAt"`
	FinishedAt  string `json:"finishedAt,omitempty"`
	LogsURL     string `json:"logsUrl"`
}

func (s *Server) handleRecentDeployments(w http.ResponseWriter, r *http.Request) {
	limit := 10
	if v, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && v > 0 && v <= 50 {
		limit = v
	}
	ds, err := s.store.ListRecentDeployments(r.Context(), limit*4)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "%v", err)
		return
	}
	out := make([]deploymentView, 0, len(ds))
	for i := range ds {
		if !s.canSeeProjectID(r, ds[i].ProjectID) {
			continue
		}
		if len(out) == limit {
			break
		}
		v := newDeploymentView(&ds[i].Deployment)
		v.ProjectName = ds[i].ProjectName
		out = append(out, v)
	}
	writeJSON(w, http.StatusOK, out)
}

func newDeploymentView(d *store.Deployment) deploymentView {
	v := deploymentView{
		ID:        d.ID,
		ProjectID: d.ProjectID,
		Status:    d.Status,
		Source:    d.Source,
		GitURL:    d.GitURL,
		Image:     d.Image,
		Framework: d.Framework,
		Error:     d.ErrorSummary,
		CreatedAt: d.CreatedAt.UTC().Format(time.RFC3339),
		LogsURL:   fmt.Sprintf("/deployments/%d/logs", d.ID),
	}
	if !d.FinishedAt.IsZero() {
		v.FinishedAt = d.FinishedAt.UTC().Format(time.RFC3339)
	}
	return v
}

func (s *Server) handleListDeployments(w http.ResponseWriter, r *http.Request) {
	project, ok := s.lookupProject(w, r)
	if !ok {
		return
	}
	ds, err := s.store.ListDeployments(r.Context(), project.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "%v", err)
		return
	}
	out := make([]deploymentView, 0, len(ds))
	for i := range ds {
		out = append(out, newDeploymentView(&ds[i]))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) lookupDeployment(w http.ResponseWriter, r *http.Request) (*store.Deployment, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid deployment id")
		return nil, false
	}
	d, err := s.store.GetDeployment(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) || (err == nil && !s.canSeeProjectID(r, d.ProjectID)) {
		writeErr(w, http.StatusNotFound, "deployment %d not found", id)
		return nil, false
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "%v", err)
		return nil, false
	}
	return d, true
}

func (s *Server) handleGetDeployment(w http.ResponseWriter, r *http.Request) {
	d, ok := s.lookupDeployment(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, newDeploymentView(d))
}

func (s *Server) handleLogs(w http.ResponseWriter, r *http.Request) {
	d, ok := s.lookupDeployment(w, r)
	if !ok {
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	// After a restart there is no in-memory replay or producer to wait for.
	s.mu.Lock()
	buf, active := s.logs[d.ID], s.inflight[d.ProjectID]
	s.mu.Unlock()
	const end = "event: end\ndata: \n\n"
	if buf == nil {
		if !active || d.Status == store.StatusRunning || d.Status == store.StatusFailed {
			fmt.Fprint(w, end)
			return
		}
		buf = s.logBuffer(d.ID)
	}
	ch, cancel := buf.Subscribe()
	defer cancel()
	for {
		select {
		case <-r.Context().Done():
			return
		case line, ok := <-ch:
			if !ok {
				if buf.Done() {
					fmt.Fprint(w, end)
					flusher.Flush()
				}
				return
			}
			fmt.Fprintf(w, "data: %s\n\n", line)
			flusher.Flush()
		}
	}
}

func (s *Server) handleCreateDB(w http.ResponseWriter, r *http.Request) {
	project, ok := s.lookupProjectFor(w, r, ProjectRoleAdmin)
	if !ok {
		return
	}
	if s.db == nil {
		writeErr(w, http.StatusNotImplemented, "database provisioning is not configured")
		return
	}
	svc, err := s.db.Provision(r.Context(), project)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "provision database: %v", err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"kind":     svc.Kind,
		"database": svc.DBName,
		"user":     svc.DBUser,
	})
}

func decodeJSON(w http.ResponseWriter, r *http.Request, v any) error {
	return json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(v)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Error("write response", "err", err)
	}
}

func writeErr(w http.ResponseWriter, status int, format string, args ...any) {
	writeJSON(w, status, map[string]string{"error": fmt.Sprintf(format, args...)})
}
