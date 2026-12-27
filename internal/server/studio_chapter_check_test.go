package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/safari3308/audiobook/internal/book"
)

var body = strings.Repeat("Gió thổi qua cánh đồng và mưa rơi mãi trên mái nhà cũ. ", 6)

// Each source file misses Chapters in one of the four ways of spec 024.
var joinedSources = map[string]struct {
	text string
	want []string
}{
	"opening pages with the first chapters": {
		"Cánh đồng gió\n\nNhà xuất bản Mẫu, in lần thứ nhất.\n\nChương 1 Lên đường\n\n" + body + "\n\nChương 2 Bến sông\n\n" + body + "\n\nChương 3: Chợ phiên\n\n" + body + "\n\nChương 4: Trở về\n\n" + body,
		[]string{"mau", "Chương 1 Lên đường", "Chương 2 Bến sông", "Chương 3: Chợ phiên", "Chương 4: Trở về"},
	},
	"chapters inside the last one": {
		"Chương 1: Lên đường\n\n" + body + "\n\nChương 2: Bến sông\n\n" + body + "\n\nChương 3 Chợ phiên\n\n" + body + "\n\nChương 4 Trở về\n\n" + body,
		[]string{"Chương 1: Lên đường", "Chương 2: Bến sông", "Chương 3 Chợ phiên", "Chương 4 Trở về"},
	},
	"the whole book in one chapter": {
		"Lời tựa ngắn.\n\nChương 1 Lên đường\n\n" + body + "\n\nChương 2 Bến sông\n\n" + body + "\n\nChương 3 Chợ phiên\n\n" + body,
		[]string{"mau", "Chương 1 Lên đường", "Chương 2 Bến sông", "Chương 3 Chợ phiên"},
	},
	"a heading inside a paragraph": {
		"Chương 1: Lên đường\n\n" + body + "Rồi trời tối. Chương 2: Bến sông. " + body + "\n\nChương 3: Chợ phiên\n\n" + body,
		[]string{"Chương 1: Lên đường", "Chương 2: Bến sông", "Chương 3: Chợ phiên"},
	},
}

func check(t *testing.T, h http.Handler, id string) book.ScanResult {
	t.Helper()
	rec := call(t, h, http.MethodPost, "/api/studio/books/"+id+"/scan", `{"pattern":"^(?:(?:Chương|Chapter)\\s+(\\d+)|Hồi\\s+(\\d+)\\s*(?:[:.\\-–—]\\B|$))"}`)
	var res book.ScanResult
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || rec.Code != 200 {
		t.Fatalf("scan = %d %s", rec.Code, rec.Body)
	}
	return res
}

func splitRequest(res book.ScanResult, extra string) string {
	var cuts []book.ChapterCuts
	for _, c := range res.Chapters {
		cc := book.ChapterCuts{Chapter: c.ID}
		for _, m := range c.Matches {
			if m.Ticked {
				cc.Cuts = append(cc.Cuts, book.Cut{Paragraph: m.Paragraph, Offset: m.Offset, HeadingEnd: m.HeadingEnd, Text: m.Text})
			}
		}
		if len(cc.Cuts) > 0 {
			cuts = append(cuts, cc)
		}
	}
	data, _ := json.Marshal(cuts)
	return fmt.Sprintf(`{"cuts":%s%s}`, data, extra)
}

func TestChapterCheckRepairsEveryMissedCase(t *testing.T) {
	for name, c := range joinedSources {
		t.Run(name, func(t *testing.T) {
			h, store := studioHandler(t)
			rec := upload(t, h, "mau.txt", c.text)
			var sum bookSummary
			_ = json.Unmarshal(rec.Body.Bytes(), &sum)
			removeIntroduction(t, h, sum.ID)
			if rec = call(t, h, http.MethodPost, "/api/studio/books/"+sum.ID+"/split-bulk", splitRequest(check(t, h, sum.ID), "")); rec.Code != 200 {
				t.Fatalf("split = %d %s", rec.Code, rec.Body)
			}
			m, _ := store.Get(sum.ID)
			var got []string
			for _, cm := range m.Chapters {
				got = append(got, cm.Title)
			}
			if strings.Join(got, "|") != strings.Join(c.want, "|") {
				t.Fatalf("chapters = %q", got)
			}
			for _, left := range check(t, h, sum.ID).Chapters {
				for _, m := range left.Matches {
					if m.Ticked {
						t.Fatalf("still offered: %+v", m)
					}
				}
			}
		})
	}
}

func TestSplitAtExactPlaces(t *testing.T) {
	h, store := studioHandler(t)
	rec := upload(t, h, "mau.txt", joinedSources["opening pages with the first chapters"].text)
	var sum bookSummary
	_ = json.Unmarshal(rec.Body.Bytes(), &sum)
	removeIntroduction(t, h, sum.ID)
	base := "/api/studio/books/" + sum.ID
	before, _ := store.Get(sum.ID)
	res := check(t, h, sum.ID)

	// The text of one place changed since the search: nothing at all is cut.
	first, second := res.Chapters[0].Matches[0], before.Chapters[0].ID
	if err := editParagraph(store, sum.ID, second, first.Paragraph, "Đã đổi"); err != nil {
		t.Fatal(err)
	}
	if rec = call(t, h, http.MethodPost, base+"/split-bulk", splitRequest(res, "")); rec.Code != 409 || !strings.Contains(rec.Body.String(), "search again") {
		t.Fatalf("changed text = %d %s", rec.Code, rec.Body)
	}
	if m, _ := store.Get(sum.ID); len(m.Chapters) != len(before.Chapters) || store.HasUndo(sum.ID) {
		t.Fatal("a refused split changed the book")
	}
	if err := editParagraph(store, sum.ID, second, first.Paragraph, "Chương 1 Lên đường"); err != nil {
		t.Fatal(err)
	}
	if rec = call(t, h, http.MethodPost, base+"/split-bulk", splitRequest(res, `,"first":{"title":"Phần mở đầu","choice":"leaveOut"}`)); rec.Code != 200 {
		t.Fatalf("split = %d %s", rec.Code, rec.Body)
	}
	if m, _ := store.Get(sum.ID); m.Chapters[0].Title != "Phần mở đầu" || !m.Chapters[0].Excluded || m.Chapters[1].Excluded {
		t.Fatalf("chapters = %+v", m.Chapters)
	}
	if rec = call(t, h, http.MethodPost, base+"/split-bulk/undo", ""); rec.Code != 200 {
		t.Fatalf("undo = %d %s", rec.Code, rec.Body)
	}
	if m, _ := store.Get(sum.ID); m.Chapters[0] != before.Chapters[0] || len(m.Chapters) != len(before.Chapters) {
		t.Fatalf("after undo = %+v", m.Chapters)
	}
}
