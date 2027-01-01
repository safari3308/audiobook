package proofread

import (
	"context"
	"strings"

	"github.com/safari3308/audiobook/internal/spellcheck"
)

// ProgressEvent reports batch progress while RunChapter executes.
type ProgressEvent struct {
	BatchIndex       int
	TotalBatches     int
	CachedParagraphs int
	NewIssues        int
	TotalIssues      int
}

// RunInput configures one Chapter Context Proofread run.
type RunInput struct {
	BookID     string
	ChapterID  string
	Language   string
	Model      string
	Paragraphs []Paragraph
	Force      bool
	BatchChars int
}

// RunResult summarizes a completed RunChapter call.
type RunResult struct {
	Issues            []spellcheck.SpellIssue
	TotalBatches      int
	CompletedBatches  int
	CachedParagraphs  int
	CheckedParagraphs int
	NewIssues         int
}

// RunChapter checks cache for each paragraph (unless Force is true), batches uncached
// paragraphs, invokes client, verifies suggestions strictly, persists each batch to cache,
// and calls onProgress after each batch (if non-nil).
func RunChapter(
	ctx context.Context,
	client *Client,
	cache *Cache,
	in RunInput,
	onProgress func(ProgressEvent),
) (RunResult, error) {
	var res RunResult
	cachedByHash := make(map[string][]CachedIssue)
	if !in.Force && cache != nil {
		loaded, err := cache.GetByHashes(ctx, in.BookID, in.ChapterID, in.Model)
		if err != nil {
			return res, err
		}
		cachedByHash = loaded
	}

	var (
		uncached []Paragraph
		all      []CachedIssue
		seenHash = make(map[string]bool)
	)
	for _, p := range in.Paragraphs {
		if strings.TrimSpace(p.Text) == "" {
			continue
		}
		if items, ok := cachedByHash[p.Hash]; ok && !in.Force {
			res.CachedParagraphs++
			for _, it := range items {
				it.ParagraphIndex = p.Index
				all = append(all, it)
			}
			continue
		}
		if seenHash[p.Hash] {
			continue
		}
		seenHash[p.Hash] = true
		uncached = append(uncached, p)
	}

	batches := BuildBatches(uncached, in.BatchChars)
	res.TotalBatches = len(batches)
	res.Issues = FilterActive(all)

	if len(batches) == 0 {
		return res, nil
	}

	for i, batch := range batches {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		raw, err := client.ProofreadBatch(ctx, in.Language, batch)
		if err != nil {
			return res, err
		}
		verified := VerifyIssues(in.ChapterID, batch, raw)
		batchNew := 0
		for _, p := range batch.Paragraphs {
			items := verified[p.Index]
			if cache != nil {
				if err := cache.PutParagraph(ctx, in.BookID, in.ChapterID, p.Hash, in.Model, items); err != nil {
					return res, err
				}
			}
			cachedByHash[p.Hash] = items
			res.CheckedParagraphs++
			batchNew += len(items)
		}
		// Rebuild active issues across all chapter paragraphs so duplicate paragraphs reflect new cache hits.
		all = all[:0]
		for _, p := range in.Paragraphs {
			if items, ok := cachedByHash[p.Hash]; ok {
				for _, it := range items {
					it.ParagraphIndex = p.Index
					all = append(all, it)
				}
			}
		}
		res.NewIssues += batchNew
		res.CompletedBatches = i + 1
		res.Issues = FilterActive(all)
		if onProgress != nil {
			onProgress(ProgressEvent{
				BatchIndex:       i + 1,
				TotalBatches:     len(batches),
				CachedParagraphs: res.CachedParagraphs,
				NewIssues:        batchNew,
				TotalIssues:      len(res.Issues),
			})
		}
	}
	return res, nil
}
