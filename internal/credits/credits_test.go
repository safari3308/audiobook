package credits

import (
	"errors"
	"strings"
	"testing"
)

func TestCleanContributors(t *testing.T) {
	got, err := CleanContributors([]Contributor{{Name: "  An ", Role: ""}, {Name: "Bình", Role: "trl"}}, false)
	if err != nil || len(got) != 2 || got[0] != (Contributor{Name: "An", Role: RoleContributor}) || got[1].Role != "trl" {
		t.Fatalf("%+v %v", got, err)
	}
	bad := [][]Contributor{
		{{Name: " ", Role: "trl"}},
		{{Name: "X", Role: "zzz"}},
		{{Name: strings.Repeat("x", MaxContributorName+1), Role: "trl"}},
		make([]Contributor, MaxContributors+1),
	}
	for i := range bad[3] {
		bad[3][i] = Contributor{Name: "n", Role: "ctb"}
	}
	for i, in := range bad {
		if _, err := CleanContributors(in, false); !errors.Is(err, ErrInvalid) {
			t.Fatalf("case %d: err = %v", i, err)
		}
	}
	lenient, err := CleanContributors(append([]Contributor{{Name: ""}, {Name: "A", Role: "zzz"}, {Name: strings.Repeat("y", MaxContributorName+5), Role: "edt"}}, bad[3]...), true)
	if err != nil || len(lenient) != MaxContributors || lenient[0] != (Contributor{Name: "A", Role: RoleContributor}) || len([]rune(lenient[1].Name)) != MaxContributorName {
		t.Fatalf("%d %+v %v", len(lenient), lenient[:2], err)
	}
}

func TestCleanCredits(t *testing.T) {
	if got, err := CleanCredits("  Converted by A \n", false); err != nil || got != "Converted by A" {
		t.Fatalf("%q %v", got, err)
	}
	long := strings.Repeat("ế", MaxCreditsRunes+3)
	if _, err := CleanCredits(long, false); !errors.Is(err, ErrInvalid) {
		t.Fatalf("err = %v", err)
	}
	if got, _ := CleanCredits(long, true); len([]rune(got)) != MaxCreditsRunes {
		t.Fatalf("cut to %d", len([]rune(got)))
	}
}
