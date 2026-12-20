package auth

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
)

// fakeIssuer is a minimal OpenID provider: discovery, keys and a token endpoint.
type fakeIssuer struct {
	srv      *httptest.Server
	key      *rsa.PrivateKey
	nonce    string
	claims   map[string]any
	noToken  bool
	badAud   bool
	gotForm  url.Values
	userinfo map[string]any // nil: no userinfo endpoint answer
	userSub  string
	discover int
}

func newFakeIssuer(t *testing.T) *fakeIssuer {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeIssuer{key: key, claims: map[string]any{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		f.discover++
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer": f.srv.URL, "authorization_endpoint": f.srv.URL + "/authorize", "token_endpoint": f.srv.URL + "/token",
			"jwks_uri": f.srv.URL + "/keys", "userinfo_endpoint": f.srv.URL + "/userinfo", "id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("/keys", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "k1", Algorithm: "RS256", Use: "sig"}}})
	})
	mux.HandleFunc("/userinfo", func(w http.ResponseWriter, _ *http.Request) {
		if f.userinfo == nil {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		out := map[string]any{"sub": "u1"}
		if f.userSub != "" {
			out["sub"] = f.userSub
		}
		for k, v := range f.userinfo {
			out[k] = v
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(out)
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		f.gotForm = r.PostForm
		resp := map[string]any{"access_token": "at", "token_type": "Bearer"}
		if !f.noToken {
			resp["id_token"] = f.idToken(t)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeIssuer) idToken(t *testing.T) string {
	t.Helper()
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: f.key}, (&jose.SignerOptions{}).WithType("JWT").WithHeader("kid", "k1"))
	if err != nil {
		t.Fatal(err)
	}
	aud := "cid"
	if f.badAud {
		aud = "someone-else"
	}
	std := jwt.Claims{Issuer: f.srv.URL, Subject: "u1", Audience: jwt.Audience{aud}, Expiry: jwt.NewNumericDate(time.Now().Add(time.Hour)), IssuedAt: jwt.NewNumericDate(time.Now())}
	extra := map[string]any{"nonce": f.nonce, "email": "fan@x.com", "email_verified": true, "name": "Fan"}
	for k, v := range f.claims {
		extra[k] = v
	}
	tok, err := jwt.Signed(signer).Claims(std).Claims(extra).Serialize()
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func TestRealProviderAgainstFakeIssuer(t *testing.T) {
	f := newFakeIssuer(t)
	cfg := Config{RoleClaim: DefaultRoleClaim, Issuer: f.srv.URL, ClientID: "cid", ClientSecret: "s", PublicURL: "https://books.example.com", SessionKey: []byte(goodKey)}
	p := &oidcProvider{cfg: cfg}
	ctx := t.Context()

	target, err := p.AuthURL(ctx, "st", "no1", "chal")
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(target)
	q := u.Query()
	if !strings.HasPrefix(target, f.srv.URL+"/authorize") || q.Get("state") != "st" || q.Get("nonce") != "no1" || q.Get("code_challenge") != "chal" ||
		q.Get("code_challenge_method") != "S256" || q.Get("prompt") != "select_account" || q.Get("redirect_uri") != "https://books.example.com/auth/callback" || !strings.Contains(q.Get("scope"), "openid") || !strings.Contains(q.Get("scope"), DefaultRoleClaim) {
		t.Fatalf("auth url %s", target)
	}
	if _, err := p.AuthURL(ctx, "st2", "no1", "chal"); err != nil || f.discover != 1 {
		t.Fatalf("discovery should be cached: %v %d", err, f.discover)
	}

	f.nonce = "no1"
	f.claims[DefaultRoleClaim] = map[string]any{"listener": map[string]any{"org": "d"}}
	cl, err := p.Exchange(ctx, "code1", "ver1", "no1")
	if err != nil {
		t.Fatal(err)
	}
	if cl.Subject != "u1" || cl.Email != "fan@x.com" || !cl.EmailVerified || cl.Name != "Fan" || cl.Raw[DefaultRoleClaim] == nil {
		t.Fatalf("%+v", cl)
	}
	if f.gotForm.Get("code") != "code1" || f.gotForm.Get("code_verifier") != "ver1" || f.gotForm.Get("grant_type") != "authorization_code" {
		t.Fatalf("token request %v", f.gotForm)
	}

	if _, err := p.Exchange(ctx, "c", "v", "other-nonce"); err == nil || !strings.Contains(err.Error(), "nonce") {
		t.Fatalf("nonce mismatch: %v", err)
	}
	f.badAud = true
	if _, err := p.Exchange(ctx, "c", "v", "no1"); err == nil {
		t.Fatal("token for another client accepted")
	}
	f.badAud, f.noToken = false, true
	if _, err := p.Exchange(ctx, "c", "v", "no1"); err == nil {
		t.Fatal("missing id_token accepted")
	}
}

func TestRealProviderUnreachable(t *testing.T) {
	p := &oidcProvider{cfg: Config{Issuer: "http://127.0.0.1:1", ClientID: "c"}}
	if _, err := p.AuthURL(t.Context(), "s", "n", "c"); err == nil {
		t.Fatal("want error")
	}
	if _, err := p.Exchange(t.Context(), "c", "v", "n"); err == nil {
		t.Fatal("want error")
	}
}

func TestDiscoveryFailureIsRemembered(t *testing.T) {
	p := &oidcProvider{cfg: Config{Issuer: "http://127.0.0.1:1", ClientID: "c"}}
	_, err1 := p.AuthURL(t.Context(), "s", "n", "c")
	start := time.Now()
	_, err2 := p.AuthURL(t.Context(), "s", "n", "c")
	if err1 == nil || err2 == nil || time.Since(start) > 50*time.Millisecond {
		t.Fatalf("second call should fail fast: %v %v %v", err1, err2, time.Since(start))
	}
}

func TestCustomRoleClaimAddsNoScope(t *testing.T) {
	p := &oidcProvider{cfg: Config{RoleClaim: "roles"}}
	for _, s := range p.scopes() {
		if s == DefaultRoleClaim {
			t.Fatal("zitadel scope requested for a custom claim")
		}
	}
}

func TestOrganizationClaimFallsBackToUserInfo(t *testing.T) {
	f := newFakeIssuer(t)
	f.nonce = "n"
	p := &oidcProvider{cfg: Config{RoleClaim: DefaultRoleClaim, Issuer: f.srv.URL, ClientID: "cid", ClientSecret: "s", PublicURL: "https://b.example.com", SessionKey: []byte(goodKey), OrgID: "42"}}

	f.userinfo = map[string]any{ResourceOwnerClaim: "42"}
	cl, err := p.Exchange(t.Context(), "c", "v", "n")
	if err != nil || cl.Raw[ResourceOwnerClaim] != "42" {
		t.Fatalf("userinfo owner not used: %v %v", cl.Raw, err)
	}
	// The ID token's own claim is never replaced.
	f.claims[ResourceOwnerClaim] = "7"
	if cl, _ = p.Exchange(t.Context(), "c", "v", "n"); cl.Raw[ResourceOwnerClaim] != "7" {
		t.Fatalf("id token claim overridden: %v", cl.Raw[ResourceOwnerClaim])
	}
	delete(f.claims, ResourceOwnerClaim)
	// Userinfo about another subject, or no userinfo at all, leaves the owner unknown.
	f.userSub = "someone-else"
	if cl, _ = p.Exchange(t.Context(), "c", "v", "n"); cl.Raw[ResourceOwnerClaim] != nil {
		t.Fatal("userinfo of another subject was used")
	}
	f.userSub, f.userinfo = "", nil
	if cl, err = p.Exchange(t.Context(), "c", "v", "n"); err != nil || cl.Raw[ResourceOwnerClaim] != nil {
		t.Fatalf("failed userinfo should not fail the exchange: %v", err)
	}
}
