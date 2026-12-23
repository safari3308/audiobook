package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Limits of an added voice, in characters.
const (
	MaxVoiceCode = 100
	maxVoiceName = 100
)

// AddedVoice is a voice the author describes for an OpenAI-compatible TTS Service, which lists none.
type AddedVoice struct {
	Code      string   `json:"code"`
	Languages []string `json:"languages"`
	Name      string   `json:"name,omitempty"`
	Gender    string   `json:"gender,omitempty"`
}

var (
	// ErrVoiceExists says there already is an added voice with this code.
	ErrVoiceExists = errors.New("there is already a voice with this code")
	// ErrVoiceUnknown says no added voice has this code.
	ErrVoiceUnknown = errors.New("there is no added voice with this code")
	// ErrVoiceInvalid wraps why a voice cannot be saved.
	ErrVoiceInvalid = errors.New("the voice cannot be saved")
)

// Validate reports why the voice cannot be saved. The messages never quote the voice.
func (v AddedVoice) Validate() error {
	printable := func(s string) bool { return strings.IndexFunc(s, unicode.IsControl) < 0 }
	switch {
	case strings.TrimSpace(v.Code) == "":
		return errors.New("a code is required")
	case utf8.RuneCountInString(v.Code) > MaxVoiceCode || !printable(v.Code):
		return fmt.Errorf("a code has at most %d characters and no control characters", MaxVoiceCode)
	case utf8.RuneCountInString(v.Name) > maxVoiceName || !printable(v.Name):
		return fmt.Errorf("a name has at most %d characters and no control characters", maxVoiceName)
	case v.Gender != "" && v.Gender != "female" && v.Gender != "male":
		return errors.New("the gender is female, male or left out")
	case len(v.Languages) == 0:
		return errors.New("a language is required: vi, en or both")
	}
	for i, l := range v.Languages {
		if (l != "vi" && l != "en") || slices.Contains(v.Languages[:i], l) {
			return errors.New("the languages are vi, en or both")
		}
	}
	return nil
}

// parseVoices reads the list of the settings file, which people also edit by hand.
func parseVoices(raw json.RawMessage) ([]AddedVoice, error) {
	var voices []AddedVoice
	if err := json.Unmarshal(raw, &voices); err != nil || string(raw) == "null" {
		return nil, errors.New("must be a list of voices, each with a code and a list of languages")
	}
	seen := map[string]bool{}
	for i, v := range voices {
		if err := v.Validate(); err != nil {
			return nil, fmt.Errorf("voice %d: %w", i+1, err)
		}
		if seen[v.Code] {
			return nil, fmt.Errorf("voice %d: the code is there twice", i+1)
		}
		seen[v.Code] = true
	}
	return voices, nil
}

// VoiceStore keeps the added voices in the settings file.
type VoiceStore struct {
	path string
	// first is saved along when the file does not exist yet.
	first map[string]string
}

// NewVoiceStore returns the store of the settings file at path; without a path it holds nothing. first are
// settings to save when adding a voice creates the file.
func NewVoiceStore(path string, first map[string]string) *VoiceStore {
	return &VoiceStore{path: path, first: first}
}

// List returns the added voices in the order they were added.
func (s *VoiceStore) List() ([]AddedVoice, error) {
	if s.path == "" {
		return nil, nil
	}
	saved, err := ReadSettings(s.path)
	return saved.Voices, err
}

// Add saves a new voice after the others.
func (s *VoiceStore) Add(v AddedVoice) error {
	return s.change(v, func(list []map[string]json.RawMessage, at int) ([]map[string]json.RawMessage, error) {
		if at >= 0 {
			return nil, ErrVoiceExists
		}
		entry := map[string]json.RawMessage{}
		setVoice(entry, v)
		return append(list, entry), nil
	})
}

// Update changes the voice with the code of v. Fields this version does not know are kept.
func (s *VoiceStore) Update(v AddedVoice) error {
	return s.change(v, func(list []map[string]json.RawMessage, at int) ([]map[string]json.RawMessage, error) {
		if at < 0 {
			return nil, ErrVoiceUnknown
		}
		setVoice(list[at], v)
		return list, nil
	})
}

// Remove takes the voice with code out. It changes nothing about any Book.
func (s *VoiceStore) Remove(code string) error {
	return s.write(code, func(list []map[string]json.RawMessage, at int) ([]map[string]json.RawMessage, error) {
		if at < 0 {
			return nil, ErrVoiceUnknown
		}
		return slices.Delete(list, at, at+1), nil
	})
}

type voiceEdit func(list []map[string]json.RawMessage, at int) ([]map[string]json.RawMessage, error)

func (s *VoiceStore) change(v AddedVoice, edit voiceEdit) error {
	if err := v.Validate(); err != nil {
		return fmt.Errorf("%w: %w", ErrVoiceInvalid, err)
	}
	return s.write(v.Code, edit)
}

// write edits the list under the lock of the settings file. at is the place of code in the list, or -1.
func (s *VoiceStore) write(code string, edit voiceEdit) error {
	if s.path == "" {
		return errors.New("there is no home folder to save the voices in")
	}
	return changeSettings(s.path, func(current *Settings) error {
		var list []map[string]json.RawMessage
		if raw, ok := current.raw[SettingVoices]; ok {
			if err := json.Unmarshal(raw, &list); err != nil {
				return fmt.Errorf("read voices: %w", err)
			}
		}
		at := slices.IndexFunc(current.Voices, func(v AddedVoice) bool { return v.Code == code })
		list, err := edit(list, at)
		if err != nil {
			return err
		}
		encoded, err := json.Marshal(list)
		if err != nil {
			return fmt.Errorf("write voices: %w", err)
		}
		current.raw[SettingVoices] = encoded
		if !current.Exists {
			for key, value := range s.first {
				if current.raw[key], err = json.Marshal(value); err != nil {
					return fmt.Errorf("write voices: %w", err)
				}
			}
		}
		return nil
	})
}

// setVoice writes the known fields of v into entry.
func setVoice(entry map[string]json.RawMessage, v AddedVoice) {
	set := func(key string, value any, empty bool) {
		if empty {
			delete(entry, key)
			return
		}
		b, _ := json.Marshal(value) // strings and lists of strings always encode
		entry[key] = b
	}
	set("code", v.Code, false)
	set("languages", v.Languages, false)
	set("name", v.Name, v.Name == "")
	set("gender", v.Gender, v.Gender == "")
}
