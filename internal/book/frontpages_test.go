package book

import (
	"fmt"
	"strings"
	"testing"
)

func contentsPage(n int) []RawParagraph {
	ps := []RawParagraph{heading("Mục lục")}
	for i := 1; i <= n; i++ {
		ps = append(ps, para(fmt.Sprintf("Chương %d: Đường xa", i)))
	}
	return ps
}

func page(title string, ps ...string) NewChapter {
	c := NewChapter{Title: title}
	for _, p := range ps {
		c.Paragraphs = append(c.Paragraphs, para(p))
	}
	return c
}

func details(f FrontPages) string {
	var out []string
	for _, d := range f.Details {
		v := d.Field + "=" + d.Value
		if d.Flagged {
			v += "!"
		}
		out = append(out, v)
	}
	return strings.Join(out, "; ")
}

func kinds(f FrontPages, m Manifest) string {
	var out []string
	for _, p := range f.Pages {
		for _, c := range m.Chapters {
			if c.ID == p.ID {
				out = append(out, c.Title+":"+p.Kind)
			}
		}
	}
	return strings.Join(out, " ")
}

func TestFrontPagesOfAConvertedFile(t *testing.T) {
	s := newStore(t)
	info := page("Thông tin",
		"Tên truyện: Đường Về Quê.", "Tác giả: Nguyễn Văn Mẫu", "Dịch: Lê Thị Thử", "Biên tập : Trần B.",
		"Nguồn: https://example.com/truyen", "Liên hệ Zalo 0900 000 000 để mua bản đẹp", "Facebook: example.com/nhom")
	m := makeBook(t, s,
		NewChapter{Title: "Mục lục", Paragraphs: contentsPage(12)},
		info,
		page("Lời nói đầu", "Lời nói đầu.", "Tôi viết cuốn này trong một mùa mưa."),
		numbered(1, "Chương 1: Lên đường"),
		page("Phụ lục", "Tác giả: Người Khác", "Dịch: Ai Đó"),
	)
	f := scan(t, s, m.ID, defaultPattern).Front
	if got := kinds(f, m); got != "Mục lục:contents Thông tin:information" {
		t.Fatalf("pages = %q", got)
	}
	want := "title=Đường Về Quê; author=Nguyễn Văn Mẫu; translator=Lê Thị Thử; editor=Trần B.; source=https://example.com/truyen!"
	if got := details(f); got != want {
		t.Fatalf("details = %q", got)
	}
	ads := f.Pages[1].Ads
	if len(ads) != 2 || !strings.Contains(ads[0], "Zalo") || !strings.Contains(ads[1], "Facebook") {
		t.Fatalf("ads = %q", ads)
	}
}

func TestFrontPagesLeaveStoryTextAlone(t *testing.T) {
	long := strings.Repeat("Trời mưa suốt đêm và sáng hôm sau cả làng vẫn còn ngập trong nước. ", 60)
	cases := map[string]NewChapter{
		"a foreword":               page("Lời nói đầu", "Lời nói đầu.", "Tác phẩm này là của một người bạn."),
		"a prologue":               page("Mở đầu", "Đêm ấy không ai ngủ được."),
		"one labelled line":        page("Đề từ", "Tác giả: Nguyễn Văn Mẫu"),
		"sentences, not labels":    page("Kể", "Dịch giả đã về quê từ lâu.", "Tác giả của bức thư là ai.", "Dịch bệnh lan khắp làng: người ta đóng cửa.", "Dịch: "+strings.Repeat("rất dài ", 30)),
		"a page with a long story": page("Thông tin", "Tác giả: A", "Dịch: B", long),
		"a short contents list":    {Title: "Mục lục", Paragraphs: contentsPage(9)},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			s := newStore(t)
			m := makeBook(t, s, c, numbered(10, "Chương 10: Lên đường"))
			f := scan(t, s, m.ID, defaultPattern).Front
			if len(f.Pages) != 0 {
				t.Fatalf("proposed: %+v", f.Pages)
			}
		})
	}
}

func TestFrontPagesStopAtTheFirstNumberedChapter(t *testing.T) {
	s := newStore(t)
	// The first chapter opens with a numbered heading although its title has none.
	m := makeBook(t, s,
		NewChapter{Title: "Sách mẫu", Paragraphs: []RawParagraph{heading("Chương 1"), para("Tác giả: A"), para("Dịch: B")}},
		page("Sau", "Tác giả: C", "Dịch: D"))
	if f := scan(t, s, m.ID, defaultPattern).Front; len(f.Pages)+len(f.Details) != 0 {
		t.Fatalf("front = %+v", f)
	}
	// Only the first five pages are read.
	var pages []NewChapter
	for i := range 7 {
		pages = append(pages, page(fmt.Sprintf("Trang %c", 'A'+i), "Tác giả: A", "Dịch: B"))
	}
	m = makeBook(t, s, pages...)
	if f := scan(t, s, m.ID, defaultPattern).Front; len(f.Pages) != maxFrontPages {
		t.Fatalf("pages = %d", len(f.Pages))
	}
	// A book of one chapter is never proposed: nothing would be left.
	m = makeBook(t, s, page("Một", "Tác giả: A", "Dịch: B"))
	if f := scan(t, s, m.ID, defaultPattern).Front; len(f.Pages) != 0 || len(f.Details) != 2 {
		t.Fatalf("front = %+v", f)
	}
}

func TestFrontPagesBeforeAHeadingThatWillBeSplitOff(t *testing.T) {
	s := newStore(t)
	// The front page sits inside the first real chapter: it is left to the split, and only what stands before the
	// heading is read.
	m := makeBook(t, s,
		page("Sách mẫu", "Tác giả: A", "Dịch: B", "Chương 1 Lên đường", story, "Chương 2 Bến sông", "Nguồn: C", story),
		numbered(3, "Chương 3: Đêm"))
	f := scan(t, s, m.ID, defaultPattern).Front
	if len(f.Pages) != 0 || details(f) != "author=A; translator=B" {
		t.Fatalf("front = %+v", f)
	}
}

func TestAdvertising(t *testing.T) {
	for _, line := range []string{
		"Xem thêm tại www.example.com", "Truyện đăng ở example.vn", "Gọi 090-000-0000", "+84 900 000 000", "Zalo nhóm đọc", "Follow us on Facebook",
		"Bản đẹp để bán", "Liên hệ người dịch", "Buy the book", "mail: ai@example",
	} {
		if !advertises(line) {
			t.Errorf("not flagged: %q", line)
		}
	}
	for _, line := range []string{"Tác giả: Nguyễn Văn Mẫu", "Dịch: Lê Bảo Buyên", "Xuất bản năm 2004, tái bản 2019."} {
		if advertises(line) {
			t.Errorf("flagged wrongly: %q", line)
		}
	}
}
