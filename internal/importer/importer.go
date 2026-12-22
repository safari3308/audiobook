// Package importer turns uploaded files (EPUB, TXT, Markdown, PDF) into a book.NewBook.
package importer

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/text"
)

// MaxUploadBytes is the largest accepted upload.
const MaxUploadBytes = 100 << 20

// Import parses data according to the extension of filename. All errors caused by the file itself
// wrap book.ErrInvalid so the API can answer 400.
func Import(filename string, data []byte) (book.NewBook, error) {
	ext := strings.ToLower(filepath.Ext(filename))
	base := strings.TrimSuffix(filepath.Base(filename), filepath.Ext(filename))

	var nb book.NewBook
	var err error
	switch ext {
	case ".epub":
		nb, err = importEPUB(data)
		nb.SourceFormat = "epub"
	case ".txt":
		nb, err = importTXT(data, base)
		nb.SourceFormat = "txt"
	case ".md", ".markdown":
		nb, err = importMarkdown(data, base)
		nb.SourceFormat = "markdown"
	case ".pdf":
		nb, err = importPDF(data, base)
		nb.SourceFormat = "pdf"
	default:
		return book.NewBook{}, fmt.Errorf("%w: unsupported file type %q (use .epub, .pdf, .txt or .md)", book.ErrInvalid, ext)
	}
	if err != nil {
		return book.NewBook{}, err
	}
	if strings.TrimSpace(nb.Title) == "" {
		nb.Title = base
	}
	nb.SourceFileName = filepath.Base(filename)
	nb.Introduction = true
	nb.Language = text.DetectLanguage(sample(nb))
	if len(nb.Chapters) == 0 {
		return book.NewBook{}, fmt.Errorf("%w: no readable text found in %s", book.ErrInvalid, filepath.Base(filename))
	}
	return nb, nil
}

// sample joins the start of the book's text for language detection.
func sample(nb book.NewBook) string {
	var b strings.Builder
	for _, c := range nb.Chapters {
		for _, p := range c.Paragraphs {
			b.WriteString(p.Text)
			b.WriteByte('\n')
			if b.Len() > 40000 {
				return b.String()
			}
		}
	}
	return b.String()
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{book.ErrInvalid}, args...)...)
}
