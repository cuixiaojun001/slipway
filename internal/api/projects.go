package api

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/cuixiaojun001/slipway/internal/detect"
	"github.com/cuixiaojun001/slipway/internal/store"
)

// RollbackRequest re-applies a previously built image for a project.
type RollbackRequest struct {
	PreservePending bool
	Project         *store.Project
	DeploymentID    int64
	Image           string
	Port            int
	Logs            *LogBuffer
	MarkDeploying   func()
}

// Rollbacker is implemented by deployers that can roll a project back to an existing image.
type Rollbacker interface {
	Rollback(ctx context.Context, req RollbackRequest) error
}

// Deleter removes a project's workload from the cluster.
type Deleter interface {
	Delete(ctx context.Context, project *store.Project) error
}

// Deprovisioner removes a project's managed services such as its database.
type Deprovisioner interface {
	Deprovision(ctx context.Context, project *store.Project) error
}

var envKeyPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

type envView struct {
	Key    string `json:"key"`
	Source string `json:"source"`
	Value  string `json:"value,omitempty"`
}

func (s *Server) handleListEnv(w http.ResponseWriter, r *http.Request) {
	project, ok := s.lookupProject(w, r)
	if !ok {
		return
	}
	bindings, err := s.store.ListEnvBindings(r.Context(), project.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "%v", err)
		return
	}
	admin := s.projectRole(r, project) == ProjectRoleAdmin
	out := make([]envView, 0, len(bindings))
	for _, b := range bindings {
		v := envView{Key: b.Key, Source: b.Source}
		if admin && b.Source == store.BindingLiteral {
			v.Value = b.Value
		}
		out = append(out, v)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleSetEnv(w http.ResponseWriter, r *http.Request) {
	s.editEnv(w, r, false)
}
func (s *Server) handleDeleteEnv(w http.ResponseWriter, r *http.Request) {
	s.editEnv(w, r, true)
}
func (s *Server) editEnv(w http.ResponseWriter, r *http.Request, remove bool) {
	p, ok := s.lookupProjectFor(w, r, ProjectRoleAdmin)
	if !ok {
		return
	}
	previous := r.PathValue("key")
	key := previous
	var value *string
	if !remove {
		var req struct {
			Key   string `json:"key"`
			Value string `json:"value"`
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		if err := decodeJSON(w, r, &req); err != nil {
			writeErr(w, http.StatusBadRequest, "%v", err)
			return
		}
		if r.Method == http.MethodPatch {
			key = req.Key
		}
		value = &req.Value
	}
	if !envKeyPattern.MatchString(key) || !envKeyPattern.MatchString(previous) {
		writeErr(w, http.StatusBadRequest, "invalid variable name %q", key)
		return
	}
	if !s.beginDeploy(p.ID) {
		writeErr(w, http.StatusConflict, "wait for the current deployment to finish")
		return
	}
	defer s.endDeploy(p.ID)
	if err := s.store.EditLiteral(r.Context(), p.ID, previous, key, value); err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, store.ErrManagedEnv) || errors.Is(err, store.ErrEnvConflict) {
			status = http.StatusConflict
		}
		if errors.Is(err, store.ErrNotFound) {
			status = http.StatusNotFound
		}
		writeErr(w, status, "%v", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleDiscardEnv(w http.ResponseWriter, r *http.Request) {
	p, ok := s.lookupProjectFor(w, r, ProjectRoleAdmin)
	if !ok {
		return
	}
	if !s.beginDeploy(p.ID) {
		writeErr(w, http.StatusConflict, "wait for the current deployment to finish")
		return
	}
	defer s.endDeploy(p.ID)
	if err := s.store.CompleteEnvChanges(r.Context(), p.ID, true); err != nil {
		writeErr(w, http.StatusInternalServerError, "%v", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) markEnvApplied(ctx context.Context, projectID int64, logs *LogBuffer) {
	if err := s.store.CompleteEnvChanges(ctx, projectID, false); err != nil {
		logs.Printf("could not clear pending environment changes: %v", err)
	}
}

// handleRollback starts a new deployment of an earlier image; without a target it picks
// the most recent running deployment whose image differs from the current one.
func (s *Server) handleRollback(w http.ResponseWriter, r *http.Request) {
	rb, ok := s.deployer.(Rollbacker)
	if !ok {
		writeErr(w, http.StatusServiceUnavailable, "the deployer cannot roll back")
		return
	}
	project, ok := s.lookupProject(w, r)
	if !ok {
		return
	}
	var req struct {
		ToDeploymentID int64 `json:"toDeploymentId"`
	}
	if r.ContentLength > 0 {
		if err := decodeJSON(w, r, &req); err != nil {
			writeErr(w, http.StatusBadRequest, "%v", err)
			return
		}
	}
	ds, err := s.store.ListDeployments(r.Context(), project.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "%v", err)
		return
	}
	redeploy := strings.HasSuffix(r.URL.Path, "/redeploy")
	target := pickRollbackTarget(ds, req.ToDeploymentID)
	if redeploy {
		var live int64
		for _, d := range ds {
			if d.Status == store.StatusRunning && d.Image != "" {
				live = d.ID
				break
			}
		}
		if live == 0 || target == nil || target.ID != live || req.ToDeploymentID != live {
			writeErr(w, http.StatusConflict, "the current deployment has changed")
			return
		}
	}
	if target == nil {
		writeErr(w, http.StatusUnprocessableEntity, "no earlier running deployment to roll back to")
		return
	}
	// Deployments recorded before ports were stored only know their framework.
	port := target.Port
	if port == 0 {
		port = detect.DefaultPort(detect.Framework(target.Framework))
	}
	if port == 0 {
		writeErr(w, http.StatusUnprocessableEntity, "deployment %d has no known port; deploy the project again first", target.ID)
		return
	}
	if !s.beginDeploy(project.ID) {
		writeErr(w, http.StatusConflict, "a deployment for %q is already in progress", project.Name)
		return
	}
	d, err := s.store.CreateDeployment(r.Context(), project.ID, target.Source, target.GitURL, target.Framework, port)
	if err != nil {
		s.endDeploy(project.ID)
		writeErr(w, http.StatusInternalServerError, "create deployment: %v", err)
		return
	}
	if err := s.store.SetDeploymentImage(r.Context(), d.ID, target.Image); err != nil {
		s.endDeploy(project.ID)
		writeErr(w, http.StatusInternalServerError, "%v", err)
		return
	}
	logs := s.logBuffer(d.ID)
	if redeploy {
		logs.Printf("redeploying version %d (%s)", target.ID, target.Image)
	} else {
		logs.Printf("rolling back to deployment %d (%s)", target.ID, target.Image)
	}

	go func() {
		defer s.endDeploy(project.ID)
		defer logs.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
		defer cancel()
		err := rb.Rollback(ctx, RollbackRequest{
			PreservePending: !redeploy,
			Project:         project,
			DeploymentID:    d.ID,
			Image:           target.Image,
			Port:            port,
			Logs:            logs,
			MarkDeploying:   func() { s.store.SetDeploymentStatus(ctx, d.ID, store.StatusDeploying, "") },
		})
		if err != nil {
			logs.Printf("failed: %v", err)
			s.store.SetDeploymentStatus(ctx, d.ID, store.StatusFailed, summarize(err))
			return
		}
		if redeploy {
			s.markEnvApplied(ctx, project.ID, logs)
		}
		s.store.SetDeploymentStatus(ctx, d.ID, store.StatusRunning, "")
		logs.Printf("live at %s", s.urlFor(project))
	}()
	writeJSON(w, http.StatusAccepted, newDeploymentView(d))
}

// pickRollbackTarget chooses the image to restore: the latest running deployment when the
// newest attempt failed, otherwise the previous running deployment with a different image.
func pickRollbackTarget(ds []store.Deployment, to int64) *store.Deployment {
	if to != 0 {
		for i := range ds {
			if ds[i].ID == to && ds[i].Status == store.StatusRunning && ds[i].Image != "" {
				return &ds[i]
			}
		}
		return nil
	}
	var running []*store.Deployment
	for i := range ds {
		if ds[i].Status == store.StatusRunning && ds[i].Image != "" {
			running = append(running, &ds[i])
		}
	}
	if len(running) == 0 {
		return nil
	}
	if len(ds) > 0 && ds[0].Status != store.StatusRunning {
		return running[0]
	}
	for _, r := range running[1:] {
		if r.Image != running[0].Image {
			return r
		}
	}
	return nil
}

func (s *Server) handleDeleteProject(w http.ResponseWriter, r *http.Request) {
	project, ok := s.lookupProjectFor(w, r, ProjectRoleAdmin)
	if !ok {
		return
	}
	if r.URL.Query().Get("confirm") != "true" {
		writeErr(w, http.StatusBadRequest, "pass confirm=true to delete the project, its workload and its database")
		return
	}
	if !s.beginDeploy(project.ID) {
		writeErr(w, http.StatusConflict, "a deployment for %q is already in progress", project.Name)
		return
	}
	defer s.endDeploy(project.ID)

	if del, ok := s.deployer.(Deleter); ok {
		if err := del.Delete(r.Context(), project); err != nil {
			writeErr(w, http.StatusInternalServerError, "delete workload: %v", err)
			return
		}
	}
	if dep, ok := s.db.(Deprovisioner); ok {
		if err := dep.Deprovision(r.Context(), project); err != nil {
			writeErr(w, http.StatusInternalServerError, "delete database: %v", err)
			return
		}
	}
	if err := s.store.DeleteProject(r.Context(), project.ID); err != nil {
		writeErr(w, http.StatusInternalServerError, "%v", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
