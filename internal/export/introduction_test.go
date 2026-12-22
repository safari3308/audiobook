package export

import (
	"testing"

	"github.com/safari3308/audiobook/internal/book"
)

func TestExportLeavesTheIntroductionOut(t *testing.T) {
	f := newFixture([]string{"Giới thiệu", "Một", "Hai"}, map[int]bool{2: true})
	f.src.Manifest.Chapters[0].Kind = book.KindIntroduction
	for include, want := range map[bool]int{false: 1, true: 2} {
		got := Selected(f.src.Manifest, include)
		if len(got) != want || got[0].Title != "Một" {
			t.Errorf("include=%v: %+v", include, got)
		}
		if r := Check(f.src.Manifest, include, 0); r.Chapters != want {
			t.Errorf("check = %d", r.Chapters)
		}
	}
	export(t, f.src, Options{IncludeExcluded: true})
	if f.reads != 2 {
		t.Fatalf("read %d chapters", f.reads)
	}
}
