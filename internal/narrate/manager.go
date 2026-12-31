package narrate

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/safari3308/audiobook/internal/activity"
	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/tts"
	"github.com/safari3308/audiobook/internal/wav"
)

// ErrBusy is returned when a narration job is already running.
var ErrBusy = errors.New("a narration job is already running")

// Synth is the part of the TTS client the pipeline needs.
type Synth interface {
	Synthesize(ctx context.Context, text, lang, voice string, speed float64) (tts.Audio, error)
	// CacheScope goes into the key of every cached passage; see tts.Service.
	CacheScope() string
}

// Job states.
const (
	JobRunning   = "running"
	JobDone      = "done"
	JobFailed    = "failed"
	JobCancelled = "cancelled"
)

// ChapterFailure explains why one chapter could not be narrated.
type ChapterFailure struct {
	ChapterID string `json:"chapterId"`
	Error     string `json:"error"`
}

// Job is a snapshot of the current or last narration job.
type Job struct {
	// ID tells a job from the one before, whose entries the Console still holds.
	ID          string           `json:"id,omitempty"`
	BookID      string           `json:"bookId"`
	State       string           `json:"state"`
	ChapterID   string           `json:"chapterId,omitempty"`
	ChunksDone  int              `json:"chunksDone"`
	ChunksTotal int              `json:"chunksTotal"`
	Failures    []ChapterFailure `json:"failures,omitempty"`
	// Plan lists the chapters the job narrates, in order; Finished lists those narrated so far. A paused
	// job is resumed by starting again with the chapters of Plan that are not in Finished.
	Plan     []string `json:"plan,omitempty"`
	Finished []string `json:"finished,omitempty"`
	// VoiceChanged is set on a paused job when the Book's voice or speed was saved afterwards: the plan
	// no longer applies, so it has nothing to resume.
	VoiceChanged bool `json:"voiceChanged,omitempty"`
	// ChapterNumber is the 1-based position of the running chapter in Plan; ChapterChunksDone and
	// ChapterChunksTotal count the passages of that chapter.
	ChapterNumber      int `json:"chapterNumber,omitempty"`
	ChapterChunksDone  int `json:"chapterChunksDone,omitempty"`
	ChapterChunksTotal int `json:"chapterChunksTotal,omitempty"`
}

// ChapterStatus is one chapter's narration state for the UI.
type ChapterStatus struct {
	ID              string  `json:"id"`
	State           string  `json:"state"` // none, ready, stale, running, failed
	Parts           int     `json:"parts"`
	DurationSeconds float64 `json:"durationSeconds"`
	AudioVersion    string  `json:"audioVersion,omitempty"` // see Record.Version; empty without audio
	Error           string  `json:"error,omitempty"`
}

// Manager runs one narration job at a time.
type Manager struct {
	books *book.Store
	synth Synth
	enc   Encoder

	log *activity.Log

	jobs   int64
	mu     sync.Mutex
	job    *Job
	cancel context.CancelFunc
	done   chan struct{}
}

// NewManager builds a manager.
func NewManager(books *book.Store, synth Synth, enc Encoder) *Manager {
	return &Manager{books: books, synth: synth, enc: enc, log: activity.New(activity.Secrets{})}
}

type chapterPlan struct {
	bookID  string
	meta    book.ChapterMeta
	content book.ChapterContent
	chunks  []Chunk
	// fresh makes the chapter ignore cached passages and ask the TTS service again.
	fresh bool
}

// Start begins narrating the given chapters. Named chapters are always narrated, which replaces audio
// they already have. With no ids it narrates every chapter set to Narrate that is not already ready.
func (m *Manager) Start(bookID string, ids []string) error { return m.start(bookID, ids, false) }

// StartReplace is Start for named chapters, but every passage is narrated again instead of being taken
// from the cache, so a chapter that already has audio gets a new take.
func (m *Manager) StartReplace(bookID string, ids []string) error {
	if len(ids) == 0 {
		return fmt.Errorf("%w: name the chapters to narrate again", book.ErrInvalid)
	}
	return m.start(bookID, ids, true)
}

func (m *Manager) start(bookID string, ids []string, fresh bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.job != nil && m.job.State == JobRunning {
		return ErrBusy
	}
	man, err := m.books.Get(bookID)
	if err != nil {
		return err
	}
	if man.Voice == "" {
		return fmt.Errorf("%w: choose a narrator voice first", book.ErrInvalid)
	}
	speed := man.Speed
	if speed == 0 {
		speed = book.DefaultSpeed
	}
	dir, err := m.books.Dir(bookID)
	if err != nil {
		return err
	}

	named := len(ids) > 0
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	var plans []chapterPlan
	total := 0
	skipped := 0
	for _, cm := range man.Chapters {
		if cm.Excluded && want[cm.ID] {
			return fmt.Errorf("%w: chapter %q is not set to Narrate", book.ErrInvalid, cm.Title)
		}
		if cm.Excluded || (named && !want[cm.ID]) {
			delete(want, cm.ID)
			continue
		}
		delete(want, cm.ID)
		content, err := m.books.ChapterContent(bookID, cm.ID)
		if err != nil {
			return err
		}
		if !named {
			rec, err := LoadRecord(m.books.DB(), bookID, cm.ID)
			if err != nil {
				return err
			}
			if m.stateOf(rec, man.Voice, speed, content.Paragraphs) == "ready" {
				skipped++
				continue
			}
		}
		chunks := ChunkChapter(content.Paragraphs)
		plans = append(plans, chapterPlan{bookID: bookID, meta: cm, content: content, chunks: chunks, fresh: fresh})
		total += len(chunks)
	}
	if len(want) > 0 {
		return fmt.Errorf("%w: the request names an unknown chapter or one that is not set to Narrate", book.ErrInvalid)
	}
	if len(plans) == 0 {
		if skipped > 0 {
			return fmt.Errorf("%w: every chapter is already narrated; narrate a chapter again to replace it", book.ErrInvalid)
		}
		return fmt.Errorf("%w: no chapters to narrate", book.ErrInvalid)
	}
	planIDs := make([]string, len(plans))
	for i, p := range plans {
		planIDs[i] = p.meta.ID
	}

	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	m.done = make(chan struct{})
	m.jobs++
	m.job = &Job{ID: strconv.FormatInt(time.Now().UnixNano(), 36) + "-" + strconv.FormatInt(m.jobs, 36), BookID: bookID, State: JobRunning, ChunksTotal: total, Plan: planIDs}
	go m.run(ctx, dir, man, speed, plans, m.done)
	return nil
}

func speedOrDefault(s float64) float64 {
	if s == 0 {
		return book.DefaultSpeed
	}
	return s
}

// runningLocked reports whether a job for bookID is running (which includes one being paused: its state
// changes only when its goroutine has stopped).
func (m *Manager) runningLocked(bookID string) bool {
	return m.job != nil && m.job.BookID == bookID && m.job.State == JobRunning
}

// Running reports whether a narration job for the Book is running or being paused.
func (m *Manager) Running(bookID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.runningLocked(bookID)
}

// SetVoice saves the Narrator Voice and speed. It refuses with ErrBusy while the Book's job runs, so the
// voice cannot change under a job, and it marks a paused job of the Book as having an outdated plan when
// the voice or speed really changed. Taking m.mu makes the check and the save atomic against Start.
func (m *Manager) SetVoice(bookID, voice string, speed float64) (book.Manifest, error) {
	return m.SetNamedVoice(bookID, voice, "", speed)
}

// SetNamedVoice is SetVoice with the name to show for the voice.
func (m *Manager) SetNamedVoice(bookID, voice, name string, speed float64) (book.Manifest, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.runningLocked(bookID) {
		return book.Manifest{}, ErrBusy
	}
	before, err := m.books.Get(bookID)
	if err != nil {
		return book.Manifest{}, err
	}
	man, err := m.books.SetNamedVoice(bookID, voice, name, speed)
	if err != nil {
		return book.Manifest{}, err
	}
	if m.job != nil && m.job.BookID == bookID && m.job.State == JobCancelled &&
		(!m.SameVoice(before.Voice, man.Voice) || speedOrDefault(before.Speed) != speedOrDefault(man.Speed)) {
		m.job.VoiceChanged = true
	}
	return man, nil
}

// Cancel asks the running job to stop after the current chunk.
func (m *Manager) Cancel() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.job != nil && m.job.State == JobRunning && m.cancel != nil {
		m.cancel()
	}
}

// Wait blocks until the current job has finished (tests and shutdown).
func (m *Manager) Wait() {
	m.mu.Lock()
	done := m.done
	m.mu.Unlock()
	if done != nil {
		<-done
	}
}

// Job returns a copy of the job for bookID, or nil when the last job belongs to another book.
func (m *Manager) Job(bookID string) *Job {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.job == nil || m.job.BookID != bookID {
		return nil
	}
	return m.snapshotLocked()
}

// Narrating returns the Chapter of the Book whose audio is being made now, or "".
func (m *Manager) Narrating(bookID string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.runningLocked(bookID) {
		return ""
	}
	return m.job.ChapterID
}

// Chapters reports the narration state of every chapter of a book using indexed SQLite metadata
// (chapters + narration_records + narration_parts) without reading chapter_contents.
func (m *Manager) Chapters(bookID string) ([]ChapterStatus, error) {
	man, err := m.books.Get(bookID)
	if err != nil {
		return nil, err
	}
	job := m.Job(bookID)
	speed := speedOrDefault(man.Speed)

	rows, err := m.books.DB().Query(`SELECT c.id, c.text_hash,
		nr.voice, nr.speed, nr.text_hash, nr.created_at,
		COUNT(np.part_index), COALESCE(SUM(np.duration_seconds), 0)
		FROM chapters c
		LEFT JOIN narration_records nr ON nr.book_id = c.book_id AND nr.chapter_id = c.id
		LEFT JOIN narration_parts np ON np.book_id = nr.book_id AND np.chapter_id = nr.chapter_id
		WHERE c.book_id = ?
		GROUP BY c.id, c.ord
		ORDER BY c.ord`, bookID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]ChapterStatus, 0, len(man.Chapters))
	for rows.Next() {
		var (
			cid, chHash                   string
			recVoice, recHash, recCreated sql.NullString
			recSpeed                      sql.NullFloat64
			parts                         int
			totalDur                      float64
		)
		if err := rows.Scan(&cid, &chHash, &recVoice, &recSpeed, &recHash, &recCreated, &parts, &totalDur); err != nil {
			return nil, err
		}
		st := ChapterStatus{ID: cid, State: StateNone}
		if recVoice.Valid {
			st.Parts, st.DurationSeconds = parts, totalDur
			st.AudioVersion = strconv.FormatInt(parseRecordTime(recCreated.String).UnixMicro(), 36)
			switch {
			case parts == 0:
				st.State = StateNone
			case !m.SameVoice(recVoice.String, man.Voice) || recSpeed.Float64 != speed || recHash.String != chHash:
				st.State = StateStale
			default:
				st.State = StateReady
			}
		}
		if job != nil {
			if job.State == JobRunning && job.ChapterID == cid {
				st.State = "running"
			}
			for _, f := range job.Failures {
				if f.ChapterID == cid {
					st.State, st.Error = "failed", f.Error
				}
			}
		}
		out = append(out, st)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func (m *Manager) update(f func(*Job)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	f(m.job)
}

func (m *Manager) run(ctx context.Context, dir string, man book.Manifest, speed float64, plans []chapterPlan, done chan struct{}) {
	defer close(done)
	defer m.cancel()
	m.emit(activity.Entry{Kind: EventJobStarted})
	for i, p := range plans {
		if ctx.Err() != nil {
			break
		}
		m.update(func(j *Job) {
			j.ChapterID, j.ChapterNumber = p.meta.ID, i+1
			j.ChapterChunksDone, j.ChapterChunksTotal = 0, len(p.chunks)
		})
		err := m.narrateChapter(ctx, dir, man, speed, p)
		switch {
		case err == nil:
			m.update(func(j *Job) { j.Finished = append(j.Finished, p.meta.ID) })
			m.emit(activity.Entry{Kind: EventChapterDone, Quota: activity.QuotaChapter, ChapterID: p.meta.ID, ChapterTitle: p.meta.Title})
		case ctx.Err() == nil:
			// The reason is shown in the Chapter list, in Problems and in the Console.
			reason := m.log.Clean(err.Error())
			m.update(func(j *Job) {
				j.Failures = append(j.Failures, ChapterFailure{ChapterID: p.meta.ID, Error: reason})
			})
			m.emit(activity.Entry{Kind: EventChapterFailed, Level: activity.Error, Quota: activity.QuotaChapter, ChapterID: p.meta.ID, ChapterTitle: p.meta.Title, Error: reason})
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	func(j *Job) {
		j.ChapterID, j.ChapterNumber, j.ChapterChunksDone, j.ChapterChunksTotal = "", 0, 0, 0
		switch {
		case ctx.Err() != nil:
			j.State = JobCancelled
		case len(j.Failures) > 0:
			j.State = JobFailed
		default:
			j.State = JobDone
		}
	}(m.job)
	// The final state and the job-ended entry are one step under m.mu, so a job that starts right after
	// cannot see them half done.
	ended := activity.Entry{Kind: EventJobEnded, State: m.job.State}
	if m.job.State == JobFailed {
		ended.Level, ended.Count = activity.Warning, len(m.job.Failures)
	}
	m.emitLocked(ended)
}

// alive checks that the book still exists, so a job never recreates a deleted book's folders.
func (m *Manager) alive(bookID string) error {
	if _, err := m.books.Dir(bookID); err != nil {
		return fmt.Errorf("book was removed during narration: %w", err)
	}
	return nil
}

// chunkKey names a cached passage of the Audiobook TTS API. It is the key Studio always used, so that narrated
// Books are narrated again from their cache.
func chunkKey(text, lang, voice string, speed float64) string {
	return scopedKey("", text, lang, voice, speed)
}

// scopedKey is chunkKey for a TTS Service with a CacheScope, which keeps its passages apart.
func scopedKey(scope, text, lang, voice string, speed float64) string {
	h := sha256.New()
	if scope != "" {
		fmt.Fprintf(h, "%s\x00", scope)
	}
	fmt.Fprintf(h, "%s\x00%s\x00%.3f\x00%s", voice, lang, speed, text)
	return hex.EncodeToString(h.Sum(nil))
}

// ttsCacheDir is the Book's chunk cache. Chunks live in one folder per Chapter; flat files directly in it
// are from before that layout and are only read.
func ttsCacheDir(dir string) string { return filepath.Join(dir, "cache", "tts") }

func chapterCacheDir(dir, chapterID string) string { return filepath.Join(ttsCacheDir(dir), chapterID) }

func cachePath(dir, chapterID, key string) string {
	return filepath.Join(chapterCacheDir(dir, chapterID), key+".wav")
}

func legacyCachePath(dir, key string) string { return filepath.Join(ttsCacheDir(dir), key+".wav") }

// readCached reads a chunk from the Chapter's folder, and when it is not there from the old flat layout.
func readCached(dir, chapterID, key string) (PCM, error) {
	b, err := os.ReadFile(cachePath(dir, chapterID, key))
	if errors.Is(err, os.ErrNotExist) {
		b, err = os.ReadFile(legacyCachePath(dir, key))
	}
	if err != nil {
		return PCM{}, err
	}
	return ParseWAV(b)
}

// pruneChapterCache keeps only the chunks of the finished run in the Chapter's folder, which drops the
// chunks of an earlier voice, speed or text.
func pruneChapterCache(dir, chapterID string, keys []string) {
	keep := make(map[string]bool, len(keys))
	for _, k := range keys {
		keep[k+".wav"] = true
	}
	entries, _ := os.ReadDir(chapterCacheDir(dir, chapterID))
	for _, e := range entries {
		if !keep[e.Name()] {
			_ = os.Remove(filepath.Join(chapterCacheDir(dir, chapterID), e.Name()))
		}
	}
}

func (m *Manager) narrateChapter(ctx context.Context, dir string, man book.Manifest, speed float64, p chapterPlan) error {
	lang := man.Language
	keys := make([]string, len(p.chunks))
	units := make([]Unit, len(p.chunks))
	pcmLen := make([]time.Duration, len(p.chunks))
	rate := 0
	scope := m.synth.CacheScope()

	for i, c := range p.chunks {
		keys[i] = scopedKey(scope, c.Text, lang, man.Voice, speed)
		passage := activity.Entry{Kind: EventChunkStarted, Quota: activity.QuotaPassage, ChapterID: p.meta.ID, ChapterTitle: p.meta.Title, Chunk: i + 1, Chunks: len(p.chunks), Text: c.Text, Upcoming: upcoming(p.chunks, i)}
		m.emit(passage)
		cached := true
		var pcm PCM
		err := errors.New("narrating again")
		if !p.fresh {
			// A passage cached before the voice was renamed keeps its key, so pruning keeps its file.
			for _, voice := range m.voiceSpellings(man.Voice) {
				key := scopedKey(scope, c.Text, lang, voice, speed)
				if pcm, err = readCached(dir, p.meta.ID, key); err == nil {
					err = wav.CheckSpeech(pcm, c.Text)
				}
				if err == nil {
					keys[i] = key
					break
				}
			}
		}
		if err != nil { // fresh run, missing or damaged cache entry: synthesize again
			cached = false
			a, err := m.synth.Synthesize(tts.OnRetry(ctx, func(attempt int, why error) {
				m.log.Report(activity.Entry{Source: activity.SourceTTS, Kind: EventTTSRetry, Level: activity.Warning, Quota: activity.QuotaPassage,
					BookID: p.bookID, ChapterID: p.meta.ID, ChapterTitle: p.meta.Title, Chunk: i + 1, Chunks: len(p.chunks), Attempt: attempt, Error: why.Error()})
			}), c.Text, lang, man.Voice, speed)
			if err != nil {
				return fmt.Errorf("synthesize chunk %d: %w", i+1, err)
			}
			if pcm, err = ParseWAV(a.WAV); err != nil {
				return fmt.Errorf("chunk %d: %w", i+1, err)
			}
			if err := wav.CheckSpeech(pcm, c.Text); err != nil {
				return fmt.Errorf("chunk %d: %w", i+1, err)
			}
			if err := m.alive(p.bookID); err != nil {
				return err
			}
			if err := writeFileAtomic(cachePath(dir, p.meta.ID, keys[i]), a.WAV); err != nil {
				return err
			}
		}
		if rate == 0 {
			rate = pcm.SampleRate
		} else if pcm.SampleRate != rate {
			return fmt.Errorf("chunk %d has sample rate %d, expected %d", i+1, pcm.SampleRate, rate)
		}
		pcmLen[i] = pcm.Duration()
		units[i] = Unit{Length: pcmLen[i] + PauseAfter(c), ParagraphEnd: c.ParagraphEnd, Heading: c.Heading, Continues: c.Continues}
		m.update(func(j *Job) { j.ChunksDone++; j.ChapterChunksDone++ })
		passage.Kind, passage.Upcoming, passage.Cached = EventChunkDone, nil, cached
		m.emit(passage)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}

	if err := m.alive(p.bookID); err != nil {
		return err
	}
	// Invalidate the old record before touching Part files, so a failure or crash part-way never
	// leaves a record that lists a mix of old and new files.
	_ = DeleteRecord(m.books.DB(), p.bookID, p.meta.ID)

	sentenceIDs := flatIDs(p.content.Paragraphs)
	rec := Record{Voice: man.Voice, Language: lang, Speed: speed, TextHash: TextHash(p.content.Paragraphs), CreatedAt: time.Now().UTC()}
	timings := map[int][]byte{}
	keep := map[string]bool{}
	for pi, rng := range PlanParts(units) {
		index := pi + 1
		var data []byte
		var offset time.Duration
		var times []SentenceTime
		at := map[int]int{} // sentence index -> position in times
		for ci := rng[0]; ci < rng[1]; ci++ {
			pcm, err := readCached(dir, p.meta.ID, keys[ci])
			if err != nil {
				return fmt.Errorf("read cached chunk: %w", err)
			}
			data = append(data, pcm.Data...)
			data = append(data, Silence(rate, PauseAfter(p.chunks[ci]))...)
			spans := SplitByWeight(offset, pcmLen[ci], p.chunks[ci].Weights)
			for k, si := range p.chunks[ci].Sentences {
				a, b := spans[k][0].Seconds(), spans[k][1].Seconds()
				if pos, seen := at[si]; seen {
					times[pos].End = b
					continue
				}
				at[si] = len(times)
				times = append(times, SentenceTime{ID: sentenceIDs[si], Start: a, End: b})
			}
			offset += units[ci].Length
		}
		out := PCM{Data: data, SampleRate: rate}
		file := partFile(p.meta.ID, index)
		if err := m.enc.Encode(ctx, out, filepath.Join(dir, "audio", file)); err != nil {
			return err
		}
		tj, _ := json.MarshalIndent(Timing{Part: index, DurationSeconds: out.Duration().Seconds(), Sentences: times}, "", "  ")
		timings[index] = tj
		var size int64
		if st, err := os.Stat(filepath.Join(dir, "audio", file)); err == nil {
			size = st.Size()
		}
		rec.Parts = append(rec.Parts, PartInfo{
			Index: index, File: file, DurationSeconds: out.Duration().Seconds(),
			FirstSentence: times[0].ID, LastSentence: times[len(times)-1].ID, Size: size,
		})
		keep[file] = true
	}
	if err := SaveRecord(m.books.DB(), p.bookID, p.meta.ID, rec, timings); err != nil {
		return err
	}
	removeOldParts(dir, p.meta.ID, keep)
	pruneChapterCache(dir, p.meta.ID, keys)
	return nil
}

// upcoming returns the texts of the next few chunks after index i.
func upcoming(chunks []Chunk, i int) []string {
	var out []string
	for k := i + 1; k < len(chunks) && len(out) < 3; k++ {
		out = append(out, chunks[k].Text)
	}
	return out
}

func flatIDs(paragraphs []book.Paragraph) []string {
	var ids []string
	for _, p := range paragraphs {
		for _, s := range p.Sentences {
			ids = append(ids, s.ID)
		}
	}
	return ids
}
