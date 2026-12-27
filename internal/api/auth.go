package api

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/cuixiaojun001/slipway/internal/auth"
	"github.com/cuixiaojun001/slipway/internal/dex"
	"github.com/cuixiaojun001/slipway/internal/store"
)

const oidcStateTTL = 10 * time.Minute

var emailPattern = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)

type oidcState struct {
	nonce     string
	verifier  string
	browserID string
	expiry    time.Time
}

// SetAuth enables account sign-in through the OIDC provider; Dex user management is
// optional and only needed when accounts are created from the dashboard.
func (s *Server) SetAuth(p *auth.Provider, users dexUsers) {
	s.authn = p
	s.users = users
}

func (s *Server) identity(r *http.Request) *auth.Identity {
	if id, ok := r.Context().Value(identityKey{}).(*auth.Identity); ok {
		return id
	}
	return nil
}

type identityKey struct{}

func (s *Server) requireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if id := s.identity(r); id == nil || !id.Admin {
			writeErr(w, http.StatusForbidden, "administrator access required")
			return
		}
		next(w, r)
	}
}

// handleAuthStatus tells the dashboard which screen to show: setup, sign-in, or the app.
func (s *Server) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{"login": s.authn.Enabled(), "needsSetup": false, "user": nil, "githubLogin": false}
	if s.authn.Enabled() {
		out["needsSetup"] = s.authn.NeedsSetup(r.Context())
		if _, ok, _ := s.githubConnector(r.Context()); ok {
			out["githubLogin"] = true
		}
		if id, ok := s.authn.Identity(r); ok {
			out["user"] = map[string]any{"email": id.Email, "admin": id.Admin}
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !s.authn.Enabled() {
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}
	// "local" is Dex's password connector; picking it explicitly skips Dex's chooser page.
	connector := r.URL.Query().Get("connector")
	if connector != "github" && connector != "local" {
		connector = ""
	}
	data, err := s.authn.LoginWith(connector)
	if err != nil {
		http.Redirect(w, r, "/login?error="+url.QueryEscape(err.Error()), http.StatusFound)
		return
	}
	// Each tab gets its own short-lived binding. A new sign-in must not
	// invalidate a form another tab has already opened.
	state := data.State
	pending := oidcState{nonce: data.Nonce, verifier: data.CodeVerifier, browserID: rand.Text(), expiry: time.Now().Add(oidcStateTTL)}
	s.oidcStates.Store(state, pending)
	time.AfterFunc(oidcStateTTL, func() { s.oidcStates.Delete(state) })
	http.SetCookie(w, s.loginCookie(state, pending.browserID, int(oidcStateTTL.Seconds())))
	http.Redirect(w, r, data.URL, http.StatusFound)
}

func (s *Server) loginCookie(state, value string, age int) *http.Cookie {
	return &http.Cookie{Name: "slipway_oidc_" + state, Value: value, Path: "/auth/callback",
		HttpOnly: true, Secure: s.cfg.TLS, SameSite: http.SameSiteLaxMode, MaxAge: age}
}

func (s *Server) handleLoginCallback(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	state := r.URL.Query().Get("state")
	v, ok := s.oidcStates.Load(state)
	if !ok || !time.Now().Before(v.(oidcState).expiry) {
		http.Redirect(w, r, "/login?error=login+expired", http.StatusFound)
		return
	}
	st := v.(oidcState)
	cookie, err := r.Cookie("slipway_oidc_" + state)
	if err != nil || cookie.Value == "" || cookie.Value != st.browserID {
		http.Redirect(w, r, "/login?error=state+mismatch", http.StatusFound)
		return
	}
	if !s.oidcStates.CompareAndDelete(state, st) {
		http.Redirect(w, r, "/login?error=login+expired", http.StatusFound)
		return
	}
	http.SetCookie(w, s.loginCookie(state, "", -1))
	if reason := r.URL.Query().Get("error"); reason != "" {
		http.Redirect(w, r, "/login?error="+url.QueryEscape(reason), http.StatusFound)
		return
	}
	email, err := s.authn.Exchange(r.Context(), r.URL.Query().Get("code"), st.verifier, st.nonce)
	if err != nil {
		slog.Warn("login failed", "err", err)
		http.Redirect(w, r, "/login?error=sign-in+failed", http.StatusFound)
		return
	}
	if _, err := s.store.GetUser(r.Context(), email); err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			http.Redirect(w, r, "/login?error=server+error", http.StatusFound)
			return
		}
		// Anyone the identity provider authenticates joins as a member; the
		// first account (created through setup) and SLIPWAY_ADMIN_EMAILS are admins.
		if err := s.store.UpsertUser(r.Context(), email, store.RoleMember); err != nil {
			http.Redirect(w, r, "/login?error=server+error", http.StatusFound)
			return
		}
	}
	if err := s.authn.StartSession(w, r, email); err != nil {
		http.Redirect(w, r, "/login?error=server+error", http.StatusFound)
		return
	}
	http.Redirect(w, r, "/", http.StatusFound)
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if s.authn.Enabled() {
		s.authn.EndSession(w, r)
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleSetup creates the first administrator account. It is only accepted while no
// account exists, which also protects installations that start with an empty Dex.
func (s *Server) handleSetup(w http.ResponseWriter, r *http.Request) {
	if !s.authn.Enabled() || !s.authn.NeedsSetup(r.Context()) {
		writeErr(w, http.StatusForbidden, "setup is already complete; ask an administrator for an account")
		return
	}
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "%v", err)
		return
	}
	if err := s.createUser(w, r, req.Email, req.Password, store.RoleAdmin); err != nil {
		return
	}
	// The dashboard starts OIDC as soon as setup returns. The account is
	// already committed, so a slow rollout must not trigger another setup.
	if s.users != nil {
		if err := s.users.WaitForLogin(r.Context()); err != nil {
			slog.Warn("administrator created but Dex is still starting", "err", err)
		}
	}
	writeJSON(w, http.StatusCreated, map[string]any{"email": strings.ToLower(req.Email), "role": store.RoleAdmin})
}

func (s *Server) createUser(w http.ResponseWriter, r *http.Request, email, password, role string) error {
	email = strings.ToLower(strings.TrimSpace(email))
	if !emailPattern.MatchString(email) || len(password) < 8 {
		writeErr(w, http.StatusBadRequest, "enter a valid email and a password of at least 8 characters")
		return errAbort
	}
	if role != store.RoleAdmin && role != store.RoleMember {
		writeErr(w, http.StatusBadRequest, "role must be admin or member")
		return errAbort
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "%v", err)
		return errAbort
	}
	if s.users != nil {
		if err := s.users.UpsertUser(r.Context(), email, string(hash)); err != nil {
			writeErr(w, http.StatusBadGateway, "identity provider: %v", err)
			return errAbort
		}
	}
	if err := s.store.UpsertUser(r.Context(), email, role); err != nil {
		writeErr(w, http.StatusInternalServerError, "%v", err)
		return errAbort
	}
	return nil
}

var errAbort = errors.New("aborted")

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.store.ListUsers(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "%v", err)
		return
	}
	writeJSON(w, http.StatusOK, users)
}

func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
		Role     string `json:"role"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "%v", err)
		return
	}
	if req.Role == "" {
		req.Role = store.RoleMember
	}
	if err := s.createUser(w, r, req.Email, req.Password, req.Role); err != nil {
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"email": strings.ToLower(req.Email), "role": req.Role})
}

func (s *Server) handleUpdateUserRole(w http.ResponseWriter, r *http.Request) {
	email := strings.ToLower(r.PathValue("email"))
	var req struct {
		Role string `json:"role"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "%v", err)
		return
	}
	if me := s.identity(r); me != nil && me.Email == email && req.Role != store.RoleAdmin {
		writeErr(w, http.StatusBadRequest, "you cannot demote yourself")
		return
	}
	if _, err := s.store.GetUser(r.Context(), email); err != nil {
		writeErr(w, http.StatusNotFound, "user %q not found", email)
		return
	}
	if err := s.store.UpsertUser(r.Context(), email, req.Role); err != nil {
		writeErr(w, http.StatusInternalServerError, "%v", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleDeleteUser(w http.ResponseWriter, r *http.Request) {
	email := strings.ToLower(r.PathValue("email"))
	if me := s.identity(r); me != nil && me.Email == email {
		writeErr(w, http.StatusBadRequest, "you cannot delete your own account")
		return
	}
	if s.users != nil {
		if err := s.users.DeleteUser(r.Context(), email); err != nil {
			writeErr(w, http.StatusBadGateway, "identity provider: %v", err)
			return
		}
	}
	if err := s.store.DeleteUser(r.Context(), email); err != nil {
		writeErr(w, http.StatusInternalServerError, "%v", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListTokens(w http.ResponseWriter, r *http.Request) {
	id := s.identity(r)
	tokens, err := s.store.ListPersonalTokens(r.Context(), id.Email)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "%v", err)
		return
	}
	writeJSON(w, http.StatusOK, tokens)
}

func (s *Server) handleCreateToken(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	if err := decodeJSON(w, r, &req); err != nil || strings.TrimSpace(req.Name) == "" {
		writeErr(w, http.StatusBadRequest, "a token name is required")
		return
	}
	token, id, err := s.authn.NewPersonalToken(r.Context(), s.identity(r).Email, strings.TrimSpace(req.Name))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "%v", err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": id, "name": req.Name, "token": token})
}

func (s *Server) handleDeleteToken(w http.ResponseWriter, r *http.Request) {
	var id int64
	if _, err := fmt.Sscanf(r.PathValue("id"), "%d", &id); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid token id")
		return
	}
	if err := s.store.DeletePersonalToken(r.Context(), id, s.identity(r).Email); err != nil {
		writeErr(w, http.StatusInternalServerError, "%v", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleDeviceStart begins a CLI login: the CLI receives a device code to poll and a
// short user code the person types into the dashboard.
func (s *Server) handleDeviceStart(w http.ResponseWriter, r *http.Request) {
	if !s.authn.Enabled() {
		writeErr(w, http.StatusNotImplemented, "account sign-in is not configured; use a personal token")
		return
	}
	deviceCode, err := randomHex(24)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "%v", err)
		return
	}
	userCode, err := randomHex(4)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "%v", err)
		return
	}
	userCode = strings.ToUpper(userCode[:4] + "-" + userCode[4:])
	if err := s.store.CreateDeviceCode(r.Context(), auth.Hash(deviceCode), userCode, 10*time.Minute); err != nil {
		writeErr(w, http.StatusInternalServerError, "%v", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"deviceCode":      deviceCode,
		"userCode":        userCode,
		"verificationUrl": s.publicOrigin() + "/device",
		"expiresIn":       600,
		"interval":        3,
	})
}

func (s *Server) handleDeviceAuthorize(w http.ResponseWriter, r *http.Request) {
	var req struct {
		UserCode string `json:"userCode"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "%v", err)
		return
	}
	code := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(req.UserCode), " ", ""))
	me := s.identity(r)
	if _, err := s.store.GetUser(r.Context(), me.Email); err != nil {
		writeErr(w, http.StatusForbidden, "sign in with an account to approve CLI logins")
		return
	}
	if err := s.store.AuthorizeDeviceCode(r.Context(), code, me.Email); err != nil {
		writeErr(w, http.StatusBadRequest, "unknown or expired code")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleDeviceToken(w http.ResponseWriter, r *http.Request) {
	var req struct {
		DeviceCode string `json:"deviceCode"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "%v", err)
		return
	}
	status, email, err := s.store.DeviceCodeStatus(r.Context(), auth.Hash(req.DeviceCode))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "%v", err)
		return
	}
	if status == store.DevicePending {
		// 428 keeps "not yet" distinct from success for clients that treat 2xx as done.
		w.Header().Set("Retry-After", "3")
		writeErr(w, http.StatusPreconditionRequired, "authorization pending")
		return
	}
	token, _, err := s.authn.NewPersonalToken(r.Context(), email, "cli "+time.Now().UTC().Format("2006-01-02"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "%v", err)
		return
	}
	_ = s.store.DeleteDeviceCode(r.Context(), auth.Hash(req.DeviceCode))
	writeJSON(w, http.StatusOK, map[string]any{"token": token, "email": email})
}

// dexUsers is the subset of dex.Manager the API needs; it keeps the API package free
// of a direct Kubernetes dependency for tests.
type dexUsers interface {
	WaitForLogin(ctx context.Context) error
	UpsertUser(ctx context.Context, email, bcryptHash string) error
	DeleteUser(ctx context.Context, email string) error
	SetGitHubConnector(ctx context.Context, clientID, clientSecret, redirectURI, org string) error
	EnsureConfig(ctx context.Context, issuer, clientID, secret string, redirectURIs []string) error
	RemoveGitHubConnector(ctx context.Context) error
	GitHubConnector(ctx context.Context) (dex.GitHubConnector, bool, error)
}

func (s *Server) githubConnector(ctx context.Context) (dex.GitHubConnector, bool, error) {
	if s.users == nil {
		return dex.GitHubConnector{}, false, nil
	}
	return s.users.GitHubConnector(ctx)
}

// handleGitHubSource reports the GitHub sign-in configuration to administrators.
func (s *Server) handleGitHubSource(w http.ResponseWriter, r *http.Request) {
	gc, ok, err := s.githubConnector(r.Context())
	if err != nil {
		writeErr(w, http.StatusBadGateway, "identity provider: %v", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"configured":  ok,
		"clientId":    gc.ClientID,
		"org":         gc.Org,
		"redirectUri": s.authn.Issuer() + "/callback",
		"available":   s.users != nil,
	})
}

// handleSetGitHubSource installs the GitHub connector. Restarting Dex takes a few
// seconds; the login page starts offering GitHub once the connector answers.
func (s *Server) handleSetGitHubSource(w http.ResponseWriter, r *http.Request) {
	if s.users == nil {
		writeErr(w, http.StatusNotImplemented, "this installation has no identity provider to configure")
		return
	}
	var req struct {
		ClientID     string `json:"clientId"`
		ClientSecret string `json:"clientSecret"`
		Org          string `json:"org"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "%v", err)
		return
	}
	if strings.TrimSpace(req.ClientID) == "" || strings.TrimSpace(req.ClientSecret) == "" {
		writeErr(w, http.StatusBadRequest, "clientId and clientSecret are required")
		return
	}
	if err := s.users.SetGitHubConnector(r.Context(), req.ClientID, req.ClientSecret, s.authn.Issuer()+"/callback", req.Org); err != nil {
		writeErr(w, http.StatusBadGateway, "identity provider: %v", err)
		return
	}
	s.handleGitHubSource(w, r)
}

func (s *Server) handleRemoveGitHubSource(w http.ResponseWriter, r *http.Request) {
	if s.users != nil {
		if err := s.users.RemoveGitHubConnector(r.Context()); err != nil {
			writeErr(w, http.StatusBadGateway, "identity provider: %v", err)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}
