// Package spellcheck provides a pure-Go offline spell checker for English and Vietnamese text in Studio.
package spellcheck

// Issue sources shared between offline Spell Check (Spec 046) and Context Proofread (Spec 047).
const (
	SourceOffline = "offline"
	SourceLLM     = "llm"
)

// Issue kinds shared between offline Spell Check (Spec 046) and Context Proofread (Spec 047).
const (
	KindSpelling    = "spelling"
	KindSyllable    = "syllable"
	KindConfusion   = "confusion"
	KindOCR         = "ocr"
	KindPunctuation = "punctuation"
)

const (
	defaultMaxSuggestions = 5
	defaultMaxBookIssues  = 2000
)

// SpellIssue is the shared contract between offline Spell Check (Spec 046) and Context Proofread (Spec 047).
// Start and End are UTF-16 code unit offsets within the paragraph text so Go and TipTap/ProseMirror agree
// even when surrogate-pair characters (such as emoji) precede a flagged span.
type SpellIssue struct {
	ID             string   `json:"id"`
	ChapterID      string   `json:"chapterId"`
	ParagraphIndex int      `json:"paragraphIndex"`
	Start          int      `json:"start"`
	End            int      `json:"end"`
	Original       string   `json:"original"`
	Suggestions    []string `json:"suggestions"`
	Reason         string   `json:"reason,omitempty"`
	Source         string   `json:"source"`
	Kind           string   `json:"kind"`
}

// CheckOptions configures a single-Chapter or paragraph spell check run.
type CheckOptions struct {
	Language       string
	AllowEnglish   bool
	BookDict       map[string]bool
	StudioDict     map[string]bool
	ChapterID      string
	MaxSuggestions int
	MaxIssues      int
}

// CheckResult is returned for a single Chapter check.
type CheckResult struct {
	ChapterID string       `json:"chapterId"`
	Issues    []SpellIssue `json:"issues"`
	Total     int          `json:"total"`
	Truncated bool         `json:"truncated,omitempty"`
}

// ChapterIssueCount summarizes issue counts for one Chapter in a whole-Book scan.
type ChapterIssueCount struct {
	ChapterID string `json:"chapterId"`
	Title     string `json:"title"`
	Count     int    `json:"count"`
}

// BookSpellSummary is returned for a whole-Book spell check scan.
type BookSpellSummary struct {
	BookID       string              `json:"bookId"`
	Language     string              `json:"language"`
	AllowEnglish bool                `json:"allowEnglish"`
	Total        int                 `json:"total"`
	Truncated    bool                `json:"truncated,omitempty"`
	Chapters     []ChapterIssueCount `json:"chapters"`
	Issues       []SpellIssue        `json:"issues"`
}
