package book

import (
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"strings"
)

// Studio joins some names and ids written inside the files of a Book to paths. A Book that comes from outside,
// as from a Backup, is checked for them here; Studio never writes one that fails.

var coverName = regexp.MustCompile(`^cover\.(jpg|png|gif|webp)$`)

// ValidCoverName reports whether name is one Studio gives a cover file. Anything else in a manifest is not used
// as a path.
func ValidCoverName(name string) bool { return coverName.MatchString(name) }

var errBadName = errors.New("it names something outside its place in the Book")

// CheckFile checks the file rel of the Book folder of id, with forward slashes. book.json must be the manifest
// of this Book. Another file that cannot be parsed passes: Studio cannot take a name from it either.
func CheckFile(id, rel string, data []byte) error {
	dir, name := path.Split(rel)
	dir = strings.TrimSuffix(dir, "/")
	stem := strings.TrimSuffix(name, ".json")
	switch {
	case rel == manifest:
		return checkManifest(id, data)
	case ValidID(stem) && (dir == chapters || dir == undoDir+"/"+chapters || dir == reflowDir+"/"+chapters || dir == reflowPrevious+"/"+chapters):
		var c ChapterContent
		if json.Unmarshal(data, &c) == nil && c.ID != "" && c.ID != stem {
			return errBadName
		}
	case rel == cursorUndoDir+"/"+cursorUndoFirst:
		var c ChapterContent
		if json.Unmarshal(data, &c) == nil && c.ID != "" && !ValidID(c.ID) {
			return errBadName
		}
	case rel == cursorUndoDir+"/"+cursorUndoFile:
		var u cursorUndo
		if json.Unmarshal(data, &u) == nil {
			return checkIDs(u.Chapter, u.Created)
		}
	case rel == undoDir+"/"+undoPlan:
		var entries []undoEntry
		if json.Unmarshal(data, &entries) == nil {
			for _, e := range entries {
				if err := checkIDs(append([]string{e.Chapter}, e.Created...)...); err != nil {
					return err
				}
			}
		}
	case rel == reflowDir+"/"+reflowPlan || rel == reflowPrevious+"/"+reflowPlan:
		var entries []reflowEntry
		if json.Unmarshal(data, &entries) == nil {
			for _, e := range entries {
				if err := checkIDs(e.Chapter); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func checkIDs(ids ...string) error {
	for _, id := range ids {
		if !ValidID(id) {
			return errBadName
		}
	}
	return nil
}

func checkManifest(id string, data []byte) error {
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return fmt.Errorf("book.json cannot be read: %w", err)
	}
	if m.ID != id {
		return errors.New("book.json names another Book")
	}
	if m.Cover != "" && !ValidCoverName(m.Cover) {
		return errBadName
	}
	seen := map[string]bool{}
	for _, c := range m.Chapters {
		if !ValidID(c.ID) || seen[c.ID] {
			return errors.New("book.json has a bad or repeated Chapter id")
		}
		seen[c.ID] = true
	}
	return nil
}
