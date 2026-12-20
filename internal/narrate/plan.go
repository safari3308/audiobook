package narrate

import "time"

// Part length rules (spec 003, decision 7).
const (
	MinPart       = 300 * time.Second
	MaxPart       = 480 * time.Second
	TinyPart      = 90 * time.Second
	MergedMaxPart = 540 * time.Second
)

// Pauses added after a chunk.
const (
	PauseChunk     = 250 * time.Millisecond
	PauseParagraph = 600 * time.Millisecond
	PauseHeading   = 900 * time.Millisecond
)

// PauseAfter is the silence appended after chunk c.
func PauseAfter(c Chunk) time.Duration {
	switch {
	case c.ParagraphEnd && c.Heading:
		return PauseHeading
	case c.ParagraphEnd:
		return PauseParagraph
	default:
		return PauseChunk
	}
}

// Unit is one chunk's audio with its trailing pause, as the planner sees it.
type Unit struct {
	Length       time.Duration
	ParagraphEnd bool
	// Heading units never close a Part (a heading must stay with its text); Continues units never open one.
	Heading   bool
	Continues bool
}

// PlanParts groups consecutive units into Parts and returns the [start, end) unit ranges.
func PlanParts(units []Unit) [][2]int {
	var parts [][2]int
	start := 0
	var cur time.Duration
	for i, u := range units {
		if i > start && cur+u.Length > MaxPart && !u.Continues {
			parts = append(parts, [2]int{start, i})
			start, cur = i, 0
		}
		cur += u.Length
		if u.ParagraphEnd && !u.Heading && cur >= MinPart {
			parts = append(parts, [2]int{start, i + 1})
			start, cur = i+1, 0
		}
	}
	if start < len(units) {
		parts = append(parts, [2]int{start, len(units)})
	}
	if n := len(parts); n >= 2 {
		last, prev := parts[n-1], parts[n-2]
		if sum(units[last[0]:last[1]]) < TinyPart && sum(units[prev[0]:prev[1]])+sum(units[last[0]:last[1]]) <= MergedMaxPart {
			parts = append(parts[:n-2], [2]int{prev[0], last[1]})
		}
	}
	return parts
}

func sum(units []Unit) time.Duration {
	var t time.Duration
	for _, u := range units {
		t += u.Length
	}
	return t
}

// SentenceTime is the playing interval of one sentence inside a Part.
type SentenceTime struct {
	ID    string  `json:"id"`
	Start float64 `json:"start"`
	End   float64 `json:"end"`
}

// SplitByWeight divides [start, start+length) among weights proportionally and returns the boundaries.
func SplitByWeight(start, length time.Duration, weights []int) [][2]time.Duration {
	total := 0
	for _, w := range weights {
		total += w
	}
	out := make([][2]time.Duration, len(weights))
	var acc int
	for i, w := range weights {
		a := start + length*time.Duration(acc)/time.Duration(max(total, 1))
		acc += w
		b := start + length*time.Duration(acc)/time.Duration(max(total, 1))
		out[i] = [2]time.Duration{a, b}
	}
	return out
}
