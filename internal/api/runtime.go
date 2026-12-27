package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"sort"
	"time"

	"github.com/cuixiaojun001/slipway/internal/deploy"
	"github.com/cuixiaojun001/slipway/internal/naming"
	"github.com/cuixiaojun001/slipway/internal/store"
)

type runtimeChecker interface {
	CheckRuntimeHosts(ctx context.Context, projectID int64, hosts []string) error
	CheckRuntimeClaims(ctx context.Context, projectID int64, claims []store.RuntimeClaim, replicas int) error
}

type runtimeWriter interface {
	WriteRuntimeSecret(context.Context, int64, store.RuntimeSecret, map[string]string) (string, error)
	DeleteRuntimeSecret(context.Context, int64, string) error
}

type runtimeWrite struct {
	Revision int64                        `json:"revision"`
	Config   *store.RuntimeConfig         `json:"config"`
	Values   map[string]map[string]string `json:"secretValues,omitempty"`
}

type runtimeView struct {
	Revision     int64               `json:"revision"`
	Config       store.RuntimeConfig `json:"config"`
	Applied      store.RuntimeConfig `json:"applied"`
	Pending      []string            `json:"pending"`
	Manifest     string              `json:"manifest"`
	DetectedPort int                 `json:"detectedPort"`
}

func (s *Server) handleRuntime(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	p, ok := s.lookupProjectFor(w, r, ProjectRoleAdmin)
	if !ok {
		return
	}
	ctx := r.Context()
	write := r.Method == http.MethodPut || r.Method == http.MethodDelete
	if write {
		if !s.beginDeploy(p.ID) {
			writeErr(w, http.StatusConflict, "wait for the current deployment to finish")
			return
		}
		defer s.endDeploy(p.ID)
	}
	state, err := s.store.Runtime(ctx, p.ID)
	if err != nil {
		writeErr(w, 500, "Could not load runtime configuration.")
		return
	}
	if write {
		next := state.Applied
		old := state.Draft
		if r.Method == http.MethodPut {
			var req runtimeWrite
			dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&req); err != nil || req.Config == nil || dec.Decode(&struct{}{}) != io.EOF {
				writeErr(w, 400, "Invalid runtime configuration.")
				return
			}
			if req.Revision != state.Revision {
				writeErr(w, 409, "Configuration changed. Reload and try again.")
				return
			}
			next = *req.Config
			if err := validateRuntime(&next, s.cfg); err != nil {
				writeErr(w, 400, "%s", err)
				return
			}
			if err := validateClaims(next, state.Applied); err != nil {
				writeErr(w, 400, "%s", err)
				return
			}
			if checker, ok := s.deployer.(runtimeChecker); ok {
				if len(next.Domains) > 0 && !slices.Equal(old.Domains, next.Domains) {
					if err := checker.CheckRuntimeHosts(ctx, p.ID, next.Domains); err != nil {
						if errors.Is(err, store.ErrDomainTaken) {
							writeErr(w, 409, "This domain is already in use.")
						} else {
							writeErr(w, 502, "Could not verify domain availability.")
						}
						return
					}
				}
				if len(next.Claims) > 0 && (old.Replicas != next.Replicas || !slices.Equal(old.Claims, next.Claims)) {
					if err := checker.CheckRuntimeClaims(ctx, p.ID, next.Claims, next.Replicas); err != nil {
						writeErr(w, 400, "Check that existing volumes are available in this project and new names are unused.")
						return
					}
				}
			}
			if !s.prepareSecrets(w, ctx, p.ID, old, next, req.Values) {
				return
			}
		}
		state.Draft = next
		if err := s.store.SaveRuntime(ctx, p.ID, state); err != nil {
			s.cleanupRuntimeSecrets(ctx, p.ID, next, old, state.Applied)
			switch {
			case errors.Is(err, store.ErrDomainTaken):
				writeErr(w, 409, "This domain is already in use.")
			case errors.Is(err, store.ErrRuntimeConflict):
				writeErr(w, 409, "Configuration changed. Reload and try again.")
			default:
				writeErr(w, 500, "Could not save runtime configuration.")
			}
			return
		}
		state.Revision++
		s.cleanupRuntimeSecrets(ctx, p.ID, old, next, state.Applied)
	}
	v, err := s.runtimeView(ctx, p, state)
	if err != nil {
		writeErr(w, 500, "Could not render runtime configuration.")
		return
	}
	writeJSON(w, 200, v)
}

func validateClaims(next, applied store.RuntimeConfig) error {
	for _, v := range next.Claims {
		for _, a := range applied.Claims {
			if a.Name == v.Name && (a.Existing != v.Existing || a.SizeGi != v.SizeGi || a.Mode != v.Mode || a.Class != v.Class) {
				return errors.New("Only the mount path of a deployed claim can change.")
			}
		}
	}
	return nil
}

// References are resolved solely from the server-side project snapshot; a client
// cannot select an arbitrary Secret by passing its Kubernetes object name.
func (s *Server) prepareSecrets(w http.ResponseWriter, ctx context.Context, id int64, old, next store.RuntimeConfig, values map[string]map[string]string) bool {
	vault, _ := s.deployer.(runtimeWriter)
	prev := map[string]store.RuntimeSecret{}
	for _, v := range old.Secrets {
		prev[v.Name] = v
	}
	var create []int
	for i := range next.Secrets {
		v := &next.Secrets[i]
		prior := prev[v.Name]
		v.Ref = prior.Ref
		for k := range values[v.Name] {
			if !slices.Contains(v.Keys, k) {
				writeErr(w, 400, "Invalid secret key.")
				return false
			}
		}
		for _, key := range v.Keys {
			if _, written := values[v.Name][key]; !written && !slices.Contains(prior.Keys, key) {
				writeErr(w, 400, "Provide a value for every new secret key.")
				return false
			}
		}
		if !slices.Equal(prior.Keys, v.Keys) || len(values[v.Name]) > 0 {
			create = append(create, i)
		}
	}
	for name := range values {
		if !slices.ContainsFunc(next.Secrets, func(v store.RuntimeSecret) bool { return v.Name == name }) {
			writeErr(w, 400, "Unknown secret.")
			return false
		}
	}
	for _, i := range create {
		if vault == nil {
			writeErr(w, 503, "Secret storage is not configured.")
			return false
		}
		v := &next.Secrets[i]
		ref, err := vault.WriteRuntimeSecret(ctx, id, *v, values[v.Name])
		if err != nil {
			s.cleanupRuntimeSecrets(ctx, id, next, old, old)
			writeErr(w, 502, "Could not store secret.")
			return false
		}
		v.Ref = ref
	}
	return true
}

func (s *Server) cleanupRuntimeSecrets(ctx context.Context, id int64, removed, keep, applied store.RuntimeConfig) {
	vault, ok := s.deployer.(runtimeWriter)
	if !ok {
		return
	}
	refs := map[string]bool{}
	for _, v := range keep.Secrets {
		refs[v.Ref] = true
	}
	for _, v := range applied.Secrets {
		refs[v.Ref] = true
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	for _, v := range removed.Secrets {
		if v.Ref != "" && !refs[v.Ref] {
			_ = vault.DeleteRuntimeSecret(ctx, id, v.Ref)
		}
	}
}

func (s *Server) runtimeView(ctx context.Context, p *store.Project, state store.RuntimeState) (runtimeView, error) {
	result := runtimeView{Revision: state.Revision, Config: state.Draft, Applied: state.Applied, Pending: state.Changes()}
	ds, err := s.store.ListDeployments(ctx, p.ID)
	if err != nil {
		return result, err
	}
	image := ""
	for _, d := range ds {
		if d.Status == store.StatusRunning && d.Image != "" {
			image = d.Image
			result.DetectedPort = d.Port
			break
		}
	}
	if image == "" || result.DetectedPort == 0 && state.Draft.Port == 0 {
		return result, nil
	}
	bindings, err := s.store.ListEnvBindings(ctx, p.ID)
	if err != nil {
		return result, err
	}
	var keys []string
	for _, b := range bindings {
		keys = append(keys, b.Key)
	}
	sort.Strings(keys)
	port := result.DetectedPort
	if state.Draft.Port != 0 {
		port = state.Draft.Port
	}
	raw, err := deploy.Application(deploy.AppSpec{ProjectID: p.ID, ProjectName: p.Name, Image: image,
		Port: port, EnvSecret: naming.EnvSecretName(p.ID), EnvKeys: keys, Runtime: &state.Draft})
	result.Manifest = string(raw)
	return result, err
}
