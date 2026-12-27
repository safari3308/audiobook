package library

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// textChapter turns the second Chapter of a package into one without audio.
func textChapter(p pkg, noAudio string) pkg {
	p.manifest.Chapters[1] = ChapterRef{ID: chap2, Title: "Hai", NoAudio: noAudio}
	files := p.files[:0]
	for _, f := range p.files {
		if f.Path != "audio/"+chap2+"-01.m4a" && f.Path != "timing/"+chap2+"-01.json" {
			files = append(files, f)
		}
	}
	p.files = files
	p.manifest.DurationSeconds = 60
	return p
}

func TestValidateManifestChaptersWithoutAudio(t *testing.T) {
	for _, noAudio := range []string{AudioLater, AudioNever} {
		p := textChapter(newPkg("T", "a", "b"), noAudio)
		if err := ValidateManifest(p.manifest, p.files); err != nil {
			t.Errorf("%s: %v", noAudio, err)
		}
	}
	cases := map[string]func(*pkg){
		"parts and noAudio": func(p *pkg) { p.manifest.Chapters[0].NoAudio = AudioLater },
		"neither":           func(p *pkg) { p.manifest.Chapters[1].NoAudio = "" },
		"unknown value":     func(p *pkg) { p.manifest.Chapters[1].NoAudio = "soon" },
		"a duration":        func(p *pkg) { p.manifest.Chapters[1].DurationSeconds = 1 },
	}
	for name, change := range cases {
		p := textChapter(newPkg("T", "a", "b"), AudioLater)
		change(&p)
		if err := ValidateManifest(p.manifest, p.files); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestValidateManifestNeedsOneChapterWithAudio(t *testing.T) {
	m := Manifest{ID: bookID, Title: "T", Language: "vi", Chapters: []ChapterRef{{ID: chap1, Title: "Một", NoAudio: AudioNever}}}
	err := ValidateManifest(m, []File{{Path: "chapters/" + chap1 + ".json"}})
	if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "with audio") {
		t.Fatalf("err = %v", err)
	}
}

// Both Storages keep such a Book, and serve its Parts as a list.
func TestPublishChapterWithoutAudio(t *testing.T) {
	check := func(t *testing.T, info Info, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		c := info.Manifest.Chapters[1]
		if c.NoAudio != AudioNever || len(c.Parts) != 0 || len(info.Files) != 5 {
			t.Fatalf("chapter = %+v, %d files", c, len(info.Files))
		}
		served, err := json.Marshal(info.Manifest)
		if err != nil || !strings.Contains(string(served), `"parts":[],"noAudio":"never"`) {
			t.Fatalf("served %s, %v", served, err)
		}
		if strings.Count(string(served), `"noAudio"`) != 1 {
			t.Fatalf("a Chapter with audio has noAudio: %s", served)
		}
	}
	p := textChapter(newPkg("T", "a", "b"), AudioNever)
	t.Run("filesystem", func(t *testing.T) {
		s := newStore(t)
		publish(t, s, p, false)
		info, err := s.Get(bookID)
		check(t, info, err)
	})
	t.Run("object storage", func(t *testing.T) {
		s, api := newS3(t, 0)
		publishS3(t, s, api, withMD5(p), false)
		info, err := s.Get(bookID)
		check(t, info, err)
	})
}

func TestManifestFromBeforeHasAudioEverywhere(t *testing.T) {
	old := `{"id":"` + bookID + `","title":"T","language":"vi","chapters":[{"id":"` + chap1 + `","title":"Một","durationSeconds":60,` +
		`"parts":[{"index":1,"audio":"audio/` + chap1 + `-01.m4a","timing":"timing/` + chap1 + `-01.json","durationSeconds":60}]}]}`
	var m Manifest
	if err := json.Unmarshal([]byte(old), &m); err != nil {
		t.Fatal(err)
	}
	files := []File{{Path: "chapters/" + chap1 + ".json"}, {Path: "audio/" + chap1 + "-01.m4a"}, {Path: "timing/" + chap1 + "-01.json"}}
	if err := ValidateManifest(m, files); err != nil {
		t.Fatal(err)
	}
	if last, later, ends := m.AudioSummary(); last != 1 || later || ends {
		t.Fatalf("summary = %d %v %v", last, later, ends)
	}
}

func TestAudioSummaryAndPlaces(t *testing.T) {
	part := []PartRef{{Index: 1, DurationSeconds: 60}}
	m := Manifest{Chapters: []ChapterRef{
		{ID: "a", DurationSeconds: 60, Parts: part},
		{ID: "b", NoAudio: AudioNever},
		{ID: "c", DurationSeconds: 60, Parts: part},
		{ID: "d", NoAudio: AudioLater},
	}}
	if last, later, ends := m.AudioSummary(); last != 3 || !later || !ends {
		t.Fatalf("summary = %d %v", last, later)
	}
	at, ok := m.PlaceAt("d", 1, 30)
	if !ok || at.ChapterSeconds != 0 || at.BookSeconds != 120 || at.ChapterNumber != 4 || at.ChapterDurationSeconds != 0 {
		t.Fatalf("place = %+v", at)
	}
}

func TestAudioEndsForNowOnlyWhenAChapterWaitsAfterTheLastAudio(t *testing.T) {
	part := []PartRef{{Index: 1, DurationSeconds: 60}}
	gap := Manifest{Chapters: []ChapterRef{{ID: "a", Parts: part}, {ID: "b", NoAudio: AudioLater}, {ID: "c", Parts: part}, {ID: "d", NoAudio: AudioNever}}}
	if last, later, ends := gap.AudioSummary(); last != 3 || !later || ends {
		t.Fatalf("summary = %d %v %v", last, later, ends)
	}
}
