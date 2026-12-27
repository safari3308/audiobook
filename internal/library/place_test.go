package library

import "testing"

func TestManifestPlaceAt(t *testing.T) {
	m := Manifest{Chapters: []ChapterRef{
		{ID: "c1", Title: "One", DurationSeconds: 90, Parts: []PartRef{{Index: 1, DurationSeconds: 50}, {Index: 2, DurationSeconds: 40}}},
		{ID: "c2", Title: "Two", DurationSeconds: 60, Parts: []PartRef{{Index: 1, DurationSeconds: 60}}},
		{ID: "c3", Title: "Empty"},
	}}
	cases := map[string]struct {
		chapter           string
		part              int
		offset            float64
		inChapter, inBook float64
		number            int
	}{
		"second chapter":         {"c2", 1, 30, 30, 120, 2},
		"second part":            {"c1", 2, 10, 60, 60, 1},
		"clamped to the part":    {"c1", 1, 500, 50, 50, 1},
		"negative offset":        {"c1", 2, -3, 50, 50, 1},
		"gone part is the first": {"c1", 9, 20, 20, 20, 1},
		"chapter without parts":  {"c3", 1, 5, 0, 150, 3},
	}
	for name, c := range cases {
		got, ok := m.PlaceAt(c.chapter, c.part, c.offset)
		if !ok || got.ChapterSeconds != c.inChapter || got.BookSeconds != c.inBook || got.ChapterNumber != c.number {
			t.Errorf("%s = %+v %v", name, got, ok)
		}
	}
	if got, _ := m.PlaceAt("c2", 1, 0); got.ChapterTitle != "Two" || got.ChapterDurationSeconds != 60 {
		t.Errorf("fields = %+v", got)
	}
	if _, ok := m.PlaceAt("gone", 1, 0); ok {
		t.Error("found a Chapter that is gone")
	}
}
