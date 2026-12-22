package importer

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	stdhtml "html"
	"io"
	"net/url"
	"path"
	"regexp"
	"strings"

	"golang.org/x/net/html"

	"github.com/safari3308/audiobook/internal/book"
)

// creditsMarker tags the Credits page an Export writes (see export.CreditsMarker); an import skips only it.
const creditsMarker = `name="audiobook:credits-page"`

const (
	maxZipEntries   = 10000
	maxEntryBytes   = 50 << 20
	maxTotalBytes   = 500 << 20
	maxCoverBytes   = 10 << 20
	minChapterRunes = 40
	containerPath   = "META-INF/container.xml"
	mediaTypeNCX    = "application/x-dtbncx+xml"
)

type epubArchive struct {
	files map[string]*zip.File
}

func openEPUB(data []byte) (*epubArchive, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, invalid("the file is not a valid EPUB (zip) archive")
	}
	if len(zr.File) > maxZipEntries {
		return nil, invalid("the EPUB has too many entries")
	}
	var total uint64
	a := &epubArchive{files: make(map[string]*zip.File, len(zr.File))}
	for _, f := range zr.File {
		if f.UncompressedSize64 > maxEntryBytes {
			return nil, invalid("the EPUB contains a file that is too large")
		}
		total += f.UncompressedSize64
		if total > maxTotalBytes {
			return nil, invalid("the EPUB is too large when uncompressed")
		}
		a.files[path.Clean(f.Name)] = f
	}
	return a, nil
}

func (a *epubArchive) read(name string, limit int64) ([]byte, error) {
	f, ok := a.files[path.Clean(name)]
	if !ok {
		return nil, invalid("the EPUB is missing %s", name)
	}
	rc, err := f.Open()
	if err != nil {
		return nil, invalid("cannot read %s in the EPUB", name)
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, limit+1))
	if err != nil {
		return nil, invalid("cannot read %s in the EPUB", name)
	}
	if int64(len(data)) > limit {
		return nil, invalid("%s is too large", name)
	}
	return data, nil
}

type opfPackage struct {
	Metadata struct {
		Titles       []string `xml:"title"`
		Creators     []string `xml:"creator"`
		Contributors []struct {
			ID   string `xml:"id,attr"`
			Role string `xml:"role,attr"` // opf:role (EPUB 2)
			Name string `xml:",chardata"`
		} `xml:"contributor"`
		Publishers   []string `xml:"publisher"`
		Descriptions []string `xml:"description"`
		Metas        []struct {
			Name     string `xml:"name,attr"`
			Content  string `xml:"content,attr"`
			Refines  string `xml:"refines,attr"` // EPUB 3: refines="#id" property="role"
			Property string `xml:"property,attr"`
			Text     string `xml:",chardata"`
		} `xml:"meta"`
	} `xml:"metadata"`
	Manifest struct {
		Items []opfItem `xml:"item"`
	} `xml:"manifest"`
	Spine struct {
		TOC      string `xml:"toc,attr"`
		Itemrefs []struct {
			IDRef string `xml:"idref,attr"`
		} `xml:"itemref"`
	} `xml:"spine"`
}

type opfItem struct {
	ID         string `xml:"id,attr"`
	Href       string `xml:"href,attr"`
	MediaType  string `xml:"media-type,attr"`
	Properties string `xml:"properties,attr"`
}

func importEPUB(data []byte) (book.NewBook, error) {
	a, err := openEPUB(data)
	if err != nil {
		return book.NewBook{}, err
	}
	cont, err := a.read(containerPath, 1<<20)
	if err != nil {
		return book.NewBook{}, err
	}
	var container struct {
		Rootfiles []struct {
			FullPath string `xml:"full-path,attr"`
		} `xml:"rootfiles>rootfile"`
	}
	if err := xml.Unmarshal(cont, &container); err != nil || len(container.Rootfiles) == 0 {
		return book.NewBook{}, invalid("the EPUB has no readable package file")
	}
	opfPath := path.Clean(container.Rootfiles[0].FullPath)
	opfData, err := a.read(opfPath, maxEntryBytes)
	if err != nil {
		return book.NewBook{}, err
	}
	var pkg opfPackage
	if err := xml.Unmarshal(opfData, &pkg); err != nil {
		return book.NewBook{}, invalid("the EPUB package file is malformed")
	}
	opfDir := path.Dir(opfPath)

	items := make(map[string]opfItem, len(pkg.Manifest.Items))
	for _, it := range pkg.Manifest.Items {
		items[it.ID] = it
	}

	nb := book.NewBook{}
	if len(pkg.Metadata.Titles) > 0 {
		nb.Title = strings.TrimSpace(pkg.Metadata.Titles[0])
	}
	if len(pkg.Metadata.Creators) > 0 {
		nb.Author = strings.TrimSpace(strings.Join(nonEmpty(pkg.Metadata.Creators), ", "))
	}
	nb.Contributors, nb.Credits = epubCredits(pkg)
	nb.Cover = epubCover(a, pkg, items, opfDir)

	titles := epubTOC(a, pkg, items, opfDir)

	type doc struct {
		file string
	}
	var spine []doc
	for i, ref := range pkg.Spine.Itemrefs {
		if i >= maxZipEntries {
			break
		}
		it, ok := items[ref.IDRef]
		if !ok || !isHTMLMedia(it.MediaType) {
			continue
		}
		p, ok := resolve(opfDir, it.Href)
		if !ok {
			continue
		}
		spine = append(spine, doc{file: p})
	}

	var cur *book.NewChapter
	seen := map[string]bool{}
	var budget int64 = maxTotalBytes
	for _, d := range spine {
		if seen[d.file] || budget <= 0 {
			continue // a document is read once; repeated itemrefs cannot multiply the work
		}
		seen[d.file] = true
		if f, ok := a.files[path.Clean(d.file)]; ok {
			budget -= int64(f.UncompressedSize64)
		}
		raw, err := a.read(d.file, maxEntryBytes)
		if err != nil {
			continue // a missing spine document must not sink the whole book
		}
		if bytes.Contains(raw, []byte(creditsMarker)) {
			continue // an exported Credits page is metadata (dc:description), not a Chapter
		}
		paras, heading, err := htmlParagraphs(bytes.NewReader(raw))
		if err != nil || len(paras) == 0 {
			continue
		}
		title, hasEntry := titles[d.file]
		runes := 0
		for _, p := range paras {
			runes += len([]rune(p.Text))
		}

		switch {
		case !hasText(paras):
			// A document of scene breaks only is no Chapter; inside one it still separates two scenes.
			if cur != nil && !hasEntry {
				cur.Paragraphs = append(cur.Paragraphs, paras...)
			}
		case hasEntry || (len(titles) == 0 && runes >= minChapterRunes):
			if title == "" {
				title = heading
			}
			if cur != nil {
				nb.Chapters = append(nb.Chapters, *cur)
			}
			cur = &book.NewChapter{Title: title, Paragraphs: paras}
		case cur != nil:
			cur.Paragraphs = append(cur.Paragraphs, paras...)
		case runes >= minChapterRunes:
			cur = &book.NewChapter{Title: heading, Paragraphs: paras}
		}
	}
	if cur != nil {
		nb.Chapters = append(nb.Chapters, *cur)
	}
	if len(nb.Chapters) == 0 {
		return book.NewBook{}, invalid("the EPUB has no readable text")
	}
	return nb, nil
}

func epubCover(a *epubArchive, pkg opfPackage, items map[string]opfItem, opfDir string) *book.Cover {
	var item *opfItem
	for _, m := range pkg.Metadata.Metas {
		if m.Name == "cover" {
			if it, ok := items[m.Content]; ok {
				item = &it
			}
		}
	}
	if item == nil {
		for i := range pkg.Manifest.Items {
			for _, prop := range strings.Fields(pkg.Manifest.Items[i].Properties) {
				if prop == "cover-image" {
					item = &pkg.Manifest.Items[i]
				}
			}
		}
	}
	if item == nil {
		return nil
	}
	ext := map[string]string{"image/jpeg": ".jpg", "image/jpg": ".jpg", "image/png": ".png", "image/gif": ".gif", "image/webp": ".webp"}[strings.ToLower(item.MediaType)]
	p, ok := resolve(opfDir, item.Href)
	if ext == "" || !ok {
		return nil
	}
	data, err := a.read(p, maxCoverBytes)
	if err != nil {
		return nil
	}
	return &book.Cover{Ext: ext, Data: data}
}

// epubTOC maps archive paths of spine documents to their table-of-contents titles.
func epubTOC(a *epubArchive, pkg opfPackage, items map[string]opfItem, opfDir string) map[string]string {
	titles := map[string]string{}
	add := func(base, href, title string) {
		href = strings.SplitN(href, "#", 2)[0]
		if href == "" {
			return
		}
		p, ok := resolve(base, href)
		if !ok {
			return
		}
		if _, seen := titles[p]; !seen {
			titles[p] = strings.TrimSpace(collapseSpaces(title))
		}
	}

	// EPUB 3 navigation document.
	for _, it := range pkg.Manifest.Items {
		if !hasProperty(it.Properties, "nav") {
			continue
		}
		p, ok := resolve(opfDir, it.Href)
		if !ok {
			continue
		}
		raw, err := a.read(p, maxEntryBytes)
		if err != nil {
			continue
		}
		doc, err := html.Parse(bytes.NewReader(raw))
		if err != nil {
			continue
		}
		walkNavLinks(doc, func(href, label string) { add(path.Dir(p), href, label) })
		if len(titles) > 0 {
			return titles
		}
	}

	// EPUB 2 NCX.
	ncx := items[pkg.Spine.TOC]
	if ncx.Href == "" {
		for _, it := range pkg.Manifest.Items {
			if it.MediaType == mediaTypeNCX {
				ncx = it
				break
			}
		}
	}
	if ncx.Href == "" {
		return titles
	}
	p, ok := resolve(opfDir, ncx.Href)
	if !ok {
		return titles
	}
	raw, err := a.read(p, maxEntryBytes)
	if err != nil {
		return titles
	}
	var doc struct {
		Points []ncxPoint `xml:"navMap>navPoint"`
	}
	if xml.Unmarshal(raw, &doc) != nil {
		return titles
	}
	var visit func([]ncxPoint)
	visit = func(points []ncxPoint) {
		for _, np := range points {
			add(path.Dir(p), np.Content.Src, np.Label)
			visit(np.Children)
		}
	}
	visit(doc.Points)
	return titles
}

type ncxPoint struct {
	Label   string `xml:"navLabel>text"`
	Content struct {
		Src string `xml:"src,attr"`
	} `xml:"content"`
	Children []ncxPoint `xml:"navPoint"`
}

// walkNavLinks calls fn for every link inside the first nav element that looks like a table of
// contents (epub:type="toc"), or the first nav when none is marked.
func walkNavLinks(doc *html.Node, fn func(href, label string)) {
	var navs []*html.Node
	var find func(*html.Node)
	find = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "nav" {
			navs = append(navs, n)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			find(c)
		}
	}
	find(doc)
	if len(navs) == 0 {
		return
	}
	chosen := navs[0]
	for _, n := range navs {
		for _, a := range n.Attr {
			if (a.Key == "epub:type" || a.Key == "type") && strings.Contains(a.Val, "toc") {
				chosen = n
			}
		}
	}
	var links func(*html.Node)
	links = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "a" {
			href := ""
			for _, a := range n.Attr {
				if a.Key == "href" {
					href = a.Val
				}
			}
			fn(href, nodeText(n))
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			links(c)
		}
	}
	links(chosen)
}

func nodeText(n *html.Node) string {
	var b strings.Builder
	var rec func(*html.Node)
	rec = func(x *html.Node) {
		if x.Type == html.TextNode {
			b.WriteString(x.Data)
		}
		for c := x.FirstChild; c != nil; c = c.NextSibling {
			rec(c)
		}
	}
	rec(n)
	return b.String()
}

// resolve joins an href found in a document under base and refuses paths that leave the archive.
func resolve(base, href string) (string, bool) {
	if u, err := url.Parse(href); err == nil {
		if u.Scheme != "" || u.Host != "" {
			return "", false
		}
		href = u.Path
	}
	if href == "" {
		return "", false
	}
	if strings.HasPrefix(href, "/") {
		return "", false
	}
	joined := path.Clean(path.Join(base, href))
	if joined == ".." || strings.HasPrefix(joined, "../") || strings.HasPrefix(joined, "/") {
		return "", false
	}
	return joined, true
}

func isHTMLMedia(mt string) bool {
	mt = strings.ToLower(mt)
	return mt == "application/xhtml+xml" || mt == "text/html"
}

func hasProperty(props, want string) bool {
	for _, p := range strings.Fields(props) {
		if p == want {
			return true
		}
	}
	return false
}

func nonEmpty(in []string) []string {
	var out []string
	for _, s := range in {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func collapseSpaces(s string) string { return strings.Join(strings.Fields(s), " ") }

var tagPattern = regexp.MustCompile(`<[^>]*>`)

// epubCredits reads Contributors (dc:contributor with its role, dc:publisher) and Credits (dc:description)
// from the package metadata. Descriptions that carry markup are reduced to plain text.
// elementTag matches an HTML element tag: "<", an optional "/", a letter, then up to ">".
var elementTag = regexp.MustCompile(`</?[A-Za-z][^<>]*>`)

func epubCredits(pkg opfPackage) ([]book.Contributor, string) {
	roleOf := map[string]string{} // EPUB 3 refinements by element id
	for _, m := range pkg.Metadata.Metas {
		if m.Property == "role" && strings.HasPrefix(m.Refines, "#") {
			roleOf[strings.TrimPrefix(m.Refines, "#")] = strings.TrimSpace(m.Text)
		}
	}
	var out []book.Contributor
	for _, c := range pkg.Metadata.Contributors {
		role := strings.TrimSpace(c.Role)
		if role == "" {
			role = roleOf[c.ID]
		}
		out = append(out, book.Contributor{Name: c.Name, Role: role})
	}
	for _, p := range pkg.Metadata.Publishers {
		out = append(out, book.Contributor{Name: p, Role: book.RolePublisher})
	}
	var notes []string
	for _, d := range pkg.Metadata.Descriptions {
		// Strip only real element tags ("<3 by Ann >" is text), keep line breaks, collapse spaces per line.
		text := stdhtml.UnescapeString(elementTag.ReplaceAllString(d, " "))
		var lines []string
		for _, ln := range strings.Split(text, "\n") {
			if f := strings.Join(strings.Fields(ln), " "); f != "" {
				lines = append(lines, f)
			}
		}
		if len(lines) > 0 {
			notes = append(notes, strings.Join(lines, "\n"))
		}
	}
	return out, strings.Join(notes, "\n\n")
}
