package book

import (
	"fmt"
	"strings"
)

// Speed limits for narration, as a multiplier of the voice's normal pace.
const (
	MinSpeed     = 0.5
	MaxSpeed     = 1.5
	DefaultSpeed = 1.0
)

// SetVoice stores the Narrator Voice and speed for a book. An empty voice clears the choice.
func (s *Store) SetVoice(id, voice string, speed float64) (Manifest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if speed < MinSpeed || speed > MaxSpeed {
		return Manifest{}, fmt.Errorf("%w: speed must be between %.1f and %.1f", ErrInvalid, MinSpeed, MaxSpeed)
	}
	m, err := s.readManifest(id)
	if err != nil {
		return Manifest{}, err
	}
	m.Voice, m.Speed = strings.TrimSpace(voice), speed
	return m, s.saveManifest(&m)
}

// Dir returns the folder of a book, after checking that it exists.
func (s *Store) Dir(id string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.readManifest(id); err != nil {
		return "", err
	}
	return s.bookDir(id)
}
