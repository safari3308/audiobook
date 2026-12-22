package importer

import (
	"strings"
	"testing"

	"github.com/safari3308/audiobook/internal/book"
)

// The labelled lines of a converted file stay readable after the importer has joined them.
func TestFrontPagesAfterImportingTextWithConsecutiveLines(t *testing.T) {
	src := "Thông tin\n\nTên truyện: Đường Xa\nTác giả: Hoa\nDịch: Tâm\nBiên tập: Lan\n\nChương 1: Lên đường\n\nTrời sáng.\n"
	nb, err := importTXT([]byte(src), "duong-xa")
	if err != nil {
		t.Fatal(err)
	}
	checkFrontDetails(t, nb)
}

func TestFrontPagesAfterImportingEPUBLineBreaks(t *testing.T) {
	opf := `<?xml version="1.0"?><package xmlns="http://www.idpf.org/2007/opf" version="3.0"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>Đường Xa</dc:title></metadata>
<manifest><item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/><item id="a" href="a.xhtml" media-type="application/xhtml+xml"/><item id="b" href="b.xhtml" media-type="application/xhtml+xml"/></manifest>
<spine><itemref idref="a"/><itemref idref="b"/></spine></package>`
	nb, err := Import("duong-xa.epub", makeZip(t, []zipFile{
		{"mimetype", "application/epub+zip"},
		{"META-INF/container.xml", containerXML},
		{"OEBPS/content.opf", opf},
		{"OEBPS/nav.xhtml", `<html xmlns:epub="http://www.idpf.org/2007/ops"><body><nav epub:type="toc"><ol><li><a href="a.xhtml">Thông tin</a></li><li><a href="b.xhtml">Chương 1: Lên đường</a></li></ol></nav></body></html>`},
		{"OEBPS/a.xhtml", xhtml("<p>Tên truyện: Đường Xa<br/>Tác giả: Hoa<br/>Dịch: Tâm<br/>Biên tập: Lan</p>")},
		{"OEBPS/b.xhtml", xhtml("<h1>Chương 1: Lên đường</h1><p>Trời sáng.</p>")},
	}))
	if err != nil {
		t.Fatal(err)
	}
	checkFrontDetails(t, nb)
}

func checkFrontDetails(t *testing.T, nb book.NewBook) {
	t.Helper()
	s, err := book.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m, err := s.Create(nb)
	if err != nil {
		t.Fatal(err)
	}
	res, err := s.Scan(t.Context(), m.ID, `(?:chương|chapter)\s*(\d+)`)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, d := range res.Front.Details {
		got = append(got, d.Field+"="+d.Value)
	}
	if strings.Join(got, "; ") != "title=Đường Xa; author=Hoa; translator=Tâm; editor=Lan" || len(res.Front.Pages) != 1 {
		t.Fatalf("details = %q, pages = %+v", got, res.Front.Pages)
	}
}
