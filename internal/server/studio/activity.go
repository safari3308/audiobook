package studio

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/safari3308/audiobook/internal/activity"
	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/config"
	studiocfg "github.com/safari3308/audiobook/internal/config/studio"
	"github.com/safari3308/audiobook/internal/narrate"
)

// The kinds the handlers report to the Console. A change of text that failed keeps its kind and has the state
// "failed".
const (
	KindStudioStarted = "studio-started"
	KindRequestFailed = "request-failed"

	KindImportStarted   = "import-started"
	KindImportDone      = "import-done"
	KindImportFailed    = "import-failed"
	KindImportCancelled = "import-cancelled"

	KindExportDone      = "export-done"
	KindExportFailed    = "export-failed"
	KindExportCancelled = "export-cancelled"

	KindSplit              = "split"
	KindSplitUndone        = "split-undone"
	KindMerge              = "merge"
	KindBulkSplit          = "bulk-split"
	KindBulkUndone         = "bulk-split-undone"
	KindSplitBook          = "split-book"
	KindReflow             = "reflow"
	KindReflowUndone       = "reflow-undone"
	KindChapterDeleted     = "chapter-deleted"
	KindRestored           = "version-restored"
	KindMarkdownApplied    = "markdown-applied"
	KindSpellApplied       = "spellcheck-applied"
	KindProofreadStarted   = "proofread-started"
	KindProofreadBatch     = "proofread-batch"
	KindProofreadDone      = "proofread-done"
	KindProofreadCancelled = "proofread-cancelled"
	KindProofreadFailed    = "proofread-failed"
	KindIntroduction       = "introduction-rewritten"

	stateFailed = "failed"
)

// NewActivity returns the Console of a Studio with this configuration: its secrets are removed from whatever
// is reported.
func NewActivity(cfg studiocfg.Config) *activity.Log {
	return activity.New(activity.Secrets{
		Values: []string{cfg.TTSToken, cfg.LLMToken, cfg.PublishToken, cfg.SavedPublishToken,
			cfg.SignInValue(config.EnvOIDCClientSecret), cfg.SignInValue(config.EnvSessionKey)},
		URLs: []string{cfg.TTSURL, cfg.LLMURL, cfg.PublishURL, cfg.SavedPublishURL},
		Dirs: []string{cfg.DataDir},
	})
}

// useActivity makes the parts of Studio report to log.
func useActivity(log *activity.Log, deps Deps) {
	if deps.Narration != nil {
		deps.Narration.Manager.UseLog(log)
	}
	if deps.Publish != nil {
		deps.Publish.UseReporter(log)
	}
	if deps.Books != nil {
		deps.Books.OnIntroductionRewritten(func(bookID, chapterID, title string) {
			log.Report(activity.Entry{Source: activity.SourceText, Kind: KindIntroduction, BookID: bookID, ChapterID: chapterID, ChapterTitle: title})
		})
	}
}

// reason is the message of an error without the prefix that only tells the status apart.
func reason(err error) string {
	s := err.Error()
	for _, kind := range []error{book.ErrInvalid, book.ErrConflict} {
		s = strings.TrimPrefix(s, kind.Error()+": ")
	}
	return s
}

// chapterTitle is the title of a Chapter, or empty when it cannot be read.
func (h *studioBooks) chapterTitle(bookID, chapterID string) string {
	m, err := h.store.Get(bookID)
	if err != nil {
		return ""
	}
	for _, c := range m.Chapters {
		if c.ID == chapterID {
			return c.Title
		}
	}
	return ""
}

// textEntry starts the entry about a change of the Book's text. It is taken before the change, which may
// remove the Chapter it names.
func (h *studioBooks) textEntry(kind, bookID, chapterID string) activity.Entry {
	e := activity.Entry{Source: activity.SourceText, Kind: kind, BookID: bookID, ChapterID: chapterID}
	if chapterID != "" {
		e.ChapterTitle = h.chapterTitle(bookID, chapterID)
	}
	return e
}

// reportText reports what became of the change. A failure it reports is not reported again as a failed request.
func (h *studioBooks) reportText(w http.ResponseWriter, e activity.Entry, err error) {
	switch {
	case err == nil:
	case errors.Is(err, book.ErrNotFound):
		return // there is no such Book or Chapter: nothing was tried
	case errors.Is(err, narrate.ErrBusy), errors.Is(err, errNarrating), errors.Is(err, errPublishing):
		e.State, e.Level, e.Error = stateFailed, activity.Warning, reason(err)
	default:
		e.State, e.Level, e.Error = stateFailed, activity.Error, reason(err)
	}
	if err != nil {
		noteReported(w)
	}
	h.log.Report(e)
}

// repeatAfter is how long the same failed request is not news again: a page that asks every second would fill
// the Console otherwise.
const repeatAfter = time.Minute

type failures struct {
	log *activity.Log

	mu   sync.Mutex
	seen map[string]time.Time
}

// failureRecorder notes the status of an answer and why it failed.
type failureRecorder struct {
	http.ResponseWriter
	status int
	cause  error
	// reported is set when the Console already has the entry about this failure.
	reported bool
}

func (r *failureRecorder) WriteHeader(status int) {
	if r.status == 0 {
		r.status = status
	}
	r.ResponseWriter.WriteHeader(status)
}

func (r *failureRecorder) Flush() {
	if f, ok := r.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (r *failureRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// noteFailure remembers the error behind an "internal error" answer for the Console.
func noteFailure(w http.ResponseWriter, err error) {
	if r, ok := w.(*failureRecorder); ok {
		r.cause = err
	}
}

// noteReported tells that the source of a failure has put it into the Console itself.
func noteReported(w http.ResponseWriter) {
	if r, ok := w.(*failureRecorder); ok {
		r.reported = true
	}
}

// observe reports the requests that failed inside the server: a status 500, or a panic.
func (f *failures) observe(next http.Handler, books *book.Store) http.Handler {
	h := &studioBooks{store: books}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := &failureRecorder{ResponseWriter: w}
		defer func() {
			p := recover()
			if p != nil && p != http.ErrAbortHandler {
				f.report(h, r, fmt.Errorf("panic: %v", p))
			} else if p == nil && rec.status == http.StatusInternalServerError && !rec.reported {
				f.report(h, r, rec.cause)
			}
			if p != nil {
				panic(p) // net/http ends the connection and logs it, as before
			}
		}()
		next.ServeHTTP(rec, r)
	})
}

// report names the route, never the address: a query can hold anything.
func (f *failures) report(h *studioBooks, r *http.Request, cause error) {
	e := activity.Entry{Source: activity.SourceStudio, Kind: KindRequestFailed, Level: activity.Error, Name: r.Pattern,
		BookID: r.PathValue("id"), ChapterID: r.PathValue("cid")}
	if cause != nil {
		e.Error = cause.Error()
	}
	key := strings.Join([]string{e.Name, e.BookID, e.ChapterID, e.Error}, "\x00")
	f.mu.Lock()
	last, again := f.seen[key]
	now := time.Now()
	if again && now.Sub(last) < repeatAfter {
		f.mu.Unlock()
		return
	}
	if len(f.seen) >= activity.OtherLimit {
		clear(f.seen)
	}
	f.seen[key] = now
	f.mu.Unlock()
	if e.ChapterID != "" && h.store != nil {
		e.ChapterTitle = h.chapterTitle(e.BookID, e.ChapterID)
	}
	f.log.Report(e)
}
