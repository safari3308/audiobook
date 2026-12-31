// Package credits defines Contributor metadata shared by Studio (book, publish) and Hosting (library)
// without pulling Studio's SQLite Book store into Hosting.
package credits

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// ErrInvalid is returned by CleanContributors and CleanCredits on invalid input.
var ErrInvalid = errors.New("invalid request")

// Contributor is a person credited on a Book with a MARC relator role (GLOSSARY: Contributor).
type Contributor struct {
	Name string `json:"name"`
	Role string `json:"role"`
}

// Contributor roles (MARC relator codes). RoleContributor is the default for an unknown role.
const (
	RoleTranslator  = "trl"
	RoleEditor      = "edt"
	RoleIllustrator = "ill"
	RoleCompiler    = "com"
	RolePublisher   = "pbl"
	RoleContributor = "ctb"
)

// Limits on the free-form credit fields.
const (
	MaxContributors    = 20
	MaxContributorName = 200
	MaxCreditsRunes    = 4000
)

var roles = map[string]bool{
	RoleTranslator:  true,
	RoleEditor:      true,
	RoleIllustrator: true,
	RoleCompiler:    true,
	RolePublisher:   true,
	RoleContributor: true,
}

// ValidRole reports whether role is one of the supported MARC relator codes.
func ValidRole(role string) bool { return roles[role] }

// CleanContributors trims names, defaults an empty role to "contributor" and rejects bad input. An
// importer passes lenient=true to drop what it cannot use instead of failing the whole import.
func CleanContributors(in []Contributor, lenient bool) ([]Contributor, error) {
	out := make([]Contributor, 0, len(in))
	for _, c := range in {
		name := strings.TrimSpace(c.Name)
		role := strings.TrimSpace(c.Role)
		if role == "" || (lenient && !ValidRole(role)) {
			role = RoleContributor
		}
		switch {
		case name == "" && lenient:
			continue
		case name == "":
			return nil, fmt.Errorf("%w: a contributor needs a name", ErrInvalid)
		case utf8.RuneCountInString(name) > MaxContributorName:
			if !lenient {
				return nil, fmt.Errorf("%w: a contributor name is longer than %d characters", ErrInvalid, MaxContributorName)
			}
			name = string([]rune(name)[:MaxContributorName])
		case !ValidRole(role):
			return nil, fmt.Errorf("%w: unknown contributor role %q", ErrInvalid, role)
		}
		if len(out) == MaxContributors {
			if lenient {
				break
			}
			return nil, fmt.Errorf("%w: at most %d contributors", ErrInvalid, MaxContributors)
		}
		out = append(out, Contributor{Name: name, Role: role})
	}
	return out, nil
}

// CleanCredits trims the Credits text and rejects one that is too long (cut when lenient).
func CleanCredits(s string, lenient bool) (string, error) {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > MaxCreditsRunes {
		if lenient {
			return strings.TrimSpace(string([]rune(s)[:MaxCreditsRunes])), nil
		}
		return "", fmt.Errorf("%w: credits are longer than %d characters", ErrInvalid, MaxCreditsRunes)
	}
	return s, nil
}
