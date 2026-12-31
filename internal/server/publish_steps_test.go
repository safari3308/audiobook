package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/safari3308/audiobook/internal/book"
	hostingcfg "github.com/safari3308/audiobook/internal/config/hosting"
	"github.com/safari3308/audiobook/internal/library"
	"github.com/safari3308/audiobook/internal/narrate"
	"github.com/safari3308/audiobook/internal/progress"
	"github.com/safari3308/audiobook/internal/publish"
	"github.com/safari3308/audiobook/internal/server/hosting"
)

func (e *e2e) narrateChapters(t *testing.T, ids ...string) {
	t.Helper()
	if err := e.narr.Start(e.bookID, ids); err != nil {
		t.Fatal(err)
	}
	e.narr.Wait()
}

func (e *e2e) url() string { return "/api/studio/books/" + e.bookID + "/publish" }

// send publishes with what the author decided and waits for the job; it returns the answer when none started.
func (e *e2e) send(t *testing.T, opts publish.Options) (*publish.Job, int, string) {
	t.Helper()
	body, _ := json.Marshal(opts)
	rec := call(t, e.studio, http.MethodPost, e.url(), string(body))
	if rec.Code != http.StatusAccepted {
		return nil, rec.Code, rec.Body.String()
	}
	e.mgr.Wait()
	return e.mgr.Job(e.bookID), rec.Code, ""
}

func (e *e2e) done(t *testing.T, opts publish.Options) {
	t.Helper()
	if j, code, body := e.send(t, opts); j == nil || j.State != publish.JobDone {
		t.Fatalf("publish = %d %s %+v", code, body, j)
	}
}

func (e *e2e) hosted(t *testing.T) []library.ChapterRef {
	t.Helper()
	info, err := e.lib.Get(e.bookID)
	if err != nil {
		t.Fatal(err)
	}
	return info.Manifest.Chapters
}

func (e *e2e) publishFile(t *testing.T) []byte {
	t.Helper()
	dir, _ := e.store.Dir(e.bookID)
	data, err := os.ReadFile(filepath.Join(dir, "publish.json"))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// A second publish sends the new files only, asks nothing, and leaves the earlier Chapters as they were.
func TestPublishInSteps(t *testing.T) {
	e := newE2E(t, testToken)
	e.narrateChapters(t, e.chapter[0])
	e.done(t, publish.Options{})
	first := e.hosted(t)
	if first[0].NoAudio != "" || first[1].NoAudio != library.AudioLater || len(first[1].Parts) != 0 {
		t.Fatalf("first = %+v", first)
	}
	// Waiting for audio is not a change.
	if st := statusOf(t, e); st.State != "published" {
		t.Fatalf("status = %+v", st)
	}
	e.resetPuts()

	e.narrateChapters(t, e.chapter[1])
	if st := statusOf(t, e); st.State != "changed" {
		t.Fatalf("status = %+v", st)
	}
	e.done(t, publish.Options{})
	sent := e.resetPuts()
	for _, p := range sent {
		if !strings.Contains(p, e.chapter[1]) {
			t.Errorf("sent again: %s", p)
		}
	}
	if len(sent) != 2 { // audio and timing; the text was there
		t.Errorf("sent %v", sent)
	}
	if second := e.hosted(t); fmt.Sprint(second[0]) != fmt.Sprint(first[0]) || len(second[1].Parts) == 0 {
		t.Errorf("second = %+v", second)
	}
}

// Audio of an earlier voice or speed stays published while its text is unchanged.
func TestPublishKeepsAudioOfAnEarlierVoice(t *testing.T) {
	e := newE2E(t, testToken)
	e.narrateChapters(t, e.chapter[0])
	if _, err := e.store.SetVoice(e.bookID, "Ngọc Lan", 1.2); err != nil {
		t.Fatal(err)
	}
	e.narrateChapters(t, e.chapter[1])
	if r := e.readiness(t); r.Ready != 2 || r.EarlierVoice != 1 || r.Lose.Count != 0 {
		t.Fatalf("readiness = %+v", r)
	}
	e.done(t, publish.Options{})
	if got := e.hosted(t); len(got[0].Parts) == 0 || len(got[1].Parts) == 0 {
		t.Errorf("chapters = %+v", got)
	}
}

func TestARenamedVoiceIsNotAnEarlierVoice(t *testing.T) {
	e := newE2E(t, testToken)
	e.narrate(t)
	man, err := e.store.Get(e.bookID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.SetVoice(e.bookID, "vieneu:"+man.Voice, 1); err != nil {
		t.Fatal(err)
	}
	if r := e.readiness(t); r.Ready != 2 || r.EarlierVoice != 0 {
		t.Fatalf("readiness = %+v", r)
	}
	if _, err := e.store.SetVoice(e.bookID, "phonon:"+man.Voice, 1); err != nil {
		t.Fatal(err)
	}
	if r := e.readiness(t); r.EarlierVoice != 2 {
		t.Fatalf("readiness = %+v", r)
	}
}

// Text that was corrected takes the audio away only after the author confirmed exactly that list.
func TestPublishAsksBeforeListenersLoseAudio(t *testing.T) {
	e := newE2E(t, testToken)
	e.narrate(t)
	e.done(t, publish.Options{})
	published := e.publishFile(t)
	e.resetPuts()

	if err := editParagraph(e.store, e.bookID, e.chapter[1], 0, "Chương hai đã sửa."); err != nil {
		t.Fatal(err)
	}
	r := e.readiness(t)
	if r.Lose.Count != 1 || r.Lose.Key == "" || r.Lose.Chapters[0] != (publish.LostChapter{ID: e.chapter[1], Title: "Hai", Reason: publish.ReasonTextChanged}) {
		t.Fatalf("readiness = %+v", r)
	}
	if st := statusOf(t, e); st.State != "changed" {
		t.Fatalf("status = %+v", st)
	}
	for name, key := range map[string]string{"nothing confirmed": "", "another list": "0000"} {
		_, code, body := e.send(t, publish.Options{AsText: key, Overwrite: true})
		if code != http.StatusConflict || !strings.Contains(body, `"code":"confirm-text"`) {
			t.Fatalf("%s = %d %s", name, code, body)
		}
	}

	// The list changes before the confirmation arrives: the audio of the other Chapter is cleared.
	if _, err := e.narr.ClearChapterAudio(e.bookID, e.chapter[0]); err != nil {
		t.Fatal(err)
	}
	e.narrateChapters(t, e.chapter[0])
	if err := editParagraph(e.store, e.bookID, e.chapter[0], 0, "Tôi đã đi học."); err != nil {
		t.Fatal(err)
	}
	if _, code, _ := e.send(t, publish.Options{AsText: r.Lose.Key}); code != http.StatusBadRequest {
		t.Fatalf("no audio left = %d", code)
	}
	e.narrateChapters(t, e.chapter[0])
	if err := e.narr.Start(e.bookID, []string{e.chapter[1]}); err != nil {
		t.Fatal(err)
	}
	e.narr.Wait()
	if _, code, _ := e.send(t, publish.Options{AsText: r.Lose.Key}); code != http.StatusConflict {
		t.Fatalf("list that became empty = %d", code)
	}
	if got := e.resetPuts(); len(got) != 0 || string(e.publishFile(t)) != string(published) {
		t.Fatalf("a refused publish changed something: %v", got)
	}

	if err := editParagraph(e.store, e.bookID, e.chapter[1], 0, "Chương hai sửa lần nữa."); err != nil {
		t.Fatal(err)
	}
	e.done(t, publish.Options{AsText: e.readiness(t).Lose.Key})
	if got := e.hosted(t); got[1].NoAudio != library.AudioLater {
		t.Fatalf("chapters = %+v", got)
	}
	// Hosting has no audio of it now, so nothing is lost by publishing again.
	if r := e.readiness(t); r.Lose.Count != 0 {
		t.Errorf("asked again: %+v", r.Lose)
	}
	if st := statusOf(t, e); st.State != "published" {
		t.Errorf("status = %+v", st)
	}
}

func TestPublishAsksAboutClearedAudio(t *testing.T) {
	e := newE2E(t, testToken)
	e.narrate(t)
	e.done(t, publish.Options{})
	if _, err := e.narr.ClearChapterAudio(e.bookID, e.chapter[0]); err != nil {
		t.Fatal(err)
	}
	r := e.readiness(t)
	if r.Lose.Count != 1 || r.Lose.Chapters[0].Reason != publish.ReasonNoAudio {
		t.Fatalf("lose = %+v", r.Lose)
	}
	// Text only and Leave out are the author's own decision.
	for _, choice := range []book.Choice{book.TextOnly, book.LeaveOut} {
		e.setChoice(t, choice, e.chapter[0])
		if r := e.readiness(t); r.Lose.Count != 0 {
			t.Errorf("%s: %+v", choice, r.Lose)
		}
	}
}

// publish.json from before spec 033 has no list of the Chapters with audio: their record says it.
func TestPublishStateFromBefore(t *testing.T) {
	e := newE2E(t, testToken)
	e.narrate(t)
	e.done(t, publish.Options{})
	dir, _ := e.store.Dir(e.bookID)
	var old map[string]any
	if err := json.Unmarshal(e.publishFile(t), &old); err != nil {
		t.Fatal(err)
	}
	delete(old, "audio")
	data, _ := json.Marshal(old)
	if err := os.WriteFile(filepath.Join(dir, "publish.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := editParagraph(e.store, e.bookID, e.chapter[1], 0, "Chương hai đã sửa."); err != nil {
		t.Fatal(err)
	}
	if r := e.readiness(t); r.Lose.Count != 1 {
		t.Fatalf("lose = %+v", r.Lose)
	}
	// A record that is gone says nothing, but Hosting still holds the audio.
	if _, err := e.narr.ClearChapterAudio(e.bookID, e.chapter[1]); err != nil {
		t.Fatal(err)
	}
	if r := e.readiness(t); r.Lose.Count != 0 {
		t.Fatalf("lose = %+v", r.Lose)
	}
	e.resetPuts()
	j, _, _ := e.send(t, publish.Options{})
	if j.State != publish.JobConflict || j.Replace || j.Lose == nil || j.Lose.Count != 1 || j.Lose.Chapters[0].ID != e.chapter[1] {
		t.Fatalf("job = %+v", j)
	}
	if len(e.resetPuts()) != 0 || len(e.hosted(t)[1].Parts) == 0 {
		t.Fatal("something was sent")
	}
	e.done(t, publish.Options{HostedAsText: j.Lose.Key})
	if len(e.hosted(t)[1].Parts) != 0 {
		t.Error("not replaced")
	}
}

// Another Studio published the Book since: it is asked about, with the audio this publish does not have.
func TestPublishAsksToReplaceWhatAnotherStudioPublished(t *testing.T) {
	e := newE2E(t, testToken)
	e.narrateChapters(t, e.chapter[0])
	e.done(t, publish.Options{})
	mine := e.publishFile(t)
	dir, _ := e.store.Dir(e.bookID)

	// The other Studio had audio of both Chapters.
	e.narrateChapters(t, e.chapter[1])
	time.Sleep(2 * time.Millisecond) // another publish time
	e.done(t, publish.Options{})
	if err := os.WriteFile(filepath.Join(dir, "publish.json"), mine, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := e.narr.ClearChapterAudio(e.bookID, e.chapter[1]); err != nil {
		t.Fatal(err)
	}
	e.resetPuts()

	j, _, _ := e.send(t, publish.Options{})
	if j.State != publish.JobConflict || !j.Replace || j.Existing == nil || j.Lose == nil || j.Lose.Count != 1 {
		t.Fatalf("job = %+v", j)
	}
	// Replacing alone does not confirm the loss.
	again, _, _ := e.send(t, publish.Options{Overwrite: true})
	if again.State != publish.JobConflict || again.Replace || again.Lose.Key != j.Lose.Key {
		t.Fatalf("job = %+v", again)
	}
	if len(e.resetPuts()) != 0 || len(e.hosted(t)[1].Parts) == 0 {
		t.Fatal("something was sent")
	}
	e.done(t, publish.Options{Overwrite: true, HostedAsText: j.Lose.Key})
	if len(e.hosted(t)[1].Parts) != 0 {
		t.Error("not replaced")
	}
}

// publish.json of another Hosting says nothing about what the Listeners of this one have: only what it holds counts.
func TestPublishToAnotherHosting(t *testing.T) {
	for name, holds := range map[string]bool{"empty": false, "holding the audio": true} {
		t.Run(name, func(t *testing.T) {
			e := newE2E(t, testToken)
			e.narrate(t)
			e.done(t, publish.Options{})
			dir, _ := e.store.Dir(e.bookID)
			last, err := publish.LoadState(dir)
			if err != nil {
				t.Fatal(err)
			}
			last.Target = "other.example"
			if err := publish.SaveState(dir, *last); err != nil {
				t.Fatal(err)
			}
			if !holds {
				if err := e.lib.Delete(e.bookID); err != nil {
					t.Fatal(err)
				}
			}
			if err := editParagraph(e.store, e.bookID, e.chapter[1], 0, "Chương hai đã sửa."); err != nil {
				t.Fatal(err)
			}
			if r := e.readiness(t); r.Lose.Count != 0 {
				t.Fatalf("lose = %+v", r.Lose)
			}
			if st := statusOf(t, e); st.State != "none" {
				t.Fatalf("status = %+v", st)
			}
			if !holds {
				e.done(t, publish.Options{})
				return
			}
			j, _, _ := e.send(t, publish.Options{})
			if j == nil || j.State != publish.JobConflict || !j.Replace || j.Lose == nil || j.Lose.Count != 1 || j.Lose.Chapters[0].ID != e.chapter[1] {
				t.Fatalf("job = %+v", j)
			}
			e.done(t, publish.Options{Overwrite: true, HostedAsText: j.Lose.Key})
		})
	}
}

// Unpublished elsewhere: there is nothing to replace.
func TestPublishAfterHostingRemovedTheBook(t *testing.T) {
	e := newE2E(t, testToken)
	e.narrate(t)
	e.done(t, publish.Options{})
	if err := e.lib.Delete(e.bookID); err != nil {
		t.Fatal(err)
	}
	e.done(t, publish.Options{})
}

// meanwhile runs act once, when Hosting is first asked for the given route, which is after the files were
// hashed and before they are sent.
func (e *e2e) meanwhile(route string, act func()) {
	inner := e.hosting.Config.Handler
	done := false
	e.hosting.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !done && strings.HasSuffix(r.URL.Path, route) {
			done = true
			act()
		}
		inner.ServeHTTP(w, r)
	})
}

// A file that changes between hashing and uploading stops the publish, which leaves Hosting as it was.
func TestPublishStopsWhenAFileChangesWhileItUploads(t *testing.T) {
	for name, change := range map[string]func(e *e2e, dir string){
		"the text is saved": func(e *e2e, _ string) {
			_ = editParagraph(e.store, e.bookID, e.chapter[1], 0, "Sửa trong lúc gửi.")
		},
		"the audio is narrated again": func(e *e2e, _ string) {
			_ = e.narr.StartReplace(e.bookID, []string{e.chapter[1]})
			e.narr.Wait()
		},
		"the audio is gone": func(e *e2e, dir string) {
			_ = os.Remove(filepath.Join(dir, "audio", e.chapter[1]+"-01.m4a"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newE2E(t, testToken)
			e.narrateChapters(t, e.chapter[0])
			e.done(t, publish.Options{})
			published := e.publishFile(t)
			// Text that Hosting does not have yet, so that all three files of the Chapter are sent.
			if err := editParagraph(e.store, e.bookID, e.chapter[1], 0, "Chương hai đã sửa."); err != nil {
				t.Fatal(err)
			}
			e.narrateChapters(t, e.chapter[1])
			dir, _ := e.store.Dir(e.bookID)
			// Narrating again must give other audio.
			e.tts.length = 2 * time.Second
			e.meanwhile("/plan", func() { change(e, dir) })

			j, _, _ := e.send(t, publish.Options{})
			if j.State != publish.JobFailed || j.Code != publish.CodeChanged || !strings.Contains(j.Error, "publish again") {
				t.Fatalf("job = %+v", j)
			}
			if len(e.hosted(t)[1].Parts) != 0 || string(e.publishFile(t)) != string(published) {
				t.Error("Hosting or publish.json changed")
			}
		})
	}
}

// A Chapter that goes out as text may be narrated while the publish runs: its audio is not part of it.
func TestPublishIsNotStoppedByNarratingAWaitingChapter(t *testing.T) {
	e := newE2E(t, testToken)
	e.narrateChapters(t, e.chapter[0])
	e.meanwhile("/plan", func() {
		_ = e.narr.Start(e.bookID, []string{e.chapter[1]})
		e.narr.Wait()
	})
	e.done(t, publish.Options{})
	if len(e.hosted(t)[1].Parts) != 0 {
		t.Error("the audio made meanwhile was sent")
	}
	if st := statusOf(t, e); st.State != "changed" {
		t.Errorf("status = %+v", st)
	}
}

// While a Chapter is being narrated it goes out as text, and its earlier audio is asked about.
func TestPublishWhileAChapterIsNarrated(t *testing.T) {
	e := newE2E(t, testToken)
	e.narrate(t)
	e.done(t, publish.Options{})

	e.tts.gate = make(chan struct{})
	release := func() { close(e.tts.gate) }
	if err := e.narr.StartReplace(e.bookID, []string{e.chapter[1]}); err != nil {
		t.Fatal(err)
	}
	defer e.narr.Wait()
	defer release()
	deadline := time.Now().Add(5 * time.Second)
	for e.narr.Narrating(e.bookID) != e.chapter[1] {
		if time.Now().After(deadline) {
			t.Fatal("never started")
		}
		time.Sleep(time.Millisecond)
	}
	r := e.readiness(t)
	if r.Ready != 1 || r.Lose.Count != 1 || r.Lose.Chapters[0].Reason != publish.ReasonNarrating {
		t.Fatalf("readiness = %+v", r)
	}
	e.done(t, publish.Options{AsText: r.Lose.Key})
	if got := e.hosted(t); got[1].NoAudio != library.AudioLater || len(got[0].Parts) == 0 {
		t.Errorf("chapters = %+v", got)
	}
}

func TestLoseListIsCapped(t *testing.T) {
	store, err := book.NewStore(filepath.Join(t.TempDir(), "books"))
	if err != nil {
		t.Fatal(err)
	}
	const n = publish.MaxListed + 5
	var chapters []book.NewChapter
	for i := range n {
		chapters = append(chapters, book.NewChapter{Title: fmt.Sprint(i), Paragraphs: []book.RawParagraph{{Kind: book.KindText, Text: "Một câu."}}})
	}
	bk, err := store.Create(book.NewBook{Title: "Dài", Language: "vi", Chapters: chapters})
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{}
	for _, c := range bk.Chapters {
		ids = append(ids, c.ID)
	}
	dir, _ := store.Dir(bk.ID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := publish.SaveState(dir, publish.State{Audio: ids}); err != nil {
		t.Fatal(err)
	}
	r, err := publish.CheckReadiness(store, narrate.NewManager(store, &fakeTTS{}, copyEncoder{}), "", bk.ID)
	if err != nil || r.Lose.Count != n || len(r.Lose.Chapters) != publish.MaxListed {
		t.Fatalf("%d %d %v", r.Lose.Count, len(r.Lose.Chapters), err)
	}
	// The key stands for the whole list, not only for the named ones.
	if err := publish.SaveState(dir, publish.State{Audio: ids[:n-1]}); err != nil {
		t.Fatal(err)
	}
	less, err := publish.CheckReadiness(store, narrate.NewManager(store, &fakeTTS{}, copyEncoder{}), "", bk.ID)
	if err != nil || less.Lose.Count != n-1 || less.Lose.Key == r.Lose.Key {
		t.Fatalf("%+v %v", less.Lose.Count, err)
	}
}

// On both Storages a second publish sends only what Hosting does not have, and a saved place stays.
func TestSecondPublishOnBothStorages(t *testing.T) {
	for name, open := range map[string]func(t *testing.T) (library.Storage, error){
		"filesystem": func(t *testing.T) (library.Storage, error) {
			return library.NewStore(filepath.Join(t.TempDir(), "library"))
		},
		"s3": func(t *testing.T) (library.Storage, error) { return library.NewS3Store(newMemBucket(t), 0) },
	} {
		t.Run(name, func(t *testing.T) {
			e := newE2E(t, testToken)
			lib, err := open(t)
			if err != nil {
				t.Fatal(err)
			}
			places, err := progress.Open(filepath.Join(t.TempDir(), "app.db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = places.Close() })
			hh := hosting.New(hostingcfg.Config{DevNoAuth: true}, nil, "x", hosting.Deps{Library: lib, Progress: places, PublishToken: testToken})
			e.hosting.Config.Handler = hh

			e.narrateChapters(t, e.chapter[0])
			e.done(t, publish.Options{})
			info, err := lib.Get(e.bookID)
			if err != nil {
				t.Fatal(err)
			}
			first := info.Manifest.Chapters[0]
			sentence := first.Parts[0].FirstSentence
			saved := put(hh, e.bookID, `{"revision":0,"device":"phone","stopped":{"chapterId":"`+first.ID+`","part":1,"offset":0.5,"sentenceId":"`+sentence+`","sentenceIndex":0}}`, "application/json")
			if saved.Code != http.StatusOK {
				t.Fatalf("save = %d %s", saved.Code, saved.Body)
			}
			place := func() string {
				rec := hcall(hh, http.MethodGet, "/api/progress/"+e.bookID, "", nil, nil)
				if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), sentence) {
					t.Fatalf("place = %d %s", rec.Code, rec.Body)
				}
				return rec.Body.String()
			}
			before := place()

			e.narrateChapters(t, e.chapter[1])
			// Object storage keeps one copy of equal content, and the test encoder makes equal audio.
			want := map[string]int{"filesystem": 2, "s3": 1}[name]
			j, _, _ := e.send(t, publish.Options{})
			if j.State != publish.JobDone || j.FilesTotal != want {
				t.Fatalf("job = %+v", j)
			}
			if after := place(); after != before {
				t.Errorf("place changed: %s -> %s", before, after)
			}
			if info, err = lib.Get(e.bookID); err != nil || len(info.Manifest.Chapters[1].Parts) == 0 || info.Manifest.Chapters[0].Parts[0] != first.Parts[0] {
				t.Errorf("chapters = %+v %v", info.Manifest.Chapters, err)
			}
		})
	}
}
