package hosting

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/safari3308/audiobook/internal/library"
)

func TestWriteLibraryErrorMapping(t *testing.T) {
	cases := map[error]int{
		library.ErrNotFound:    404,
		library.ErrInvalid:     400,
		library.ErrConflict:    409,
		&library.ExistsError{}: 409,
		http.ErrBodyNotAllowed: 500,
	}
	for err, want := range cases {
		rec := httptest.NewRecorder()
		writeLibraryError(rec, err)
		if rec.Code != want {
			t.Errorf("%v = %d, want %d", err, rec.Code, want)
		}
	}
}
