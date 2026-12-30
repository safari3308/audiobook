package studio

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing/fstest"

	"github.com/safari3308/audiobook/internal/book"
)

var testWeb = fstest.MapFS{
	"index.html":    {Data: []byte("<html>app</html>")},
	"assets/app.js": {Data: []byte("console.log(1)")},
}

// localRequest is a request as the author's browser or curl sends it to Studio. httptest names example.com,
// which Studio refuses (spec 028).
func localRequest(method, target string, body io.Reader) *http.Request {
	r := httptest.NewRequest(method, target, body)
	r.Host = "127.0.0.1:9393"
	return r
}

// editParagraph changes one paragraph the way the editor does: by saving the whole Chapter.
func editParagraph(store *book.Store, id, cid string, n int, text string) error {
	c, err := store.Open(id, cid)
	if err != nil {
		return err
	}
	save := book.TextSave{Base: c.Version, Title: c.Title, ReadAloud: c.HeadingTitle}
	for i, p := range c.Paragraphs {
		raw := book.RawParagraph{Kind: p.Kind, Text: p.Text()}
		if i == n {
			raw.Text = text
		}
		switch {
		case i > 0 || !c.HeadingTitle:
			save.Paragraphs = append(save.Paragraphs, raw)
		case i == n:
			save.Title = text
		}
	}
	_, err = store.SaveText(id, cid, save)
	return err
}
