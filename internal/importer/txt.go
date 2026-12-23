package importer

import (
	"bytes"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/safari3308/audiobook/internal/book"
)

const maxHeadingLen = 80

// A chapter line starts with a keyword followed by an Arabic number, an uppercase Roman numeral or a
// spelled-out number, so ordinary sentences that begin with "Chapter" or "Part" are not headings.
var chapterLine = regexp.MustCompile(`^(?i:chương|chapter|phần|part|hồi|quyển)\s+(?:[0-9]+|[IVXLCDM]+|(?i:one|two|three|four|five|six|seven|eight|nine|ten|eleven|twelve|một|hai|ba|bốn|năm|sáu|bảy|tám|chín|mười|nhất|nhì|tư|cuối))(?:\s*[.:)\-–—]|\s*$)`)

func importTXT(data []byte, fallbackTitle string) (book.NewBook, error) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	if !utf8.Valid(data) {
		return book.NewBook{}, invalid("the text file is not valid UTF-8; convert it to UTF-8 and try again")
	}
	src := strings.ReplaceAll(strings.ReplaceAll(string(data), "\r\n", "\n"), "\r", "\n")
	lines := strings.Split(src, "\n")

	hasBlank := false
	for _, l := range lines {
		if strings.TrimSpace(l) == "" {
			hasBlank = true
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
		if hasText(cur.Paragraphs) {
			chapters = append(chapters, cur)
		}
	}

	prevBlank := true
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" {
			flushPara()
			prevBlank = true
			continue
		}
		if isSceneBreak(line) {
			flushPara()
			cur.Paragraphs = append(cur.Paragraphs, sceneBreak())
			prevBlank = true
			continue
		}
		if (prevBlank || !hasBlank) && utf8.RuneCountInString(line) <= maxHeadingLen && chapterLine.MatchString(line) {
			flushChapter()
			cur = book.NewChapter{Title: line, Paragraphs: []book.RawParagraph{{Kind: book.KindHeading, Text: line}}}
			prevBlank = false
			continue
		}
		prevBlank = false
		if !hasBlank {
			cur.Paragraphs = append(cur.Paragraphs, book.RawParagraph{Kind: book.KindText, Text: line})
			continue
		}
		para = append(para, line)
	}
	flushChapter()
	return book.NewBook{Title: fallbackTitle, Chapters: chapters}, nil
}
