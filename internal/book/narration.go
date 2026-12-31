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
	return s.SetNamedVoice(id, voice, "", speed)
}

// SetNamedVoice is SetVoice with the name to show for the voice. An empty name keeps the one saved for the
// same voice.
func (s *Store) SetNamedVoice(id, voice, name string, speed float64) (Manifest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if speed < MinSpeed || speed > MaxSpeed {
		return Manifest{}, fmt.Errorf("%w: speed must be between %.1f and %.1f", ErrInvalid, MinSpeed, MaxSpeed)
	}
	tx, err := s.db.Begin()
	if err != nil {
		return Manifest{}, err
	}
	defer func() { _ = tx.Rollback() }()

	s.manifestReads.Add(1)
	m, err := readManifestTx(tx, id)
	if err != nil {
		return Manifest{}, err
	}
	voice = strings.TrimSpace(voice)
	if voice != m.Voice {
		m.VoiceName = ""
	}
	if name = cleanVoiceName(name); name != "" && voice != "" {
		m.VoiceName = name
	}
	m.Voice, m.Speed = voice, speed
	rewritten, err := s.followDetailsTx(tx, &m)
	if err != nil {
		return Manifest{}, err
	}
	m.UpdatedAt = s.now().UTC()
	if err := saveManifestTx(tx, &m); err != nil {
		return Manifest{}, err
	}
	if err := tx.Commit(); err != nil {
		return Manifest{}, err
	}
	if rewritten != nil && s.introductionRewritten != nil {
		s.introductionRewritten(m.ID, rewritten.ID, rewritten.Title)
	}
	return m, nil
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
