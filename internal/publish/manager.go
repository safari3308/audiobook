package publish

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/safari3308/audiobook/internal/activity"
	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/library"
)

// ErrBusy is returned when a publish job is already running.
var ErrBusy = errors.New("a publish job is already running")

var (
	// ErrNotConnected means Studio has no Hosting to publish to.
	ErrNotConnected = errors.New("not connected to a Hosting")
	// ErrSwitching means the Hosting is being changed at this moment.
	ErrSwitching = errors.New("Studio is connecting to Hosting; try again")
	// ErrRefused means Hosting no longer accepts the Studio Token.
	ErrRefused = errors.New("Hosting no longer accepts this Studio: connect again")
)

// Job states.
const (
	JobRunning   = "running"
	JobDone      = "done"
	JobFailed    = "failed"
	JobConflict  = "conflict"
	JobCancelled = "cancelled"
)

// CodeHostingOutdated marks a publish an older Hosting refused, CodeConnectionRefused one that failed because
// the Studio Token was revoked or has expired, CodeChanged one during which the Book changed, and
// CodeConfirmText one that needs the author to confirm which Chapters lose their audio.
const (
	CodeHostingOutdated   = "hosting-outdated"
	CodeConnectionRefused = "connection-refused"
	CodeChanged           = "changed"
	CodeConfirmText       = "confirm-text"
	// CodeStorageFull and CodeStorageUnavailable mark a publish that Hosting refused because of a Storage; the
	// job's error is then Hosting's own message.
	CodeStorageFull        = "storage-full"
	CodeStorageUnavailable = "storage-unavailable"
	// CodeStorageGone marks a publish whose chosen Storage Hosting no longer offers.
	CodeStorageGone = "storage-gone"
)

// ErrStorageGone means the chosen Audio Storage cannot be asked for any more.
var ErrStorageGone = errors.New("Hosting no longer offers the chosen storage")

// ErrConfirmText means that Listeners would lose audio and the author has not confirmed exactly those
// Chapters.
var ErrConfirmText = errors.New("confirm which chapters are published as text; the list may have changed")

// Options are what the author decided for one publish.
type Options struct {
	// Overwrite replaces a published Book that this Studio did not publish last.
	Overwrite bool `json:"overwrite"`
	// AsText is the key of the confirmed Package.Lose.
	AsText string `json:"asText"`
	// HostedAsText is the key of the confirmed Job.Lose: audio only Hosting knows about.
	HostedAsText string `json:"hostedAsText"`
	// AudioStorage is the Storage chosen for the audio of a Book that Hosting does not hold yet; empty when the
	// author was offered no choice.
	AudioStorage string `json:"audioStorage"`
}

// ErrHostingOutdated means Hosting is older than this Studio: it rejects manifest fields it does not know.
var ErrHostingOutdated = errors.New("Hosting needs an update before it can accept this Book; update Hosting, then publish again")

// maxCommits bounds how often one job commits: Hosting refuses when files it had are gone, for example
// removed as leftovers of an old upload, and the job then sends them again.
const maxCommits = 3

// Job is a snapshot of the current or last publish job.
type Job struct {
	// ID tells the jobs of one run of Studio apart, so that a page asks only about the one it started.
	ID         int    `json:"id"`
	BookID     string `json:"bookId"`
	State      string `json:"state"`
	FilesDone  int    `json:"filesDone"`
	FilesTotal int    `json:"filesTotal"`
	BytesDone  int64  `json:"bytesDone"`
	BytesTotal int64  `json:"bytesTotal"`
	Error      string `json:"error,omitempty"`
	// Code names a failure the UI explains in its own words; see CodeHostingOutdated.
	Code     string           `json:"code,omitempty"`
	Existing *library.Summary `json:"existing,omitempty"`
	// Replace and Lose say what a job in state conflict asks the author: to replace a Book that this Studio did
	// not publish last, and to confirm the Chapters whose audio on Hosting this publish does not have.
	Replace bool      `json:"replace,omitempty"`
	Lose    *LoseList `json:"lose,omitempty"`
}

// Manager runs one publish job at a time.
type Manager struct {
	books     *book.Store
	narration NarrationStates
	reporter  activity.Reporter

	mu sync.Mutex
	// client is nil while no Hosting is known. It is only replaced between beginSwitch and endSwitch, so it
	// stays the same while a job runs.
	client     *Client
	switching  bool
	job        *Job
	lastID     int
	digest     string // of the package the running job publishes
	cancel     context.CancelFunc
	committing bool
	done       chan struct{}
	// quietUntil is when Status asks Hosting again after it did not answer.
	quietUntil time.Time
}

// NewManager builds a manager. client may be nil when no Hosting is known yet.
func NewManager(books *book.Store, narration NarrationStates, client *Client) *Manager {
	return &Manager{books: books, narration: narration, client: client}
}

// Target returns the Hosting host shown in the UI, or "" without a Hosting.
func (m *Manager) Target() string {
	c := m.hosting()
	if c == nil {
		return ""
	}
	return c.Target()
}

func (m *Manager) hosting() *Client {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.client
}

// beginSwitch keeps a publish from starting while the Hosting is changed, and refuses while one runs.
func (m *Manager) beginSwitch() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.job != nil && m.job.State == JobRunning {
		return ErrBusy
	}
	if m.switching {
		return ErrSwitching
	}
	m.switching = true
	return nil
}

func (m *Manager) endSwitch() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.switching = false
}

// setClient replaces the Hosting, between beginSwitch and endSwitch. The job of another Hosting is forgotten.
func (m *Manager) setClient(c *Client) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.client, m.job, m.quietUntil = c, nil, time.Time{}
}

// Start begins publishing a Book. The Book is checked synchronously so the author sees why it is not ready.
func (m *Manager) Start(bookID string, opts Options) (err error) {
	defer func() {
		if err != nil {
			m.reportFailure(bookID, KindFailed, err)
		}
	}()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.job != nil && m.job.State == JobRunning {
		return ErrBusy
	}
	if m.switching {
		return ErrSwitching
	}
	if m.client == nil {
		return ErrNotConnected
	}
	pkg, err := Prepare(m.books, m.narration, m.client.Target(), bookID)
	if err != nil {
		return err
	}
	if opts.AsText != pkg.Lose.Key {
		return ErrConfirmText
	}
	last, err := LoadState(pkg.dir)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	m.done = make(chan struct{})
	m.committing = false
	m.lastID++
	m.job = &Job{ID: m.lastID, BookID: bookID, State: JobRunning, FilesTotal: len(pkg.Files)}
	m.digest = pkg.Digest()
	m.report(bookID, activity.Entry{Kind: KindStarted, Total: len(pkg.Files)})
	ctx = onRetry(ctx, func(attempt int, why error) {
		m.report(bookID, activity.Entry{Kind: KindRetry, Level: activity.Warning, Attempt: attempt, Error: why.Error()})
	})
	go m.run(ctx, last, pkg, opts, m.done)
	return nil
}

// WhileIdle runs a change of the Book while no publish of it runs or can start, and refuses with ErrBusy while
// one does. change may take the narration manager's lock, never the other way round: Start holds this lock
// while it reads the narration states.
func (m *Manager) WhileIdle(bookID string, change func() error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.job != nil && m.job.BookID == bookID && m.job.State == JobRunning {
		return ErrBusy
	}
	return change()
}

// Cancel stops the running job after the current file.
func (m *Manager) Cancel(bookID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.job != nil && m.job.BookID == bookID && m.job.State == JobRunning && !m.committing && m.cancel != nil {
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
	j := *m.job
	return &j
}

func (m *Manager) update(f func(*Job)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	f(m.job)
}

func (m *Manager) fail(err error) {
	message := m.client.hide(err.Error())
	m.update(func(j *Job) { j.State, j.Error = JobFailed, message })
}

// refusedBy reports whether a failure comes from a Studio Token that Hosting no longer accepts. It asks
// Hosting again when a connection broke: a server may close that of a large upload before its 401 is read.
// Other failures say what they are, and ctx ends the question with the job or the request.
func refusedBy(ctx context.Context, c *Client, err error) bool {
	if !c.paired {
		return false
	}
	if unauthorized(err) {
		return true
	}
	var broken *url.Error
	return errors.As(err, &broken) && unauthorized(c.checkToken(ctx))
}

func (m *Manager) run(ctx context.Context, last *State, pkg *Package, opts Options, done chan struct{}) {
	defer close(done)
	defer m.cancel()

	id := pkg.Manifest.ID
	err := pkg.HashFiles(ctx)
	if err == nil {
		err = pkg.Verify()
	}
	if err != nil {
		m.finish(ctx, id, err)
		return
	}
	var size int64
	for _, f := range pkg.Files {
		size += f.Size
	}
	m.report(id, activity.Entry{Kind: KindChecked, Count: len(pkg.Files), Bytes: size})
	overwrite, found, err := m.replaces(ctx, last, pkg, opts)
	var storage string
	// A published Book keeps its Audio Storage.
	if err == nil && !found {
		storage, err = m.wished(ctx, opts.AudioStorage)
	}
	if err != nil {
		m.finish(ctx, id, err)
		return
	}
	sum, err := m.uploadAndCommit(ctx, pkg, overwrite, storage)
	if err != nil {
		m.finish(ctx, id, err)
		return
	}
	published := State{Target: m.client.Target(), PublishedAt: sum.PublishedAt, Digest: pkg.Digest(), Audio: pkg.audioChapters()}
	if err := SaveState(pkg.dir, published); err != nil {
		m.finish(ctx, id, fmt.Errorf("save publish state: %w", err))
		return
	}
	sent := 0
	m.update(func(j *Job) { sent = j.FilesDone })
	// Reported before the job is seen as done, so whoever sees that finds the entry.
	m.report(id, activity.Entry{Kind: KindDone, Count: sent, Total: len(pkg.Files), Bytes: size})
	m.update(func(j *Job) { j.State = JobDone })
}

// questionError stops a job that needs an answer from the author before it may send anything.
type questionError struct {
	existing library.Summary
	replace  bool
	lose     *LoseList
}

func (e *questionError) Error() string { return "the publish needs a confirmation" }

// wished is the Audio Storage to send for a Book that Hosting does not hold: the chosen one, while Hosting
// still offers a choice with it. Sending it to a Hosting that lists none would get the request refused, and
// leaving it out would put the audio where the author did not ask for it.
func (m *Manager) wished(ctx context.Context, name string) (string, error) {
	if name == "" {
		return "", nil
	}
	list, err := m.client.Storages(ctx)
	if err != nil {
		return "", err
	}
	if len(list) < 2 || !slices.ContainsFunc(list, func(s library.StorageState) bool { return s.Name == name }) {
		return "", fmt.Errorf("%w %q; choose again", ErrStorageGone, name)
	}
	return name, nil
}

// replaces looks at what Hosting holds and reports whether it holds the Book and whether the commit replaces it. It asks the author when
// Hosting holds something else than what this Studio published last, and when it holds audio that this publish
// would take away and publish.json cannot say so.
func (m *Manager) replaces(ctx context.Context, last *State, pkg *Package, opts Options) (overwrite, found bool, err error) {
	info, found, err := m.client.Book(ctx, pkg.Manifest.ID)
	if err != nil || !found {
		return opts.Overwrite, false, err
	}
	ours := last != nil && last.Target == m.client.Target() && last.PublishedAt.Equal(info.PublishedAt)
	var hosted []LostChapter
	if !ours || last.Audio == nil {
		hosted = pkg.losesOnHosting(info.Manifest)
	}
	q := &questionError{existing: info.Summary, replace: !ours && !opts.Overwrite}
	lose := loseList(hosted)
	if lose.Key != "" && lose.Key != opts.HostedAsText {
		q.lose = &lose
	}
	if q.replace || q.lose != nil {
		return false, true, q
	}
	return true, true, nil
}

// losesOnHosting lists the waiting Chapters that have audio in the published manifest and that the author was
// not asked about yet.
func (p *Package) losesOnHosting(published library.Manifest) []LostChapter {
	hasAudio := map[string]bool{}
	for _, c := range published.Chapters {
		if len(c.Parts) > 0 {
			hasAudio[c.ID] = true
		}
	}
	var lose []LostChapter
	for _, c := range p.waiting {
		if hasAudio[c.ID] && !p.asked[c.ID] {
			lose = append(lose, c)
		}
	}
	return lose
}

// uploadAndCommit sends the files and commits, again when Hosting reports that some are missing.
func (m *Manager) uploadAndCommit(ctx context.Context, pkg *Package, overwrite bool, storage string) (library.Summary, error) {
	plans := 0
	for commits := 1; ; commits++ {
		if err := m.upload(ctx, pkg, overwrite, storage, &plans); err != nil {
			return library.Summary{}, err
		}
		if !m.setCommitting(ctx, true) {
			return library.Summary{}, ctx.Err()
		}
		sum, err := m.client.Commit(context.WithoutCancel(ctx), pkg.Manifest.ID, pkg.Manifest, pkg.Files, overwrite, storage)
		var se *statusError
		if errors.As(err, &se) && outdatedHosting(se, pkg.Manifest) {
			return sum, ErrHostingOutdated
		}
		if !errors.As(err, &se) || se.code != http.StatusConflict || commits == maxCommits {
			return sum, err
		}
		retried(ctx, commits+1, err)
		m.setCommitting(ctx, false)
	}
}

// outdatedHosting recognises the answer of a Hosting that predates the manifest's optional fields. It decodes
// strictly, so a field it does not know makes it say the body is not valid JSON.
func outdatedHosting(se *statusError, m library.Manifest) bool {
	if se.code != http.StatusBadRequest || se.msg != "invalid JSON body" {
		return false
	}
	return len(m.Contributors) > 0 || m.Credits != "" || m.Series != "" || m.SeriesIndex != 0 ||
		slices.ContainsFunc(m.Chapters, func(c library.ChapterRef) bool { return c.NoAudio != "" })
}

// setCommitting turns Cancel off while Hosting commits, unless the job was cancelled already.
func (m *Manager) setCommitting(ctx context.Context, on bool) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if ctx.Err() != nil {
		return false
	}
	m.committing = on
	return true
}

// upload asks Hosting what it needs and sends it. Presigned URLs expire, and a first publish of a long Book
// can take longer than they last: the object store then answers 403, and upload asks for a new plan, which
// leaves out what already arrived. It gives up when a new plan did not help or when the job has used
// library.MaxPlans; plans counts them.
func (m *Manager) upload(ctx context.Context, pkg *Package, overwrite bool, storage string, plans *int) error {
	id := pkg.Manifest.ID
	files := make(map[string]library.File, len(pkg.Files))
	for _, f := range pkg.Files {
		files[f.Path] = f
	}
	fruitless := 0 // plans in a row that ended in 403 before any file was sent
	for {
		if *plans == library.MaxPlans {
			return fmt.Errorf("publishing took too long; publish again to continue where it stopped")
		}
		*plans++
		plan, err := m.client.Plan(ctx, id, pkg.Files, overwrite, storage)
		if err != nil {
			return err
		}
		var total int64
		for _, p := range plan.Need {
			total += files[p].Size
		}
		m.update(func(j *Job) { j.FilesTotal, j.BytesTotal = j.FilesDone+len(plan.Need), j.BytesDone+total })
		m.report(id, activity.Entry{Kind: KindFiles, Count: len(plan.Need), Skipped: len(pkg.Files) - len(plan.Need), Bytes: total})

		sent, err := m.send(ctx, pkg, plan, files)
		if err == nil {
			return nil
		}
		if sent > 0 {
			fruitless = 0
		} else {
			fruitless++
		}
		var refused *library.UploadStatusError
		if !errors.As(err, &refused) || refused.Code != http.StatusForbidden || fruitless > 1 || *plans == library.MaxPlans {
			return err
		}
		retried(ctx, *plans+1, err)
	}
}

// send uploads the files of one plan and returns how many arrived.
func (m *Manager) send(ctx context.Context, pkg *Package, plan library.PlanResult, files map[string]library.File) (int, error) {
	for i, p := range plan.Need {
		f := files[p]
		var direct *library.Upload
		if up, ok := plan.Uploads[p]; ok {
			direct = &up
		}
		var err error
		if data, ok, rerr := pkg.ReadVirtual(p); ok {
			if rerr != nil {
				if ctx.Err() == nil && (errors.Is(rerr, book.ErrNotFound) || errors.Is(rerr, os.ErrNotExist)) {
					return i, ErrChanged
				}
				return i, fmt.Errorf("upload %s: %w", p, rerr)
			}
			if sha, _, size := hashBytes(data); size != f.Size || sha != f.SHA256 {
				return i, ErrChanged
			}
			err = m.client.UploadBytes(ctx, pkg.Manifest.ID, p, data, f.SHA256, f.Size, direct)
		} else {
			err = m.client.Upload(ctx, pkg.Manifest.ID, p, pkg.AbsPath(p), f.SHA256, f.Size, direct)
		}
		if err != nil {
			// A file that was replaced after it was hashed is refused; say that instead of why.
			if ctx.Err() == nil && !pkg.unchanged(f) {
				return i, ErrChanged
			}
			return i, fmt.Errorf("upload %s: %w", p, err)
		}
		m.update(func(j *Job) { j.FilesDone++; j.BytesDone += f.Size })
	}
	return len(plan.Need), nil
}

func (m *Manager) finish(ctx context.Context, bookID string, err error) {
	var ex *ExistsError
	cancelled := func() {
		m.report(bookID, activity.Entry{Kind: KindCancelled})
		m.update(func(j *Job) { j.State = JobCancelled })
	}
	var q *questionError
	var se *statusError
	switch {
	case ctx.Err() != nil:
		cancelled()
	case errors.As(err, &q):
		m.report(bookID, activity.Entry{Kind: KindConflict, Level: activity.Warning})
		m.update(func(j *Job) { j.State, j.Existing, j.Replace, j.Lose = JobConflict, &q.existing, q.replace, q.lose })
	case errors.Is(err, ErrChanged):
		m.reportFailure(bookID, KindFailed, ErrChanged)
		m.update(func(j *Job) { j.State, j.Code, j.Error = JobFailed, CodeChanged, ErrChanged.Error() })
	case errors.Is(err, ErrStorageGone):
		m.reportFailure(bookID, KindFailed, err)
		message := err.Error()
		m.update(func(j *Job) { j.State, j.Code, j.Error = JobFailed, CodeStorageGone, message })
	case errors.Is(err, ErrHostingOutdated):
		m.reportFailure(bookID, KindFailed, err)
		m.update(func(j *Job) { j.State, j.Code, j.Error = JobFailed, CodeHostingOutdated, err.Error() })
	case errors.As(err, &ex):
		m.report(bookID, activity.Entry{Kind: KindConflict, Level: activity.Warning})
		m.update(func(j *Job) { j.State, j.Existing, j.Replace = JobConflict, &ex.Existing, true })
	case refusedBy(ctx, m.client, err):
		m.reportRefused(m.client)
		m.reportFailure(bookID, KindFailed, ErrRefused)
		m.update(func(j *Job) { j.State, j.Code, j.Error = JobFailed, CodeConnectionRefused, ErrRefused.Error() })
	case ctx.Err() != nil: // cancelled while Hosting was asked about the token
		cancelled()
	case errors.As(err, &se) && (se.reason == reasonStorageFull || se.reason == reasonStorageUnavailable):
		m.reportFailure(bookID, KindFailed, err)
		code := CodeStorageFull
		if se.reason == reasonStorageUnavailable {
			code = CodeStorageUnavailable
		}
		m.update(func(j *Job) { j.State, j.Code, j.Error = JobFailed, code, se.msg })
	default:
		m.reportFailure(bookID, KindFailed, err)
		m.fail(err)
	}
}

// Status is the publish state of a Book for the UI.
type Status struct {
	State       string `json:"state"` // none, published, changed
	PublishedAt string `json:"publishedAt,omitempty"`
	Job         *Job   `json:"job"`
	Target      string `json:"target"`
}

// Status compares the Book with what was last published.
func (m *Manager) Status(bookID string) (Status, error) {
	dir, err := m.books.Dir(bookID)
	if err != nil {
		return Status{}, err
	}
	if err := m.noticeRemoved(bookID, dir); err != nil {
		return Status{}, err
	}
	st := Status{State: "none", Job: m.Job(bookID), Target: m.Target()}
	rec, err := LoadState(dir)
	if err != nil {
		return Status{}, err
	}
	if rec == nil || rec.Target != m.Target() { // published somewhere else: not published here
		return st, nil
	}
	st.PublishedAt = rec.PublishedAt.Format("2006-01-02T15:04:05Z07:00")
	st.State = "changed"
	if m.currentDigest(bookID, st.Job) == rec.Digest {
		st.State = "published"
	}
	return st, nil
}

// currentDigest identifies what Publish would send now, or is empty when the Book is not ready. The UI polls
// Status every second while a job runs; that job's own package answers then, because preparing a long Book
// reads thousands of files.
func (m *Manager) currentDigest(bookID string, job *Job) string {
	if job != nil && job.State == JobRunning {
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.digest
	}
	pkg, err := Prepare(m.books, m.narration, m.Target(), bookID)
	if err != nil {
		return ""
	}
	return pkg.Digest()
}

// Unpublish removes the Book from Hosting and forgets the local publish state.
func (m *Manager) Unpublish(ctx context.Context, bookID string) (err error) {
	defer func() {
		if err != nil {
			m.reportFailure(bookID, KindUnpublishFailed, err)
		} else {
			m.report(bookID, activity.Entry{Kind: KindUnpublished})
		}
	}()
	dir, err := m.books.Dir(bookID)
	if err != nil {
		return err
	}
	m.mu.Lock()
	busy := m.job != nil && m.job.State == JobRunning && m.job.BookID == bookID
	client := m.client
	m.mu.Unlock()
	if busy {
		return ErrBusy
	}
	if client == nil {
		return ErrNotConnected
	}
	if err := client.Unpublish(ctx, bookID); err != nil {
		if refusedBy(ctx, client, err) {
			m.reportRefused(client)
			return ErrRefused
		}
		return err
	}
	m.mu.Lock()
	if m.job != nil && m.job.BookID == bookID {
		m.job = nil
	}
	m.mu.Unlock()
	return ClearState(dir)
}
