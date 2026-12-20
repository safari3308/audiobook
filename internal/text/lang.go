package text

import "unicode"

const (
	langSampleRunes = 20000
	// viThreshold is the share of letters that must be Vietnamese-specific for a text to count as Vietnamese.
	viThreshold = 0.08
)

// DetectLanguage returns "vi" or "en" for the given text.
func DetectLanguage(s string) string {
	letters, vi := 0, 0
	n := 0
	for _, r := range s {
		if n >= langSampleRunes {
			break
		}
		n++
		if !unicode.IsLetter(r) {
			continue
		}
		letters++
		if isVietnameseSpecific(r) {
			vi++
		}
	}
	if letters > 0 && float64(vi)/float64(letters) >= viThreshold {
		return "vi"
	}
	return "en"
}

// isVietnameseSpecific reports letters that appear in Vietnamese but not in English:
// đ, ă, â, ê, ô, ơ, ư and every tone-marked vowel in the Latin Extended Additional block.
func isVietnameseSpecific(r rune) bool {
	r = unicode.ToLower(r)
	switch r {
	case 'đ', 'ă', 'â', 'ê', 'ô', 'ơ', 'ư':
		return true
	}
	return r >= 0x1EA0 && r <= 0x1EF9
}
