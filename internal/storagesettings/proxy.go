package storagesettings

import (
	"context"
	"io"

	"github.com/safari3308/audiobook/internal/audiomove"
	"github.com/safari3308/audiobook/internal/library"
)

// managedLibrary implements library.Storage, audiomove.Library, streamOpener, blobUploader,
// and stateReporter over Manager's active S3Store.
type managedLibrary struct {
	m *Manager
}

func (l *managedLibrary) active() (*library.S3Store, error) {
	l.m.mu.RLock()
	defer l.m.mu.RUnlock()
	if l.m.state != library.StateReady || l.m.lib == nil {
		return nil, &library.NotReadyError{State: l.m.state, Reason: l.m.reason}
	}
	return l.m.lib, nil
}

func (l *managedLibrary) State() string      { return l.m.State() }
func (l *managedLibrary) NotReadyErr() error { return l.m.NotReadyErr() }

func (l *managedLibrary) List() ([]library.Summary, error) {
	s, err := l.active()
	if err != nil {
		return nil, err
	}
	return s.List()
}

func (l *managedLibrary) Get(id string) (library.Info, error) {
	s, err := l.active()
	if err != nil {
		return library.Info{}, err
	}
	return s.Get(id)
}

func (l *managedLibrary) Plan(id string, files []library.File, overwrite bool, storage string) (library.PlanResult, error) {
	s, err := l.active()
	if err != nil {
		return library.PlanResult{}, err
	}
	return s.Plan(id, files, overwrite, storage)
}

func (l *managedLibrary) Put(id, path, sha string, body io.Reader) error {
	s, err := l.active()
	if err != nil {
		return err
	}
	return s.Put(id, path, sha, body)
}

func (l *managedLibrary) Commit(id string, m library.Manifest, files []library.File, overwrite bool, storage string) (library.Summary, error) {
	s, err := l.active()
	if err != nil {
		return library.Summary{}, err
	}
	return s.Commit(id, m, files, overwrite, storage)
}

func (l *managedLibrary) Delete(id string) error {
	s, err := l.active()
	if err != nil {
		return err
	}
	return s.Delete(id)
}

func (l *managedLibrary) Open(id, path string) (io.ReadCloser, error) {
	s, err := l.active()
	if err != nil {
		return nil, err
	}
	return s.Open(id, path)
}

func (l *managedLibrary) Locate(id, path string) (library.Location, error) {
	s, err := l.active()
	if err != nil {
		return library.Location{}, err
	}
	return s.Locate(id, path)
}

func (l *managedLibrary) GC(ctx context.Context) error {
	s, err := l.active()
	if err != nil {
		return err
	}
	return s.GC(ctx)
}

func (l *managedLibrary) GCRequested() <-chan struct{} {
	s, err := l.active()
	if err != nil {
		return nil
	}
	return s.GCRequested()
}

func (l *managedLibrary) Stats() library.Stats {
	s, err := l.active()
	if err != nil {
		return library.Stats{}
	}
	return s.Stats()
}

func (l *managedLibrary) Storages(ctx context.Context) []library.StorageState {
	s, err := l.active()
	if err != nil {
		return []library.StorageState{}
	}
	return s.Storages(ctx)
}

func (l *managedLibrary) Freeing() map[string]int64 {
	s, err := l.active()
	if err != nil {
		return map[string]int64{}
	}
	raw := s.Freeing()
	if len(raw) == 0 {
		return raw
	}
	mainName := l.mainRecordName()
	if mainName == "" || mainName == library.MainStorageName() {
		return raw
	}
	out := make(map[string]int64, len(raw))
	for k, v := range raw {
		if k == library.MainStorageName() {
			out[mainName] = v
		} else {
			out[k] = v
		}
	}
	return out
}

func (l *managedLibrary) mainRecordName() string {
	l.m.mu.RLock()
	defer l.m.mu.RUnlock()
	if r, ok := l.m.findMainLocked(); ok {
		return r.Name
	}
	return ""
}

func (l *managedLibrary) normalizeStorageName(name string) string {
	if name == "" || name == library.MainStorageName() {
		return name
	}
	if name == l.mainRecordName() {
		return library.MainStorageName()
	}
	return name
}

func (l *managedLibrary) Unread(id string) bool {
	s, err := l.active()
	if err != nil {
		return false
	}
	return s.Unread(id)
}

func (l *managedLibrary) AdminStorages(ctx context.Context) []library.AdminStorage {
	s, err := l.active()
	if err != nil {
		return []library.AdminStorage{}
	}
	return s.AdminStorages(ctx)
}

func (l *managedLibrary) AdminBooks() ([]library.AdminBook, error) {
	s, err := l.active()
	if err != nil {
		return nil, err
	}
	return s.AdminBooks()
}

func (l *managedLibrary) OpenStream(id, path string) (library.StreamFile, error) {
	s, err := l.active()
	if err != nil {
		return library.StreamFile{}, err
	}
	return s.OpenStream(id, path)
}

func (l *managedLibrary) PutBlob(ctx context.Context, name, sha256Hex string, body io.Reader, size int64, contentType string) error {
	s, err := l.active()
	if err != nil {
		return err
	}
	return s.PutBlob(ctx, name, sha256Hex, body, size, contentType)
}

func (l *managedLibrary) QueueMove(ctx context.Context, id, to string, accept func(library.MoveBook) error) error {
	s, err := l.active()
	if err != nil {
		return err
	}
	return s.QueueMove(ctx, id, l.normalizeStorageName(to), accept)
}

func (l *managedLibrary) QueueMoves(ctx context.Context, ids []string, to string, accept func(string, library.MoveBook) error) []error {
	s, err := l.active()
	if err != nil {
		errs := make([]error, len(ids))
		for i := range errs {
			errs[i] = err
		}
		return errs
	}
	return s.QueueMoves(ctx, ids, l.normalizeStorageName(to), accept)
}

func (l *managedLibrary) MoveAudio(ctx context.Context, id, to string, report func(library.MoveProgress)) error {
	s, err := l.active()
	if err != nil {
		return err
	}
	return s.MoveAudio(ctx, id, l.normalizeStorageName(to), report)
}

func (l *managedLibrary) SetMoves(m library.Moves) {
	l.m.mu.Lock()
	defer l.m.mu.Unlock()
	if l.m.lib != nil {
		l.m.lib.SetMoves(m)
	}
}

var (
	_ library.Storage   = (*managedLibrary)(nil)
	_ audiomove.Library = (*managedLibrary)(nil)
)
