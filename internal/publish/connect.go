package publish

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/safari3308/audiobook/internal/activity"
)

// The kinds the Console gets about the connection to Hosting.
const (
	KindConnected    = "connection-connected"
	KindDisconnected = "connection-disconnected"
	KindRefused      = "connection-refused"
)

// Why connecting or disconnecting did not happen. The texts are Studio's own: nothing a Hosting says is
// passed on, so it cannot make Studio show the token or the code.
var (
	ErrEnvironment = errors.New("the Hosting settings come from the environment")
	ErrBadAddress  = errors.New("use an https address")
	ErrInvalidCode = errors.New("this code is not valid; create a new one on Hosting")
	ErrTooOld      = errors.New("this Hosting is too old to connect; update it first")
	ErrNotHosting  = errors.New("this address is not an audiobook Hosting")
	ErrUnreachable = errors.New("Hosting cannot be reached")
	ErrRedirected  = errors.New("this address leads to another one; use that one")
	ErrBadAnswer   = errors.New("Hosting did not give a token")
	ErrNotSaved    = errors.New("the settings could not be saved")
)

// The states of the connection.
const (
	StateNotConnected = "not-connected"
	StateConnected    = "connected"
	StateRefused      = "refused"
	StateUnreachable  = "unreachable"
	StateTooOld       = "too-old"
	StateEnvironment  = "environment"
)

const (
	connectTimeout = 20 * time.Second
	checkTimeout   = 10 * time.Second
	maxPairAnswer  = 4 << 10
	minTokenLength = 16
	maxTokenLength = 512
)

// ConnectionState is what the Publish drawer shows. It never holds the token.
type ConnectionState struct {
	State string `json:"state"`
	// Host is the Hosting's host name, when one is known.
	Host string `json:"host"`
	// Address fills the form; FixedAddress says that the environment sets it.
	Address      string `json:"address"`
	FixedAddress bool   `json:"fixedAddress"`
	// Name is what this computer is called on Hosting unless the author changes it.
	Name string `json:"name"`
}

// ConnectionOptions is what a Connection starts from.
type ConnectionOptions struct {
	// EnvToken says that the environment gives the publish token: pairing is then not used.
	EnvToken bool
	// EnvURL is the address from the environment, or "".
	EnvURL string
	// SavedURL and SavedToken are the saved pairing.
	SavedURL   string
	SavedToken string
	// Save writes the pairing to the settings file, and removes it when both are empty. Nil when there is no
	// settings file.
	Save func(url, token string) error
	// Secret tells the Console about a new token.
	Secret func(string)
	// Name is what this computer is called by default.
	Name string
}

// Connection pairs a Studio with a Hosting (ADR-0010) and hands the Manager the client for it.
type Connection struct {
	m    *Manager
	opts ConnectionOptions

	mu    sync.Mutex // guards url and token
	url   string
	token string
}

// NewConnection returns the connection of a Studio that publishes with m.
func NewConnection(m *Manager, opts ConnectionOptions) *Connection {
	return &Connection{m: m, opts: opts, url: opts.SavedURL, token: opts.SavedToken}
}

func (c *Connection) saved() (string, string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.url, c.token
}

// State says whether Studio is connected. With a Studio Token in use it asks Hosting.
func (c *Connection) State(ctx context.Context) ConnectionState {
	client := c.m.hosting()
	savedURL, _ := c.saved()
	st := ConnectionState{State: StateNotConnected, Address: savedURL, Name: c.opts.Name}
	if c.opts.EnvURL != "" {
		st.Address, st.FixedAddress = c.opts.EnvURL, true
	}
	if client != nil {
		st.Host = client.Target()
	}
	switch {
	case c.opts.EnvToken:
		st.State = StateEnvironment
	case client != nil && client.paired:
		ctx, cancel := context.WithTimeout(ctx, checkTimeout)
		defer cancel()
		err := client.checkToken(ctx)
		var se *statusError
		switch {
		case err == nil:
			st.State = StateConnected
		case unauthorized(err):
			st.State = StateRefused
			c.m.reportRefused(client)
		// A proxy in front of a Hosting that is down may answer 404 too: only a Hosting that answers is too old.
		case errors.As(err, &se) && se.code == http.StatusNotFound && isHosting(ctx, &http.Client{CheckRedirect: noRedirects}, strings.TrimRight(client.base, "/")):
			st.State = StateTooOld
		default:
			st.State = StateUnreachable
		}
	}
	return st
}

// Connect exchanges a Pairing Code for a Studio Token, saves it and uses it from now on. It is refused while a
// publish runs.
func (c *Connection) Connect(ctx context.Context, address, code, name string) error {
	if c.opts.EnvToken {
		return ErrEnvironment
	}
	if c.opts.Save == nil {
		return ErrNotSaved
	}
	if c.opts.EnvURL != "" {
		address = c.opts.EnvURL
	} else {
		var err error
		if address, err = hostingAddress(address); err != nil {
			return err
		}
	}
	if err := c.m.beginSwitch(); err != nil {
		return err
	}
	defer c.m.endSwitch()

	// A browser that gives up must not leave Hosting with a token that Studio never saved.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), connectTimeout)
	defer cancel()
	token, err := exchange(ctx, address, code, name)
	if err != nil {
		return err
	}
	if c.opts.Secret != nil {
		c.opts.Secret(token)
	}
	client := NewPairedClient(address, token)
	if err := c.opts.Save(address, token); err != nil {
		_ = client.revokeToken(ctx)
		return ErrNotSaved
	}
	oldURL, oldToken := c.saved()
	c.mu.Lock()
	c.url, c.token = address, token
	c.mu.Unlock()
	c.m.setClient(client)
	if oldToken != "" && sameHosting(oldURL, address) {
		// It no longer works after this; when it cannot be revoked, the Admin page still lists it.
		_ = NewPairedClient(oldURL, oldToken).revokeToken(ctx)
	}
	c.m.report("", activity.Entry{Kind: KindConnected, Name: client.Target()})
	return nil
}

// Disconnect removes the saved pairing and revokes its token. revoked is false when Hosting did not take the
// revocation: the Admin then removes this Studio on Hosting.
func (c *Connection) Disconnect(ctx context.Context) (revoked bool, err error) {
	if c.opts.EnvToken {
		return false, ErrEnvironment
	}
	if c.opts.Save == nil {
		return false, ErrNotSaved
	}
	if err := c.m.beginSwitch(); err != nil {
		return false, err
	}
	defer c.m.endSwitch()
	address, token := c.saved()
	if token == "" {
		return true, nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), checkTimeout)
	defer cancel()
	// Saved first: when that fails Studio stays connected, so Hosting must still accept the token.
	if err := c.opts.Save("", ""); err != nil {
		return false, ErrNotSaved
	}
	c.mu.Lock()
	c.url, c.token = "", ""
	c.mu.Unlock()
	c.m.setClient(nil)
	client := NewPairedClient(address, token)
	err = client.revokeToken(ctx)
	// A 401 means the token is gone already.
	revoked = err == nil || unauthorized(err)
	c.m.report("", activity.Entry{Kind: KindDisconnected, Name: client.Target()})
	return revoked, nil
}

// reportRefused tells the Console, once per token, that Hosting no longer accepts it.
func (m *Manager) reportRefused(c *Client) {
	if c.refusedReported.CompareAndSwap(false, true) {
		m.report("", activity.Entry{Kind: KindRefused, Level: activity.Warning, Name: c.Target()})
	}
}

func unauthorized(err error) bool {
	var se *statusError
	return errors.As(err, &se) && se.code == http.StatusUnauthorized
}

// checkToken asks Hosting whether it still accepts the token.
func (c *Client) checkToken(ctx context.Context) error {
	return c.tokenCall(ctx, http.MethodGet)
}

// revokeToken gives the token up.
func (c *Client) revokeToken(ctx context.Context) error {
	return c.tokenCall(ctx, http.MethodDelete)
}

func (c *Client) tokenCall(ctx context.Context, method string) error {
	resp, cancel, err := c.do(ctx, checkTimeout, method, "/token", nil, 0, nil)
	if err != nil {
		return err
	}
	defer cancel()
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		return c.readStatus(resp)
	}
	return nil
}

// hostingAddress turns what the author typed into the address of a Hosting: https when no scheme is given,
// plain http for this machine, and no path, so that a pasted "…/admin" works.
func hostingAddress(typed string) (string, error) {
	raw := strings.TrimSpace(typed)
	if raw == "" || strings.IndexFunc(raw, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
		return "", ErrBadAddress
	}
	if !strings.Contains(raw, "://") {
		scheme := "https://"
		if u, err := url.Parse("http://" + raw); err == nil && loopback(u.Hostname()) {
			scheme = "http://"
		}
		raw = scheme + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && (u.Scheme != "http" || !loopback(u.Hostname()))) {
		return "", ErrBadAddress
	}
	return u.Scheme + "://" + strings.ToLower(u.Host), nil
}

func loopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func sameHosting(a, b string) bool {
	return strings.EqualFold(strings.TrimRight(a, "/"), strings.TrimRight(b, "/"))
}

// exchange sends the code to Hosting and returns the Studio Token.
func exchange(ctx context.Context, base, code, name string) (string, error) {
	base = strings.TrimRight(base, "/")
	body, err := json.Marshal(map[string]string{"code": code, "name": name})
	if err != nil {
		return "", ErrBadAnswer
	}
	hc := &http.Client{CheckRedirect: noRedirects}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+apiBase+"/pair", bytes.NewReader(body))
	if err != nil {
		return "", ErrBadAddress
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := hc.Do(req)
	if err != nil {
		return "", ErrUnreachable
	}
	defer resp.Body.Close()
	var answer struct {
		Token string `json:"token"`
		Code  string `json:"code"`
	}
	decodeErr := json.NewDecoder(io.LimitReader(resp.Body, maxPairAnswer)).Decode(&answer)
	switch {
	case resp.StatusCode == http.StatusOK:
		if decodeErr != nil || !usableToken(answer.Token) {
			return "", ErrBadAnswer
		}
		return answer.Token, nil
	case resp.StatusCode == http.StatusBadRequest && answer.Code == "invalid_code":
		return "", ErrInvalidCode
	case resp.StatusCode/100 == 3:
		return "", ErrRedirected
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed:
		if isHosting(ctx, hc, base) {
			return "", ErrTooOld
		}
		return "", ErrNotHosting
	case resp.StatusCode >= 500:
		return "", ErrUnreachable
	default:
		return "", ErrNotHosting
	}
}

func usableToken(token string) bool {
	return len(token) >= minTokenLength && len(token) <= maxTokenLength &&
		strings.IndexFunc(token, func(r rune) bool { return r <= ' ' || r > '~' }) < 0
}

// isHosting reports whether base answers like an audiobook Hosting of any version.
func isHosting(ctx context.Context, hc *http.Client, base string) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/info", nil)
	if err != nil {
		return false
	}
	resp, err := hc.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	var info struct {
		Name string `json:"name"`
		Mode string `json:"mode"`
	}
	return resp.StatusCode == http.StatusOK && json.NewDecoder(io.LimitReader(resp.Body, maxPairAnswer)).Decode(&info) == nil &&
		info.Name == "audiobook" && info.Mode == "hosting"
}
