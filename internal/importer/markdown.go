package importer

import (
	"bytes"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/safari3308/audiobook/internal/book"
)

var (
	mdHeading   = regexp.MustCompile(`^(#{1,6})\s+(.*?)\s*#*\s*$`)
	mdImage     = regexp.MustCompile(`!\[[^\]]*\]\([^)]*\)`)
	mdLink      = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
	mdStrong    = regexp.MustCompile("(\\*\\*|__|~~|`)")
	mdOpenEm    = regexp.MustCompile(`(^|[\s(\[])[*_]+(\S)`)
	mdCloseEm   = regexp.MustCompile(`(\S)[*_]+($|[\s).,;:!?\]])`)
	mdHTMLTag   = regexp.MustCompile(`</?[A-Za-z][^>]*>`)
	mdSetext1   = regexp.MustCompile(`^\s*=+\s*$`)
	mdSetext2   = regexp.MustCompile(`^\s*-+\s*$`)
	mdListStart = regexp.MustCompile(`^\s*(?:[-*+]|\d+[.)])\s+`)
	mdQuote     = regexp.MustCompile(`^\s*>\s?`)
	mdRule      = regexp.MustCompile(`^\s*(?:(?:-\s*){3,}|(?:\*\s*){3,}|(?:_\s*){3,})$`)
)

func importMarkdown(data []byte, fallbackTitle string) (book.NewBook, error) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	if !utf8.Valid(data) {
		return book.NewBook{}, invalid("the Markdown file is not valid UTF-8; convert it to UTF-8 and try again")
	}
	lines := strings.Split(strings.ReplaceAll(strings.ReplaceAll(string(data), "\r\n", "\n"), "\r", "\n"), "\n")

	lines = normalizeMarkdownLines(lines)

	// Chapters start at level-1 headings, or level-2 when the file has none.
	chapterLevel := 2
	inFence := false
	for _, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), "```") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		if m := mdHeading.FindStringSubmatch(l); m != nil && len(m[1]) == 1 {
			chapterLevel = 1
			break
		}
	}

	var chapters []book.NewChapter
	cur := book.NewChapter{Title: fallbackTitle}
	var para []string
	flushPara := func() {
		if len(para) > 0 {
			cur.Paragraphs = append(cur.Paragraphs, book.RawParagraph{Kind: book.KindText, Text: strings.Join(para, " ")})
			para = nil
		}
	}
	flushChapter := func() {
		flushPara()
		if len(cur.Paragraphs) > 0 {
			chapters = append(chapters, cur)
		}
	}

	inFence = false
	for _, raw := range lines {
		if strings.HasPrefix(strings.TrimSpace(raw), "```") {
			inFence = !inFence
			flushPara()
			continue
		}
		if inFence {
			continue
		}
		if strings.TrimSpace(raw) == "" || mdRule.MatchString(raw) {
			flushPara()
			continue
		}
		if m := mdHeading.FindStringSubmatch(raw); m != nil {
			flushPara()
			title := stripMarkdown(m[2])
			if title == "" {
				continue
			}
			if len(m[1]) <= chapterLevel {
				flushChapter()
				cur = book.NewChapter{Title: title, Paragraphs: []book.RawParagraph{{Kind: book.KindHeading, Text: title}}}
			} else {
				cur.Paragraphs = append(cur.Paragraphs, book.RawParagraph{Kind: book.KindHeading, Text: title})
			}
			continue
		}
		line := mdQuote.ReplaceAllString(raw, "")
		if mdListStart.MatchString(line) {
			flushPara()
			line = mdListStart.ReplaceAllString(line, "")
		}
		if line = stripMarkdown(line); line != "" {
			para = append(para, line)
		}
	}
	flushChapter()
	return book.NewBook{Title: fallbackTitle, Chapters: chapters}, nil
}

func stripMarkdown(s string) string {
	s = mdImage.ReplaceAllString(s, "")
	s = mdLink.ReplaceAllString(s, "$1")
	s = mdHTMLTag.ReplaceAllString(s, "")
	s = mdStrong.ReplaceAllString(s, "")
	s = mdOpenEm.ReplaceAllString(s, "$1$2")
	s = mdCloseEm.ReplaceAllString(s, "$1$2")
	return strings.TrimSpace(s)
}

// normalizeMarkdownLines drops YAML front matter and turns Setext headings ("Title" over "=====" or
// "-----") into ATX headings, so the rest of the importer sees one heading syntax.
func normalizeMarkdownLines(lines []string) []string {
	if len(lines) > 0 && strings.TrimSpace(lines[0]) == "---" {
		for i := 1; i < len(lines); i++ {
			if strings.TrimSpace(lines[i]) == "---" {
				lines = lines[i+1:]
				break
			}
		}
	}
	out := make([]string, 0, len(lines))
	for i := 0; i < len(lines); i++ {
		cur := lines[i]
		if i+1 < len(lines) && strings.TrimSpace(cur) != "" && !mdHeading.MatchString(cur) && !mdListStart.MatchString(cur) {
			switch {
			case mdSetext1.MatchString(lines[i+1]):
				out = append(out, "# "+strings.TrimSpace(cur))
				i++
				continue
			case mdSetext2.MatchString(lines[i+1]) && len(strings.TrimSpace(lines[i+1])) >= 2:
				out = append(out, "## "+strings.TrimSpace(cur))
				i++
				continue
			}
		}
		out = append(out, cur)
	}
	return out
}
