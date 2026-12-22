package book

import (
	"strings"
	"testing"
)

// The importer joins the lines of one paragraph, so several labels can stand in it.
func TestFrontPagesReadEveryLabelOfAParagraph(t *testing.T) {
	cases := map[string]struct {
		paragraph, want string
	}{
		"lines joined by the importer":  {"Tác giả: Hoa Mai Dịch giả: Tâm An Biên tập: Lan", "author=Hoa Mai; translator=Tâm An; editor=Lan"},
		"a title first":                 {"Tên truyện: Đường Xa Tác giả: Hoa Dịch: Tâm Biên tập: Lan", "title=Đường Xa; author=Hoa; translator=Tâm; editor=Lan"},
		"bars":                          {"Tác giả: Thổ Đậu | Dịch giả: AB", "author=Thổ Đậu; translator=AB"},
		"dashes":                        {"Tác giả: Thổ Đậu - Dịch giả: AB – Biên tập: Lan", "author=Thổ Đậu; translator=AB; editor=Lan"},
		"another spelling":              {"Tác Giả : Thổ Đậu\u00a0Dịch Giả\u00a0: AB", "author=Thổ Đậu; translator=AB"},
		"brackets":                      {"[Tác giả: Hoa (bút danh)] [Dịch: Tâm]", "author=Hoa (bút danh); translator=Tâm"},
		"a label that proposes nothing": {"Tác giả: Hoa Thể loại: Kiếm hiệp Nhóm dịch: Sao Dịch: Tâm", "author=Hoa; translator=Tâm"},
		"advertising after a separator": {"Tác giả: Hoa - Đọc tại www.example.com | Dịch: Tâm", "author=Hoa; translator=Tâm"},
		"advertising glued to a value":  {"Tác giả: Hoa Đọc tại www.example.com Dịch: Tâm", "author=Hoa Đọc tại www.example.com!; translator=Tâm"},
		"advertising before the labels": {"Tải tại example.com | Tác giả: Hoa | Dịch: Tâm", "author=Hoa; translator=Tâm"},
		"a label without its colon":     {"Tác giả: Hoa Dịch giả Tâm\nBiên tập: Lan", "author=Hoa Dịch giả Tâm?; editor=Lan"},
		"an unknown label":              {"Tác giả: Hoa Hiệu đính: Tâm Biên tập: Lan", "author=Hoa Hiệu đính: Tâm?; editor=Lan"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			s := newStore(t)
			m := makeBook(t, s, page("Thông tin", c.paragraph), numbered(1, "Chương 1: Lên đường"))
			f := scan(t, s, m.ID, defaultPattern).Front
			var got []string
			for _, d := range f.Details {
				v := d.Field + "=" + d.Value
				if d.Flagged {
					v += "!"
				}
				if d.Mixed {
					v += "?"
				}
				got = append(got, v)
			}
			if strings.Join(got, "; ") != c.want {
				t.Fatalf("details = %q", strings.Join(got, "; "))
			}
			// Two labels in one paragraph make an information page.
			if kinds(f, m) != "Thông tin:information" || f.Pages[0].Prose {
				t.Fatalf("pages = %+v", f.Pages)
			}
			if strings.HasPrefix(name, "advertising after") || strings.HasPrefix(name, "advertising before") {
				if len(f.Pages[0].Ads) != 1 || !strings.Contains(f.Pages[0].Ads[0], "example.com") {
					t.Fatalf("ads = %q", f.Pages[0].Ads)
				}
			}
		})
	}
}

func TestStorySentencesGiveNoDetails(t *testing.T) {
	for _, line := range []string{
		"Ông gật đầu rồi đọc to tấm biển, nguồn: suối trong sau núi.",
		"Nó bảo tên tác giả: không ai nhớ nữa.",
		"Anh ta hỏi về bản chuyển dịch: chẳng ai đáp.",
		"Subtitle: the long road",
	} {
		s := newStore(t)
		m := makeBook(t, s, page("Kể", line), numbered(1, "Chương 1: Lên đường"))
		if f := scan(t, s, m.ID, defaultPattern).Front; len(f.Details) != 0 {
			t.Fatalf("%q gave %q", line, details(f))
		}
	}
}

func TestAPageWithProseBesidesItsLabelsIsNotTicked(t *testing.T) {
	foreword := strings.Repeat("Tôi dịch cuốn này trong một mùa mưa dài. ", 10)
	for name, c := range map[string]struct {
		text  string
		prose bool
	}{
		"a foreword":              {foreword, true},
		"a few advertising lines": {"Liên hệ Zalo 0900 000 000 để mua bản đẹp. " + strings.Repeat("www.example.com ", 30), false},
	} {
		t.Run(name, func(t *testing.T) {
			s := newStore(t)
			m := makeBook(t, s, page("Lời người dịch", "Tác giả: Hoa", "Dịch: Tâm", c.text), numbered(1, "Chương 1: Lên đường"))
			f := scan(t, s, m.ID, defaultPattern).Front
			if len(f.Pages) != 1 || f.Pages[0].Prose != c.prose {
				t.Fatalf("pages = %+v", f.Pages)
			}
		})
	}
}
