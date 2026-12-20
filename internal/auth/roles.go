package auth

import (
	"slices"
	"strings"
)

// ResourceOwnerClaim holds the id of the organization a Zitadel user belongs to.
const ResourceOwnerClaim = "urn:zitadel:iam:user:resourceowner:id"

// Role is what a signed-in Listener may do.
type Role string

const (
	// RoleAdmin may unpublish Books and see the other Listeners.
	RoleAdmin Role = "admin"
	// RoleBasic may read and play Books and keep their own Progress.
	RoleBasic Role = "basic"
)

// Claims are the ID token facts the app uses.
type Claims struct {
	Subject       string
	Email         string
	EmailVerified bool
	Name          string
	// Raw holds all claims so the configurable role claim can be read.
	Raw map[string]any
}

// Authorize maps a token to a Role. It fails closed: ok is false unless a role or a listed email grants one.
//
// When the token has the role claim (whatever its value, even empty), only roles decide and an email list
// never widens it. Only when the claim is missing does the email list apply, and then only for a verified email.
func (c Config) Authorize(cl Claims) (Role, bool) {
	if c.OrgID != "" {
		// Zitadel names the organization that owns the user in this claim (scope ...:user:resourceowner).
		if owner, _ := cl.Raw[ResourceOwnerClaim].(string); owner != c.OrgID {
			return "", false
		}
	}
	if raw, has := cl.Raw[c.RoleClaim]; has && raw != nil {
		roles := roleNames(raw)
		switch {
		case slices.Contains(roles, c.AdminRole):
			return RoleAdmin, true
		case slices.Contains(roles, c.BasicRole):
			return RoleBasic, true
		}
		return "", false
	}
	if !cl.EmailVerified || cl.Email == "" {
		return "", false
	}
	email := normalizeEmail(cl.Email)
	switch {
	case slices.Contains(c.AdminEmails, email):
		return RoleAdmin, true
	case slices.Contains(c.AllowedEmails, email):
		return RoleBasic, true
	}
	return "", false
}

// roleNames reads a role claim given as an object keyed by role (Zitadel), a list or a single string.
// Any other shape yields no roles.
func roleNames(v any) (names []string) {
	switch t := v.(type) {
	case map[string]any:
		for k := range t {
			names = append(names, k)
		}
	case []any:
		for _, e := range t {
			if s, ok := e.(string); ok && s != "" {
				names = append(names, s)
			}
		}
	case string:
		if t != "" {
			names = []string{t}
		}
	}
	return names
}

func normalizeEmail(s string) string { return strings.ToLower(strings.TrimSpace(s)) }
