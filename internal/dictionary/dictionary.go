// Package dictionary looks words up in public dictionaries on behalf of Listeners and caches the answers.
package dictionary

import (
	"encoding/json"
	"errors"
	"html"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// Errors a caller can tell apart.
var (
	ErrInvalid     = errors.New("invalid word")
	ErrNotFound    = errors.New("no definition found")
	ErrUnavailable = errors.New("the dictionary is not available")
	ErrBusy        = errors.New("too many dictionary lookups; try again shortly")
)

const (
	maxWordRunes   = 48
	maxMeanings    = 6
	maxDefinitions = 4
	maxDefRunes    = 400
)

// Entry is what the reader shows.
type Entry struct {
	Word     string    `json:"word"`
	Lang     string    `json:"lang"`
	Source   string    `json:"source"`
	Phonetic string    `json:"phonetic,omitempty"`
	Meanings []Meaning `json:"meanings"`
	// Stale marks an answer from an expired cache entry, served because the source could not be reached.
	Stale bool `json:"-"`
}

// Meaning groups definitions by part of speech.
type Meaning struct {
	PartOfSpeech string   `json:"partOfSpeech"`
	Definitions  []string `json:"definitions"`
	Example      string   `json:"example,omitempty"`
}

// Normalize turns what the Listener tapped into the form that is looked up, or ErrInvalid.
func Normalize(lang, word string) (string, error) {
	if lang != "en" && lang != "vi" {
		return "", ErrInvalid
	}
	w := norm.NFC.String(strings.ToLower(strings.TrimFunc(norm.NFC.String(strings.TrimSpace(word)), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r)
	})))
	hasLetter := false
	for _, r := range w {
		if unicode.IsLetter(r) {
			hasLetter = true
			break
		}
	}
	if !hasLetter || utf8.RuneCountInString(w) > maxWordRunes {
		return "", ErrInvalid
	}
	syllables := 1
	prevSpace := false
	for _, r := range w {
		switch {
		case unicode.IsLetter(r) || unicode.IsMark(r) || unicode.IsDigit(r):
			prevSpace = false
		case r == '\'' || r == '’' || r == '-':
			prevSpace = false
		case r == ' ' && lang == "vi" && !prevSpace:
			prevSpace = true
			syllables++
		default:
			return "", ErrInvalid
		}
	}
	if syllables > 3 {
		return "", ErrInvalid
	}
	return w, nil
}

// Only things that look like tags are removed, so "a < b" survives.
var tags = regexp.MustCompile(`<[a-zA-Z/!][^>]*>`)

// plain removes markup and collapses whitespace.
func plain(s string) string {
	// Markup is removed after entities are decoded, so "&lt;script&gt;" cannot come out as a tag.
	s = tags.ReplaceAllString(html.UnescapeString(s), "")
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > maxDefRunes {
		r := []rune(s)
		s = strings.TrimSpace(string(r[:maxDefRunes])) + "…"
	}
	return s
}

// parseFreeDictionary reads api.dictionaryapi.dev.
func parseFreeDictionary(word string, body []byte) (Entry, error) {
	var in []struct {
		Phonetic  string `json:"phonetic"`
		Phonetics []struct {
			Text string `json:"text"`
		} `json:"phonetics"`
		Meanings []struct {
			PartOfSpeech string `json:"partOfSpeech"`
			Definitions  []struct {
				Definition string `json:"definition"`
				Example    string `json:"example"`
			} `json:"definitions"`
		} `json:"meanings"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		return Entry{}, ErrUnavailable
	}
	e := Entry{Word: word, Lang: "en", Source: "dictionaryapi.dev"}
	for _, item := range in {
		if e.Phonetic == "" {
			e.Phonetic = plain(item.Phonetic)
			for _, p := range item.Phonetics {
				if e.Phonetic == "" {
					e.Phonetic = plain(p.Text)
				}
			}
		}
		for _, m := range item.Meanings {
			mm := Meaning{PartOfSpeech: plain(m.PartOfSpeech)}
			for _, d := range m.Definitions {
				if def := plain(d.Definition); def != "" && len(mm.Definitions) < maxDefinitions {
					mm.Definitions = append(mm.Definitions, def)
					if mm.Example == "" {
						mm.Example = plain(d.Example)
					}
				}
			}
			if len(mm.Definitions) > 0 && len(e.Meanings) < maxMeanings {
				e.Meanings = append(e.Meanings, mm)
			}
		}
	}
	if len(e.Meanings) == 0 {
		return Entry{}, ErrNotFound
	}
	return e, nil
}

// parseWiktionary reads the English Wiktionary REST definition endpoint, keeping the section for lang.
func parseWiktionary(word, lang string, body []byte) (Entry, error) {
	var in map[string][]struct {
		PartOfSpeech string `json:"partOfSpeech"`
		Definitions  []struct {
			Definition string   `json:"definition"`
			Examples   []string `json:"examples"`
		} `json:"definitions"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		return Entry{}, ErrUnavailable
	}
	e := Entry{Word: word, Lang: lang, Source: "en.wiktionary.org"}
	for _, m := range in[lang] {
		mm := Meaning{PartOfSpeech: plain(m.PartOfSpeech)}
		for _, d := range m.Definitions {
			if def := plain(d.Definition); def != "" && len(mm.Definitions) < maxDefinitions {
				mm.Definitions = append(mm.Definitions, def)
				if mm.Example == "" && len(d.Examples) > 0 {
					mm.Example = plain(d.Examples[0])
				}
			}
		}
		if len(mm.Definitions) > 0 && len(e.Meanings) < maxMeanings {
			e.Meanings = append(e.Meanings, mm)
		}
	}
	if len(e.Meanings) == 0 {
		return Entry{}, ErrNotFound
	}
	return e, nil
}
