// Package proofread provides an optional OpenAI-compatible Context Proofread engine
// with strict span verification and SQLite paragraph-hash caching (spec 047).
package proofread

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
)

// DefaultBatchChars is the target maximum character count per LLM batch.
const DefaultBatchChars = 2500

// Paragraph identifies one plain-text paragraph of a Chapter for batching, verification, and caching.
type Paragraph struct {
	Index int    `json:"index"`
	Text  string `json:"text"`
	Hash  string `json:"hash"`
}

// HashParagraph returns the SHA-256 hex digest of a paragraph's exact plain text.
func HashParagraph(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// NewParagraphs wraps plain-text paragraphs with deterministic indices and content hashes.
func NewParagraphs(texts []string) []Paragraph {
	out := make([]Paragraph, len(texts))
	for i, text := range texts {
		out[i] = Paragraph{
			Index: i,
			Text:  text,
			Hash:  HashParagraph(text),
		}
	}
	return out
}

// Batch is one group of paragraphs sent together to the LLM.
type Batch struct {
	Paragraphs []Paragraph
}

// BuildBatches groups non-empty paragraphs into batches up to maxChars characters.
// A single paragraph larger than maxChars gets its own batch so no text is split or dropped.
func BuildBatches(paragraphs []Paragraph, maxChars int) []Batch {
	if maxChars <= 0 {
		maxChars = DefaultBatchChars
	}
	var batches []Batch
	var cur []Paragraph
	curLen := 0
	for _, p := range paragraphs {
		if strings.TrimSpace(p.Text) == "" {
			continue
		}
		pLen := len([]rune(p.Text))
		if len(cur) > 0 && curLen+pLen > maxChars {
			batches = append(batches, Batch{Paragraphs: cur})
			cur = nil
			curLen = 0
		}
		cur = append(cur, p)
		curLen += pLen
	}
	if len(cur) > 0 {
		batches = append(batches, Batch{Paragraphs: cur})
	}
	return batches
}

// SystemPrompt returns the strict proofreading-only system prompt for English or Vietnamese.
func SystemPrompt(language string) string {
	langNote := "English"
	ocrExamples := "OCR confusions (such as 1/l, rn/m, 0/O, cl/d)"
	if strings.EqualFold(strings.TrimSpace(language), "vi") {
		langNote = "Vietnamese (may contain embedded English names or terms)"
		ocrExamples = "Vietnamese diacritic errors, real-word confusions (such as s/x, ch/tr, d/gi/r, l/n, hỏi/ngã), and OCR confusions (such as 1/l, rn/m, 0/O)"
	}
	return "You are a strict copy-editor proofreading " + langNote + " book paragraphs.\n" +
		"Report ONLY:\n" +
		"- contextual spelling errors\n" +
		"- " + ocrExamples + "\n" +
		"- obvious punctuation typos or accidentally duplicated words\n\n" +
		"STRICT RULES:\n" +
		"- Do NOT rewrite style, tone, grammar phrasing, or synonyms.\n" +
		"- Do NOT add or remove sentences or alter meaning.\n" +
		"- Do NOT change valid Vietnamese tone placement variants (e.g. hòa/hoà) or i/y variants (e.g. kĩ/kỹ).\n" +
		"- Every `original` value MUST be an exact verbatim substring of the paragraph text at `paragraphIndex`.\n" +
		"- Return JSON only matching this schema:\n" +
		`{"issues":[{"paragraphIndex":0,"original":"exact span","suggestions":["fixed span"],"reason":"brief reason","kind":"spelling|confusion|ocr|punctuation"}]}` + "\n" +
		`If there are no errors, return {"issues":[]}.`
}

// UserPrompt encodes the batch paragraphs as JSON so quotes and newlines preserve exact boundaries.
func UserPrompt(batch Batch) string {
	type promptParagraph struct {
		Index int    `json:"index"`
		Text  string `json:"text"`
	}
	items := make([]promptParagraph, len(batch.Paragraphs))
	for i, p := range batch.Paragraphs {
		items[i] = promptParagraph{Index: p.Index, Text: p.Text}
	}
	b, _ := json.Marshal(items)
	return "Proofread these paragraphs and return JSON only:\n" + string(b)
}
