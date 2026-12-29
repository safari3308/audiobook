package publish

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/safari3308/audiobook/internal/library"
)

// manifestOf returns a manifest that needs exactly files files: Chapters of one Part (3 files) and, for the
// remainder, extra Parts (2 files) in the first one.
func manifestOf(files int, title string) library.Manifest {
	m := library.Manifest{ID: "aaaaaaaaaaaa", Title: "T", Language: "vi"}
	extra := 2 * files % 3
	for i := range (files - 2*extra) / 3 {
		c := library.ChapterRef{ID: fmt.Sprintf("%012x", i), Title: "C" + title}
		for p := 1; p == 1 || (i == 0 && p <= 1+extra); p++ {
			stem := fmt.Sprintf("%s-%02d", c.ID, p)
			c.Parts = append(c.Parts, library.PartRef{Index: p, Audio: "audio/" + stem + ".m4a", Timing: "timing/" + stem + ".json", FirstSentence: "0a1b2c3d-0", LastSentence: "0a1b2c3d-99"})
		}
		m.Chapters = append(m.Chapters, c)
	}
	return m
}

func TestCheckLimitsBoundaries(t *testing.T) {
	for _, c := range []struct {
		files int
		over  string
	}{{library.MaxFiles - 1, ""}, {library.MaxFiles, ""}, {library.MaxFiles + 1, OverFiles}} {
		if files, over := checkLimits(manifestOf(c.files, "")); files != c.files || over != c.over {
			t.Errorf("%d files: got %d, %q", c.files, files, over)
		}
	}
	// The cover counts as a file.
	m := manifestOf(library.MaxFiles, "")
	m.Cover = "cover.jpg"
	if files, over := checkLimits(m); files != library.MaxFiles+1 || over != OverFiles {
		t.Errorf("with a cover: %d, %q", files, over)
	}
}

// Few files can still exceed the body limit when titles are very long; what checkLimits accepts must fit.
func TestCheckLimitsCoversTheRequestSize(t *testing.T) {
	request := func(m library.Manifest) int {
		req := library.CommitRequest{Manifest: m, Overwrite: true}
		for _, c := range m.Chapters {
			for range 1 + 2*len(c.Parts) {
				req.Files = append(req.Files, library.File{Path: c.Parts[0].Timing, Size: library.MaxAudioBytes, SHA256: strings.Repeat("a", 64), MD5: strings.Repeat("b", 32)})
			}
		}
		data, _ := json.Marshal(req)
		return len(data)
	}
	base := request(manifestOf(3, ""))
	if _, over := checkLimits(manifestOf(3, strings.Repeat("a", library.MaxPackageBytes-base-1000))); over != "" {
		t.Fatalf("under the limit: %q", over)
	}
	m := manifestOf(3, strings.Repeat("a", library.MaxPackageBytes-base+1000))
	if files, over := checkLimits(m); files != 3 || over != OverSize || request(m) <= library.MaxPackageBytes {
		t.Fatalf("over the limit: %d, %q", files, over)
	}
	if m.Chapters[0].Parts[0].Size != 0 {
		t.Fatal("checkLimits must not change the manifest it measures")
	}
}

func TestClientRefusesAnOversizedAnswerOnce(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		_, _ = w.Write([]byte(strings.Repeat(" ", library.MaxPlanBytes+1)))
	}))
	defer srv.Close()
	_, err := fastClient(srv.URL).Plan(context.Background(), "aaaaaaaaaaaa", nil, false, "")
	if !errors.Is(err, errAnswerTooLarge) || calls.Load() != 1 {
		t.Fatalf("%v after %d calls", err, calls.Load())
	}
}
