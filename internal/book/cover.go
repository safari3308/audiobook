package book

import (
	"bytes"
	"fmt"
	"image/jpeg"
	"os"
	"path/filepath"
)

// Limits for a cover set from the Studio. The browser crops to 2:3 and sends at most 600x900; these
// bounds only keep a stored cover small.
const (
	MaxCoverBytes  = 500 << 10
	MaxCoverWidth  = 1200
	MaxCoverHeight = 1800
	coverFile      = "cover.jpg"
)

// SetCover replaces the Book's cover with a JPEG. The old cover file goes only after the new one and
// the manifest are written.
func (s *Store) SetCover(id string, data []byte) error {
	if len(data) == 0 || len(data) > MaxCoverBytes {
		return fmt.Errorf("%w: cover must be a JPEG of at most %d KB", ErrInvalid, MaxCoverBytes>>10)
	}
	// The header is checked first: a tiny file can claim huge dimensions, and a full decode would
	// allocate the whole image before failing.
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("%w: cover must be a valid JPEG", ErrInvalid)
	}
	if cfg.Width > MaxCoverWidth || cfg.Height > MaxCoverHeight {
		return fmt.Errorf("%w: cover must be at most %dx%d pixels", ErrInvalid, MaxCoverWidth, MaxCoverHeight)
	}
	if _, err := jpeg.Decode(bytes.NewReader(data)); err != nil {
		return fmt.Errorf("%w: cover must be a valid JPEG", ErrInvalid)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.readManifest(id)
	if err != nil {
		return err
	}
	dir, err := s.bookDir(id)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, dirPerm); err != nil {
		return err
	}
	tmp := filepath.Join(dir, coverFile+".tmp")
	if err := os.WriteFile(tmp, data, filePerm); err != nil {
		return err
	}
	if err := os.Rename(tmp, filepath.Join(dir, coverFile)); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	old := m.Cover
	m.Cover = coverFile
	if err := s.saveManifest(&m); err != nil {
		return err
	}
	if ValidCoverName(old) && old != coverFile {
		_ = os.Remove(filepath.Join(dir, old))
	}
	return nil
}

// RemoveCover deletes the Book's cover. A Book without one is left as it is.
func (s *Store) RemoveCover(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.readManifest(id)
	if err != nil {
		return err
	}
	if m.Cover == "" {
		return nil
	}
	dir, err := s.bookDir(id)
	if err != nil {
		return err
	}
	old := m.Cover
	m.Cover = ""
	if err := s.saveManifest(&m); err != nil {
		return err
	}
	if ValidCoverName(old) {
		_ = os.Remove(filepath.Join(dir, old))
	}
	return nil
}
