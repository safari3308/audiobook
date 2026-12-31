package narrate

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/tts"
)

// wavBytes builds a mono 16-bit WAV of the given length.
func wavBytes(rate int, d time.Duration) []byte {
	data := make([]byte, int(int64(d)*int64(rate)/int64(time.Second))*2)
	h := make([]byte, 44)
	copy(h[0:], "RIFF")
	binary.LittleEndian.PutUint32(h[4:], uint32(36+len(data)))
	copy(h[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(h[16:], 16)
	binary.LittleEndian.PutUint16(h[20:], 1)
	binary.LittleEndian.PutUint16(h[22:], 1)
	binary.LittleEndian.PutUint32(h[24:], uint32(rate))
	binary.LittleEndian.PutUint32(h[28:], uint32(rate*2))
	binary.LittleEndian.PutUint16(h[32:], 2)
	binary.LittleEndian.PutUint16(h[34:], 16)
	copy(h[36:], "data")
	binary.LittleEndian.PutUint32(h[40:], uint32(len(data)))
	return append(h, data...)
}

func TestParseWAV(t *testing.T) {
	p, err := ParseWAV(wavBytes(24000, time.Second))
	if err != nil || p.SampleRate != 24000 || p.Duration() != time.Second || len(p.Data) != 48000 {
		t.Fatalf("%+v %v", p.SampleRate, err)
	}
	// Extra chunk before data and a bogus (too large) data size, as streaming writers produce.
	w := wavBytes(8000, time.Second)
	extra := append([]byte("LIST\x03\x00\x00\x00abc\x00"), w[36:]...) // odd-sized chunk plus pad byte
	w = append(append([]byte{}, w[:36]...), extra...)
	binary.LittleEndian.PutUint32(w[36+12+4:], 0xFFFFFFFF)
	p, err = ParseWAV(w)
	if err != nil || p.Duration() != time.Second {
		t.Fatalf("streaming wav: %v %v", p.Duration(), err)
	}
	if (PCM{}).Duration() != 0 {
		t.Fatal("zero rate must give zero duration")
	}
}

func TestParseWAVErrors(t *testing.T) {
	good := wavBytes(8000, time.Second)
	stereo := append([]byte{}, good...)
	binary.LittleEndian.PutUint16(stereo[22:], 2)
	float := append([]byte{}, good...)
	binary.LittleEndian.PutUint16(float[20:], 3)
	noData := append([]byte{}, good[:36]...)
	dataFirst := append(append([]byte{}, good[:12]...), good[36:]...)
	for name, b := range map[string][]byte{
		"empty": nil, "not riff": []byte("hello world, this is long enough"), "stereo": stereo,
		"float": float, "no data": noData, "data before fmt": dataFirst, "truncated fmt": good[:20],
	} {
		if _, err := ParseWAV(b); err == nil {
			t.Errorf("%s: want error", name)
		}
	}
}

func para(kind string, sentences ...string) book.Paragraph {
	p := book.Paragraph{Kind: kind}
	for _, s := range sentences {
		p.Sentences = append(p.Sentences, book.Sentence{Text: s})
	}
	return p
}

func TestChunkChapter(t *testing.T) {
	long := strings.Repeat("a", 200) + ". "
	paras := []book.Paragraph{
		para(book.KindHeading, "Chương 1"),
		para(book.KindText, "Một.", "Hai.", "Ba."),
		para(book.KindText, long+"x", strings.Repeat("b", 150)), // 2nd sentence does not fit with the 1st
	}
	chunks := ChunkChapter(paras)
	if len(chunks) != 4 {
		t.Fatalf("chunks = %d: %+v", len(chunks), chunks)
	}
	if !chunks[0].Heading || !chunks[0].ParagraphEnd || chunks[0].Text != "Chương 1" {
		t.Fatalf("heading chunk = %+v", chunks[0])
	}
	if chunks[1].Text != "Một. Hai. Ba." || len(chunks[1].Sentences) != 3 || chunks[1].Sentences[2] != 3 || chunks[1].Heading {
		t.Fatalf("chunk 1 = %+v", chunks[1])
	}
	if chunks[2].ParagraphEnd || !chunks[3].ParagraphEnd || chunks[3].Sentences[0] != 5 {
		t.Fatalf("paragraph ends wrong: %+v %+v", chunks[2], chunks[3])
	}
	for _, c := range chunks {
		if utf8.RuneCountInString(c.Text) > MaxChunkChars || len(c.Weights) != len(c.Sentences) {
			t.Fatalf("bad chunk %+v", c)
		}
	}
}

func TestChunkSplitsLongSentencesWithoutBreakingWords(t *testing.T) {
	text := strings.Repeat("từ ngữ dài, ", 60) + "kết thúc" // ~730 chars with commas
	chunks := ChunkChapter([]book.Paragraph{para(book.KindText, "Mở đầu.", text, "Cuối.")})
	if len(chunks) < 4 {
		t.Fatalf("chunks = %d", len(chunks))
	}
	var joined []string
	for _, c := range chunks[1 : len(chunks)-1] {
		if utf8.RuneCountInString(c.Text) > MaxChunkChars {
			t.Fatalf("too long: %d", utf8.RuneCountInString(c.Text))
		}
		if len(c.Sentences) != 1 || c.Sentences[0] != 1 {
			t.Fatalf("pieces belong to sentence 1: %+v", c)
		}
		joined = append(joined, c.Text)
	}
	if strings.Join(strings.Fields(strings.Join(joined, " ")), " ") != strings.Join(strings.Fields(text), " ") {
		t.Fatal("split pieces must rebuild the sentence")
	}
	if chunks[len(chunks)-1].Text != "Cuối." || !chunks[len(chunks)-1].ParagraphEnd {
		t.Fatalf("last chunk = %+v", chunks[len(chunks)-1])
	}
}

func TestChunkSplitsTextWithoutSpacesOrCommas(t *testing.T) {
	chunks := ChunkChapter([]book.Paragraph{para(book.KindText, strings.Repeat("x", 650))})
	if len(chunks) != 3 {
		t.Fatalf("chunks = %d", len(chunks))
	}
	chunks = ChunkChapter([]book.Paragraph{para(book.KindText, strings.Repeat("word ", 130)), para(book.KindText, "  ")})
	if len(chunks) != 3 || strings.HasPrefix(chunks[1].Text, " ") {
		t.Fatalf("space split = %d", len(chunks))
	}
}

func units(secs ...int) []Unit {
	u := make([]Unit, len(secs))
	for i, s := range secs {
		u[i] = Unit{Length: time.Duration(abs(s)) * time.Second, ParagraphEnd: s > 0}
	}
	return u
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func TestPlanParts(t *testing.T) {
	cases := []struct {
		name string
		in   []Unit
		want [][2]int
	}{
		{"empty", nil, nil},
		{"short chapter is one part", units(20, 30, 40), [][2]int{{0, 3}}},
		{"close at first paragraph end past 300s", units(-100, -100, 100, 200, 100), [][2]int{{0, 3}, {3, 5}}},
		{"no paragraph end: cut at 480s chunk boundary", units(-200, -200, -200, -200, -200, 100), [][2]int{{0, 2}, {2, 4}, {4, 6}}},
		{"tiny tail merges into previous", units(-290, 60, 50), [][2]int{{0, 3}}},
		{"tail not merged when result is too long", units(-480, 80), [][2]int{{0, 1}, {1, 2}}},
		{"single huge unit stands alone", units(-900, 10), [][2]int{{0, 1}, {1, 2}}},
	}
	for _, c := range cases {
		got := PlanParts(c.in)
		if len(got) != len(c.want) {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("%s: got %v want %v", c.name, got, c.want)
			}
		}
	}
}

func TestPlanPartsStaysWithinLimits(t *testing.T) {
	var in []Unit
	for i := 0; i < 400; i++ {
		in = append(in, Unit{Length: time.Duration(7+i%11) * time.Second, ParagraphEnd: i%9 == 8})
	}
	parts := PlanParts(in)
	for i, p := range parts {
		d := sum(in[p[0]:p[1]])
		if d > MergedMaxPart || (i < len(parts)-1 && d < MinPart-30*time.Second) {
			t.Fatalf("part %d lasts %v", i, d)
		}
		if i > 0 && parts[i-1][1] != p[0] {
			t.Fatal("parts must be contiguous")
		}
	}
	if parts[0][0] != 0 || parts[len(parts)-1][1] != len(in) {
		t.Fatal("parts must cover every unit")
	}
}

func TestSplitByWeightAndPause(t *testing.T) {
	s := SplitByWeight(10*time.Second, 4*time.Second, []int{1, 3})
	if s[0] != [2]time.Duration{10 * time.Second, 11 * time.Second} || s[1][1] != 14*time.Second {
		t.Fatalf("%v", s)
	}
	if got := SplitByWeight(0, time.Second, []int{0}); got[0][1] != 0 {
		t.Fatalf("zero weights: %v", got)
	}
	if PauseAfter(Chunk{ParagraphEnd: true, Heading: true}) != PauseHeading ||
		PauseAfter(Chunk{ParagraphEnd: true}) != PauseParagraph || PauseAfter(Chunk{}) != PauseChunk {
		t.Fatal("pauses")
	}
	if len(Silence(1000, 500*time.Millisecond)) != 1000 {
		t.Fatal("silence length")
	}
}

func TestRecordStateAndTextHash(t *testing.T) {
	a := []book.Paragraph{{Sentences: []book.Sentence{{ID: "x-0"}, {ID: "y-1"}}}}
	b := []book.Paragraph{{Sentences: []book.Sentence{{ID: "x-0"}}}, {Sentences: []book.Sentence{{ID: "y-1"}}}}
	if TextHash(a) == TextHash(b) {
		t.Fatal("paragraph structure must change the hash")
	}
	if StateOf(nil, "v", 1, a) != StateNone || StateOf(&Record{}, "v", 1, a) != StateNone {
		t.Fatal("none")
	}
	r := &Record{Voice: "v", Speed: 1, TextHash: TextHash(a), Parts: []PartInfo{{DurationSeconds: 2}, {DurationSeconds: 3}}}
	if StateOf(r, "v", 1, a) != StateReady || r.TotalSeconds() != 5 {
		t.Fatal("ready")
	}
	for _, c := range []struct {
		v string
		s float64
		p []book.Paragraph
	}{{"w", 1, a}, {"v", 1.2, a}, {"v", 1, b}} {
		if StateOf(r, c.v, c.s, c.p) != StateStale {
			t.Fatalf("stale for %+v", c)
		}
	}
}

func TestPartPathValidation(t *testing.T) {
	dir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(dir, "audio"), 0o700)
	_ = os.WriteFile(filepath.Join(dir, "audio", "aaaaaaaaaaaa-01.m4a"), []byte("x"), 0o600)
	if p, err := PartPath(dir, "aaaaaaaaaaaa", 1); err != nil || !strings.HasSuffix(p, "aaaaaaaaaaaa-01.m4a") {
		t.Fatalf("%q %v", p, err)
	}
	for _, c := range []struct {
		id string
		n  int
	}{{"../x", 1}, {"aaaaaaaaaaaa", 0}, {"aaaaaaaaaaaa", 1000}, {"aaaaaaaaaaaa", 2}} {
		if _, err := PartPath(dir, c.id, c.n); !errors.Is(err, book.ErrNotFound) {
			t.Errorf("%+v = %v", c, err)
		}
	}
}

func TestLoadRecordErrors(t *testing.T) {
	store, err := book.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	bk, err := store.Create(book.NewBook{
		Title: "T", Language: "en",
		Chapters: []book.NewChapter{{Title: "C1", Paragraphs: []book.RawParagraph{{Kind: book.KindText, Text: "Hello."}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	cid := bk.Chapters[0].ID
	if r, err := LoadRecord(store.DB(), bk.ID, cid); r != nil || err != nil {
		t.Fatal("missing record must be (nil, nil)")
	}
	if _, err := ParseRecord(cid, []byte("{bad")); err == nil {
		t.Fatal("want decode error")
	}
}

func TestLoadTimingAndTextHashParity(t *testing.T) {
	store, err := book.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	bk, err := store.Create(book.NewBook{
		Title: "T", Language: "en",
		Chapters: []book.NewChapter{{Title: "C1", Paragraphs: []book.RawParagraph{{Kind: book.KindText, Text: "Hello."}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	cid := bk.Chapters[0].ID
	if tm, err := LoadTiming(store.DB(), bk.ID, cid, 1); tm != nil || err != nil {
		t.Fatalf("missing timing = (%v, %v), want (nil, nil)", tm, err)
	}
	raw := `{"part":1,"durationSeconds":2.5,"sentences":[{"id":"s-0","start":0,"end":2.5}]}`
	rec := Record{
		Voice: "v", Language: "en", Speed: 1.0, TextHash: "h", CreatedAt: time.Now().UTC(),
		Parts: []PartInfo{
			{Index: 1, File: cid + "-01.m4a", DurationSeconds: 2.5, FirstSentence: "s-0", LastSentence: "s-0", Size: 10},
			{Index: 2, File: cid + "-02.m4a", DurationSeconds: 1.0, FirstSentence: "s-1", LastSentence: "s-1", Size: 10},
		},
	}
	if err := SaveRecord(store.DB(), bk.ID, cid, rec, map[int][]byte{1: []byte(raw), 2: []byte("{bad")}); err != nil {
		t.Fatal(err)
	}
	data, err := LoadTimingData(store.DB(), bk.ID, cid, 1)
	if err != nil || string(data) != raw {
		t.Fatalf("LoadTimingData = (%q, %v)", data, err)
	}
	tm, err := LoadTiming(store.DB(), bk.ID, cid, 1)
	if err != nil || tm == nil || tm.Part != 1 || tm.DurationSeconds != 2.5 || len(tm.Sentences) != 1 {
		t.Fatalf("LoadTiming = (%+v, %v)", tm, err)
	}
	if _, err := LoadTiming(store.DB(), bk.ID, cid, 2); err == nil {
		t.Fatal("want decode error for invalid timing json")
	}
	paras := []book.Paragraph{{Kind: book.KindText, Sentences: []book.Sentence{{ID: "s-0", Text: "Hi."}}}}
	if TextHash(paras) != book.TextHash(paras) {
		t.Fatal("narrate.TextHash must match book.TextHash")
	}
}

// --- Manager ---

type fakeSynth struct {
	calls atomic.Int32
	fail  func(text string) error
	perCh time.Duration
	rate  int
	gate  chan struct{}
}

func (f *fakeSynth) Synthesize(ctx context.Context, text, lang, voice string, speed float64) (tts.Audio, error) {
	f.calls.Add(1)
	if f.gate != nil {
		select {
		case <-f.gate:
		case <-ctx.Done():
			return tts.Audio{}, ctx.Err()
		}
	}
	if f.fail != nil {
		if err := f.fail(text); err != nil {
			return tts.Audio{}, err
		}
	}
	rate := f.rate
	if rate == 0 {
		rate = 24000
	}
	per := f.perCh
	if per == 0 {
		per = 50 * time.Millisecond
	}
	return tts.Audio{WAV: wavBytes(rate, time.Duration(utf8.RuneCountInString(text))*per), SampleRate: rate}, nil
}

type fakeEncoder struct {
	mu   sync.Mutex
	pcms []PCM
	err  error
}

func (e *fakeEncoder) Encode(_ context.Context, pcm PCM, dst string) error {
	if e.err != nil {
		return e.err
	}
	e.mu.Lock()
	e.pcms = append(e.pcms, pcm)
	e.mu.Unlock()
	_ = os.MkdirAll(filepath.Dir(dst), 0o700)
	return os.WriteFile(dst, []byte("m4a"), 0o600)
}

func newBook(t *testing.T) (*book.Store, book.Manifest) {
	t.Helper()
	store, err := book.NewStore(filepath.Join(t.TempDir(), "books"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := store.Create(book.NewBook{
		Title: "T", Language: "vi",
		Chapters: []book.NewChapter{
			{Title: "Một", Paragraphs: []book.RawParagraph{{Kind: book.KindHeading, Text: "Chương một"}, {Kind: book.KindText, Text: "Tôi đi học. Trời mưa."}, {Kind: book.KindText, Text: "Hết."}}},
			{Title: "Hai", Paragraphs: []book.RawParagraph{{Kind: book.KindText, Text: "Chương hai."}}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetVoice(m.ID, "Hải Đăng", 1); err != nil {
		t.Fatal(err)
	}
	return store, m
}

func waitDone(t *testing.T, m *Manager, id string) *Job {
	t.Helper()
	m.Wait()
	j := m.Job(id)
	if j == nil {
		t.Fatal("no job")
	}
	return j
}

func TestManagerNarratesChaptersAndCaches(t *testing.T) {
	store, bk := newBook(t)
	syn, enc := &fakeSynth{}, &fakeEncoder{}
	m := NewManager(store, syn, enc)
	if err := m.Start(bk.ID, nil); err != nil {
		t.Fatal(err)
	}
	job := waitDone(t, m, bk.ID)
	if job.State != JobDone || job.ChunksDone != job.ChunksTotal || job.ChunksTotal != 4 {
		t.Fatalf("job = %+v", job)
	}
	st, err := m.Chapters(bk.ID)
	if err != nil || len(st) != 2 || st[0].State != StateReady || st[0].Parts != 1 || st[0].DurationSeconds <= 0 {
		t.Fatalf("%+v %v", st, err)
	}
	// Manager.Chapters must never load chapter_contents.
	readsBefore := store.ChapterContentReads()
	if _, err := m.Chapters(bk.ID); err != nil {
		t.Fatal(err)
	}
	if delta := store.ChapterContentReads() - readsBefore; delta != 0 {
		t.Fatalf("Manager.Chapters read chapter_contents %d times, want 0", delta)
	}

	cid := bk.Chapters[0].ID
	rec, _ := LoadRecord(store.DB(), bk.ID, cid)
	if rec.Voice != "Hải Đăng" || rec.Language != "vi" || len(rec.Parts) != 1 || rec.Parts[0].Size != 3 {
		t.Fatalf("record = %+v", rec)
	}
	tm, err := LoadTiming(store.DB(), bk.ID, cid, 1)
	if err != nil || tm == nil {
		t.Fatalf("LoadTiming = (%+v, %v)", tm, err)
	}
	if len(tm.Sentences) != 4 || tm.Sentences[0].Start != 0 || tm.Sentences[3].End > tm.DurationSeconds {
		t.Fatalf("timing = %+v", tm)
	}
	for i := 1; i < len(tm.Sentences); i++ {
		if tm.Sentences[i].Start < tm.Sentences[i-1].End-1e-9 {
			t.Fatalf("overlapping sentences: %+v", tm.Sentences)
		}
	}
	if enc.pcms[0].SampleRate != 24000 {
		t.Fatal("encoder must get the service sample rate")
	}

	// Running again is served from the cache.
	before := syn.calls.Load()
	_ = m.Start(bk.ID, nil)
	waitDone(t, m, bk.ID)
	if syn.calls.Load() != before {
		t.Fatalf("cache miss: %d new calls", syn.calls.Load()-before)
	}
}

func readJSON(t *testing.T, path string, v any) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := jsonUnmarshal(b, v); err != nil {
		t.Fatal(err)
	}
}

func TestManagerStaleAfterEditAndVoiceChange(t *testing.T) {
	store, bk := newBook(t)
	m := NewManager(store, &fakeSynth{}, &fakeEncoder{})
	_ = m.Start(bk.ID, nil)
	waitDone(t, m, bk.ID)

	if err := editParagraph(store, bk.ID, bk.Chapters[0].ID, 2, "Hết rồi."); err != nil {
		t.Fatal(err)
	}
	st, _ := m.Chapters(bk.ID)
	if st[0].State != StateStale || st[1].State != StateReady {
		t.Fatalf("after edit: %+v", st)
	}
	_, _ = store.SetVoice(bk.ID, "Mai Anh", 1)
	st, _ = m.Chapters(bk.ID)
	if st[1].State != StateStale {
		t.Fatalf("after voice change: %+v", st)
	}
}

func TestManagerRenarrationReplacesOldParts(t *testing.T) {
	store, bk := newBook(t)
	m := NewManager(store, &fakeSynth{}, &fakeEncoder{})
	_ = m.Start(bk.ID, []string{bk.Chapters[1].ID})
	waitDone(t, m, bk.ID)
	dir, _ := store.Dir(bk.ID)
	stray := filepath.Join(dir, "audio", bk.Chapters[1].ID+"-07.m4a")
	_ = os.WriteFile(stray, []byte("old"), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "timing", bk.Chapters[1].ID+"-07.json"), []byte("{}"), 0o600)
	_ = m.Start(bk.ID, []string{bk.Chapters[1].ID})
	waitDone(t, m, bk.ID)
	if _, err := os.Stat(stray); !os.IsNotExist(err) {
		t.Fatal("stale part must be removed")
	}
	if _, err := os.Stat(filepath.Join(dir, "audio", bk.Chapters[1].ID+"-01.m4a")); err != nil {
		t.Fatal("new part must exist")
	}
}

func TestManagerSkipsExcludedAndValidatesRequests(t *testing.T) {
	store, bk := newBook(t)
	ex := book.LeaveOut
	_, _ = store.UpdateChapter(bk.ID, bk.Chapters[1].ID, nil, &ex)
	m := NewManager(store, &fakeSynth{}, &fakeEncoder{})
	if err := m.Start(bk.ID, []string{bk.Chapters[1].ID}); !errors.Is(err, book.ErrInvalid) {
		t.Fatalf("excluded chapter = %v", err)
	}
	if err := m.Start(bk.ID, []string{"aaaaaaaaaaaa"}); !errors.Is(err, book.ErrInvalid) {
		t.Fatalf("unknown chapter = %v", err)
	}
	if err := m.Start("aaaaaaaaaaaa", nil); !errors.Is(err, book.ErrNotFound) {
		t.Fatalf("unknown book = %v", err)
	}
	_ = m.Start(bk.ID, nil)
	job := waitDone(t, m, bk.ID)
	if job.ChunksTotal != 3 {
		t.Fatalf("excluded chapter must be skipped: %+v", job)
	}
	_, _ = store.Delete, 0
	ex = book.Narrate
	_, _ = store.UpdateChapter(bk.ID, bk.Chapters[1].ID, nil, &ex)
	_, _ = store.UpdateChapter(bk.ID, bk.Chapters[0].ID, nil, func() *book.Choice { c := book.LeaveOut; return &c }())
	_, _ = store.UpdateChapter(bk.ID, bk.Chapters[1].ID, nil, func() *book.Choice { c := book.LeaveOut; return &c }())
	if err := m.Start(bk.ID, nil); !errors.Is(err, book.ErrInvalid) {
		t.Fatalf("nothing to narrate = %v", err)
	}
	if m.Job("bbbbbbbbbbbb") != nil {
		t.Fatal("job of another book must be hidden")
	}
}

func TestManagerRequiresVoice(t *testing.T) {
	store, bk := newBook(t)
	_, _ = store.SetVoice(bk.ID, "", 1)
	m := NewManager(store, &fakeSynth{}, &fakeEncoder{})
	if err := m.Start(bk.ID, nil); !errors.Is(err, book.ErrInvalid) {
		t.Fatalf("%v", err)
	}
}

func TestManagerReportsFailuresAndContinues(t *testing.T) {
	store, bk := newBook(t)
	syn := &fakeSynth{fail: func(text string) error {
		if strings.Contains(text, "Chương hai") {
			return errors.New("engine exploded")
		}
		return nil
	}}
	m := NewManager(store, syn, &fakeEncoder{})
	_ = m.Start(bk.ID, nil)
	job := waitDone(t, m, bk.ID)
	if job.State != JobFailed || len(job.Failures) != 1 || !strings.Contains(job.Failures[0].Error, "engine exploded") {
		t.Fatalf("job = %+v", job)
	}
	st, _ := m.Chapters(bk.ID)
	if st[0].State != StateReady || st[1].State != "failed" || st[1].Error == "" {
		t.Fatalf("states = %+v", st)
	}
}

func TestManagerEncoderAndBadAudioErrors(t *testing.T) {
	store, bk := newBook(t)
	m := NewManager(store, &fakeSynth{}, &fakeEncoder{err: errors.New("ffmpeg not found on PATH")})
	_ = m.Start(bk.ID, nil)
	if j := waitDone(t, m, bk.ID); j.State != JobFailed || !strings.Contains(j.Failures[0].Error, "ffmpeg") {
		t.Fatalf("%+v", j)
	}

	store2, bk2 := newBook(t)
	bad := &badWAVSynth{}
	m2 := NewManager(store2, bad, &fakeEncoder{})
	_ = m2.Start(bk2.ID, nil)
	if j := waitDone(t, m2, bk2.ID); j.State != JobFailed {
		t.Fatalf("%+v", j)
	}

	store3, bk3 := newBook(t)
	m3 := NewManager(store3, &mixedRateSynth{}, &fakeEncoder{})
	_ = m3.Start(bk3.ID, nil)
	if j := waitDone(t, m3, bk3.ID); j.State != JobFailed || !strings.Contains(j.Failures[0].Error, "sample rate") {
		t.Fatalf("%+v", j)
	}
}

type badWAVSynth struct{}

func (badWAVSynth) Synthesize(context.Context, string, string, string, float64) (tts.Audio, error) {
	return tts.Audio{WAV: []byte("not a wav at all, sorry")}, nil
}

type mixedRateSynth struct{ n int }

func (s *mixedRateSynth) Synthesize(_ context.Context, text, _, _ string, _ float64) (tts.Audio, error) {
	s.n++
	return tts.Audio{WAV: wavBytes(16000+s.n*8000, time.Second)}, nil
}

func TestManagerBusyAndCancel(t *testing.T) {
	store, bk := newBook(t)
	syn := &fakeSynth{gate: make(chan struct{})}
	m := NewManager(store, syn, &fakeEncoder{})
	if err := m.Start(bk.ID, nil); err != nil {
		t.Fatal(err)
	}
	if err := m.Start(bk.ID, nil); !errors.Is(err, ErrBusy) {
		t.Fatalf("second start = %v", err)
	}
	st, _ := m.Chapters(bk.ID)
	running := false
	for _, s := range st {
		running = running || s.State == "running"
	}
	_ = running // the chapter id is set once the goroutine starts; either state is acceptable here
	m.Cancel()
	job := waitDone(t, m, bk.ID)
	if job.State != JobCancelled || len(job.Failures) != 0 {
		t.Fatalf("job = %+v", job)
	}
	m.Cancel() // no job running: harmless
	// A new job can start after cancel.
	close(syn.gate)
	if err := m.Start(bk.ID, nil); err != nil {
		t.Fatal(err)
	}
	if j := waitDone(t, m, bk.ID); j.State != JobDone {
		t.Fatalf("%+v", j)
	}
}

func TestManagerMultiPartChapter(t *testing.T) {
	store, err := book.NewStore(filepath.Join(t.TempDir(), "books"))
	if err != nil {
		t.Fatal(err)
	}
	var paras []book.RawParagraph
	for i := 0; i < 40; i++ {
		paras = append(paras, book.RawParagraph{Kind: book.KindText, Text: strings.Repeat("Câu số một. ", 10) + "Hết đoạn."})
	}
	bk, err := store.Create(book.NewBook{Title: "Long", Language: "vi", Chapters: []book.NewChapter{{Title: "Dài", Paragraphs: paras}}})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = store.SetVoice(bk.ID, "v", 1)
	// About 52 s per paragraph, 35 minutes in all: a multi-part chapter.
	enc := &fakeEncoder{}
	m := NewManager(store, &fakeSynth{perCh: 400 * time.Millisecond, rate: 8000}, enc)
	_ = m.Start(bk.ID, nil)
	if j := waitDone(t, m, bk.ID); j.State != JobDone {
		t.Fatalf("%+v", j)
	}
	rec, _ := LoadRecord(store.DB(), bk.ID, bk.Chapters[0].ID)
	if len(rec.Parts) < 2 {
		t.Fatalf("parts = %d", len(rec.Parts))
	}
	for i, p := range rec.Parts {
		if p.DurationSeconds > MergedMaxPart.Seconds() || (i < len(rec.Parts)-1 && p.DurationSeconds < 240) {
			t.Fatalf("part %d lasts %.0f s", i+1, p.DurationSeconds)
		}
	}
	if rec.Parts[0].LastSentence == rec.Parts[1].FirstSentence {
		t.Fatal("parts must not share a sentence")
	}
}

func jsonUnmarshal(b []byte, v any) error { return json.Unmarshal(b, v) }

func TestPlanPartsKeepsLongSentencesAndHeadingsTogether(t *testing.T) {
	// The 480 s limit falls between two pieces of one sentence: the cut moves to before the sentence.
	in := []Unit{{Length: 300 * time.Second}, {Length: 100 * time.Second}, {Length: 100 * time.Second, Continues: true}, {Length: 50 * time.Second, ParagraphEnd: true}}
	parts := PlanParts(in)
	for _, p := range parts {
		if p[0] > 0 && in[p[0]].Continues {
			t.Fatalf("part starts on a continuation: %v", parts)
		}
	}
	// A heading at the 300 s mark does not close the Part.
	in = []Unit{{Length: 310 * time.Second, ParagraphEnd: true, Heading: true}, {Length: 40 * time.Second, ParagraphEnd: true}}
	if got := PlanParts(in); len(got) != 1 {
		t.Fatalf("heading closed a part: %v", got)
	}
}

func TestChunkMarksContinuations(t *testing.T) {
	chunks := ChunkChapter([]book.Paragraph{para(book.KindText, strings.Repeat("từ dài ", 100))})
	if len(chunks) < 2 || chunks[0].Continues || !chunks[1].Continues {
		t.Fatalf("%+v", chunks)
	}
}

func TestManagerRejectsShortAudioAndDoesNotCacheIt(t *testing.T) {
	store, bk := newBook(t)
	m := NewManager(store, shortSynth{}, &fakeEncoder{})
	_ = m.Start(bk.ID, nil)
	j := waitDone(t, m, bk.ID)
	if j.State != JobFailed || !strings.Contains(j.Failures[0].Error, "too short") {
		t.Fatalf("%+v", j)
	}
	dir, _ := store.Dir(bk.ID)
	if entries, _ := os.ReadDir(filepath.Join(dir, "cache", "tts")); len(entries) != 0 {
		t.Fatalf("bad audio was cached: %d files", len(entries))
	}
	empty := NewManager(store, emptySynth{}, &fakeEncoder{})
	_ = empty.Start(bk.ID, nil)
	if j := waitDone(t, empty, bk.ID); !strings.Contains(j.Failures[0].Error, "empty") {
		t.Fatalf("%+v", j)
	}
}

type shortSynth struct{}

func (shortSynth) Synthesize(context.Context, string, string, string, float64) (tts.Audio, error) {
	return tts.Audio{WAV: wavBytes(8000, 20*time.Millisecond)}, nil
}

type emptySynth struct{}

func (emptySynth) Synthesize(context.Context, string, string, string, float64) (tts.Audio, error) {
	return tts.Audio{WAV: wavBytes(8000, 0)}, nil
}

func TestManagerResynthesizesDamagedCacheEntries(t *testing.T) {
	store, bk := newBook(t)
	syn := &fakeSynth{}
	m := NewManager(store, syn, &fakeEncoder{})
	_ = m.Start(bk.ID, nil)
	waitDone(t, m, bk.ID)
	dir, _ := store.Dir(bk.ID)
	folder := filepath.Join(dir, "cache", "tts", bk.Chapters[0].ID)
	entries, _ := os.ReadDir(folder)
	_ = os.WriteFile(filepath.Join(folder, entries[0].Name()), []byte("garbage"), 0o600)
	before := syn.calls.Load()
	_ = m.Start(bk.ID, []string{bk.Chapters[0].ID, bk.Chapters[1].ID})
	if j := waitDone(t, m, bk.ID); j.State != JobDone || syn.calls.Load() != before+1 {
		t.Fatalf("%+v calls=%d", j, syn.calls.Load()-before)
	}
}

func TestManagerInvalidatesRecordBeforeRewriting(t *testing.T) {
	store, bk := newBook(t)
	m := NewManager(store, &fakeSynth{}, &fakeEncoder{})
	_ = m.Start(bk.ID, nil)
	waitDone(t, m, bk.ID)
	_, _ = store.SetVoice(bk.ID, "Mai Anh", 1)
	m2 := NewManager(store, &fakeSynth{}, &fakeEncoder{err: errors.New("disk full")})
	_ = m2.Start(bk.ID, nil)
	waitDone(t, m2, bk.ID)
	st, _ := m2.Chapters(bk.ID)
	if st[0].State == StateReady || st[0].State == StateStale {
		t.Fatalf("a half-rewritten chapter must not look usable: %+v", st[0])
	}
}

func TestManagerStopsWhenBookIsDeleted(t *testing.T) {
	store, bk := newBook(t)
	syn := &fakeSynth{gate: make(chan struct{})}
	m := NewManager(store, syn, &fakeEncoder{})
	_ = m.Start(bk.ID, nil)
	dir, _ := store.Dir(bk.ID)
	_ = store.Delete(bk.ID)
	close(syn.gate)
	j := waitDone(t, m, bk.ID)
	if j.State != JobFailed || !strings.Contains(j.Failures[0].Error, "removed") {
		t.Fatalf("%+v", j)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("the book folder must not be recreated")
	}
}

func TestManagerNamesExcludedChapterInRequest(t *testing.T) {
	store, bk := newBook(t)
	ex := book.LeaveOut
	_, _ = store.UpdateChapter(bk.ID, bk.Chapters[1].ID, nil, &ex)
	m := NewManager(store, &fakeSynth{}, &fakeEncoder{})
	err := m.Start(bk.ID, []string{bk.Chapters[1].ID})
	if !errors.Is(err, book.ErrInvalid) || !strings.Contains(err.Error(), "not set to Narrate") {
		t.Fatalf("%v", err)
	}
}

func TestStartAllSkipsReadyChapters(t *testing.T) {
	store, bk := newBook(t)
	syn := &fakeSynth{}
	m := NewManager(store, syn, &fakeEncoder{})
	_ = m.Start(bk.ID, []string{bk.Chapters[0].ID})
	waitDone(t, m, bk.ID)
	before := syn.calls.Load()
	if err := m.Start(bk.ID, nil); err != nil {
		t.Fatal(err)
	}
	j := waitDone(t, m, bk.ID)
	if len(j.Plan) != 1 || j.Plan[0] != bk.Chapters[1].ID || j.State != JobDone || syn.calls.Load() == before {
		t.Fatalf("only the chapter without audio should be narrated: %+v", j)
	}
	// Everything ready: starting all is refused, naming a chapter replaces it.
	if err := m.Start(bk.ID, nil); !errors.Is(err, book.ErrInvalid) {
		t.Fatalf("all ready: %v", err)
	}
	if err := m.Start(bk.ID, []string{bk.Chapters[0].ID}); err != nil {
		t.Fatalf("narrate again: %v", err)
	}
	if j := waitDone(t, m, bk.ID); len(j.Plan) != 1 || j.Plan[0] != bk.Chapters[0].ID {
		t.Fatalf("%+v", j)
	}
}

func TestStartAllNarratesStaleAndFailedChapters(t *testing.T) {
	store, bk := newBook(t)
	m := NewManager(store, &fakeSynth{}, &fakeEncoder{})
	_ = m.Start(bk.ID, nil)
	waitDone(t, m, bk.ID)
	_, _ = store.SetVoice(bk.ID, "Mai Anh", 1) // every chapter is now outdated
	if err := m.Start(bk.ID, nil); err != nil {
		t.Fatal(err)
	}
	if j := waitDone(t, m, bk.ID); len(j.Plan) != len(bk.Chapters) {
		t.Fatalf("outdated chapters must be narrated: %+v", j)
	}
}

func TestJobReportsPlanFinishedAndChapterProgress(t *testing.T) {
	store, bk := newBook(t)
	gate := make(chan struct{})
	syn := &gatedSynth{gate: gate, entered: make(chan struct{}, 16)}
	m := NewManager(store, syn, &fakeEncoder{})
	if err := m.Start(bk.ID, nil); err != nil {
		t.Fatal(err)
	}
	<-syn.entered // inside the first chunk of the first chapter
	j := m.Job(bk.ID)
	if j.ChapterNumber != 1 || j.ChapterID != bk.Chapters[0].ID || j.ChapterChunksTotal == 0 || len(j.Plan) != len(bk.Chapters) || len(j.Finished) != 0 {
		t.Fatalf("running: %+v", j)
	}
	m.Cancel() // pause
	close(gate)
	m.Wait()
	j = m.Job(bk.ID)
	if j.State != JobCancelled || j.ChapterNumber != 0 || len(j.Finished) >= len(j.Plan) {
		t.Fatalf("paused: %+v", j)
	}
	// Resume: the chapters of the plan that are not finished.
	var rest []string
	for _, id := range j.Plan {
		done := false
		for _, f := range j.Finished {
			done = done || f == id
		}
		if !done {
			rest = append(rest, id)
		}
	}
	if err := m.Start(bk.ID, rest); err != nil {
		t.Fatal(err)
	}
	if j := waitDone(t, m, bk.ID); j.State != JobDone || len(j.Finished) != len(rest) {
		t.Fatalf("resumed: %+v", j)
	}
}

// gatedSynth blocks every call until gate is closed, and says when a call has started.
type gatedSynth struct {
	gate    chan struct{}
	entered chan struct{}
}

func (g *gatedSynth) Synthesize(ctx context.Context, text, _, _ string, _ float64) (tts.Audio, error) {
	g.entered <- struct{}{}
	select {
	case <-g.gate:
	case <-ctx.Done():
		return tts.Audio{}, ctx.Err()
	}
	return tts.Audio{WAV: wavBytes(8000, time.Duration(len([]rune(text)))*20*time.Millisecond)}, nil
}

func TestStartReplaceNarratesAgainWithoutTheCache(t *testing.T) {
	store, bk := newBook(t)
	syn := &fakeSynth{}
	m := NewManager(store, syn, &fakeEncoder{})
	ch := []string{bk.Chapters[0].ID}
	_ = m.Start(bk.ID, ch)
	waitDone(t, m, bk.ID)
	first := syn.calls.Load()
	_ = m.Start(bk.ID, ch) // named, but cached: no new synthesis
	waitDone(t, m, bk.ID)
	if syn.calls.Load() != first {
		t.Fatalf("a plain start must reuse the cache: %d -> %d", first, syn.calls.Load())
	}
	if err := m.StartReplace(bk.ID, ch); err != nil {
		t.Fatal(err)
	}
	if j := waitDone(t, m, bk.ID); j.State != JobDone || syn.calls.Load() != first*2 {
		t.Fatalf("replace must synthesize every passage again: %+v calls=%d", j, syn.calls.Load())
	}
	if err := m.StartReplace(bk.ID, nil); !errors.Is(err, book.ErrInvalid) {
		t.Fatalf("replace without chapters: %v", err)
	}
}

func TestChaptersParsesTheManifestOncePerCall(t *testing.T) {
	store, err := book.NewStore(filepath.Join(t.TempDir(), "books"))
	if err != nil {
		t.Fatal(err)
	}
	nb := book.NewBook{Title: "Big", Language: "vi"}
	for i := 0; i < 300; i++ {
		nb.Chapters = append(nb.Chapters, book.NewChapter{Title: "C", Paragraphs: []book.RawParagraph{{Kind: book.KindText, Text: "Xin chào."}}})
	}
	bk, err := store.Create(nb)
	if err != nil {
		t.Fatal(err)
	}
	m := NewManager(store, &fakeSynth{}, &fakeEncoder{})
	before := store.ManifestReads()
	st, err := m.Chapters(bk.ID)
	if err != nil || len(st) != 300 {
		t.Fatalf("%d statuses, %v", len(st), err)
	}
	// Get and Dir read it once each; the 300 Chapters must not read it again.
	if n := store.ManifestReads() - before; n > 3 {
		t.Fatalf("manifest parsed %d times for 300 chapters", n)
	}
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

func (f *fakeSynth) CacheScope() string { return "" }

func (badWAVSynth) CacheScope() string { return "" }

func (s *mixedRateSynth) CacheScope() string { return "" }

func (shortSynth) CacheScope() string { return "" }

func (emptySynth) CacheScope() string { return "" }

func (g *gatedSynth) CacheScope() string { return "" }
