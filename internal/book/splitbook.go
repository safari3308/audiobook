package book

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// SplitBookPart describes one new Book to create from an inclusive Chapter range of a source Book.
type SplitBookPart struct {
	Title          string  `json:"title"`
	StartChapterID string  `json:"startChapterId"`
	EndChapterID   string  `json:"endChapterId"`
	Series         string  `json:"series,omitempty"`
	SeriesIndex    float64 `json:"seriesIndex,omitempty"`
}

// SplitBookRequest configures a Split Book operation.
type SplitBookRequest struct {
	Parts           []SplitBookPart `json:"parts"`
	SkipLeaveOut    bool            `json:"skipLeaveOut"`
	AddIntroduction bool            `json:"addIntroduction"`
}

type preparedPart struct {
	title       string
	series      string
	seriesIndex float64
	chapters    []ChapterMeta
}

// SplitBook creates one or more new Books from chosen Chapter ranges of sourceID in a single SQLite
// transaction, leaving the source Book untouched. It copies text, Formatting, metadata, Cover, and Narrator
// Voice, optionally generates a fresh Introduction per new Book, and never copies audio Parts, chunk cache,
// narration records, or publish state.
func (s *Store) SplitBook(sourceID string, req SplitBookRequest) ([]Manifest, error) {
	if len(req.Parts) == 0 {
		return nil, fmt.Errorf("%w: at least one part is required", ErrInvalid)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	s.manifestReads.Add(1)
	src, err := readManifestTx(tx, sourceID)
	if err != nil {
		return nil, err
	}

	ordByID := make(map[string]int, len(src.Chapters))
	for i, cm := range src.Chapters {
		ordByID[cm.ID] = i
	}

	planned := make([]preparedPart, 0, len(req.Parts))
	for i, p := range req.Parts {
		title := strings.TrimSpace(p.Title)
		if title == "" {
			return nil, fmt.Errorf("%w: part %d title is required", ErrInvalid, i+1)
		}
		series, seriesIndex, err := CleanSeries(p.Series, p.SeriesIndex)
		if err != nil {
			return nil, fmt.Errorf("%w: part %d: %v", ErrInvalid, i+1, strings.TrimPrefix(err.Error(), ErrInvalid.Error()+": "))
		}
		startOrd, ok := ordByID[p.StartChapterID]
		if !ok {
			return nil, fmt.Errorf("%w: part %d start chapter not found", ErrInvalid, i+1)
		}
		endOrd, ok := ordByID[p.EndChapterID]
		if !ok {
			return nil, fmt.Errorf("%w: part %d end chapter not found", ErrInvalid, i+1)
		}
		if startOrd > endOrd {
			return nil, fmt.Errorf("%w: part %d start chapter must not come after end chapter", ErrInvalid, i+1)
		}
		var selected []ChapterMeta
		for _, cm := range src.Chapters[startOrd : endOrd+1] {
			if cm.Kind == KindIntroduction {
				continue
			}
			if req.SkipLeaveOut && cm.Choice() == LeaveOut {
				continue
			}
			selected = append(selected, cm)
		}
		if len(selected) == 0 {
			return nil, fmt.Errorf("%w: part %d has no readable chapters", ErrInvalid, i+1)
		}
		planned = append(planned, preparedPart{
			title:       title,
			series:      series,
			seriesIndex: seriesIndex,
			chapters:    selected,
		})
	}

	var coverData []byte
	var coverName string
	if ValidCoverName(src.Cover) {
		coverPath := filepath.Join(s.dir, sourceID, src.Cover)
		if fi, err := os.Lstat(coverPath); err == nil && fi.Mode().IsRegular() {
			data, err := os.ReadFile(coverPath)
			if err != nil {
				return nil, err
			}
			if len(data) > 0 {
				coverData = data
				coverName = src.Cover
			}
		} else if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}

	var createdDirs []string
	cleanup := func() {
		for _, d := range createdDirs {
			_ = os.RemoveAll(d)
		}
	}

	now := s.now().UTC()
	out := make([]Manifest, 0, len(planned))
	for _, pp := range planned {
		bookID, err := newID()
		if err != nil {
			cleanup()
			return nil, err
		}
		m := Manifest{
			ID:             bookID,
			Title:          pp.title,
			Author:         src.Author,
			Language:       src.Language,
			SourceFormat:   src.SourceFormat,
			SourceFileName: src.SourceFileName,
			Cover:          coverName,
			Contributors:   slices.Clone(src.Contributors),
			Credits:        src.Credits,
			Voice:          src.Voice,
			Speed:          src.Speed,
			VoiceName:      src.VoiceName,
			Series:         pp.series,
			SeriesIndex:    pp.seriesIndex,
			CreatedAt:      now,
			UpdatedAt:      now,
		}

		contents := make([]ChapterContent, 0, len(pp.chapters)+1)
		for _, srcCM := range pp.chapters {
			s.chapterContentReads.Add(1)
			srcContent, err := readChapterContentTx(tx, sourceID, srcCM.ID)
			if err != nil {
				cleanup()
				return nil, err
			}
			cid, err := newID()
			if err != nil {
				cleanup()
				return nil, err
			}
			m.Chapters = append(m.Chapters, ChapterMeta{
				ID:           cid,
				Title:        srcCM.Title,
				Excluded:     srcCM.Excluded,
				TextOnly:     srcCM.TextOnly,
				OpeningPages: srcCM.OpeningPages,
			})
			contents = append(contents, ChapterContent{ID: cid, Paragraphs: srcContent.Paragraphs})
		}

		if req.AddIntroduction {
			introID, err := newID()
			if err != nil {
				cleanup()
				return nil, err
			}
			introTitle, introContent := introduction(m, introID)
			m.Chapters = append([]ChapterMeta{{ID: introID, Title: introTitle, Kind: KindIntroduction}}, m.Chapters...)
			contents = append([]ChapterContent{introContent}, contents...)
		}

		if len(coverData) > 0 {
			dir := filepath.Join(s.dir, bookID)
			if err := os.MkdirAll(dir, dirPerm); err != nil {
				cleanup()
				return nil, err
			}
			createdDirs = append(createdDirs, dir)
			if err := os.WriteFile(filepath.Join(dir, coverName), coverData, filePerm); err != nil {
				cleanup()
				return nil, err
			}
		}

		if err := upsertBookTx(tx, &m); err != nil {
			cleanup()
			return nil, err
		}
		for ord, cm := range m.Chapters {
			if err := upsertChapterTx(tx, bookID, ord, cm, contents[ord]); err != nil {
				cleanup()
				return nil, err
			}
		}
		out = append(out, m)
	}

	if err := tx.Commit(); err != nil {
		cleanup()
		return nil, err
	}
	return out, nil
}
