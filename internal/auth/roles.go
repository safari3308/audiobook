package auth

import (
	"slices"
	"strings"
)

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
// When the token has the role claim, only roles decide (an email list never widens it). Only when the
// claim is missing or empty does the email list apply, and then only for a verified email.
func (c Config) Authorize(cl Claims) (Role, bool) {
	if roles, present := roleNames(cl.Raw[c.RoleClaim]); present {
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
// present is false for a missing or empty claim.
func roleNames(v any) (names []string, present bool) {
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
	return names, len(names) > 0
}

func normalizeEmail(s string) string { return strings.ToLower(strings.TrimSpace(s)) }
