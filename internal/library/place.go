package library

// PlaceAt is where a point of a Part lies in a published Book.
type PlaceAt struct {
	ChapterTitle           string  `json:"chapterTitle"`
	ChapterNumber          int     `json:"chapterNumber"`
	ChapterSeconds         float64 `json:"chapterSeconds"`
	BookSeconds            float64 `json:"bookSeconds"`
	ChapterDurationSeconds float64 `json:"chapterDurationSeconds"`
}

// AudioSummary reports the 1-based number of the last Chapter with audio, 0 when there is none; whether
// audio of some Chapter comes later; and whether such a Chapter follows the last one with audio, so that the
// audio ends there for now.
func (m Manifest) AudioSummary() (lastAudioChapterNumber int, audioLater, endsForNow bool) {
	for i, c := range m.Chapters {
		if len(c.Parts) > 0 {
			lastAudioChapterNumber, endsForNow = i+1, false
		}
		if c.NoAudio == AudioLater {
			audioLater, endsForNow = true, true
		}
	}
	return lastAudioChapterNumber, audioLater, endsForNow
}

// PlaceAt finds an offset in a Part, clamped to that Part. A Part the Chapter no longer has counts as its
// first one. It reports false when the Book has no such Chapter. The web app does the same in lib/place.ts.
func (m Manifest) PlaceAt(chapterID string, part int, offset float64) (PlaceAt, bool) {
	before := 0.0
	for i, c := range m.Chapters {
		if c.ID != chapterID {
			before += c.DurationSeconds
			continue
		}
		start, length := 0.0, 0.0
		if len(c.Parts) > 0 {
			length = c.Parts[0].DurationSeconds
		}
		sum := 0.0
		for _, p := range c.Parts {
			if p.Index == part {
				start, length = sum, p.DurationSeconds
				break
			}
			sum += p.DurationSeconds
		}
		seconds := start + min(max(offset, 0), length)
		return PlaceAt{
			ChapterTitle:           c.Title,
			ChapterNumber:          i + 1,
			ChapterSeconds:         seconds,
			BookSeconds:            before + seconds,
			ChapterDurationSeconds: c.DurationSeconds,
		}, true
	}
	return PlaceAt{}, false
}
