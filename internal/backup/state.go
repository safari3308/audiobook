package backup

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/safari3308/audiobook/internal/disk"
)

// stateName is the file in a data folder that remembers the Books at the last backup or restore on this
// computer. Without it every Book that differs from the one in a Backup is asked about.
const stateName = "backup-state.json"

type state struct {
	// LastAt is when the Books were last seen here as a file: when the last backup was made, or when the newest
	// file that was restored was.
	LastAt time.Time            `json:"lastAt"`
	Books  map[string]bookState `json:"books"`
}

type bookState struct {
	Digest  string   `json:"digest"`
	History []string `json:"history,omitempty"`
}

// readState never fails on a damaged file: it then knows nothing, so every change is asked about.
func readState(dataDir string) state {
	var s state
	data, err := os.ReadFile(filepath.Join(dataDir, stateName))
	if err == nil && json.Unmarshal(data, &s) != nil {
		s = state{}
	}
	if s.Books == nil {
		s.Books = map[string]bookState{}
	}
	return s
}

func writeState(dataDir string, s state) (err error) {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dataDir, ".state-*") // created 0600
	if err != nil {
		return fmt.Errorf("note the Books: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
			err = fmt.Errorf("note the Books: %w", err)
		}
	}()
	if _, err = tmp.Write(data); err != nil {
		return err
	}
	if err = tmp.Sync(); err != nil {
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	if err = os.Rename(tmp.Name(), filepath.Join(dataDir, stateName)); err != nil {
		return err
	}
	disk.SyncDir(dataDir)
	return nil
}

// history joins the digests of lists, ends with last and keeps the newest ones.
func history(last string, lists ...[]string) []string {
	var out []string
	for _, l := range lists {
		for _, d := range l {
			if d != last && !slices.Contains(out, d) {
				out = append(out, d)
			}
		}
	}
	out = append(out, last)
	if len(out) > maxHistory {
		out = out[len(out)-maxHistory:]
	}
	return out
}

// note remembers a Book as it is now.
func (s *state) note(id, digest string, others []string) {
	s.Books[id] = bookState{Digest: digest, History: history(digest, s.Books[id].History, others)}
}
