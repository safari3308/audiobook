package book

import (
	"errors"
	"fmt"

	"github.com/safari3308/audiobook/internal/credits"
)

// CleanContributors trims names, defaults an empty role to "contributor" and rejects bad input.
func CleanContributors(in []Contributor, lenient bool) ([]Contributor, error) {
	out, err := credits.CleanContributors(in, lenient)
	if errors.Is(err, credits.ErrInvalid) {
		return nil, fmt.Errorf("%w: %s", ErrInvalid, trimErrPrefix(err, credits.ErrInvalid))
	}
	return out, err
}

// CleanCredits trims the Credits text and rejects one that is too long (cut when lenient).
func CleanCredits(s string, lenient bool) (string, error) {
	out, err := credits.CleanCredits(s, lenient)
	if errors.Is(err, credits.ErrInvalid) {
		return "", fmt.Errorf("%w: %s", ErrInvalid, trimErrPrefix(err, credits.ErrInvalid))
	}
	return out, err
}

func trimErrPrefix(err, prefix error) string {
	s := err.Error()
	p := prefix.Error() + ": "
	if len(s) >= len(p) && s[:len(p)] == p {
		return s[len(p):]
	}
	return s
}
