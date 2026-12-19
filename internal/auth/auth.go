// Package auth implements sign-in through an OpenID Connect provider (Dex), browser
// sessions, and personal access tokens used by the CLI and MCP clients.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/cuixiaojun001/slipway/internal/store"
)

const (
	SessionCookie = "slipway_session"
	sessionTTL    = 7 * 24 * time.Hour
	TokenPrefix   = "slw_"
)

type Config struct {
	Issuer       string
	ClientID     string
	ClientSecret string
	RedirectURL  string
	// InternalIssuerURL is where the server itself reaches the provider when the
	// issuer's public host is only resolvable from browsers, e.g. http://slipway-dex.slipway.svc:5556.
	InternalIssuerURL string
	// StaticToken grants administrator access without sign-in; used by CI and scripts.
	StaticToken string
	AdminEmails []string
}

type Identity struct {
	Email    string
	Admin    bool
	ViaToken bool
}

type Provider struct {
	cfg    Config
	store  *store.Store
	oauth  oauth2.Config
	verif  *oidc.IDTokenVerifier
	issuer *oidc.Provider
	client *http.Client
}

type issuerRewrite struct {
	base   http.RoundTripper
	public string
	target *url.URL
}

func (t issuerRewrite) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Host == t.public {
		clone := req.Clone(req.Context())
		clone.URL.Scheme, clone.URL.Host = t.target.Scheme, t.target.Host
		clone.Host = t.public
		req = clone
	}
	return t.base.RoundTrip(req)
}

// New discovers the issuer once so misconfiguration surfaces at startup.
func New(ctx context.Context, cfg Config, st *store.Store) (*Provider, error) {
	if cfg.Issuer == "" {
		return nil, nil
	}
	client := &http.Client{Timeout: 15 * time.Second}
	if cfg.InternalIssuerURL != "" {
		target, err := url.Parse(cfg.InternalIssuerURL)
		if err != nil {
			return nil, err
		}
		public, err := url.Parse(cfg.Issuer)
		if err != nil {
			return nil, err
		}
		client.Transport = issuerRewrite{base: http.DefaultTransport, public: public.Host, target: target}
	}
	ctx = oidc.ClientContext(ctx, client)
	issuer, err := oidc.NewProvider(ctx, cfg.Issuer)
	if err != nil {
		return nil, err
	}
	return &Provider{
		cfg:    cfg,
		store:  st,
		issuer: issuer,
		oauth: oauth2.Config{ClientID: cfg.ClientID, ClientSecret: cfg.ClientSecret, RedirectURL: cfg.RedirectURL,
			Endpoint: issuer.Endpoint(), Scopes: []string{"openid", "email", "profile"}},
		verif:  issuer.Verifier(&oidc.Config{ClientID: cfg.ClientID}),
		client: client,
	}, nil
}

func (p *Provider) Enabled() bool { return p != nil }

// Issuer is the public OIDC issuer URL, used to derive Dex's callback address.
func (p *Provider) Issuer() string {
	if p == nil {
		return ""
	}
	return strings.TrimRight(p.cfg.Issuer, "/")
}

// NewWithoutDiscovery builds a provider that skips issuer discovery. Tests use it, and
// so does any deployment that only needs sessions and personal tokens.
func NewWithoutDiscovery(cfg Config, st *store.Store) *Provider {
	return &Provider{cfg: cfg, store: st}
}

// LoginData is everything the browser needs to start the sign-in redirect.
type LoginData struct {
	URL          string
	State        string
	Nonce        string
	CodeVerifier string
}

// Login prepares an authorization-code request with PKCE.
func (p *Provider) Login() (LoginData, error) { return p.LoginWith("") }

// LoginWith starts sign-in through a specific Dex connector such as "github".
func (p *Provider) LoginWith(connector string) (LoginData, error) {
	verifier, err := randomToken(32)
	if err != nil {
		return LoginData{}, err
	}
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	state, err := randomToken(16)
	if err != nil {
		return LoginData{}, err
	}
	nonce, err := randomToken(16)
	if err != nil {
		return LoginData{}, err
	}
	opts := []oauth2.AuthCodeOption{
		oauth2.SetAuthURLParam("code_challenge", challenge),
		oauth2.SetAuthURLParam("code_challenge_method", "S256"),
		oidc.Nonce(nonce),
	}
	if connector != "" {
		opts = append(opts, oauth2.SetAuthURLParam("connector_id", connector))
	}
	url := p.oauth.AuthCodeURL(state, opts...)
	return LoginData{URL: url, State: state, Nonce: nonce, CodeVerifier: verifier}, nil
}

// Exchange turns the callback code into the signed-in email address.
func (p *Provider) Exchange(ctx context.Context, code, verifier, nonce string) (string, error) {
	tok, err := p.oauth.Exchange(oidc.ClientContext(ctx, p.client), code, oauth2.SetAuthURLParam("code_verifier", verifier))
	if err != nil {
		return "", err
	}
	raw, ok := tok.Extra("id_token").(string)
	if !ok {
		return "", errors.New("auth: provider returned no id_token")
	}
	idToken, err := p.verif.Verify(oidc.ClientContext(ctx, p.client), raw)
	if err != nil {
		return "", err
	}
	var claims struct {
		Email         string `json:"email"`
		EmailVerified bool   `json:"email_verified"`
	}
	if err := idToken.Claims(&claims); err != nil {
		return "", err
	}
	if claims.Email == "" {
		return "", errors.New("auth: provider returned no email claim")
	}
	return strings.ToLower(claims.Email), nil
}

// StartSession creates a session for email and sets the cookie on w.
func (p *Provider) StartSession(w http.ResponseWriter, r *http.Request, email string) error {
	token, err := randomToken(32)
	if err != nil {
		return err
	}
	if _, err := p.store.CreateSession(r.Context(), email, Hash(token), sessionTTL); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{Name: SessionCookie, Value: token, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteLaxMode, Secure: strings.HasPrefix(p.cfg.RedirectURL, "https://"), MaxAge: int(sessionTTL.Seconds())})
	return nil
}

func (p *Provider) EndSession(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(SessionCookie); err == nil {
		_ = p.store.DeleteSession(r.Context(), Hash(c.Value))
	}
	http.SetCookie(w, &http.Cookie{Name: SessionCookie, Value: "", Path: "/", HttpOnly: true, MaxAge: -1})
}

// Identity resolves who is calling: a browser session, a personal token, or the static token.
func (p *Provider) Identity(r *http.Request) (*Identity, bool) {
	if p == nil {
		return nil, false
	}
	if header := r.Header.Get("Authorization"); strings.HasPrefix(header, "Bearer ") {
		bearer := strings.TrimPrefix(header, "Bearer ")
		if p.cfg.StaticToken != "" && subtle.ConstantTimeCompare([]byte(bearer), []byte(p.cfg.StaticToken)) == 1 {
			return &Identity{Email: "automation", Admin: true, ViaToken: true}, true
		}
		if email, _, err := p.store.PersonalTokenEmail(r.Context(), Hash(bearer)); err == nil {
			return p.forEmail(email, true), true
		}
		return nil, false
	}
	if c, err := r.Cookie(SessionCookie); err == nil && c.Value != "" {
		if email, err := p.store.SessionEmail(r.Context(), Hash(c.Value)); err == nil {
			return p.forEmail(email, false), true
		}
	}
	return nil, false
}

func (p *Provider) forEmail(email string, viaToken bool) *Identity {
	id := &Identity{Email: email, ViaToken: viaToken}
	for _, a := range p.cfg.AdminEmails {
		if strings.EqualFold(a, email) {
			id.Admin = true
		}
	}
	if u, err := p.store.GetUser(context.Background(), email); err == nil && u.Role == store.RoleAdmin {
		id.Admin = true
	}
	return id
}

// NeedsSetup reports whether no account exists yet and the first admin must be created.
func (p *Provider) NeedsSetup(ctx context.Context) bool {
	if p == nil {
		return false
	}
	n, err := p.store.CountUsers(ctx)
	return err == nil && n == 0
}

// NewPersonalToken issues a token for email and returns the plaintext once.
func (p *Provider) NewPersonalToken(ctx context.Context, email, name string) (string, int64, error) {
	raw, err := randomToken(24)
	if err != nil {
		return "", 0, err
	}
	token := TokenPrefix + raw
	id, err := p.store.CreatePersonalToken(ctx, email, name, Hash(token))
	return token, id, err
}

// Hash is how sessions and personal tokens are stored; only hashes touch the database.
func Hash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func randomToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
