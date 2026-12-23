package book

import (
	"os"
	"path/filepath"
)

// HasBooks reports whether the data folder dataDir holds at least one Book. It only reads.
func HasBooks(dataDir string) bool {
	entries, err := os.ReadDir(filepath.Join(dataDir, BooksDir))
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !e.IsDir() || !ValidID(e.Name()) {
			continue
		}
		info, err := os.Lstat(filepath.Join(dataDir, BooksDir, e.Name(), manifest))
		if err == nil && info.Mode().IsRegular() {
			return true
		}
	}
	return false
}

// BooksDir is the folder of the Books inside a data folder.
const BooksDir = "books"
