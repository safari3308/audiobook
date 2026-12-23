package narrate

import "github.com/safari3308/audiobook/internal/activity"

// The kinds of the Narration Feed, the narration entries of the Console.
const (
	EventJobStarted    = "job-started"
	EventChunkStarted  = "chunk-started"
	EventChunkDone     = "chunk-done"
	EventChapterFailed = "chapter-failed"
	EventChapterDone   = "chapter-done"
	EventJobEnded      = "job-ended"
)

// The kinds reported besides the Feed.
const (
	EventTTSRetry = "tts-retry"
	// EventAudioCleared tells open tabs that audio was deleted (ChapterID is empty for the whole Book).
	EventAudioCleared     = "audio-cleared"
	EventAudioClearFailed = "audio-clear-failed"
	EventCacheCleared     = "cache-cleared"
	EventCacheClearFailed = "cache-clear-failed"
)

// UseLog makes the Manager report to log, the Console of this Studio. Call it before the first job.
func (m *Manager) UseLog(log *activity.Log) { m.log = log }

// Log returns where the Manager reports.
func (m *Manager) Log() *activity.Log { return m.log }

// emit reports a narration entry carrying the job snapshot taken after the change. It reports while holding
// m.mu, so entries stay in the order of the state changes and never leak into the next job. A report never
// blocks.
func (m *Manager) emit(e activity.Entry) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.emitLocked(e)
}

func (m *Manager) emitLocked(e activity.Entry) {
	e.Source = activity.SourceNarration
	if m.job != nil {
		j := m.snapshotLocked()
		e.Job, e.BookID = j, j.BookID
	}
	m.log.Report(e)
}

func (m *Manager) snapshotLocked() *Job {
	j := *m.job
	j.Failures = append([]ChapterFailure(nil), m.job.Failures...)
	j.Plan = append([]string(nil), m.job.Plan...)
	j.Finished = append([]string(nil), m.job.Finished...)
	return &j
}

// reportCleared reports what a clear request of a Book did. A refusal because a job runs or because there is
// no such Chapter is answered to the caller and is not news.
func (m *Manager) reportCleared(cache bool, bookID, chapterID string, c Cleared, err error) {
	e := activity.Entry{Source: activity.SourceAudio, Kind: EventAudioCleared, BookID: bookID, ChapterID: chapterID, Count: c.Chapters, Bytes: c.Bytes}
	failed := EventAudioClearFailed
	if cache {
		e.Kind, failed = EventCacheCleared, EventCacheClearFailed
	}
	if err != nil {
		if expected(err) {
			return
		}
		e.Kind, e.Level, e.Error = failed, activity.Error, err.Error()
	}
	if chapterID != "" {
		e.ChapterTitle = m.chapterTitle(bookID, chapterID)
	}
	m.log.Report(e)
}

// chapterTitle is the title of a Chapter, or empty when it cannot be read.
func (m *Manager) chapterTitle(bookID, chapterID string) string {
	man, err := m.books.Get(bookID)
	if err != nil {
		return ""
	}
	for _, c := range man.Chapters {
		if c.ID == chapterID {
			return c.Title
		}
	}
	return ""
}
