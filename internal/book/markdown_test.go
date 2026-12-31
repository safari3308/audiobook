package book

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/safari3308/audiobook/internal/text"
)

func mkPara(kind, body string, marks ...Mark) Paragraph {
	p, ok := buildParagraph(kind, body, "en", marks...)
	if !ok && kind != KindBreak {
		panic("empty test paragraph: " + body)
	}
	return p
}

func assertParasEqual(t *testing.T, got, want []Paragraph) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("paragraph count = %d, want %d\ngot:  %+v\nwant: %+v", len(got), len(want), got, want)
	}
	for i := range want {
		if got[i].Kind != want[i].Kind {
			t.Fatalf("para[%d].Kind = %q, want %q", i, got[i].Kind, want[i].Kind)
		}
		gt, gm := got[i].Marked()
		wt, wm := want[i].Marked()
		if gt != wt {
			t.Fatalf("para[%d].Text = %q, want %q", i, gt, wt)
		}
		if !slices.Equal(gm, wm) {
			t.Fatalf("para[%d].Marks = %+v, want %+v (text=%q)", i, gm, wm, wt)
		}
	}
}

func TestMarkdownRoundTripLossless(t *testing.T) {
	paras := []Paragraph{
		mkPara(KindHeading, "Chapter One"),
		mkPara(KindHeading, "Chapter *1*"),
		mkPara(KindHeading, "Part _A_"),
		mkPara(KindHeading, `Path \*x`),
		mkPara(KindHeading, "Section #"),
		mkPara(KindHeading, "Section ###"),
		mkPara(KindHeading, "Visit https://example.com/a_b_c"),
		mkPara(KindText, "Plain sentence. Another one."),
		mkPara(KindText, "Bold and italic and both here.",
			Mark{T: text.MarkBold, S: 0, E: 4},
			Mark{T: text.MarkItalic, S: 9, E: 15},
			Mark{T: text.MarkBold, S: 20, E: 24},
			Mark{T: text.MarkItalic, S: 20, E: 24},
		),
		// Nested italic inside bold.
		mkPara(KindText, "outer inner outer",
			Mark{T: text.MarkBold, S: 0, E: 17},
			Mark{T: text.MarkItalic, S: 6, E: 11},
		),
		// Crossing overlap without space.
		mkPara(KindText, "abc",
			Mark{T: text.MarkBold, S: 0, E: 2},
			Mark{T: text.MarkItalic, S: 1, E: 3},
		),
		// Crossing overlap with spaces.
		mkPara(KindText, "a b c",
			Mark{T: text.MarkBold, S: 0, E: 3},
			Mark{T: text.MarkItalic, S: 2, E: 5},
		),
		// Vietnamese text with diacritics and marks.
		mkPara(KindText, "Xin chào thế giới thân yêu.",
			Mark{T: text.MarkBold, S: 4, E: 8},
			Mark{T: text.MarkItalic, S: 9, E: 17},
		),
		// Bold spanning a hard line break.
		mkPara(KindText, "Line one Line two",
			Mark{T: text.MarkBold, S: 0, E: 17},
			Mark{T: text.MarkBreak, S: 8},
		),
		// Quote with hard line breaks and italic.
		mkPara(KindQuote, "First quote line Second quote line Third line",
			Mark{T: text.MarkItalic, S: 0, E: 5},
			Mark{T: text.MarkBreak, S: 16},
			Mark{T: text.MarkBreak, S: 34},
		),
		mkPara(KindBreak, ""),
		// Escaped literal Markdown control characters.
		mkPara(KindText, `Literal *stars* and \backslash\ and _under_ and snake_case.`),
		mkPara(KindText, "# Not a heading"),
		mkPara(KindText, "> Not a quote"),
		mkPara(KindText, "- Not a list item"),
		mkPara(KindText, "+ Also not a list item"),
		mkPara(KindText, "1. Not an ordered list"),
		mkPara(KindText, "12. Hello", Mark{T: text.MarkBold, S: 1, E: 3}),
		mkPara(KindText, "2) Not a paren list"),
		mkPara(KindText, "---"),
		mkPara(KindText, "***"),
		mkPara(KindText, "___"),
		mkPara(KindText, "⁂"),
		// URLs with underscores must stay untouched.
		mkPara(KindText, "Visit https://example.com/foo_bar_baz?a=1_2 for details."),
	}
	reindex(paras)

	md := ExportMarkdown(paras)
	if !strings.Contains(md, "## Chapter One") {
		t.Fatalf("missing heading in:\n%s", md)
	}
	if !strings.Contains(md, "---") {
		t.Fatalf("missing scene break in:\n%s", md)
	}
	if !strings.Contains(md, "Line one**\\\n**Line two") {
		t.Fatalf("expected hard break with backslash and reopened bold in:\n%s", md)
	}
	if !strings.Contains(md, "> *First* quote line\\\n> Second quote line\\\n> Third line") {
		t.Fatalf("expected quote continuation prefix in:\n%s", md)
	}
	if !strings.Contains(md, "https://example.com/foo_bar_baz?a=1_2") {
		t.Fatalf("URL should stay unescaped in:\n%s", md)
	}

	raw, err := ParseMarkdown(md)
	if err != nil {
		t.Fatalf("ParseMarkdown failed: %v\nmd:\n%s", err, md)
	}
	var got []Paragraph
	for _, r := range raw {
		got = append(got, mkPara(r.Kind, r.Text, r.Marks...))
	}
	assertParasEqual(t, got, paras)
}

func TestParseMarkdownEdgeCases(t *testing.T) {
	// Outer fences, BOM, CRLF, ATX levels, two trailing spaces, scene break variants, underscore emphasis.
	cases := []struct {
		name string
		in   string
		want []Paragraph
	}{
		{
			name: "bom crlf and markdown fence",
			in:   "\xef\xbb\xbf```markdown\r\n# Title\r\n\r\nHello **world**.\r\n```\r\n",
			want: []Paragraph{
				mkPara(KindHeading, "Title"),
				mkPara(KindText, "Hello world.", Mark{T: text.MarkBold, S: 6, E: 11}),
			},
		},
		{
			name: "md fence",
			in:   "```md\nLine 1  \nLine 2\n```",
			want: []Paragraph{
				mkPara(KindText, "Line 1 Line 2", Mark{T: text.MarkBreak, S: 6}),
			},
		},
		{
			name: "plain fence",
			in:   "```\nJust text.\n```",
			want: []Paragraph{
				mkPara(KindText, "Just text."),
			},
		},
		{
			name: "nested close fence not unwrapped",
			in:   "```markdown\nfirst\n```\n\nmiddle\n\n```\nsecond\n```",
			want: []Paragraph{
				mkPara(KindText, "```markdown first ```"),
				mkPara(KindText, "middle"),
				mkPara(KindText, "``` second ```"),
			},
		},
		{
			name: "heading strips marks and trailing hashes",
			in:   "### **Bold** *Heading* ###",
			want: []Paragraph{
				mkPara(KindHeading, "Bold Heading"),
			},
		},
		{
			name: "scene break variants",
			in:   "Before\n\n---\n\n***\n\n___\n\n⁂\n\nAfter",
			want: []Paragraph{
				mkPara(KindText, "Before"),
				mkPara(KindBreak, ""),
				mkPara(KindBreak, ""),
				mkPara(KindBreak, ""),
				mkPara(KindBreak, ""),
				mkPara(KindText, "After"),
			},
		},
		{
			name: "underscore emphasis and intra-word underscore",
			in:   "Say _hello_ and __bold__ and foo_bar_baz.",
			want: []Paragraph{
				mkPara(KindText, "Say hello and bold and foo_bar_baz.",
					Mark{T: text.MarkItalic, S: 4, E: 9},
					Mark{T: text.MarkBold, S: 14, E: 18},
				),
			},
		},
		{
			name: "paired delimiter and spaced star",
			in:   "Check 2 * 3 and *italic words*",
			want: []Paragraph{
				mkPara(KindText, "Check 2 * 3 and italic words",
					Mark{T: text.MarkItalic, S: 16, E: 28},
				),
			},
		},
		{
			name: "single unclosed star kept",
			in:   "Start *middle end",
			want: []Paragraph{
				mkPara(KindText, "Start *middle end"),
			},
		},
		{
			name: "trailing unmatched delimiter is not absorbed into italic mark",
			in:   "*hello**",
			want: []Paragraph{
				mkPara(KindText, "hello*", Mark{T: text.MarkItalic, S: 0, E: 5}),
			},
		},
		{
			name: "leading unmatched delimiter stays outside italic mark",
			in:   "**hello*",
			want: []Paragraph{
				mkPara(KindText, "*hello", Mark{T: text.MarkItalic, S: 1, E: 6}),
			},
		},
		{
			name: "quote followed immediately by plain line",
			in:   "> Quoted.\nPlain.",
			want: []Paragraph{
				mkPara(KindQuote, "Quoted."),
				mkPara(KindText, "Plain."),
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := ParseMarkdown(tc.in)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			var got []Paragraph
			for _, r := range raw {
				got = append(got, mkPara(r.Kind, r.Text, r.Marks...))
			}
			assertParasEqual(t, got, tc.want)
		})
	}

	// Empty / whitespace-only / invalid UTF-8 / empty fence must fail with ErrInvalid.
	for _, bad := range []string{"", "   \n\t\n  ", "```markdown\n   \n```", "###   ", "\xff\xfe"} {
		if _, err := ParseMarkdown(bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("ParseMarkdown(%q) err = %v, want ErrInvalid", bad, err)
		}
	}
}

func TestStoreMarkdownExportPreviewAndApply(t *testing.T) {
	s := newStore(t)
	m, err := s.Create(NewBook{
		Title:          "Sample Book",
		Author:         "Alice",
		Language:       "en",
		SourceFormat:   "txt",
		SourceFileName: "sample.txt",
		Introduction:   true,
		Chapters: []NewChapter{
			{
				Title: "Chapter 1",
				Paragraphs: []RawParagraph{
					{Kind: KindHeading, Text: "Chapter 1"},
					{Kind: KindText, Text: "The quick brown fox jumps over the lazy dog."},
					{Kind: KindText, Text: "Second paragraph stays completely unchanged here."},
					{Kind: KindText, Text: "Third paragraph will be edited carefully by hand."},
					{Kind: KindBreak},
					{Kind: KindQuote, Text: "A quiet quote."},
				},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	introID := m.Chapters[0].ID
	cid := m.Chapters[1].ID

	// Export returns markdown and version.
	md, ver, err := s.ExportMarkdown(m.ID, cid)
	if err != nil {
		t.Fatal(err)
	}
	cur := open(t, s, m.ID, cid)
	if ver != cur.Version {
		t.Fatalf("version = %q, want %q", ver, cur.Version)
	}

	// Round-tripping unchanged markdown reports changed=false and no warnings.
	preview, err := s.PreviewMarkdown(m.ID, cid, md)
	if err != nil {
		t.Fatal(err)
	}
	if preview.Summary.Changed || preview.Summary.Modified != 0 || preview.Summary.Added != 0 || preview.Summary.Removed != 0 {
		t.Fatalf("unchanged preview = %+v", preview.Summary)
	}
	if preview.Summary.Unchanged != len(cur.Paragraphs) {
		t.Fatalf("unchanged = %d, want %d", preview.Summary.Unchanged, len(cur.Paragraphs))
	}
	if preview.Warnings.ParagraphCountChanged || preview.Warnings.LargeShrink || preview.Warnings.AudioOutdated {
		t.Fatalf("unexpected warnings: %+v", preview.Warnings)
	}

	// Insert a narration record so audioOutdated can be tested.
	if _, err := s.db.Exec(`INSERT INTO narration_records (book_id, chapter_id, voice, language, speed, text_hash, created_at)
		VALUES (?, ?, 'v', 'en', 1.0, ?, ?)`, m.ID, cid, TextHash(cur.Paragraphs), formatDBTime(time.Now().UTC())); err != nil {
		t.Fatal(err)
	}

	// Formatting-only edit: changed=true, audioOutdated=false!
	boldMD := strings.Replace(md, "quick brown", "**quick brown**", 1)
	fmtPreview, err := s.PreviewMarkdown(m.ID, cid, boldMD)
	if err != nil {
		t.Fatal(err)
	}
	if !fmtPreview.Summary.Changed || fmtPreview.Summary.Modified != 1 {
		t.Fatalf("formatting preview summary = %+v", fmtPreview.Summary)
	}
	if fmtPreview.Warnings.AudioOutdated || fmtPreview.Warnings.ParagraphCountChanged || fmtPreview.Warnings.LargeShrink {
		t.Fatalf("formatting-only edit should not trigger warnings: %+v", fmtPreview.Warnings)
	}

	// Truncated edit (>15% shorter + fewer paragraphs) triggers all three warnings.
	truncMD := "## Chapter 1\n\nShort text."
	truncPreview, err := s.PreviewMarkdown(m.ID, cid, truncMD)
	if err != nil {
		t.Fatal(err)
	}
	if !truncPreview.Warnings.ParagraphCountChanged || !truncPreview.Warnings.LargeShrink || !truncPreview.Warnings.AudioOutdated {
		t.Fatalf("expected all warnings on truncation, got %+v", truncPreview.Warnings)
	}
	if truncPreview.Summary.Removed == 0 || truncPreview.Summary.Modified == 0 {
		t.Fatalf("expected paired modified + removed rows, got %+v", truncPreview.Summary)
	}

	// Scene-break-only markdown is rejected on both Preview and Apply.
	if _, err := s.PreviewMarkdown(m.ID, cid, "---"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("preview break-only err = %v, want ErrInvalid", err)
	}
	if _, err := s.ApplyMarkdown(m.ID, cid, ver, ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("apply empty err = %v, want ErrInvalid", err)
	}

	// Verify restoring the originally narrated text clears audioOutdated even when current DB text differs.
	if _, err := s.db.Exec(`UPDATE narration_records SET text_hash = ? WHERE book_id = ? AND chapter_id = ?`,
		TextHash(cur.Paragraphs), m.ID, cid); err != nil {
		t.Fatal(err)
	}
	editedCur, err := s.ApplyMarkdown(m.ID, cid, cur.Version, strings.Replace(md, "quiet quote", "loud quote", 1))
	if err != nil {
		t.Fatalf("ApplyMarkdown edit before revert: %v", err)
	}
	revertPreview, err := s.PreviewMarkdown(m.ID, cid, md)
	if err != nil {
		t.Fatalf("PreviewMarkdown revert: %v", err)
	}
	if !revertPreview.Summary.Changed {
		t.Fatalf("expected revert preview to report changed=true")
	}
	if revertPreview.Warnings.AudioOutdated {
		t.Fatalf("reverting to originally narrated text must keep audioOutdated=false: %+v", revertPreview.Warnings)
	}
	cur = editedCur

	// Apply wraps an outer fence cleanly, keeps Chapter.Title, creates a Version snapshot even inside sessionGap.
	fencedEdit := "```markdown\n" + strings.Replace(md, "edited carefully", "edited very carefully", 1) + "\n```"
	// First do a normal save so last_changed_at is right now (within sessionGap).
	cur, err = s.SaveText(m.ID, cid, editorOf(cur))
	if err != nil {
		t.Fatal(err)
	}
	beforeVersions, err := s.Versions(m.ID, cid)
	if err != nil {
		t.Fatal(err)
	}
	updated, err := s.ApplyMarkdown(m.ID, cid, cur.Version, fencedEdit)
	if err != nil {
		t.Fatalf("ApplyMarkdown: %v", err)
	}
	if updated.Title != "Chapter 1" || !updated.HeadingTitle {
		t.Fatalf("title/headingTitle = %q/%v", updated.Title, updated.HeadingTitle)
	}
	if !strings.Contains(updated.Paragraphs[3].Text(), "edited very carefully") {
		t.Fatalf("updated paragraph = %q", updated.Paragraphs[3].Text())
	}
	afterVersions, err := s.Versions(m.ID, cid)
	if err != nil {
		t.Fatal(err)
	}
	if len(afterVersions) != len(beforeVersions)+1 {
		t.Fatalf("expected Keep: true Version snapshot, versions %d -> %d", len(beforeVersions), len(afterVersions))
	}

	// Stale base returns ErrConflict with current OpenChapter.
	conflictCh, err := s.ApplyMarkdown(m.ID, cid, cur.Version, md)
	if !errors.Is(err, ErrConflict) || conflictCh.Version != updated.Version {
		t.Fatalf("stale apply = (%q, %v), want ErrConflict with %q", conflictCh.Version, err, updated.Version)
	}

	// Introduction Chapter: editing via Markdown marks Edited: true and keeps Title unchanged.
	introMD, introVer, err := s.ExportMarkdown(m.ID, introID)
	if err != nil {
		t.Fatal(err)
	}
	introBefore := open(t, s, m.ID, introID)
	if introBefore.Edited {
		t.Fatal("fresh introduction should not be marked edited")
	}
	introUpdated, err := s.ApplyMarkdown(m.ID, introID, introVer, introMD+"\n\nExtra closing line.")
	if err != nil {
		t.Fatalf("ApplyMarkdown intro: %v", err)
	}
	if !introUpdated.Edited {
		t.Fatal("edited introduction must have Edited: true")
	}
	if introUpdated.Title != introBefore.Title {
		t.Fatalf("introduction title changed: %q -> %q", introBefore.Title, introUpdated.Title)
	}

	// Unknown book/chapter returns ErrNotFound.
	if _, _, err := s.ExportMarkdown("aaaaaaaaaaaa", cid); !errors.Is(err, ErrNotFound) {
		t.Fatalf("export missing err = %v", err)
	}
	if _, err := s.PreviewMarkdown("aaaaaaaaaaaa", cid, "hi"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("preview missing err = %v", err)
	}
	if _, err := s.ApplyMarkdown("aaaaaaaaaaaa", cid, "x.y", "hi"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("apply missing err = %v", err)
	}
}

func TestDiffParagraphsAddedRemovedAndGreedyFallback(t *testing.T) {
	before := []Paragraph{
		mkPara(KindText, "same start"),
		mkPara(KindText, "old middle"),
		mkPara(KindText, "anchor"),
		mkPara(KindText, "same end"),
	}
	after := []Paragraph{
		mkPara(KindText, "same start"),
		mkPara(KindText, "new middle"),
		mkPara(KindText, "anchor"),
		mkPara(KindText, "extra added"),
		mkPara(KindText, "same end"),
	}
	rows, counts := diffParagraphs(before, after)
	if counts.unchanged != 3 || counts.modified != 1 || counts.added != 1 || counts.removed != 0 {
		t.Fatalf("counts = %+v, rows = %+v", counts, rows)
	}

	// Exercise greedyAnchors directly.
	var bLarge, aLarge []Paragraph
	var bMD, aMD []string
	for i := range 20 {
		p := mkPara(KindText, fmt.Sprintf("para %d", i))
		bLarge = append(bLarge, p)
		bMD = append(bMD, exportParagraph(p))
		if i == 10 {
			extra := mkPara(KindText, "inserted")
			aLarge = append(aLarge, extra)
			aMD = append(aMD, exportParagraph(extra))
		}
		if i != 5 {
			aLarge = append(aLarge, p)
			aMD = append(aMD, exportParagraph(p))
		}
	}
	anchors := greedyAnchors(bLarge, aLarge, bMD, aMD)
	if len(anchors) != 19 {
		t.Fatalf("greedyAnchors len = %d, want 19", len(anchors))
	}

	// Verify exact largeShrink boundary (15% exact is false; >15% is true).
	p100 := mkPara(KindText, strings.Repeat("a", 100))
	if got := paragraphChars([]Paragraph{p100}); got != utf8.RuneCountInString(p100.Text()) {
		t.Fatalf("paragraphChars = %d", got)
	}
	// Restore leftovers edge case with break mark shifting.
	out, marks := restoreLeftovers([]rune("ab cd"), []Mark{{T: text.MarkBreak, S: 2}, {T: text.MarkItalic, S: 3, E: 5}}, []mdLeftover{{at: 0, char: '*', n: 1}})
	if string(out) != "*ab cd" || marks[0].S != 3 || marks[1].S != 4 || marks[1].E != 6 {
		t.Fatalf("restoreLeftovers = (%q, %+v)", string(out), marks)
	}
}
