package spellcheck

import (
	"bufio"
	"bytes"
	"compress/gzip"
	_ "embed"
	"sort"
	"strings"
	"unicode"
)

//go:embed data/en_words.txt.gz
var enWordsGZ []byte

const (
	symPrefixLen    = 7
	symIndexTopN    = 35000
	maxEditDistance = 2
)

type englishDict struct {
	words   []string            // frequency-ranked lowercase words (index 0 = most frequent)
	ranks   map[string]int      // lowercase word -> frequency rank
	deletes map[string][]uint32 // SymSpell delete key -> indices into words
}

func loadEnglishDict() (*englishDict, error) {
	gr, err := gzip.NewReader(bytes.NewReader(enWordsGZ))
	if err != nil {
		return nil, err
	}
	defer func() { _ = gr.Close() }()

	words := make([]string, 0, 81000)
	ranks := make(map[string]int, 81000)

	sc := bufio.NewScanner(gr)
	for sc.Scan() {
		w := strings.TrimSpace(sc.Text())
		if w == "" {
			continue
		}
		if _, exists := ranks[w]; exists {
			continue
		}
		ranks[w] = len(words)
		words = append(words, w)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}

	d := &englishDict{
		words:   words,
		ranks:   ranks,
		deletes: make(map[string][]uint32, 200000),
	}

	limit := min(symIndexTopN, len(words))
	for i := range limit {
		w := words[i]
		if len(w) < 2 {
			continue
		}
		prefix := w
		if len(prefix) > symPrefixLen {
			prefix = prefix[:symPrefixLen]
		}
		seen := make(map[string]struct{}, 32)
		d.addDeletes(prefix, uint32(i), 0, seen)
	}
	return d, nil
}

func (d *englishDict) addDeletes(s string, idx uint32, depth int, seen map[string]struct{}) {
	if depth >= maxEditDistance || len(s) <= 1 {
		return
	}
	for i := range len(s) {
		del := s[:i] + s[i+1:]
		if _, ok := seen[del]; ok {
			continue
		}
		seen[del] = struct{}{}
		d.deletes[del] = append(d.deletes[del], idx)
		if depth+1 < maxEditDistance && len(del) > 2 {
			d.addDeletes(del, idx, depth+1, seen)
		}
	}
}

func (d *englishDict) hasExact(word string) bool {
	_, ok := d.ranks[word]
	return ok
}

var commonContractions = map[string]bool{
	"aren't": true, "can't": true, "couldn't": true, "didn't": true, "doesn't": true,
	"don't": true, "hadn't": true, "hasn't": true, "haven't": true, "he'd": true,
	"he'll": true, "he's": true, "i'd": true, "i'll": true, "i'm": true, "i've": true,
	"isn't": true, "it'd": true, "it'll": true, "it's": true, "let's": true,
	"mightn't": true, "mustn't": true, "needn't": true, "shan't": true, "she'd": true,
	"she'll": true, "she's": true, "shouldn't": true, "that's": true, "there's": true,
	"they'd": true, "they'll": true, "they're": true, "they've": true, "wasn't": true,
	"we'd": true, "we'll": true, "we're": true, "we've": true, "weren't": true,
	"what's": true, "where's": true, "who's": true, "won't": true, "wouldn't": true,
	"you'd": true, "you'll": true, "you're": true, "you've": true, "o'clock": true,
	"ma'am": true, "y'all": true,
}

func (d *englishDict) isValid(word string) bool {
	w := strings.ReplaceAll(strings.ToLower(word), "\u2019", "'")
	if w == "" || len(w) == 1 {
		return true
	}
	if d.hasExact(w) || commonContractions[w] {
		return true
	}
	// Possessive forms: author's, readers'
	if base, ok := strings.CutSuffix(w, "'s"); ok && d.isValidBase(base) {
		return true
	}
	if strings.ContainsRune(w, '-') {
		parts := strings.Split(w, "-")
		allValid := true
		for _, part := range parts {
			if part == "" {
				continue
			}
			if !d.isValidBase(part) {
				allValid = false
				break
			}
		}
		if allValid {
			return true
		}
	}
	return d.isValidBase(w)
}

func (d *englishDict) isValidBase(w string) bool {
	if w == "" || len(w) == 1 || d.hasExact(w) {
		return true
	}
	// Basic suffix/inflection checks.
	if d.hasSuffixStem(w) {
		return true
	}
	// Basic prefix stripping (un-, re-, non-, pre-, dis-, mis-, etc.).
	for _, pre := range []string{"un", "re", "non", "pre", "dis", "mis", "over", "under", "semi", "anti", "multi", "sub", "auto", "de", "co"} {
		if len(w) > len(pre)+2 && strings.HasPrefix(w, pre) {
			rest := w[len(pre):]
			if d.hasExact(rest) || d.hasSuffixStem(rest) {
				return true
			}
		}
	}
	return false
}

func (d *englishDict) hasSuffixStem(w string) bool {
	n := len(w)
	if n > 3 && strings.HasSuffix(w, "s") && d.hasExact(w[:n-1]) {
		return true
	}
	if n > 4 && strings.HasSuffix(w, "es") && d.hasExact(w[:n-2]) {
		return true
	}
	if n > 4 && strings.HasSuffix(w, "ies") && d.hasExact(w[:n-3]+"y") {
		return true
	}
	if n > 4 && strings.HasSuffix(w, "ed") {
		stem := w[:n-2]
		if d.hasExact(stem) || d.hasExact(w[:n-1]) {
			return true
		}
		if len(stem) >= 3 && stem[len(stem)-1] == stem[len(stem)-2] && d.hasExact(stem[:len(stem)-1]) {
			return true
		}
		if strings.HasSuffix(w, "ied") && d.hasExact(w[:n-3]+"y") {
			return true
		}
	}
	if n > 5 && strings.HasSuffix(w, "ing") {
		stem := w[:n-3]
		if d.hasExact(stem) || d.hasExact(stem+"e") {
			return true
		}
		if len(stem) >= 3 && stem[len(stem)-1] == stem[len(stem)-2] && d.hasExact(stem[:len(stem)-1]) {
			return true
		}
	}
	for _, suf := range []string{"ly", "er", "est", "ness", "ment", "ful", "less", "able", "ible", "ize", "ise", "izing", "ising", "ized", "ised", "ers", "ors", "tion", "tions"} {
		if n > len(suf)+2 && strings.HasSuffix(w, suf) {
			stem := w[:n-len(suf)]
			if d.hasExact(stem) || d.hasExact(stem+"e") {
				return true
			}
			if suf == "ly" || suf == "ness" || suf == "er" || suf == "est" {
				if strings.HasSuffix(stem, "i") && d.hasExact(stem[:len(stem)-1]+"y") {
					return true
				}
			}
		}
	}
	return false
}

type rankedCandidate struct {
	word string
	dist int
	rank int
}

// suggest returns up to limit spelling suggestions ordered by Damerau-Levenshtein distance
// and corpus frequency rank, preserving the casing style of raw.
func (d *englishDict) suggest(raw string, limit int) []string {
	if limit <= 0 {
		limit = defaultMaxSuggestions
	}
	query := strings.ReplaceAll(strings.ToLower(raw), "\u2019", "'")
	if query == "" {
		return nil
	}

	maxDist := maxEditDistance
	if len(query) <= 3 {
		maxDist = 1
	}

	prefix := query
	if len(prefix) > symPrefixLen {
		prefix = prefix[:symPrefixLen]
	}

	checked := make(map[string]struct{}, 64)
	best := make(map[string]rankedCandidate, 32)
	addCandidate := func(w string) {
		if w == query {
			return
		}
		if _, ok := checked[w]; ok {
			return
		}
		checked[w] = struct{}{}
		rank, ok := d.ranks[w]
		if !ok {
			return
		}
		dist := damerauLevenshtein(query, w, maxDist)
		if dist <= maxDist && dist > 0 {
			best[w] = rankedCandidate{word: w, dist: dist, rank: rank}
		}
	}

	queryDeletes := make(map[string]struct{}, 32)
	queryDeletes[prefix] = struct{}{}
	collectQueryDeletes(prefix, 0, maxDist, queryDeletes)

	for qd := range queryDeletes {
		addCandidate(qd)
		if indices, ok := d.deletes[qd]; ok {
			for _, idx := range indices {
				addCandidate(d.words[idx])
			}
		}
	}

	// Fallback: exact edit-distance-1 check against full 80k dictionary for less-frequent words.
	if len(best) < limit {
		for _, c := range singleEdits(query) {
			if _, ok := d.ranks[c]; ok {
				addCandidate(c)
			}
		}
	}

	if len(best) == 0 {
		return nil
	}

	cands := make([]rankedCandidate, 0, len(best))
	for _, c := range best {
		cands = append(cands, c)
	}
	sort.Slice(cands, func(i, j int) bool {
		if cands[i].dist != cands[j].dist {
			return cands[i].dist < cands[j].dist
		}
		return cands[i].rank < cands[j].rank
	})
	if len(cands) > limit {
		cands = cands[:limit]
	}
	out := make([]string, len(cands))
	for i, c := range cands {
		out[i] = matchCase(raw, c.word)
	}
	return out
}

func collectQueryDeletes(s string, depth, maxDist int, out map[string]struct{}) {
	if depth >= maxDist || len(s) <= 1 {
		return
	}
	for i := range len(s) {
		del := s[:i] + s[i+1:]
		if _, ok := out[del]; ok {
			continue
		}
		out[del] = struct{}{}
		if depth+1 < maxDist && len(del) > 2 {
			collectQueryDeletes(del, depth+1, maxDist, out)
		}
	}
}

func singleEdits(s string) []string {
	const alpha = "abcdefghijklmnopqrstuvwxyz"
	out := make([]string, 0, len(s)*30)
	for i := range len(s) {
		out = append(out, s[:i]+s[i+1:])
	}
	for i := range len(s) - 1 {
		out = append(out, s[:i]+string(s[i+1])+string(s[i])+s[i+2:])
	}
	for i := range len(s) {
		for j := range len(alpha) {
			if alpha[j] != s[i] {
				out = append(out, s[:i]+alpha[j:j+1]+s[i+1:])
			}
		}
	}
	for i := range len(s) + 1 {
		for j := range len(alpha) {
			out = append(out, s[:i]+alpha[j:j+1]+s[i:])
		}
	}
	return out
}

// damerauLevenshtein computes optimal string alignment distance bounded by maxDist.
func damerauLevenshtein(a, b string, maxDist int) int {
	ra := []rune(a)
	rb := []rune(b)
	la, lb := len(ra), len(rb)
	if abs(la-lb) > maxDist {
		return maxDist + 1
	}
	if la == 0 {
		return lb
	}
	if lb == 0 {
		return la
	}

	prev2 := make([]int, lb+1)
	prev := make([]int, lb+1)
	cur := make([]int, lb+1)
	for j := range lb + 1 {
		prev[j] = j
	}
	for i := 1; i <= la; i++ {
		cur[0] = i
		rowMin := cur[0]
		for j := 1; j <= lb; j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			v := min(prev[j]+1, min(cur[j-1]+1, prev[j-1]+cost))
			if i > 1 && j > 1 && ra[i-1] == rb[j-2] && ra[i-2] == rb[j-1] {
				v = min(v, prev2[j-2]+1)
			}
			cur[j] = v
			if v < rowMin {
				rowMin = v
			}
		}
		if rowMin > maxDist {
			return maxDist + 1
		}
		prev2, prev, cur = prev, cur, prev2
	}
	return prev[lb]
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func matchCase(sample, target string) string {
	runes := []rune(sample)
	if len(runes) == 0 || target == "" {
		return target
	}
	allUpper := true
	hasLetter := false
	for _, r := range runes {
		if unicode.IsLetter(r) {
			hasLetter = true
			if !unicode.IsUpper(r) {
				allUpper = false
				break
			}
		}
	}
	if hasLetter && allUpper && len(runes) > 1 {
		return strings.ToUpper(target)
	}
	if unicode.IsUpper(runes[0]) {
		tr := []rune(target)
		tr[0] = unicode.ToUpper(tr[0])
		return string(tr)
	}
	return target
}
