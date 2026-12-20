package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

const (
	sessionCookie = "ab_session"
	loginCookie   = "ab_login"
	loginLifetime = 10 * time.Minute
	renewBelow    = SessionLifetime / 2
)

// Provider is the identity provider side of the sign-in, replaceable in tests.
type Provider interface {
	// AuthURL is where to send the Listener; challenge is the PKCE S256 challenge.
	AuthURL(ctx context.Context, state, nonce, challenge string) (string, error)
	// Exchange trades the code for a verified ID token's claims.
	Exchange(ctx context.Context, code, verifier, nonce string) (Claims, error)
}

// Service holds the sign-in endpoints and the session check.
type Service struct {
	cfg  Config
	idp  Provider
	now  func() time.Time
	rand func([]byte) (int, error)
}

// New returns a Service that talks to the issuer in cfg. The issuer is contacted on first sign-in, not
// at start-up, so Hosting still starts when the identity provider is down.
func New(cfg Config) *Service {
	return &Service{cfg: cfg, idp: &oidcProvider{cfg: cfg}, now: time.Now, rand: rand.Read}
}

// NewWithProvider is for tests.
func NewWithProvider(cfg Config, idp Provider, now func() time.Time) *Service {
	return &Service{cfg: cfg, idp: idp, now: now, rand: rand.Read}
}

// Routes registers /auth/login, /auth/callback, /auth/logout and /api/me.
func (s *Service) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /auth/login", s.login)
	mux.HandleFunc("GET /auth/callback", s.callback)
	mux.HandleFunc("POST /auth/logout", s.logout)
	mux.HandleFunc("GET /api/me", s.me)
}

type loginState struct {
	State    string    `json:"s"`
	Nonce    string    `json:"n"`
	Verifier string    `json:"v"`
	Expires  time.Time `json:"e"`
}

func (s *Service) token() (string, error) {
	b := make([]byte, 32)
	if _, err := s.rand(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func (s *Service) login(w http.ResponseWriter, r *http.Request) {
	var ls loginState
	for _, f := range []*string{&ls.State, &ls.Nonce, &ls.Verifier} {
		v, err := s.token()
		if err != nil {
			http.Error(w, "could not start sign-in", http.StatusInternalServerError)
			return
		}
		*f = v
	}
	ls.Expires = s.now().Add(loginLifetime)
	sum := sha256.Sum256([]byte(ls.Verifier))
	target, err := s.idp.AuthURL(r.Context(), ls.State, ls.Nonce, base64.RawURLEncoding.EncodeToString(sum[:]))
	if err != nil {
		log.Printf("auth: identity provider unavailable: %v", err)
		http.Error(w, "the identity provider is not reachable", http.StatusBadGateway)
		return
	}
	sealed, err := seal(s.cfg.SessionKey, "login", ls)
	if err != nil {
		http.Error(w, "could not start sign-in", http.StatusInternalServerError)
		return
	}
	s.setCookie(w, loginCookie, sealed, "/auth", loginLifetime)
	http.Redirect(w, r, target, http.StatusFound)
}

func (s *Service) callback(w http.ResponseWriter, r *http.Request) {
	// The login cookie is single use, so it goes whatever the outcome.
	s.clearCookie(w, loginCookie, "/auth")
	c, err := r.Cookie(loginCookie)
	if err != nil {
		http.Error(w, "sign-in expired, start again", http.StatusBadRequest)
		return
	}
	var ls loginState
	if err := open(s.cfg.SessionKey, "login", c.Value, &ls); err != nil || s.now().After(ls.Expires) {
		http.Error(w, "sign-in expired, start again", http.StatusBadRequest)
		return
	}
	q := r.URL.Query()
	if q.Get("state") != ls.State {
		http.Error(w, "sign-in state does not match, start again", http.StatusBadRequest)
		return
	}
	if q.Get("error") != "" || q.Get("code") == "" {
		http.Error(w, "sign-in was not completed", http.StatusForbidden)
		return
	}
	claims, err := s.idp.Exchange(r.Context(), q.Get("code"), ls.Verifier, ls.Nonce)
	if err != nil {
		log.Printf("auth: token exchange failed: %v", err)
		http.Error(w, "sign-in failed", http.StatusBadGateway)
		return
	}
	role, ok := s.cfg.Authorize(claims)
	if !ok {
		log.Printf("auth: sign-in denied for subject %s", claims.Subject)
		http.Error(w, "this account is not allowed to use this library", http.StatusForbidden)
		return
	}
	sess := Session{Subject: claims.Subject, Email: claims.Email, Name: claims.Name, Role: role, Expires: s.now().Add(SessionLifetime)}
	if err := s.writeSession(w, sess); err != nil {
		http.Error(w, "could not sign in", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/", http.StatusFound)
}

func (s *Service) logout(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		http.Error(w, "cross-site request refused", http.StatusForbidden)
		return
	}
	s.clearCookie(w, sessionCookie, "/")
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) me(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.Session(w, r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "not signed in", "code": "signin_required"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"sub": sess.Subject, "email": sess.Email, "name": sess.Name, "role": string(sess.Role)})
}

// Session returns the signed-in Listener. A session past half its life is renewed.
func (s *Service) Session(w http.ResponseWriter, r *http.Request) (Session, bool) {
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return Session{}, false
	}
	var sess Session
	if err := open(s.cfg.SessionKey, "session", c.Value, &sess); err != nil || !s.now().Before(sess.Expires) || sess.Subject == "" {
		return Session{}, false
	}
	if sess.Expires.Sub(s.now()) < renewBelow && w != nil {
		sess.Expires = s.now().Add(SessionLifetime)
		_ = s.writeSession(w, sess)
	}
	return sess, true
}

// Require wraps a handler so it runs only for a signed-in Listener with at least the given role.
// Unsafe methods must come from the same origin.
func (s *Service) Require(role Role, next func(http.ResponseWriter, *http.Request, Session)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sess, ok := s.Session(w, r)
		if !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "sign in required", "code": "signin_required"})
			return
		}
		if role == RoleAdmin && sess.Role != RoleAdmin {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "admin only"})
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !sameOrigin(r) {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "cross-site request refused"})
			return
		}
		next(w, r, sess)
	}
}

func (s *Service) writeSession(w http.ResponseWriter, sess Session) error {
	sealed, err := seal(s.cfg.SessionKey, "session", sess)
	if err != nil {
		return err
	}
	s.setCookie(w, sessionCookie, sealed, "/", SessionLifetime)
	return nil
}

func (s *Service) setCookie(w http.ResponseWriter, name, value, path string, ttl time.Duration) {
	http.SetCookie(w, &http.Cookie{
		Name: name, Value: value, Path: path, MaxAge: int(ttl.Seconds()),
		HttpOnly: true, Secure: s.cfg.SecureCookies(), SameSite: http.SameSiteLaxMode,
	})
}

func (s *Service) clearCookie(w http.ResponseWriter, name, path string) {
	http.SetCookie(w, &http.Cookie{
		Name: name, Value: "", Path: path, MaxAge: -1,
		HttpOnly: true, Secure: s.cfg.SecureCookies(), SameSite: http.SameSiteLaxMode,
	})
}

// sameOrigin accepts a request whose Origin (when sent) is this site, or a non-cross-site fetch.
func sameOrigin(r *http.Request) bool {
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
		return false
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		u, err := url.Parse(origin)
		return err == nil && u.Host == r.Host
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// oidcProvider is the real identity provider, using OpenID Connect discovery.
type oidcProvider struct {
	cfg Config

	mu       sync.Mutex
	provider *oidc.Provider
}

func (p *oidcProvider) discover(ctx context.Context) (*oidc.Provider, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.provider != nil {
		return p.provider, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	pr, err := oidc.NewProvider(ctx, p.cfg.Issuer)
	if err != nil {
		return nil, err
	}
	p.provider = pr
	return pr, nil
}

func (p *oidcProvider) oauth(pr *oidc.Provider) *oauth2.Config {
	return &oauth2.Config{
		ClientID: p.cfg.ClientID, ClientSecret: p.cfg.ClientSecret, Endpoint: pr.Endpoint(),
		RedirectURL: p.cfg.CallbackURL(), Scopes: []string{oidc.ScopeOpenID, "profile", "email"},
	}
}

func (p *oidcProvider) AuthURL(ctx context.Context, state, nonce, challenge string) (string, error) {
	pr, err := p.discover(ctx)
	if err != nil {
		return "", err
	}
	return p.oauth(pr).AuthCodeURL(state,
		oidc.Nonce(nonce),
		oauth2.SetAuthURLParam("code_challenge", challenge),
		oauth2.SetAuthURLParam("code_challenge_method", "S256"),
	), nil
}

func (p *oidcProvider) Exchange(ctx context.Context, code, verifier, nonce string) (Claims, error) {
	pr, err := p.discover(ctx)
	if err != nil {
		return Claims{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	tok, err := p.oauth(pr).Exchange(ctx, code, oauth2.SetAuthURLParam("code_verifier", verifier))
	if err != nil {
		return Claims{}, fmt.Errorf("exchange code: %w", err)
	}
	raw, _ := tok.Extra("id_token").(string)
	if raw == "" {
		return Claims{}, errors.New("no id_token in the response")
	}
	idt, err := pr.Verifier(&oidc.Config{ClientID: p.cfg.ClientID}).Verify(ctx, raw)
	if err != nil {
		return Claims{}, fmt.Errorf("verify id_token: %w", err)
	}
	if idt.Nonce != nonce {
		return Claims{}, errors.New("nonce mismatch")
	}
	var all map[string]any
	if err := idt.Claims(&all); err != nil {
		return Claims{}, err
	}
	str := func(k string) string { v, _ := all[k].(string); return v }
	verified, _ := all["email_verified"].(bool)
	return Claims{Subject: idt.Subject, Email: str("email"), EmailVerified: verified, Name: str("name"), Raw: all}, nil
}
