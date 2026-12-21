package book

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
	// An importer is lenient: it drops empty names, repairs roles, cuts what is too long.
	lenient, err := CleanContributors(append([]Contributor{{Name: ""}, {Name: "A", Role: "zzz"}, {Name: strings.Repeat("y", MaxContributorName+5), Role: "edt"}}, bad[3]...), true)
	if err != nil || len(lenient) != MaxContributors || lenient[0] != (Contributor{Name: "A", Role: RoleContributor}) || len([]rune(lenient[1].Name)) != MaxContributorName {
		t.Fatalf("%d %+v %v", len(lenient), lenient[:2], err)
	}
}

func TestCleanCredits(t *testing.T) {
	if got, err := CleanCredits("  Chuyển đổi bởi A \n", false); err != nil || got != "Chuyển đổi bởi A" {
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

func TestStoreKeepsAndUpdatesContributorsAndCredits(t *testing.T) {
	s := newStore(t)
	nb := sample()
	nb.Contributors = []Contributor{{Name: "Dịch giả", Role: "trl"}}
	nb.Credits = "  Nguồn: example.org "
	m, err := s.Create(nb)
	if err != nil || len(m.Contributors) != 1 || m.Credits != "Nguồn: example.org" {
		t.Fatalf("%+v %v", m, err)
	}

	// UpdateMetadata (no extras) keeps them.
	if got, err := s.UpdateMetadata(m.ID, "T", "A", "vi"); err != nil || len(got.Contributors) != 1 || got.Credits == "" {
		t.Fatalf("kept = %+v %v", got, err)
	}
	// Explicit values replace; an empty list and string clear.
	list, text := []Contributor{{Name: "Biên tập", Role: "edt"}, {Name: "Hoạ sĩ", Role: ""}}, "Mới"
	got, err := s.Update(m.ID, MetadataUpdate{Title: "T", Language: "vi", Contributors: &list, Credits: &text})
	if err != nil || len(got.Contributors) != 2 || got.Contributors[1].Role != RoleContributor || got.Credits != "Mới" {
		t.Fatalf("replaced = %+v %v", got, err)
	}
	empty, none := []Contributor{}, ""
	got, err = s.Update(m.ID, MetadataUpdate{Title: "T", Language: "vi", Contributors: &empty, Credits: &none})
	if err != nil || len(got.Contributors) != 0 || got.Credits != "" {
		t.Fatalf("cleared = %+v %v", got, err)
	}
	// A bad value changes nothing.
	badList := []Contributor{{Name: "", Role: "trl"}}
	if _, err := s.Update(m.ID, MetadataUpdate{Title: "Other", Language: "vi", Contributors: &badList}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("err = %v", err)
	}
	longText := strings.Repeat("a", MaxCreditsRunes+1)
	if _, err := s.Update(m.ID, MetadataUpdate{Title: "Other", Language: "vi", Credits: &longText}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("err = %v", err)
	}
	if again, _ := s.Get(m.ID); again.Title != "T" {
		t.Fatalf("a rejected update changed the title to %q", again.Title)
	}
}
