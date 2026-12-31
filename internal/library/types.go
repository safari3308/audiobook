// Package library holds the published form of a Book: its manifest, the file rules shared by Studio
// and Hosting, and Hosting's on-disk storage with atomic publish.
package library

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/safari3308/audiobook/internal/credits"
)

// Errors returned by the Store; the HTTP layer maps them to statuses.
var (
	ErrNotFound = errors.New("not found")
	// ErrUnread is a Book whose record could not be read: it may or may not be published.
	ErrUnread   = errors.New("the book cannot be read right now")
	ErrInvalid  = errors.New("invalid request")
	ErrExists   = errors.New("book already published")
	ErrConflict = errors.New("files are missing or changed")
)

// Limits (spec 004, "Size limits" has the measurements behind them).
const (
	MaxFiles      = 20_000
	MaxAudioBytes = 200 << 20
	MaxJSONBytes  = 20 << 20
	MaxCoverBytes = 10 << 20
	// MaxPackageBytes limits the JSON that describes a Book: a plan or commit request, and the record object
	// storage keeps. One constant for all of them, so whatever Commit accepts can be read back.
	MaxPackageBytes = 16 << 20
	// MaxPlanBytes limits the plan answer Studio reads: on object storage it has a presigned URL per file.
	MaxPlanBytes = 32 << 20
)

// CommitRequest is the body of a commit. It is the largest request of the publish protocol.
type CommitRequest struct {
	Manifest  Manifest `json:"manifest"`
	Files     []File   `json:"files"`
	Overwrite bool     `json:"overwrite"`
	// AudioStorage is the wished Audio Storage. Studio leaves it out for a Hosting that does not list Storages.
	AudioStorage string `json:"audioStorage,omitempty"`
}

// File is one file of a Book package with its content hash.
type File struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
	// MD5 is optional on the wire; object storage backends require it (they compare it with the ETag).
	MD5 string `json:"md5,omitempty"`
}

// PartRef describes one Part of a chapter in the published manifest.
type PartRef struct {
	Index           int     `json:"index"`
	Audio           string  `json:"audio"`
	Timing          string  `json:"timing"`
	DurationSeconds float64 `json:"durationSeconds"`
	Size            int64   `json:"size"`
	FirstSentence   string  `json:"firstSentence"`
	LastSentence    string  `json:"lastSentence"`
}

// Values of ChapterRef.NoAudio (ADR-0013).
const (
	AudioLater = "later" // the audio comes with a later publish; playback stops before the Chapter
	AudioNever = "never" // Text only; playback passes over the Chapter
)

// ChapterRef is a chapter in the published manifest. It has either Parts or NoAudio.
type ChapterRef struct {
	ID              string    `json:"id"`
	Title           string    `json:"title"`
	DurationSeconds float64   `json:"durationSeconds"`
	Parts           []PartRef `json:"parts"`
	NoAudio         string    `json:"noAudio,omitempty"`
}

// MarshalJSON writes the Parts of a Chapter without audio as an empty list, never null: readers that are
// already installed iterate over it.
func (c ChapterRef) MarshalJSON() ([]byte, error) {
	type plain ChapterRef
	if c.Parts == nil {
		c.Parts = []PartRef{}
	}
	return json.Marshal(plain(c))
}

// validAudio says whether a Chapter has exactly one of Parts and a reason to have none.
func (c ChapterRef) validAudio() bool {
	if len(c.Parts) > 0 {
		return c.NoAudio == ""
	}
	return (c.NoAudio == AudioLater || c.NoAudio == AudioNever) && c.DurationSeconds == 0
}

// Manifest is the published book.json.
type Manifest struct {
	ID              string       `json:"id"`
	Title           string       `json:"title"`
	Author          string       `json:"author"`
	Language        string       `json:"language"`
	Voice           string       `json:"voice"`
	Cover           string       `json:"cover,omitempty"`
	PublishedAt     time.Time    `json:"publishedAt"`
	DurationSeconds float64      `json:"durationSeconds"`
	Chapters        []ChapterRef `json:"chapters"`
	// Contributors and Credits are shown to Listeners as plain text. A Studio older than spec 025 does not
	// send them, and packages published by it stay valid.
	Contributors []credits.Contributor `json:"contributors,omitempty"`
	Credits      string                `json:"credits,omitempty"`
	// Series and SeriesIndex group related Books in reading order (spec 044). Older packages without them stay valid.
	Series      string  `json:"series,omitempty"`
	SeriesIndex float64 `json:"seriesIndex,omitempty"`
}

// Summary is what listings show about a published Book.
type Summary struct {
	ID              string    `json:"id"`
	Title           string    `json:"title"`
	PublishedAt     time.Time `json:"publishedAt"`
	DurationSeconds float64   `json:"durationSeconds"`
}

// Info is a published Book with its file list.
type Info struct {
	Summary
	Manifest Manifest `json:"manifest"`
	Files    []File   `json:"files"`
	// AudioStorage names the Storage that holds the audio; empty is the Main Storage.
	AudioStorage string `json:"audioStorage,omitempty"`
	// Retired is what moved audio left to delete. It is state of the Storage, so no API answer carries it.
	Retired []Retired `json:"-"`
}

var (
	idRe      = regexp.MustCompile(`^[0-9a-f]{12}$`)
	chapterRe = regexp.MustCompile(`^chapters/([0-9a-f]{12})\.json$`)
	audioRe   = regexp.MustCompile(`^audio/([0-9a-f]{12})-\d{2,3}\.m4a$`)
	timingRe  = regexp.MustCompile(`^timing/([0-9a-f]{12})-\d{2,3}\.json$`)
	coverRe   = regexp.MustCompile(`^cover\.(jpg|png|gif|webp)$`)
	hashRe    = regexp.MustCompile(`^[0-9a-f]{64}$`)
	md5Re     = regexp.MustCompile(`^[0-9a-f]{32}$`)
)

// ValidID reports whether id is a well-formed book id.
func ValidID(id string) bool { return idRe.MatchString(id) }

// ValidHash reports whether h is a lowercase hex SHA-256.
func ValidHash(h string) bool { return hashRe.MatchString(h) }

// MaxBytes returns the size limit for a package path, or 0 when the path is not allowed.
func MaxBytes(path string) int64 {
	switch {
	case chapterRe.MatchString(path), timingRe.MatchString(path):
		return MaxJSONBytes
	case audioRe.MatchString(path):
		return MaxAudioBytes
	case coverRe.MatchString(path):
		return MaxCoverBytes
	default:
		return 0
	}
}

// ValidateFiles checks paths, sizes, hashes and duplicates of a file list.
func ValidateFiles(files []File) error {
	if len(files) == 0 || len(files) > MaxFiles {
		return fmt.Errorf("%w: a book needs between 1 and %d files", ErrInvalid, MaxFiles)
	}
	seen := make(map[string]bool, len(files))
	for _, f := range files {
		limit := MaxBytes(f.Path)
		switch {
		case limit == 0:
			return fmt.Errorf("%w: path %q is not allowed", ErrInvalid, f.Path)
		case seen[f.Path]:
			return fmt.Errorf("%w: duplicate path %q", ErrInvalid, f.Path)
		case f.Size < 0 || f.Size > limit:
			return fmt.Errorf("%w: %q has a bad size", ErrInvalid, f.Path)
		case !ValidHash(f.SHA256), f.MD5 != "" && !md5Re.MatchString(f.MD5):
			return fmt.Errorf("%w: %q has a bad hash", ErrInvalid, f.Path)
		}
		seen[f.Path] = true
	}
	return nil
}

// validateCredits applies the limits the Studio has again: the values come from imported files, and Hosting
// does not trust the sender.
func validateCredits(m Manifest) error {
	if len(m.Contributors) > credits.MaxContributors {
		return fmt.Errorf("%w: at most %d contributors", ErrInvalid, credits.MaxContributors)
	}
	for _, c := range m.Contributors {
		if strings.TrimSpace(c.Name) == "" || utf8.RuneCountInString(c.Name) > credits.MaxContributorName || !credits.ValidRole(c.Role) {
			return fmt.Errorf("%w: bad contributor", ErrInvalid)
		}
	}
	if utf8.RuneCountInString(m.Credits) > credits.MaxCreditsRunes {
		return fmt.Errorf("%w: credits are longer than %d characters", ErrInvalid, credits.MaxCreditsRunes)
	}
	return nil
}

// MaxSeriesRunes bounds the length of a Series name on Hosting.
const MaxSeriesRunes = 200

func validateSeries(m Manifest) error {
	if m.Series != strings.TrimSpace(m.Series) {
		return fmt.Errorf("%w: series must not have leading or trailing whitespace", ErrInvalid)
	}
	if utf8.RuneCountInString(m.Series) > MaxSeriesRunes {
		return fmt.Errorf("%w: series is longer than %d characters", ErrInvalid, MaxSeriesRunes)
	}
	if math.IsNaN(m.SeriesIndex) || math.IsInf(m.SeriesIndex, 0) || m.SeriesIndex < 0 {
		return fmt.Errorf("%w: series index must be a finite number >= 0", ErrInvalid)
	}
	if m.Series == "" && m.SeriesIndex != 0 {
		return fmt.Errorf("%w: series index requires a series name", ErrInvalid)
	}
	return nil
}

// ValidateManifest checks that the manifest and the file list describe exactly the same package.
func ValidateManifest(m Manifest, files []File) error {
	if !ValidID(m.ID) {
		return fmt.Errorf("%w: bad book id", ErrInvalid)
	}
	if strings.TrimSpace(m.Title) == "" || (m.Language != "vi" && m.Language != "en") {
		return fmt.Errorf("%w: title and language (vi or en) are required", ErrInvalid)
	}
	if len(m.Chapters) == 0 {
		return fmt.Errorf("%w: a book needs at least one chapter", ErrInvalid)
	}
	if err := validateCredits(m); err != nil {
		return err
	}
	if err := validateSeries(m); err != nil {
		return err
	}
	want := map[string]bool{}
	add := func(p string) error {
		if want[p] {
			return fmt.Errorf("%w: %q is referenced twice", ErrInvalid, p)
		}
		want[p] = true
		return nil
	}
	if m.Cover != "" {
		if !coverRe.MatchString(m.Cover) {
			return fmt.Errorf("%w: bad cover path", ErrInvalid)
		}
		if err := add(m.Cover); err != nil {
			return err
		}
	}
	chapterIDs := map[string]bool{}
	hasAudio := false
	for _, c := range m.Chapters {
		if !ValidID(c.ID) || chapterIDs[c.ID] || strings.TrimSpace(c.Title) == "" || !c.validAudio() {
			return fmt.Errorf("%w: bad chapter %q", ErrInvalid, c.ID)
		}
		hasAudio = hasAudio || len(c.Parts) > 0
		chapterIDs[c.ID] = true
		if err := add("chapters/" + c.ID + ".json"); err != nil {
			return err
		}
		for _, p := range c.Parts {
			a, t := audioRe.FindStringSubmatch(p.Audio), timingRe.FindStringSubmatch(p.Timing)
			if a == nil || t == nil || a[1] != c.ID || t[1] != c.ID {
				return fmt.Errorf("%w: bad part paths in chapter %q", ErrInvalid, c.ID)
			}
			if err := add(p.Audio); err != nil {
				return err
			}
			if err := add(p.Timing); err != nil {
				return err
			}
		}
	}
	if !hasAudio {
		return fmt.Errorf("%w: a book needs at least one chapter with audio", ErrInvalid)
	}
	if len(want) != len(files) {
		return fmt.Errorf("%w: the manifest and the file list do not match", ErrInvalid)
	}
	for _, f := range files {
		if !want[f.Path] {
			return fmt.Errorf("%w: file %q is not referenced by the manifest", ErrInvalid, f.Path)
		}
	}
	return nil
}
