package library

// What the Admin page of Hosting shows: each Storage with what is still to be freed in it, and each published
// Book with the space its unpublish frees (spec 037, FR-13 and FR-25).

import (
	"context"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/safari3308/audiobook/internal/storage"
)

// AdminStorage is one Storage on the Admin page.
type AdminStorage struct {
	StorageState
	// Configured is false for a Storage that a Book or a removed file names and Hosting does not have.
	Configured bool `json:"configured"`
	// Counted says that UsedBytes means something: the filesystem is not counted.
	Counted bool `json:"counted"`
	// FreeBytes is available disk space when the driver reports it (for example, a folder Storage).
	FreeBytes *int64 `json:"freeBytes,omitempty"`
	// FreeingBytes are those of unpublished Books that are still to be deleted.
	FreeingBytes int64 `json:"freeingBytes"`
	// RetiringBytes are the old files of moved audio, and RetiringUntil when the last of them is due.
	RetiringBytes int64      `json:"retiringBytes"`
	RetiringUntil *time.Time `json:"retiringUntil,omitempty"`
	// TakesAudio reports whether new Books and moves may place audio in this Storage.
	TakesAudio bool `json:"takesAudio"`
}

// Freed is the space an unpublish frees in one Storage, by the name people see.
type Freed struct {
	Storage string `json:"storage"`
	Bytes   int64  `json:"bytes"`
}

// AdminBook is one published Book on the Admin page.
type AdminBook struct {
	ID          string    `json:"id"`
	Title       string    `json:"title"`
	PublishedAt time.Time `json:"publishedAt"`
	AudioBytes  int64     `json:"audioBytes"`
	// AudioStorage is the name people see of the Audio Storage, and Configured whether Hosting has it.
	AudioStorage string  `json:"audioStorage"`
	Configured   bool    `json:"configured"`
	Frees        []Freed `json:"frees"`
}

// adminBook describes info. label gives the shown name of a Storage and whether it is configured. A blob that
// used counts more than once is one that another Book keeps, so it is not freed.
func adminBook(info Info, label func(name string) (string, bool), used map[storedBlob]int) AdminBook {
	b := AdminBook{ID: info.ID, Title: info.Title, PublishedAt: info.PublishedAt}
	b.AudioStorage, b.Configured = label(storedName("audio/000000000000-01.m4a", info.AudioStorage))
	freed := map[string]int64{}
	seen := map[storedBlob]bool{}
	for _, f := range info.Files {
		if audioRe.MatchString(f.Path) {
			b.AudioBytes += f.Size
		}
	}
	storedFiles(info, func(key storedBlob, f File) {
		if !seen[key] && used[key] <= 1 {
			freed[key.storage] += f.Size
		}
		seen[key] = true
	})
	b.Frees = []Freed{}
	for _, name := range slices.Sorted(maps.Keys(freed)) {
		shown, _ := label(name)
		b.Frees = append(b.Frees, Freed{Storage: shown, Bytes: freed[name]})
	}
	return b
}

// storedFiles calls fn for each file a published Book keeps: those of its record and the retired ones.
func storedFiles(info Info, fn func(storedBlob, File)) {
	for _, f := range info.Files {
		fn(storedBlob{storedName(f.Path, info.AudioStorage), f.SHA256}, f)
	}
	for _, r := range info.Retired {
		for _, f := range r.Files {
			fn(storedBlob{r.Storage, f.SHA256}, f)
		}
	}
}

// label is the name people see of a Storage, and whether it is configured.
func (s *S3Store) label(name string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if name == mainStorage {
		return s.main.getLabel(), true
	}
	b, ok := s.audio[name]
	if !ok {
		return name, false
	}
	return b.getLabel(), true
}

// AdminBooks lists the published Books, newest first.
func (s *S3Store) AdminBooks() ([]AdminBook, error) {
	s.mu.Lock()
	infos := slices.Collect(maps.Values(s.index))
	s.mu.Unlock()
	slices.SortFunc(infos, func(a, b Info) int { return b.PublishedAt.Compare(a.PublishedAt) })
	used := map[storedBlob]int{} // how many Books have each blob
	for _, info := range infos {
		seen := map[storedBlob]bool{}
		storedFiles(info, func(key storedBlob, _ File) {
			if !seen[key] {
				used[key]++
			}
			seen[key] = true
		})
	}
	out := make([]AdminBook, len(infos))
	for i, info := range infos {
		out[i] = adminBook(info, s.label, used)
	}
	return out, nil
}

// freeing returns the bytes of each Storage that are listed as removed and that no published Book uses, and the
// Storages that a Book or a removed file names.
func (s *S3Store) freeing() (bytes map[string]int64, named map[string]bool) {
	s.op.Lock()
	defer s.op.Unlock()
	bytes, named = map[string]int64{}, map[string]bool{}
	seen := map[storedBlob]bool{}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, info := range s.index {
		named[storedName("audio/000000000000-01.m4a", info.AudioStorage)] = true
		storedFiles(info, func(key storedBlob, _ File) {
			named[key.storage] = true
			seen[key] = true
		})
	}
	for _, r := range s.removed {
		for _, rec := range r.records {
			for _, f := range rec.Files {
				key := storedBlob{storedName(f.Path, rec.AudioStorage), f.SHA256}
				named[key.storage] = true
				if !seen[key] {
					bytes[key.storage] += f.Size
				}
				seen[key] = true
			}
		}
	}
	return bytes, named
}

// retiring returns, for each Storage, the bytes of retired files that no record uses, and when the last is due.
func (s *S3Store) retiring() (bytes map[string]int64, until map[string]time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	bytes, until = map[string]int64{}, map[string]time.Time{}
	seen := map[storedBlob]bool{}
	for _, info := range s.index {
		for _, f := range info.Files {
			seen[storedBlob{storedName(f.Path, info.AudioStorage), f.SHA256}] = true
		}
	}
	for _, info := range s.index {
		for _, r := range info.Retired {
			for _, f := range r.Files {
				key := storedBlob{r.Storage, f.SHA256}
				if seen[key] {
					continue
				}
				seen[key] = true
				bytes[r.Storage] += f.Size
				if r.Until.After(until[r.Storage]) {
					until[r.Storage] = r.Until
				}
			}
		}
	}
	return bytes, until
}

// Freeing says how many bytes of each Storage are still to be freed. It asks no Storage, so it can be polled.
func (s *S3Store) Freeing() map[string]int64 {
	bytes, _ := s.freeing()
	return bytes
}

// Unread is false: the filesystem reads a record when it is asked for.
func (s *Store) Unread(string) bool { return false }

// Freeing is empty: an unpublish on the filesystem removes the files before it answers.
func (s *Store) Freeing() map[string]int64 { return map[string]int64{} }

// AdminStorages lists the configured Storages, the Main Storage first, then those that are only named.
func (s *S3Store) AdminStorages(ctx context.Context) []AdminStorage {
	buckets := s.allBuckets()
	states := make([]StorageState, len(buckets))
	free := make([]*int64, len(buckets))
	var wg sync.WaitGroup
	for i, b := range buckets {
		wg.Go(func() {
			states[i] = s.state(ctx, b)
			if fs, ok := b.drv.(storage.FreeSpace); ok {
				fctx, cancel := context.WithTimeout(ctx, stateTimeout)
				defer cancel()
				if n, err := fs.FreeBytes(fctx); err == nil && n >= 0 {
					free[i] = &n
				}
			}
		})
	}
	wg.Wait()
	bytes, named := s.freeing()
	out := make([]AdminStorage, 0, len(states))
	for i, st := range states {
		out = append(out, AdminStorage{StorageState: st, Configured: true, Counted: true, FreeBytes: free[i], FreeingBytes: bytes[st.Name], TakesAudio: buckets[i].getTakesAudio()})
		delete(named, st.Name)
	}
	for _, name := range slices.Sorted(maps.Keys(named)) {
		out = append(out, AdminStorage{StorageState: StorageState{Name: name, Label: name}, FreeingBytes: bytes[name]})
	}
	old, until := s.retiring()
	for i, st := range out {
		if t, ok := until[st.Name]; ok {
			out[i].RetiringBytes, out[i].RetiringUntil = old[st.Name], &t
		}
	}
	return out
}

// AdminBooks lists the published Books, newest first. Each has its own files.
func (s *Store) AdminBooks() ([]AdminBook, error) {
	books, err := s.List()
	if err != nil {
		return nil, err
	}
	label := func(name string) (string, bool) { return name, true }
	out := make([]AdminBook, 0, len(books))
	for _, b := range books {
		info, err := s.Get(b.ID)
		if err != nil {
			continue // unpublished while listing
		}
		out = append(out, adminBook(info, label, nil))
	}
	return out, nil
}

// AdminStorages lists the filesystem, where an unpublish removes the files before it answers.
func (s *Store) AdminStorages(ctx context.Context) []AdminStorage {
	return []AdminStorage{{StorageState: s.Storages(ctx)[0], Configured: true, TakesAudio: true}}
}
