// Package export builds an EPUB 3 file from a Book (ADR-0007). It is one-way: nothing is written back.
package export

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"path"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/text"
)

// ErrNothingToExport is returned when no Chapter would be in the file.
var ErrNothingToExport = errors.New("no chapters to export")

// CreditsMarker names the meta element in the Credits page an Export writes. The importer skips only
// pages that carry it, so a third-party book's own credits section is never dropped.
const CreditsMarker = "audiobook:credits-page"

// NavGroup is how many Chapters share one range in the navigation, so a Book with thousands of
// Chapters keeps a table of contents a reader can open.
const NavGroup = 100

// Source is what an Export reads. Chapter is called once per exported Chapter, in order, so memory stays
// flat however many Chapters there are.
type Source struct {
	Manifest book.Manifest
	// Cover returns the Cover image bytes and its extension (".jpg"), or ok=false when there is none.
	Cover   func() (data []byte, ext string, ok bool, err error)
	Chapter func(id string) (book.ChapterContent, error)
}

// Options control an Export.
type Options struct {
	// IncludeExcluded also exports Chapters set to Leave out (such as an imported index).
	IncludeExcluded bool
	// Now stamps dcterms:modified; time.Now when nil.
	Now func() time.Time
}

// Selected lists the Chapters an Export contains, in Book order: Narrate and Text only, and with
// includeExcluded also Leave out. The Introduction is never one of them: the file has its own Credits page.
func Selected(m book.Manifest, includeExcluded bool) []book.ChapterMeta {
	out := make([]book.ChapterMeta, 0, len(m.Chapters))
	for _, c := range m.Chapters {
		if c.Kind != book.KindIntroduction && (includeExcluded || c.Choice() != book.LeaveOut) {
			out = append(out, c)
		}
	}
	return out
}

// Warning codes. Export warns and never blocks (ADR-0007).
const (
	WarnStaleAudio       = "stale-audio"
	WarnCreatedWithTitle = "created-with-title"
)

// Warning is something the author should look at before exporting.
type Warning struct {
	Code  string `json:"code"`
	Count int    `json:"count,omitempty"`
}

// Report is what an Export would contain.
type Report struct {
	// IncludeExcluded echoes the request so a client can tell which answer it holds.
	IncludeExcluded bool      `json:"includeExcluded"`
	Chapters        int       `json:"chapters"`
	Warnings        []Warning `json:"warnings"`
}

// Check summarises an Export. staleAudio is how many of the selected Chapters have audio older than
// their text; pass 0 when narration is not available.
func Check(m book.Manifest, includeExcluded bool, staleAudio int) Report {
	r := Report{IncludeExcluded: includeExcluded, Chapters: len(Selected(m, includeExcluded)), Warnings: []Warning{}}
	if staleAudio > 0 {
		r.Warnings = append(r.Warnings, Warning{Code: WarnStaleAudio, Count: staleAudio})
	}
	if strings.Contains(strings.ToLower(m.Title), "created with") {
		r.Warnings = append(r.Warnings, Warning{Code: WarnCreatedWithTitle})
	}
	return r
}

var mediaTypes = map[string]string{".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".png": "image/png", ".gif": "image/gif", ".webp": "image/webp"}

const (
	containerXML = `<?xml version="1.0" encoding="UTF-8"?>
<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
<rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles>
</container>`
	styleCSS = `body{line-height:1.5;margin:1em}h1{font-size:1.4em;margin:1em 0}h2{font-size:1.15em}p{margin:.6em 0;text-indent:0}blockquote{margin:.6em 1.5em}hr{width:30%;margin:1.5em auto}.credits p{white-space:pre-wrap}`
)

// Write streams the EPUB to w. It reads one Chapter at a time.
func Write(w io.Writer, src Source, opt Options) error {
	m := src.Manifest
	chapters := Selected(m, opt.IncludeExcluded)
	if len(chapters) == 0 {
		return ErrNothingToExport
	}
	for i := range chapters {
		if strings.TrimSpace(chapters[i].Title) == "" {
			chapters[i].Title = fmt.Sprintf("%s %d", chapterWord(m.Language), i+1) // a link needs text
		}
	}
	if strings.TrimSpace(m.Title) == "" {
		m.Title = "Untitled"
	}
	now := time.Now
	if opt.Now != nil {
		now = opt.Now
	}
	zw := zip.NewWriter(w)

	// The mimetype entry comes first and is stored, so a reader can recognise the file by its bytes.
	mime := []byte("application/epub+zip")
	mw, err := zw.CreateRaw(&zip.FileHeader{
		Name: "mimetype", Method: zip.Store, CRC32: crc32.ChecksumIEEE(mime),
		CompressedSize64: uint64(len(mime)), UncompressedSize64: uint64(len(mime)),
	})
	if err != nil {
		return err
	}
	if _, err := mw.Write(mime); err != nil {
		return err
	}

	put := func(name string, data []byte) error {
		f, err := zw.Create(name)
		if err != nil {
			return err
		}
		_, err = f.Write(data)
		return err
	}
	if err := put("META-INF/container.xml", []byte(containerXML)); err != nil {
		return err
	}

	var cover struct {
		name, mediaType string
	}
	if src.Cover != nil {
		data, ext, ok, err := src.Cover()
		if err != nil {
			return err
		}
		if mt := mediaTypes[strings.ToLower(ext)]; ok && mt != "" {
			cover.name, cover.mediaType = "cover"+strings.ToLower(ext), mt
			if err := put("OEBPS/images/"+cover.name, data); err != nil {
				return err
			}
		}
	}

	hasCredits := strings.TrimSpace(m.Credits) != ""
	if err := put("OEBPS/style.css", []byte(styleCSS)); err != nil {
		return err
	}
	if hasCredits {
		if err := put("OEBPS/credits.xhtml", creditsPage(m)); err != nil {
			return err
		}
	}
	if err := put("OEBPS/nav.xhtml", navPage(m, chapters, hasCredits)); err != nil {
		return err
	}
	if err := put("OEBPS/content.opf", packageFile(m, chapters, hasCredits, cover.name, cover.mediaType, now())); err != nil {
		return err
	}
	for i, c := range chapters {
		content, err := src.Chapter(c.ID)
		if err != nil {
			return fmt.Errorf("export chapter %q: %w", c.Title, err)
		}
		if err := put("OEBPS/"+chapterFile(i), chapterPage(m, c, content)); err != nil {
			return err
		}
	}
	return zw.Close()
}

func chapterFile(i int) string { return fmt.Sprintf("chapters/c%05d.xhtml", i+1) }

// esc makes text safe for XML 1.0: control characters that cannot appear are dropped, the rest escaped.
func esc(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '\t' || r == '\n' || r == '\r':
			return r
		case r < 0x20 || r == 0x7f || r == 0xfffe || r == 0xffff || unicode.Is(unicode.Cs, r):
			return -1
		}
		return r
	}, s)
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func page(lang, title, cssPath, body string) []byte {
	return []byte(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE html>
<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops" lang="` + esc(lang) + `" xml:lang="` + esc(lang) + `">
<head><meta charset="utf-8"/><title>` + esc(title) + `</title><link rel="stylesheet" type="text/css" href="` + cssPath + `"/></head>
<body>
` + body + `</body>
</html>
`)
}

func chapterPage(m book.Manifest, c book.ChapterMeta, content book.ChapterContent) []byte {
	var b strings.Builder
	b.WriteString("<h1>" + esc(c.Title) + "</h1>\n")
	quoted := false
	// Quoted paragraphs that follow each other are one quote.
	quote := func(on bool) {
		if on == quoted {
			return
		}
		quoted = on
		if on {
			b.WriteString("<blockquote>\n")
		} else {
			b.WriteString("</blockquote>\n")
		}
	}
	// The first paragraph with words; a scene break before it is not one.
	opening := slices.IndexFunc(content.Paragraphs, func(p book.Paragraph) bool { return p.Kind != book.KindBreak })
	for i, p := range content.Paragraphs {
		if p.Kind == book.KindBreak {
			quote(false)
			b.WriteString("<hr/>\n")
			continue
		}
		text, marks := p.Marked()
		if i == opening && p.Kind == book.KindHeading && strings.TrimSpace(text) == strings.TrimSpace(c.Title) {
			continue // the page title already says it
		}
		if strings.TrimSpace(text) == "" {
			continue
		}
		quote(p.Kind == book.KindQuote)
		tag := "p"
		if p.Kind == book.KindHeading {
			tag, marks = "h2", nil
		}
		b.WriteString("<" + tag + ">" + inline(text, marks) + "</" + tag + ">\n")
	}
	quote(false)
	return page(m.Language, c.Title, "../style.css", b.String())
}

// inline writes a paragraph's text with its formatting. Every piece of text is escaped: the elements come from the
// marks alone.
func inline(s string, marks []book.Mark) string {
	if len(marks) == 0 {
		return esc(s)
	}
	runes := []rune(s)
	bold, italic, lineBreak := make([]bool, len(runes)), make([]bool, len(runes)), make([]bool, len(runes))
	for _, m := range marks {
		switch {
		case m.T == text.MarkBreak && m.S >= 0 && m.S < len(runes):
			lineBreak[m.S] = true
		case (m.T == text.MarkBold || m.T == text.MarkItalic) && m.S >= 0 && m.E <= len(runes):
			for i := m.S; i < m.E; i++ {
				bold[i] = bold[i] || m.T == text.MarkBold
				italic[i] = italic[i] || m.T == text.MarkItalic
			}
		}
	}
	var b strings.Builder
	for from := 0; from < len(runes); {
		to := from + 1
		for to < len(runes) && bold[to] == bold[from] && italic[to] == italic[from] {
			to++
		}
		var piece strings.Builder
		last := from
		for i := from; i < to; i++ {
			if lineBreak[i] {
				piece.WriteString(esc(string(runes[last:i])) + "<br/>")
				last = i + 1 // the break stands for its space
			}
		}
		piece.WriteString(esc(string(runes[last:to])))
		out := piece.String()
		if italic[from] {
			out = "<em>" + out + "</em>"
		}
		if bold[from] {
			out = "<strong>" + out + "</strong>"
		}
		b.WriteString(out)
		from = to
	}
	return b.String()
}

func chapterWord(lang string) string {
	if lang == "vi" {
		return "Chương"
	}
	return "Chapter"
}

func creditsLabel(lang string) string {
	if lang == "vi" {
		return "Ghi công"
	}
	return "Credits"
}

func creditsPage(m book.Manifest) []byte {
	var b strings.Builder
	b.WriteString("<section epub:type=\"credits\" class=\"credits\">\n<h1>" + esc(creditsLabel(m.Language)) + "</h1>\n")
	for _, para := range strings.Split(strings.TrimSpace(m.Credits), "\n") {
		if strings.TrimSpace(para) != "" {
			b.WriteString("<p>" + esc(strings.TrimSpace(para)) + "</p>\n")
		}
	}
	b.WriteString("</section>\n")
	return []byte(strings.Replace(string(page(m.Language, creditsLabel(m.Language), "style.css", b.String())), "<head>", "<head><meta name=\""+CreditsMarker+"\" content=\"1\"/>", 1))
}

// navPage builds the table of contents from the exported Chapters. More than NavGroup Chapters are
// grouped in ranges ("1–100") so the list stays usable.
func navPage(m book.Manifest, chapters []book.ChapterMeta, hasCredits bool) []byte {
	var b strings.Builder
	b.WriteString("<nav epub:type=\"toc\" id=\"toc\">\n<h1>" + esc(m.Title) + "</h1>\n<ol>\n")
	if hasCredits {
		b.WriteString("<li><a href=\"credits.xhtml\">" + esc(creditsLabel(m.Language)) + "</a></li>\n")
	}
	item := func(i int) string {
		return "<li><a href=\"" + chapterFile(i) + "\">" + esc(chapters[i].Title) + "</a></li>\n"
	}
	if len(chapters) <= NavGroup {
		for i := range chapters {
			b.WriteString(item(i))
		}
	} else {
		for start := 0; start < len(chapters); start += NavGroup {
			end := min(start+NavGroup, len(chapters))
			// A heading-only entry (span, not a link): it must not give the first Chapter's file a second title.
			fmt.Fprintf(&b, "<li><span>%d–%d</span>\n<ol>\n", start+1, end)
			for i := start; i < end; i++ {
				b.WriteString(item(i))
			}
			b.WriteString("</ol></li>\n")
		}
	}
	b.WriteString("</ol>\n</nav>\n")
	return page(m.Language, m.Title, "style.css", b.String())
}

func packageFile(m book.Manifest, chapters []book.ChapterMeta, hasCredits bool, coverName, coverType string, modified time.Time) []byte {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="uid" xml:lang="` + esc(m.Language) + `">
<metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
`)
	b.WriteString("<dc:identifier id=\"uid\">urn:audiobook:" + esc(m.ID) + "</dc:identifier>\n")
	b.WriteString("<dc:title>" + esc(m.Title) + "</dc:title>\n")
	b.WriteString("<dc:language>" + esc(m.Language) + "</dc:language>\n")
	if strings.TrimSpace(m.Author) != "" {
		b.WriteString("<dc:creator>" + esc(m.Author) + "</dc:creator>\n")
	}
	if c := strings.TrimSpace(m.Credits); c != "" {
		b.WriteString("<dc:description>" + esc(c) + "</dc:description>\n") // so an import can fill Credits again
	}
	for i, c := range m.Contributors {
		id := fmt.Sprintf("contrib%d", i+1)
		b.WriteString("<dc:contributor id=\"" + id + "\">" + esc(c.Name) + "</dc:contributor>\n")
		b.WriteString("<meta refines=\"#" + id + "\" property=\"role\" scheme=\"marc:relators\">" + esc(c.Role) + "</meta>\n")
	}
	b.WriteString("<meta property=\"dcterms:modified\">" + modified.UTC().Format("2006-01-02T15:04:05Z") + "</meta>\n")
	if coverName != "" {
		b.WriteString("<meta name=\"cover\" content=\"cover-image\"/>\n")
	}
	b.WriteString("</metadata>\n<manifest>\n")
	b.WriteString("<item id=\"nav\" href=\"nav.xhtml\" media-type=\"application/xhtml+xml\" properties=\"nav\"/>\n")
	b.WriteString("<item id=\"css\" href=\"style.css\" media-type=\"text/css\"/>\n")
	if coverName != "" {
		b.WriteString("<item id=\"cover-image\" href=\"" + path.Join("images", coverName) + "\" media-type=\"" + coverType + "\" properties=\"cover-image\"/>\n")
	}
	if hasCredits {
		b.WriteString("<item id=\"credits\" href=\"credits.xhtml\" media-type=\"application/xhtml+xml\"/>\n")
	}
	for i := range chapters {
		fmt.Fprintf(&b, "<item id=\"c%05d\" href=\"%s\" media-type=\"application/xhtml+xml\"/>\n", i+1, chapterFile(i))
	}
	b.WriteString("</manifest>\n<spine>\n")
	if hasCredits {
		b.WriteString("<itemref idref=\"credits\"/>\n")
	}
	for i := range chapters {
		fmt.Fprintf(&b, "<itemref idref=\"c%05d\"/>\n", i+1)
	}
	b.WriteString("</spine>\n</package>\n")
	return []byte(b.String())
}
