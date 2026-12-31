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

	mu sync.Mutex
	// ended holds a channel per Studio session that is waited for or was signed out; it is closed at sign-out.
	ended map[string]chan struct{}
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

// Mux is what Routes registers on.
type Mux interface {
	HandleFunc(pattern string, handler func(http.ResponseWriter, *http.Request))
}

// PublicURL is the configured public address.
func (s *Service) PublicURL() string { return s.cfg.PublicURL }

// Left is how long sess still lasts.
func (s *Service) Left(sess Session) time.Duration { return sess.Expires.Sub(s.now()) }

// Ended is closed when the Studio session with this id is signed out.
func (s *Service) Ended(id string) <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.endedLocked(id)
}

func (s *Service) endedLocked(id string) chan struct{} {
	if s.ended == nil {
		s.ended = map[string]chan struct{}{}
	}
	c, ok := s.ended[id]
	if !ok {
		c = make(chan struct{})
		s.ended[id] = c
	}
	return c
}

func (s *Service) signedOut(id string) bool {
	s.mu.Lock()
	c, ok := s.ended[id]
	s.mu.Unlock()
	if !ok {
		return false
	}
	select {
	case <-c:
		return true
	default:
		return false
	}
}

// end signs a Studio session out in this process: a renewal that is on its way, or a copy of the cookie, does
// not bring it back before the next restart.
func (s *Service) end(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.endedLocked(id)
	select {
	case <-c:
	default:
		close(c)
	}
}

// Routes registers /auth/login, /auth/callback, /auth/logout and /api/me.
func (s *Service) Routes(mux Mux) {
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
	s.noStore(w)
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
		log.Printf("auth: identity provider unavailable: %s", errClass(err))
		http.Error(w, "the identity provider is not reachable", http.StatusBadGateway)
		return
	}
	_, loginName, loginPath := s.cfg.cookies()
	_, loginPurpose := s.cfg.purposes()
	sealed, err := seal(s.cfg.SessionKey, loginPurpose, ls)
	if err != nil {
		http.Error(w, "could not start sign-in", http.StatusInternalServerError)
		return
	}
	s.setCookie(w, loginName, sealed, loginPath, loginLifetime)
	http.Redirect(w, r, target, http.StatusFound)
}

func (s *Service) callback(w http.ResponseWriter, r *http.Request) {
	s.noStore(w)
	// The login cookie is single use, so it goes whatever the outcome.
	_, loginName, loginPath := s.cfg.cookies()
	_, loginPurpose := s.cfg.purposes()
	s.clearCookie(w, loginName, loginPath)
	c, err := r.Cookie(loginName)
	if err != nil {
		http.Error(w, "sign-in expired, start again", http.StatusBadRequest)
		return
	}
	var ls loginState
	if err := open(s.cfg.SessionKey, loginPurpose, c.Value, &ls); err != nil || s.now().After(ls.Expires) {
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
		log.Printf("auth: token exchange failed: %s", errClass(err))
		http.Error(w, "sign-in failed", http.StatusBadGateway)
		return
	}
	if claims.Subject == "" {
		log.Print("auth: sign-in refused: the token has no subject")
		http.Error(w, "sign-in failed", http.StatusBadGateway)
		return
	}
	role, ok := s.cfg.Authorize(claims)
	if ok && s.cfg.App == AppStudio && role != RoleAdmin {
		ok = false
	}
	if !ok {
		reason := ""
		if owner, _ := claims.Raw[ResourceOwnerClaim].(string); s.cfg.OrgID != "" && owner == "" {
			reason = " (the token does not say which organization owns the user; enable user info in the ID token on the Zitadel app)"
		}
		log.Printf("auth: sign-in denied for subject %s%s", claims.Subject, reason)
		if s.cfg.App == AppStudio {
			// The web app says it, in the author's language, and offers another account.
			http.Redirect(w, r, "/?signin=denied", http.StatusFound)
			return
		}
		http.Error(w, "this account is not allowed to use this library", http.StatusForbidden)
		return
	}
	org, _ := claims.Raw[ResourceOwnerClaim].(string)
	sess := Session{Subject: claims.Subject, Email: claims.Email, Name: claims.Name, Role: role, Org: s.cfg.sessionOrg(org), Started: s.now(), Expires: s.now().Add(SessionLifetime)}
	if sess.ID, err = s.token(); err != nil {
		http.Error(w, "could not sign in", http.StatusInternalServerError)
		return
	}
	if err := s.writeSession(w, sess); err != nil {
		http.Error(w, "could not sign in", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/", http.StatusFound)
}

func (s *Service) logout(w http.ResponseWriter, r *http.Request) {
	if !s.sameOrigin(r) {
		http.Error(w, "cross-site request refused", http.StatusForbidden)
		return
	}
	name, _, _ := s.cfg.cookies()
	purpose, _ := s.cfg.purposes()
	var sess Session
	if c, err := r.Cookie(name); err == nil && open(s.cfg.SessionKey, purpose, c.Value, &sess) == nil && sess.ID != "" {
		s.end(sess.ID)
	}
	s.clearCookie(w, name, "/")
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
	name, _, _ := s.cfg.cookies()
	purpose, _ := s.cfg.purposes()
	c, err := r.Cookie(name)
	if err != nil {
		return Session{}, false
	}
	var sess Session
	if err := open(s.cfg.SessionKey, purpose, c.Value, &sess); err != nil || !s.now().Before(sess.Expires) || sess.Subject == "" {
		return Session{}, false
	}
	if s.cfg.App == AppStudio && (sess.Role != RoleAdmin || sess.ID == "" || s.signedOut(sess.ID)) {
		return Session{}, false
	}
	if sess.ID != "" && s.signedOut(sess.ID) {
		return Session{}, false
	}
	// Sessions from before the organization restriction was turned on, or for another organization, end here.
	if s.cfg.OrgID != "" && sess.Org != s.cfg.OrgID {
		return Session{}, false
	}
	if sess.Expires.Sub(s.now()) < renewBelow && w != nil {
		renewed := s.now().Add(SessionLifetime)
		if limit := sess.Started.Add(MaxSessionAge); renewed.After(limit) {
			renewed = limit
		}
		if renewed.After(sess.Expires) {
			sess.Expires = renewed
			_ = s.writeSession(w, sess)
		}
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
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !s.sameOrigin(r) {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "cross-site request refused"})
			return
		}
		next(w, r, sess)
	}
}

// RequireSameOrigin is Require with the same-origin rule for reading too, for routes that only this site's own
// pages have a reason to ask.
func (s *Service) RequireSameOrigin(role Role, next func(http.ResponseWriter, *http.Request, Session)) http.HandlerFunc {
	require := s.Require(role, next)
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.sameOrigin(r) {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "cross-site request refused"})
			return
		}
		require(w, r)
	}
}

func (s *Service) writeSession(w http.ResponseWriter, sess Session) error {
	name, _, _ := s.cfg.cookies()
	purpose, _ := s.cfg.purposes()
	sealed, err := seal(s.cfg.SessionKey, purpose, sess)
	if err != nil {
		return err
	}
	s.setCookie(w, name, sealed, "/", SessionLifetime)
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

// noStore keeps Studio's redirects, which set cookies, out of any cache on the way.
func (s *Service) noStore(w http.ResponseWriter) {
	if s.cfg.App == AppStudio {
		w.Header().Set("Cache-Control", "no-store")
	}
}

// sameOrigin accepts a request whose Origin (when sent) is this site, or a non-cross-site fetch. The site
// is the configured public URL, so a reverse proxy that rewrites Host does not break it. A request with
// neither header (not a browser) passes: it cannot ride on a browser's cookies.
func (s *Service) sameOrigin(r *http.Request) bool {
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
		return false
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	want := r.Host
	if pu, err := url.Parse(s.cfg.PublicURL); err == nil && pu.Host != "" {
		want = pu.Host
		if s.cfg.App == AppStudio && u.Scheme != pu.Scheme {
			return false
		}
	}
	return u.Host == want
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
	failedAt time.Time
	failure  error
}

// retryAfterFailure is how long a failed discovery is remembered, so a provider that is down is not hit
// by every unauthenticated /auth/login.
const retryAfterFailure = 10 * time.Second

func (p *oidcProvider) discover(ctx context.Context) (*oidc.Provider, error) {
	p.mu.Lock()
	if p.provider != nil {
		defer p.mu.Unlock()
		return p.provider, nil
	}
	if p.failure != nil && time.Since(p.failedAt) < retryAfterFailure {
		defer p.mu.Unlock()
		return nil, p.failure
	}
	p.mu.Unlock()

	fetchCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	pr, err := oidc.NewProvider(fetchCtx, p.cfg.Issuer)

	p.mu.Lock()
	defer p.mu.Unlock()
	if err != nil {
		p.failedAt, p.failure = time.Now(), err
		return nil, err
	}
	p.provider, p.failure = pr, nil
	return pr, nil
}

func (p *oidcProvider) scopes() []string {
	sc := []string{oidc.ScopeOpenID, "profile", "email"}
	if p.cfg.RoleClaim == DefaultRoleClaim {
		// Zitadel puts the roles in the ID token when this scope is asked for.
		sc = append(sc, DefaultRoleClaim)
	}
	if p.cfg.OrgID != "" {
		// Zitadel keeps the login inside the organization (a hint to its login page, not the enforcement),
		// and puts the owning organization in the token; Authorize does the enforcing.
		sc = append(sc, "urn:zitadel:iam:org:id:"+p.cfg.OrgID, "urn:zitadel:iam:user:resourceowner")
	}
	return sc
}

func (p *oidcProvider) oauth(pr *oidc.Provider) *oauth2.Config {
	return &oauth2.Config{
		ClientID: p.cfg.ClientID, ClientSecret: p.cfg.ClientSecret, Endpoint: pr.Endpoint(),
		RedirectURL: p.cfg.CallbackURL(), Scopes: p.scopes(),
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
		// Let a Listener who was denied pick another account instead of being signed straight back in.
		oauth2.SetAuthURLParam("prompt", "select_account"),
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
	if p.cfg.OrgID != "" {
		if _, has := all[ResourceOwnerClaim]; !has {
			// Zitadel puts the owner in the ID token only when the app asks for user info there; otherwise
			// it is in the userinfo answer. The answer is used only for the same subject.
			if info, err := pr.UserInfo(ctx, oauth2.StaticTokenSource(tok)); err == nil && info.Subject == idt.Subject {
				var extra map[string]any
				if info.Claims(&extra) == nil {
					if owner, ok := extra[ResourceOwnerClaim]; ok {
						all[ResourceOwnerClaim] = owner
					}
				}
			}
		}
	}
	str := func(k string) string { v, _ := all[k].(string); return v }
	verified, _ := all["email_verified"].(bool)
	return Claims{Subject: idt.Subject, Email: str("email"), EmailVerified: verified, Name: str("name"), Raw: all}, nil
}

// errClass describes an error without the provider's response body, which can echo request details.
func errClass(err error) string {
	var re *oauth2.RetrieveError
	if errors.As(err, &re) {
		return fmt.Sprintf("provider answered %d", re.Response.StatusCode)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "timed out"
	}
	return "failed"
}
