package proofread

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/safari3308/audiobook/internal/spellcheck"
)

const timeLayout = "2006-01-02T15:04:05.000000000Z"

// Cache persists verified LLM proofread findings per (book_id, chapter_id, paragraph_hash, llm_model).
type Cache struct {
	db *sql.DB
}

// NewCache returns a Cache backed by Studio's SQLite database.
func NewCache(db *sql.DB) *Cache {
	return &Cache{db: db}
}

// GetByHashes loads cached issues for the given chapter and model keyed by paragraph_hash.
func (c *Cache) GetByHashes(ctx context.Context, bookID, chapterID, model string) (map[string][]CachedIssue, error) {
	rows, err := c.db.QueryContext(ctx,
		`SELECT paragraph_hash, issues_json FROM proofread_cache
		 WHERE book_id = ? AND chapter_id = ? AND llm_model = ?`,
		bookID, chapterID, model,
	)
	if err != nil {
		return nil, fmt.Errorf("read proofread cache: %w", err)
	}
	defer rows.Close()

	out := make(map[string][]CachedIssue)
	for rows.Next() {
		var hash, raw string
		if err := rows.Scan(&hash, &raw); err != nil {
			return nil, fmt.Errorf("scan proofread cache: %w", err)
		}
		var list []CachedIssue
		if err := json.Unmarshal([]byte(raw), &list); err != nil {
			continue // ignore corrupted cache row so it can be regenerated
		}
		out[hash] = list
	}
	return out, rows.Err()
}

// PutParagraph writes (or replaces) cached issues for one paragraph hash and model.
func (c *Cache) PutParagraph(ctx context.Context, bookID, chapterID, paraHash, model string, issues []CachedIssue) error {
	if issues == nil {
		issues = []CachedIssue{}
	}
	b, err := json.Marshal(issues)
	if err != nil {
		return fmt.Errorf("encode proofread cache: %w", err)
	}
	_, err = c.db.ExecContext(ctx,
		`INSERT INTO proofread_cache (book_id, chapter_id, paragraph_hash, llm_model, issues_json, created_at)
		 VALUES (?, ?, ?, ?, ?, ?)
		 ON CONFLICT (book_id, chapter_id, paragraph_hash, llm_model)
		 DO UPDATE SET issues_json = excluded.issues_json, created_at = excluded.created_at`,
		bookID, chapterID, paraHash, model, string(b), time.Now().UTC().Format(timeLayout),
	)
	if err != nil {
		return fmt.Errorf("write proofread cache: %w", err)
	}
	return nil
}

// expandIssue attaches the current paragraph index and emits a paragraph-scoped ID
// so identical paragraphs in one Chapter never collide on SpellIssue.ID.
func expandIssue(it CachedIssue, paraIdx int) CachedIssue {
	it.ParagraphIndex = paraIdx
	it.ID = fmt.Sprintf("%s:%d", it.ID, paraIdx)
	return it
}

// baseIssueID strips a trailing ":<paragraphIndex>" suffix added by expandIssue.
func baseIssueID(id string) string {
	idx := strings.LastIndexByte(id, ':')
	if idx <= 0 || idx == len(id)-1 {
		return id
	}
	for _, b := range id[idx+1:] {
		if b < '0' || b > '9' {
			return id
		}
	}
	return id[:idx]
}

// CachedIssues returns all non-dismissed issues matching the chapter's current paragraph hashes.
// Paragraph indices and IDs are expanded to the current chapter order so identical paragraphs stay distinct.
func (c *Cache) CachedIssues(ctx context.Context, bookID, chapterID, model string, paragraphs []Paragraph) ([]spellcheck.SpellIssue, error) {
	byHash, err := c.GetByHashes(ctx, bookID, chapterID, model)
	if err != nil {
		return nil, err
	}
	var all []CachedIssue
	for _, p := range paragraphs {
		items, ok := byHash[p.Hash]
		if !ok {
			continue
		}
		for _, it := range items {
			all = append(all, expandIssue(it, p.Index))
		}
	}
	return FilterActive(all), nil
}

// Dismiss marks one cached suggestion as dismissed so it does not reappear on reload.
// Accepts either a paragraph-scoped ID ("<base>:<index>") or the underlying base ID.
func (c *Cache) Dismiss(ctx context.Context, bookID, chapterID, model, issueID string) (bool, error) {
	byHash, err := c.GetByHashes(ctx, bookID, chapterID, model)
	if err != nil {
		return false, err
	}
	base := baseIssueID(issueID)
	for hash, items := range byHash {
		changed := false
		for i := range items {
			if items[i].ID == issueID || items[i].ID == base {
				items[i].Dismissed = true
				changed = true
			}
		}
		if changed {
			if err := c.PutParagraph(ctx, bookID, chapterID, hash, model, items); err != nil {
				return false, err
			}
			return true, nil
		}
	}
	return false, nil
}
