package book

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// chapterChoices is the choice of every Chapter, one letter each: n Narrate, t Text only, x Leave out.
func chapterChoices(t *testing.T, s *Store, id string) string {
	t.Helper()
	var b strings.Builder
	for _, c := range mustGet(t, s, id).Chapters {
		b.WriteString(map[Choice]string{Narrate: "n", TextOnly: "t", LeaveOut: "x"}[c.Choice()])
	}
	return b.String()
}

func TestChoiceReadsBothFlags(t *testing.T) {
	for stored, want := range map[string]Choice{
		`{}`:                                 Narrate,
		`{"excluded":false}`:                 Narrate,
		`{"excluded":true}`:                  LeaveOut, // a Book from before spec 033
		`{"excluded":true,"textOnly":true}`:  TextOnly,
		`{"excluded":false,"textOnly":true}`: Narrate,
		`{"textOnly":true}`:                  Narrate,
		`{"excluded":true,"textOnly":false}`: LeaveOut,
	} {
		var c ChapterMeta
		if err := json.Unmarshal([]byte(stored), &c); err != nil {
			t.Fatal(err)
		}
		if got := c.Choice(); got != want {
			t.Errorf("%s = %s, want %s", stored, got, want)
		}
	}
}

func TestSetChoiceStoresTheFlags(t *testing.T) {
	s := newStore(t)
	m := makeBook(t, s, numbered(1, "Chương 1"), numbered(2, "Chương 2"))
	ids := []string{m.Chapters[0].ID}
	stored := func() string {
		data, err := os.ReadFile(filepath.Join(s.dir, m.ID, manifest))
		if err != nil {
			t.Fatal(err)
		}
		var raw struct {
			Chapters []map[string]any `json:"chapters"`
		}
		if err := json.Unmarshal(data, &raw); err != nil {
			t.Fatal(err)
		}
		out, _ := json.Marshal(map[string]any{"excluded": raw.Chapters[0]["excluded"], "textOnly": raw.Chapters[0]["textOnly"]})
		return string(out)
	}
	for _, step := range []struct {
		choice Choice
		want   string
	}{
		{TextOnly, `{"excluded":true,"textOnly":true}`},
		{LeaveOut, `{"excluded":true,"textOnly":null}`},
		{TextOnly, `{"excluded":true,"textOnly":true}`},
		{Narrate, `{"excluded":false,"textOnly":null}`},
	} {
		if err := s.SetChoice(m.ID, ids, step.choice); err != nil {
			t.Fatal(err)
		}
		if got := stored(); got != step.want {
			t.Errorf("%s stored %s, want %s", step.choice, got, step.want)
		}
	}
	other := Choice("include")
	if err := s.SetChoice(m.ID, ids, other); !errors.Is(err, ErrInvalid) {
		t.Errorf("SetChoice = %v", err)
	}
	if _, err := s.UpdateChapter(m.ID, ids[0], nil, &other); !errors.Is(err, ErrInvalid) {
		t.Errorf("UpdateChapter = %v", err)
	}
	if got := chapterChoices(t, s, m.ID); got != "nn" {
		t.Errorf("choices = %s", got)
	}
}

func TestEverySplitKeepsTheChoice(t *testing.T) {
	for _, choice := range []Choice{Narrate, TextOnly, LeaveOut} {
		letter := map[Choice]string{Narrate: "n", TextOnly: "t", LeaveOut: "x"}[choice]
		setup := func(t *testing.T) (*Store, Manifest) {
			s := newStore(t)
			m := makeBook(t, s, NewChapter{Title: "Đầu", Paragraphs: []RawParagraph{para("Một."), para("Hai."), para("Ba.")}})
			if err := s.SetChoice(m.ID, []string{m.Chapters[0].ID}, choice); err != nil {
				t.Fatal(err)
			}
			return s, m
		}
		t.Run("at paragraphs "+letter, func(t *testing.T) {
			s, m := setup(t)
			if _, err := s.SplitMany(m.ID, m.Chapters[0].ID, []int{1, 2}); err != nil {
				t.Fatal(err)
			}
			if got, want := chapterChoices(t, s, m.ID), strings.Repeat(letter, 3); got != want {
				t.Errorf("choices = %s, want %s", got, want)
			}
		})
		t.Run("at the cursor, undone "+letter, func(t *testing.T) {
			s, m := setup(t)
			open, err := s.Open(m.ID, m.Chapters[0].ID)
			if err != nil {
				t.Fatal(err)
			}
			made, err := s.SplitAt(m.ID, m.Chapters[0].ID, SplitPlace{Base: open.Version, Paragraph: 1, Text: "Hai."})
			if err != nil {
				t.Fatal(err)
			}
			if got, want := chapterChoices(t, s, m.ID), strings.Repeat(letter, 2); got != want {
				t.Errorf("choices = %s, want %s", got, want)
			}
			if err := s.UndoSplitAt(m.ID, made.ID); err != nil {
				t.Fatal(err)
			}
			if got := chapterChoices(t, s, m.ID); got != letter {
				t.Errorf("after undo = %s", got)
			}
		})
	}
}

// joinedFront is a Book whose first Chapter holds its opening pages and two Chapters.
func joinedFront(t *testing.T, choice Choice) (*Store, string, string) {
	t.Helper()
	s := newStore(t)
	m := makeBook(t, s, NewChapter{Title: "mau", Paragraphs: []RawParagraph{para("Lời tựa."), para("Chương 1: Một"), para(story)}}, numbered(2, "Chương 2"))
	if err := s.SetChoice(m.ID, []string{m.Chapters[0].ID}, choice); err != nil {
		t.Fatal(err)
	}
	return s, m.ID, m.Chapters[0].ID
}

func TestBulkSplitAndUndoRestoreTheChoice(t *testing.T) {
	for _, before := range []Choice{Narrate, TextOnly, LeaveOut} {
		for _, after := range []Choice{Narrate, TextOnly, LeaveOut} {
			s, id, _ := joinedFront(t, before)
			was := chapterChoices(t, s, id)
			if _, err := s.SplitBulk(id, tickedCuts(scan(t, s, id, defaultPattern)), &FirstChange{Choice: &after}); err != nil {
				t.Fatal(err)
			}
			got := mustGet(t, s, id).Chapters
			if got[0].Choice() != after || got[1].Choice() != before {
				t.Errorf("%s to %s: split = %s, %s", before, after, got[0].Choice(), got[1].Choice())
			}
			if _, _, err := s.UndoSplit(id); err != nil {
				t.Fatal(err)
			}
			if now := chapterChoices(t, s, id); now != was {
				t.Errorf("%s to %s: undo = %s, want %s", before, after, now, was)
			}
		}
	}
}

func TestBulkSplitRefusesAnUnknownChoice(t *testing.T) {
	s, id, _ := joinedFront(t, Narrate)
	bad := Choice("x")
	if _, err := s.SplitBulk(id, tickedCuts(scan(t, s, id, defaultPattern)), &FirstChange{Choice: &bad}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("SplitBulk = %v", err)
	}
	if got := chapterChoices(t, s, id); got != "nn" {
		t.Errorf("choices = %s", got)
	}
}

func TestUndoLeavesAChoiceMadeAfterTheSplit(t *testing.T) {
	s, id, first := joinedFront(t, Narrate)
	leave := LeaveOut
	if _, err := s.SplitBulk(id, tickedCuts(scan(t, s, id, defaultPattern)), &FirstChange{Choice: &leave}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetChoice(id, []string{first}, TextOnly); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.UndoSplit(id); err != nil {
		t.Fatal(err)
	}
	if got := chapterChoices(t, s, id); got != "tn" {
		t.Errorf("choices = %s", got)
	}
}

// A snapshot written before spec 033 has "excluded" where it now has "choice".
func TestUndoReadsASnapshotFromBefore(t *testing.T) {
	for name, tc := range map[string]struct {
		later Choice
		want  string
	}{"restored": {"", "nn"}, "changed since": {TextOnly, "tn"}} {
		t.Run(name, func(t *testing.T) {
			s, id, first := joinedFront(t, Narrate)
			leave := LeaveOut
			if _, err := s.SplitBulk(id, tickedCuts(scan(t, s, id, defaultPattern)), &FirstChange{Choice: &leave}); err != nil {
				t.Fatal(err)
			}
			plan := filepath.Join(s.dir, id, undoDir, undoPlan)
			data, err := os.ReadFile(plan)
			if err != nil {
				t.Fatal(err)
			}
			var entries []map[string]any
			if err := json.Unmarshal(data, &entries); err != nil {
				t.Fatal(err)
			}
			delete(entries[0], "choice")
			entries[0]["excluded"] = map[string]bool{"from": false, "to": true}
			if err := writeJSON(plan, entries); err != nil {
				t.Fatal(err)
			}
			if tc.later != "" {
				if err := s.SetChoice(id, []string{first}, tc.later); err != nil {
					t.Fatal(err)
				}
			}
			if _, _, err := s.UndoSplit(id); err != nil {
				t.Fatal(err)
			}
			if got := chapterChoices(t, s, id); got != tc.want {
				t.Errorf("choices = %s, want %s", got, tc.want)
			}
		})
	}
}

func TestFrontPagesLetLaterChaptersBeNarrated(t *testing.T) {
	for _, choice := range []Choice{TextOnly, LeaveOut} {
		s := newStore(t)
		m := makeBook(t, s, NewChapter{Title: "Lời tựa", Paragraphs: []RawParagraph{para("Một."), para("Hai.")}})
		first := m.Chapters[0].ID
		if err := s.SetFrontPages(m.ID, []string{first}, choice); err != nil {
			t.Fatal(err)
		}
		if _, err := s.SplitMany(m.ID, first, []int{1}); err != nil {
			t.Fatal(err)
		}
		got := mustGet(t, s, m.ID).Chapters
		if got[0].Choice() != choice || got[1].Choice() != Narrate {
			t.Errorf("%s: split = %s, %s", choice, got[0].Choice(), got[1].Choice())
		}
	}
}

func TestFrontPagesAreOnlyTextOnlyOrLeftOut(t *testing.T) {
	s := newStore(t)
	m := makeBook(t, s, numbered(1, "Chương 1"), numbered(2, "Chương 2"))
	ids := []string{m.Chapters[0].ID}
	if err := s.SetFrontPages(m.ID, ids, Narrate); !errors.Is(err, ErrInvalid) {
		t.Errorf("SetFrontPages = %v", err)
	}
	// A page the author decided on is left as it is.
	if err := s.SetChoice(m.ID, ids, TextOnly); err != nil {
		t.Fatal(err)
	}
	if err := s.SetFrontPages(m.ID, ids, LeaveOut); err != nil {
		t.Fatal(err)
	}
	if got := chapterChoices(t, s, m.ID); got != "tn" {
		t.Errorf("choices = %s", got)
	}
}
