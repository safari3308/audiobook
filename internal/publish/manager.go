package publish

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/library"
)

// ErrBusy is returned when a publish job is already running.
var ErrBusy = errors.New("a publish job is already running")

// Job states.
const (
	JobRunning   = "running"
	JobDone      = "done"
	JobFailed    = "failed"
	JobConflict  = "conflict"
	JobCancelled = "cancelled"
)

// Job is a snapshot of the current or last publish job.
type Job struct {
	BookID     string           `json:"bookId"`
	State      string           `json:"state"`
	FilesDone  int              `json:"filesDone"`
	FilesTotal int              `json:"filesTotal"`
	BytesDone  int64            `json:"bytesDone"`
	BytesTotal int64            `json:"bytesTotal"`
	Error      string           `json:"error,omitempty"`
	Existing   *library.Summary `json:"existing,omitempty"`
}

// Manager runs one publish job at a time.
type Manager struct {
	books     *book.Store
	narration NarrationStates
	client    *Client

	mu         sync.Mutex
	job        *Job
	cancel     context.CancelFunc
	committing bool
	done       chan struct{}
}

// NewManager builds a manager.
func NewManager(books *book.Store, narration NarrationStates, client *Client) *Manager {
	return &Manager{books: books, narration: narration, client: client}
}

// Target returns the Hosting host shown in the UI.
func (m *Manager) Target() string { return m.client.Target() }

// Start begins publishing a Book. The Book is checked synchronously so the author sees why it is not ready.
func (m *Manager) Start(bookID string, overwrite bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.job != nil && m.job.State == JobRunning {
		return ErrBusy
	}
	pkg, err := Prepare(m.books, m.narration, bookID)
	if err != nil {
		return err
	}
	dir, err := m.books.Dir(bookID)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	m.done = make(chan struct{})
	m.committing = false
	m.job = &Job{BookID: bookID, State: JobRunning, FilesTotal: len(pkg.Files)}
	go m.run(ctx, dir, pkg, overwrite, m.done)
	return nil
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
	m.update(func(j *Job) { j.State, j.Error = JobFailed, err.Error() })
}

func (m *Manager) run(ctx context.Context, dir string, pkg *Package, overwrite bool, done chan struct{}) {
	defer close(done)
	defer m.cancel()
	id := pkg.Manifest.ID

	if err := pkg.HashFiles(ctx); err != nil {
		m.finish(ctx, err)
		return
	}
	plan, err := m.client.Plan(ctx, id, pkg.Files, overwrite)
	var ex *ExistsError
	if errors.As(err, &ex) {
		m.update(func(j *Job) { j.State, j.Existing = JobConflict, &ex.Existing })
		return
	}
	if err != nil {
		m.finish(ctx, err)
		return
	}

	bySize := map[string]library.File{}
	for _, f := range pkg.Files {
		bySize[f.Path] = f
	}
	var total int64
	for _, p := range plan.Need {
		total += bySize[p].Size
	}
	m.update(func(j *Job) { j.FilesTotal, j.BytesTotal = len(plan.Need), total })

	for _, p := range plan.Need {
		f := bySize[p]
		var direct *library.Upload
		if up, ok := plan.Uploads[p]; ok {
			direct = &up
		}
		if err := m.client.Upload(ctx, id, p, pkg.AbsPath(p), f.SHA256, f.Size, direct); err != nil {
			m.finish(ctx, fmt.Errorf("upload %s: %w", p, err))
			return
		}
		m.update(func(j *Job) { j.FilesDone++; j.BytesDone += f.Size })
	}

	m.mu.Lock()
	if ctx.Err() != nil {
		m.mu.Unlock()
		m.finish(ctx, ctx.Err())
		return
	}
	m.committing = true
	m.mu.Unlock()
	sum, err := m.client.Commit(context.WithoutCancel(ctx), id, pkg.Manifest, pkg.Files, overwrite)
	if err != nil {
		m.finish(ctx, err)
		return
	}
	if err := SaveState(dir, State{Target: m.client.Target(), PublishedAt: sum.PublishedAt, Digest: pkg.Digest()}); err != nil {
		m.finish(ctx, fmt.Errorf("save publish state: %w", err))
		return
	}
	m.update(func(j *Job) { j.State = JobDone })
}

func (m *Manager) finish(ctx context.Context, err error) {
	if ctx.Err() != nil {
		m.update(func(j *Job) { j.State = JobCancelled })
		return
	}
	m.fail(err)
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
	if pkg, err := Prepare(m.books, m.narration, bookID); err == nil && pkg.Digest() == rec.Digest {
		st.State = "published"
	}
	return st, nil
}

// Unpublish removes the Book from Hosting and forgets the local publish state.
func (m *Manager) Unpublish(ctx context.Context, bookID string) error {
	dir, err := m.books.Dir(bookID)
	if err != nil {
		return err
	}
	m.mu.Lock()
	busy := m.job != nil && m.job.State == JobRunning && m.job.BookID == bookID
	m.mu.Unlock()
	if busy {
		return ErrBusy
	}
	if err := m.client.Unpublish(ctx, bookID); err != nil {
		return err
	}
	m.mu.Lock()
	if m.job != nil && m.job.BookID == bookID {
		m.job = nil
	}
	m.mu.Unlock()
	return ClearState(dir)
}
