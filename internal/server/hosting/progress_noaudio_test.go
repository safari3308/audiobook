package hosting

import (
	"bytes"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/safari3308/audiobook/internal/config"
	"github.com/safari3308/audiobook/internal/library"
	"github.com/safari3308/audiobook/internal/progress"
)

const silentChap = "dddddddddddd"

// publishWithSilentChapter publishes a Chapter with audio followed by a Text only one.
func publishWithSilentChapter(t *testing.T, lib library.Storage) {
	t.Helper()
	files := map[string][]byte{
		"chapters/" + libChap + ".json":    []byte(`{}`),
		"audio/" + libChap + "-01.m4a":     []byte("audio"),
		"timing/" + libChap + "-01.json":   []byte(`{}`),
		"chapters/" + silentChap + ".json": []byte(`{}`),
	}
	var list []library.File
	for p, b := range files {
		list = append(list, library.File{Path: p, Size: int64(len(b)), SHA256: shaHex(b)})
	}
	m := library.Manifest{ID: libBook, Title: "T", Language: "vi", DurationSeconds: 60, Chapters: []library.ChapterRef{
		{ID: libChap, Title: "One", DurationSeconds: 60, Parts: []library.PartRef{
			{Index: 1, Audio: "audio/" + libChap + "-01.m4a", Timing: "timing/" + libChap + "-01.json", DurationSeconds: 60}}},
		{ID: silentChap, Title: "Two", NoAudio: library.AudioNever},
	}}
	plan, err := lib.Plan(libBook, list, false, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range plan.Need {
		if err := lib.Put(libBook, p, shaHex(files[p]), bytes.NewReader(files[p])); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := lib.Commit(libBook, m, list, false, ""); err != nil {
		t.Fatal(err)
	}
}

func TestProgressKeepsNoBareStartOfAChapterWithoutAudio(t *testing.T) {
	lib, err := library.NewStore(filepath.Join(t.TempDir(), "library"))
	if err != nil {
		t.Fatal(err)
	}
	publishWithSilentChapter(t, lib)
	store, err := progress.Open(filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	h := New(config.Config{Mode: config.ModeHosting, DevNoAuth: true}, nil, "x", Deps{Library: lib, Progress: store})

	place := func(chapter, rest string) string {
		return `{"chapterId":"` + chapter + `","part":1,` + rest + `}`
	}
	bare := place(silentChap, `"offset":0,"sentenceIndex":0`)
	save := func(revision int, places string) (int, progress.Progress) {
		rec := put(h, libBook, `{"revision":`+strconv.Itoa(revision)+`,"device":"old",`+places+`}`, "application/json")
		var p progress.Progress
		if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
			t.Fatal(err)
		}
		return rec.Code, p
	}

	// Before there is any record.
	if code, p := save(0, `"stopped":`+bare); code != http.StatusOK || p.Revision != 0 || p.Stopped != nil {
		t.Fatalf("first = %d %+v", code, p)
	}
	heard := place(libChap, `"offset":30,"sentenceIndex":0`)
	if code, p := save(0, `"stopped":`+heard+`,"interaction":`+heard); code != http.StatusOK || p.Revision != 1 {
		t.Fatalf("heard = %d %+v", code, p)
	}
	for _, places := range []string{`"stopped":` + bare, `"stopped":` + bare + `,"interaction":` + bare} {
		if code, p := save(1, places); code != http.StatusOK || p.Revision != 1 || p.Stopped.ChapterID != libChap {
			t.Fatalf("bare = %d %+v", code, p)
		}
	}
	// A device that is behind still meets the conflict.
	if rec := put(h, libBook, `{"revision":0,"device":"old","stopped":`+bare+`}`, "application/json"); rec.Code != http.StatusConflict {
		t.Fatalf("behind = %d", rec.Code)
	}
	// Only the bare one of two is left out.
	if code, p := save(1, `"stopped":`+bare+`,"interaction":`+heard); code != http.StatusOK || p.Revision != 2 || p.Stopped.ChapterID != libChap {
		t.Fatalf("mixed = %d %+v", code, p)
	}
	// A place made while the Chapter had audio, sent later, is kept.
	lost := place(silentChap, `"offset":12,"sentenceId":"s1","sentenceIndex":0`)
	if code, p := save(2, `"stopped":`+lost); code != http.StatusOK || p.Stopped.ChapterID != silentChap {
		t.Fatalf("lost = %d %+v", code, p)
	}
	// An invalid save is still refused.
	if rec := put(h, libBook, `{"revision":3,"device":"old"}`, "application/json"); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid") {
		t.Fatalf("empty = %d %s", rec.Code, rec.Body)
	}
}
