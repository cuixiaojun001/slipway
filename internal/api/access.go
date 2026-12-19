package api

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/cuixiaojun001/slipway/internal/store"
)

const (
	ProjectRoleAdmin  = "admin"
	ProjectRoleMember = "member"
)

// siteAdmin reports whether the caller may see and change every project. Installations
// without accounts have a single token, which is administrator-only.
func (s *Server) siteAdmin(r *http.Request) bool {
	id := s.identity(r)
	return id == nil || id.Admin
}

// projectRole is the caller's role in a project: site administrators act as project
// administrators everywhere; non-members get "".
func (s *Server) projectRole(r *http.Request, p *store.Project) string {
	if s.siteAdmin(r) {
		return ProjectRoleAdmin
	}
	role, _ := s.store.ProjectRole(r.Context(), p.ID, s.identity(r).Email)
	return role
}

// requireProjectRole admits callers with at least min role. Non-members receive 404 so
// private projects are not discoverable; members without enough rights receive 403.
func (s *Server) requireProjectRole(w http.ResponseWriter, r *http.Request, p *store.Project, min string) bool {
	role := s.projectRole(r, p)
	if role == "" {
		writeErr(w, http.StatusNotFound, "project %q not found", p.Name)
		return false
	}
	if min == ProjectRoleAdmin && role != ProjectRoleAdmin {
		writeErr(w, http.StatusForbidden, "project administrator access required")
		return false
	}
	return true
}

// grantCreator makes the creating user the project's first administrator.
func (s *Server) grantCreator(ctx context.Context, p *store.Project, email string) {
	if email == "" || email == "automation" {
		return
	}
	_ = s.store.AddProjectMember(ctx, p.ID, email, ProjectRoleAdmin)
}

// visibleProjects keeps the projects the caller may see.
func (s *Server) visibleProjects(r *http.Request, projects []store.Project) []store.Project {
	if s.siteAdmin(r) {
		return projects
	}
	ids, err := s.store.AccessibleProjectIDs(r.Context(), s.identity(r).Email)
	if err != nil {
		return nil
	}
	out := projects[:0]
	for _, p := range projects {
		if ids[p.ID] {
			out = append(out, p)
		}
	}
	return out
}

func (s *Server) canSeeProjectID(r *http.Request, id int64) bool {
	if s.siteAdmin(r) {
		return true
	}
	ids, err := s.store.AccessibleProjectIDs(r.Context(), s.identity(r).Email)
	return err == nil && ids[id]
}

func normalizeEmail(email string) string { return strings.ToLower(strings.TrimSpace(email)) }

type memberView struct {
	Email     string `json:"email"`
	Role      string `json:"role"`
	CreatedAt string `json:"createdAt"`
}

func (s *Server) handleListMembers(w http.ResponseWriter, r *http.Request) {
	project, ok := s.lookupProject(w, r)
	if !ok {
		return
	}
	members, err := s.store.ListProjectMembers(r.Context(), project.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "%v", err)
		return
	}
	out := make([]memberView, 0, len(members))
	for _, m := range members {
		out = append(out, memberView{Email: m.Email, Role: m.Role, CreatedAt: m.CreatedAt.UTC().Format(time.RFC3339)})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleAddMember(w http.ResponseWriter, r *http.Request) {
	project, ok := s.lookupProjectFor(w, r, ProjectRoleAdmin)
	if !ok {
		return
	}
	var req struct {
		Email string `json:"email"`
		Role  string `json:"role"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "%v", err)
		return
	}
	req.Email = normalizeEmail(req.Email)
	if req.Role == "" {
		req.Role = ProjectRoleMember
	}
	if req.Role != ProjectRoleAdmin && req.Role != ProjectRoleMember {
		writeErr(w, http.StatusBadRequest, "role must be admin or member")
		return
	}
	if _, err := s.store.GetUser(r.Context(), req.Email); err != nil {
		writeErr(w, http.StatusNotFound, "no team member with email %q; invite them on the Team page first", req.Email)
		return
	}
	if err := s.store.AddProjectMember(r.Context(), project.ID, req.Email, req.Role); err != nil {
		writeErr(w, http.StatusInternalServerError, "%v", err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"email": req.Email, "role": req.Role})
}

func (s *Server) handleUpdateMember(w http.ResponseWriter, r *http.Request) {
	project, ok := s.lookupProjectFor(w, r, ProjectRoleAdmin)
	if !ok {
		return
	}
	email := normalizeEmail(r.PathValue("email"))
	var req struct {
		Role string `json:"role"`
	}
	if err := decodeJSON(w, r, &req); err != nil || (req.Role != ProjectRoleAdmin && req.Role != ProjectRoleMember) {
		writeErr(w, http.StatusBadRequest, "role must be admin or member")
		return
	}
	if role, _ := s.store.ProjectRole(r.Context(), project.ID, email); role == "" {
		writeErr(w, http.StatusNotFound, "member %q not found", email)
		return
	}
	if err := s.store.AddProjectMember(r.Context(), project.ID, email, req.Role); err != nil {
		writeErr(w, http.StatusInternalServerError, "%v", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleRemoveMember(w http.ResponseWriter, r *http.Request) {
	project, ok := s.lookupProjectFor(w, r, ProjectRoleAdmin)
	if !ok {
		return
	}
	email := normalizeEmail(r.PathValue("email"))
	if err := s.store.RemoveProjectMember(r.Context(), project.ID, email); err != nil {
		writeErr(w, http.StatusInternalServerError, "%v", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
