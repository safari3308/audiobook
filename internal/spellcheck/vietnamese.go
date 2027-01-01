package spellcheck

import (
	"bufio"
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/json"
	"sort"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

//go:embed data/vi_words.txt.gz
var viWordsGZ []byte

//go:embed data/vi_confusions.json
var viConfusionsJSON []byte

type confusionRule struct {
	Wrong  string `json:"wrong"`
	Right  string `json:"right"`
	Reason string `json:"reason"`
	tokens []string
}

type vietnameseChecker struct {
	syllables  []string
	sylRanks   map[string]int
	sylDeletes map[string][]uint32
	// maxConfusionLen is the maximum number of tokens in any confusion rule.
	maxConfusionLen int
	confusions      map[string]confusionRule
}

type viTone uint8

const (
	toneNone  viTone = iota
	toneSac          // acute (´)
	toneHuyen        // grave (`)
	toneHoi          // hook above (ˀ)
	toneNga          // tilde (~)
	toneNang         // dot below (.)
)

type viVowelInfo struct {
	base rune
	tone viTone
}

// viVowelMap maps every lowercase precomposed Vietnamese vowel (NFC) to its base vowel and tone.
var viVowelMap = func() map[rune]viVowelInfo {
	rows := []struct {
		base  rune
		forms [6]rune // none, sac, huyen, hoi, nga, nang
	}{
		{'a', [6]rune{'a', 'á', 'à', 'ả', 'ã', 'ạ'}},
		{'ă', [6]rune{'ă', 'ắ', 'ằ', 'ẳ', 'ẵ', 'ặ'}},
		{'â', [6]rune{'â', 'ấ', 'ầ', 'ẩ', 'ẫ', 'ậ'}},
		{'e', [6]rune{'e', 'é', 'è', 'ẻ', 'ẽ', 'ẹ'}},
		{'ê', [6]rune{'ê', 'ế', 'ề', 'ể', 'ễ', 'ệ'}},
		{'i', [6]rune{'i', 'í', 'ì', 'ỉ', 'ĩ', 'ị'}},
		{'o', [6]rune{'o', 'ó', 'ò', 'ỏ', 'õ', 'ọ'}},
		{'ô', [6]rune{'ô', 'ố', 'ồ', 'ổ', 'ỗ', 'ộ'}},
		{'ơ', [6]rune{'ơ', 'ớ', 'ờ', 'ở', 'ỡ', 'ợ'}},
		{'u', [6]rune{'u', 'ú', 'ù', 'ủ', 'ũ', 'ụ'}},
		{'ư', [6]rune{'ư', 'ứ', 'ừ', 'ử', 'ữ', 'ự'}},
		{'y', [6]rune{'y', 'ý', 'ỳ', 'ỷ', 'ỹ', 'ỵ'}},
	}
	m := make(map[rune]viVowelInfo, 72)
	for _, r := range rows {
		for t, ch := range r.forms {
			m[ch] = viVowelInfo{base: r.base, tone: viTone(t)}
		}
	}
	return m
}()

var viValidConsonants = map[rune]bool{
	'b': true, 'c': true, 'd': true, 'đ': true, 'g': true, 'h': true,
	'k': true, 'l': true, 'm': true, 'n': true, 'p': true, 'q': true,
	'r': true, 's': true, 't': true, 'v': true, 'x': true,
}

// validOnsets lists Vietnamese initial consonant clusters.
// Note: 'gi' and 'qu' are handled explicitly in splitVietnameseSyllable so tone position on the
// medial/onset letter is checked accurately.
var validOnsets = map[string]bool{
	"": true, "b": true, "c": true, "ch": true, "d": true, "đ": true,
	"g": true, "gh": true, "h": true, "k": true, "kh": true, "l": true,
	"m": true, "n": true, "ng": true, "ngh": true, "nh": true, "p": true,
	"ph": true, "r": true, "s": true, "t": true, "th": true, "tr": true,
	"v": true, "x": true,
}

// validCodas lists Vietnamese final consonants.
var validCodas = map[string]bool{
	"": true, "c": true, "ch": true, "m": true, "n": true, "ng": true, "nh": true, "p": true, "t": true,
}

var stopCodas = map[string]bool{
	"c": true, "ch": true, "p": true, "t": true,
}

// Coda compatibility sets (informed by standard Vietnamese phonology and MIT bamboo-vi/bamboo-core).
const (
	codaNone uint8 = 1 << iota
	codaPalatal
	codaVelar
	codaLabialAlveolar // m, n, p, t
)

var rimeCodaMask = map[string]uint8{
	// Single vowels
	"a": codaNone | codaPalatal | codaVelar | codaLabialAlveolar,
	"ă": codaVelar | codaLabialAlveolar,
	"â": codaVelar | codaLabialAlveolar,
	"e": codaNone | codaVelar | codaLabialAlveolar,
	"ê": codaNone | codaPalatal | codaLabialAlveolar,
	"i": codaNone | codaPalatal | codaLabialAlveolar,
	"o": codaNone | codaVelar | codaLabialAlveolar,
	"ô": codaNone | codaVelar | codaLabialAlveolar,
	"ơ": codaNone | codaLabialAlveolar,
	"u": codaNone | codaVelar | codaLabialAlveolar,
	"ư": codaNone | codaVelar | codaLabialAlveolar,
	"y": codaNone,

	// Two-vowel rimes requiring coda or glide
	"iê": codaVelar | codaLabialAlveolar,
	"yê": codaVelar | codaLabialAlveolar,
	"uô": codaVelar | codaLabialAlveolar,
	"ươ": codaVelar | codaLabialAlveolar,
	"uâ": codaVelar | codaLabialAlveolar,
	"oă": codaVelar | codaLabialAlveolar,
	"oo": codaVelar,

	// Two-vowel open/glide rimes (no final consonant)
	"ai": codaNone, "ao": codaNone, "au": codaNone, "ay": codaNone,
	"âu": codaNone, "ây": codaNone,
	"eo": codaNone, "êu": codaNone,
	"ia": codaNone, "iu": codaNone,
	"oa": codaNone | codaPalatal | codaVelar | codaLabialAlveolar,
	"oe": codaNone | codaLabialAlveolar,
	"oi": codaNone, "ôi": codaNone, "ơi": codaNone,
	"ua": codaNone, "uê": codaNone | codaPalatal | codaLabialAlveolar,
	"ui": codaNone, "uy": codaNone | codaPalatal | codaLabialAlveolar,
	"ưa": codaNone, "ưi": codaNone, "ưu": codaNone,
	"uơ": codaNone, // allowed only after h, kh, th (checked below)

	// Three-vowel rimes
	"iêu": codaNone, "yêu": codaNone,
	"oai": codaNone, "oao": codaNone, "oay": codaNone,
	"oeo": codaNone,
	"uây": codaNone,
	"uôi": codaNone,
	"ươi": codaNone, "ươu": codaNone,
	"uya": codaNone, "uyu": codaNone, "uêu": codaNone,
	"uyê": codaVelar | codaLabialAlveolar,
}

func loadVietnameseChecker() (*vietnameseChecker, error) {
	gr, err := gzip.NewReader(bytes.NewReader(viWordsGZ))
	if err != nil {
		return nil, err
	}
	defer func() { _ = gr.Close() }()

	vc := &vietnameseChecker{
		syllables:  make([]string, 0, 2600),
		sylRanks:   make(map[string]int, 2600),
		sylDeletes: make(map[string][]uint32, 16000),
		confusions: make(map[string]confusionRule, 128),
	}

	sc := bufio.NewScanner(gr)
	for sc.Scan() {
		w := strings.ToLower(norm.NFC.String(strings.TrimSpace(sc.Text())))
		if w == "" || strings.ContainsRune(w, ' ') {
			continue
		}
		if _, exists := vc.sylRanks[w]; exists {
			continue
		}
		if !isValidVietnameseSyllable(w) {
			continue
		}
		idx := uint32(len(vc.syllables))
		vc.sylRanks[w] = int(idx)
		vc.syllables = append(vc.syllables, w)
		seen := make(map[string]struct{}, 16)
		vc.addSylDeletes([]rune(w), idx, 0, seen)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}

	var rules []confusionRule
	if err := json.Unmarshal(viConfusionsJSON, &rules); err != nil {
		return nil, err
	}
	for _, r := range rules {
		wrong := strings.ToLower(norm.NFC.String(strings.TrimSpace(r.Wrong)))
		right := norm.NFC.String(strings.TrimSpace(r.Right))
		if wrong == "" || right == "" || wrong == strings.ToLower(right) {
			continue
		}
		toks := strings.Fields(wrong)
		if len(toks) == 0 {
			continue
		}
		r.Wrong = wrong
		r.Right = right
		r.tokens = toks
		vc.confusions[strings.Join(toks, " ")] = r
		if len(toks) > vc.maxConfusionLen {
			vc.maxConfusionLen = len(toks)
		}
	}
	return vc, nil
}

func (vc *vietnameseChecker) addSylDeletes(runes []rune, idx uint32, depth int, seen map[string]struct{}) {
	if depth >= 2 || len(runes) <= 1 {
		return
	}
	for i := range len(runes) {
		buf := make([]rune, 0, len(runes)-1)
		buf = append(buf, runes[:i]...)
		buf = append(buf, runes[i+1:]...)
		key := string(buf)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		vc.sylDeletes[key] = append(vc.sylDeletes[key], idx)
		if depth+1 < 2 && len(buf) > 2 {
			vc.addSylDeletes(buf, idx, depth+1, seen)
		}
	}
}

// isValidVietnameseSyllable validates a single lowercased NFC Vietnamese syllable deterministically.
// Accepts both old ("hòa", "thúy") and new ("hoà", "thuý") tone placements and i/y variants ("kĩ"/"kỹ").
func isValidVietnameseSyllable(raw string) bool {
	s := strings.ToLower(norm.NFC.String(strings.TrimSpace(raw)))
	if s == "" || strings.ContainsAny(s, " -'") {
		return false
	}

	runes := []rune(s)
	bases := make([]rune, len(runes))
	isVowel := make([]bool, len(runes))
	toneCount := 0
	tone := toneNone
	tonePos := -1

	for i, r := range runes {
		if unicode.Is(unicode.Mn, r) {
			// Uncomposed/stray combining mark (e.g. stacked tones or invalid base letter).
			return false
		}
		if vi, ok := viVowelMap[r]; ok {
			bases[i] = vi.base
			isVowel[i] = true
			if vi.tone != toneNone {
				toneCount++
				tone = vi.tone
				tonePos = i
			}
		} else if viValidConsonants[r] {
			bases[i] = r
		} else {
			return false
		}
	}
	if toneCount > 1 {
		return false
	}

	// Find vowel cluster boundaries.
	firstVowel := -1
	for i, v := range isVowel {
		if v {
			firstVowel = i
			break
		}
	}
	if firstVowel < 0 {
		return false
	}
	lastVowel := firstVowel
	for i := firstVowel + 1; i < len(isVowel); i++ {
		if isVowel[i] {
			lastVowel = i
		} else {
			break
		}
	}
	// Reject any additional vowel after a consonant coda (e.g. "baba", "ngườii" caught by rime too).
	for i := lastVowel + 1; i < len(isVowel); i++ {
		if isVowel[i] {
			return false
		}
	}

	onset := string(bases[:firstVowel])
	vowelStart := firstVowel
	vowelEnd := lastVowel + 1
	coda := string(bases[vowelEnd:])

	// Special handling for onset "qu": the 'u' is part of the onset when followed by another vowel.
	if onset == "q" {
		if vowelEnd-vowelStart < 2 || bases[vowelStart] != 'u' {
			return false
		}
		// Reject tone placed on the 'u' of "qu" (e.g. "qùa").
		if tonePos == vowelStart {
			return false
		}
		onset = "qu"
		vowelStart++
	} else if onset == "g" && bases[vowelStart] == 'i' && vowelEnd-vowelStart >= 2 {
		// Special handling for onset "gi" followed by a vowel (e.g. "giá", "giường", "giao").
		// Reject tone placed on the 'i' of "gi" (e.g. "gìa").
		if tonePos == vowelStart {
			return false
		}
		onset = "gi"
		vowelStart++
	}

	if onset != "qu" && onset != "gi" && !validOnsets[onset] {
		return false
	}
	if !validCodas[coda] {
		return false
	}

	rime := string(bases[vowelStart:vowelEnd])
	// Special case: "gi" + "ên"/"êng"/"êt"/"êc"/"êu"... wait: "giêng", "giết" have rime "iê" -> wait,
	// above stripped 'i' leaving "ê", which is valid! And "giu" is invalid unless "giữ"/"giú".
	// Check rime+coda matrix.
	// After onset "qu", "y" represents underlying "uy" in words like "quýt", "quỳnh", "quỵt".
	// After onset "qu", "yu" represents underlying "uyu" in words like "quỵu", "quỷu".
	mask, ok := rimeCodaMask[rime]
	if !ok && !(onset == "qu" && rime == "yu") {
		return false
	}
	// After onset "gi", "ê" represents underlying "iê" in words like "giếng", "giết", "giếc".
	if onset == "gi" && rime == "ê" {
		mask |= rimeCodaMask["iê"]
	}
	// After onset "qu", "y" represents underlying "uy" in words like "quýt", "quỳnh", "quỵt".
	if onset == "qu" && rime == "y" {
		mask |= rimeCodaMask["uy"]
	}
	// After onset "qu", "yu" represents underlying "uyu" in words like "quỵu", "quỷu".
	if onset == "qu" && rime == "yu" {
		mask |= rimeCodaMask["uyu"]
	}
	if !codaAllowed(mask, coda) {
		return false
	}

	// Orthographic onset-vowel rules.
	firstRime := []rune(rime)[0]
	switch onset {
	case "c":
		if firstRime == 'e' || firstRime == 'ê' || firstRime == 'i' || firstRime == 'y' {
			return false
		}
	case "k":
		if firstRime != 'e' && firstRime != 'ê' && firstRime != 'i' && firstRime != 'y' {
			return false
		}
	case "g":
		// "gi" with implicit vowel 'i' (e.g. "gì", "gìn") is valid; "ge"/"gê" are not.
		if firstRime == 'e' || firstRime == 'ê' {
			return false
		}
	case "gh", "ngh":
		if firstRime != 'e' && firstRime != 'ê' && firstRime != 'i' {
			return false
		}
	case "ng":
		if firstRime == 'e' || firstRime == 'ê' || firstRime == 'i' {
			return false
		}
	case "qu":
		if firstRime == 'u' || firstRime == 'ư' || rime == "oa" || rime == "oe" || rime == "oă" {
			return false
		}
	case "gi":
		if rime == "i" || rime == "ia" || rime == "iê" || rime == "iêu" || rime == "iu" {
			// "gi" already absorbed the 'i'; "gii" is invalid, "giê" becomes onset "gi" + rime "ê".
			return false
		}
	}

	// "uơ" is only valid after h, kh, th (e.g. "huơ", "khuơ", "thuở").
	if rime == "uơ" && onset != "h" && onset != "kh" && onset != "th" {
		return false
	}
	// "yê" only appears with no onset ("yêu", "yên") or after "qu" ("quyến", "quyết").
	if (rime == "yê" || rime == "yêu") && onset != "" && onset != "qu" {
		return false
	}
	// "iê" / "iêu" require an onset (bare "iêu" -> "yêu").
	if (rime == "iê" || rime == "iêu") && onset == "" {
		return false
	}
	// "gi" + "ê" with velar/labial/alveolar coda (like "giếng", "giết") is valid because the underlying rime is "iê";
	// open "giê" is also rare/valid in borrowed terms or dialect, while "giế" with tone is valid.
	// Allow "oa" + coda only for valid combinations; "oach"/"oat"/"oan"/"oang" are all covered above.

	// Stop-coda tone rule: syllables ending in c/ch/p/t may ONLY carry sắc (acute) or nặng (dot below).
	if stopCodas[coda] && tone != toneSac && tone != toneNang {
		return false
	}

	// Tone placement check (accepts BOTH old "hòa"/"thúy" and new "hoà"/"thuý" placement styles).
	if toneCount == 1 && !validTonePosition(rime, coda, tonePos-vowelStart) {
		return false
	}
	return true
}

func codaAllowed(mask uint8, coda string) bool {
	switch coda {
	case "":
		return mask&codaNone != 0
	case "ch", "nh":
		return mask&codaPalatal != 0
	case "c", "ng":
		return mask&codaVelar != 0
	case "m", "n", "p", "t":
		return mask&codaLabialAlveolar != 0
	default:
		return false
	}
}

func validTonePosition(rime, coda string, pos int) bool {
	rs := []rune(rime)
	if pos < 0 || pos >= len(rs) {
		return false
	}
	if len(rs) == 1 {
		return pos == 0
	}
	// Any diacritic-bearing vowel (ơ, ê, ô, â, ă) attracts the tone.
	if len(rs) == 2 {
		// Accept both old and new placement for oa, oe, uy (e.g. hòa/hoà, hòe/hoè, thúy/thuý).
		if coda == "" && (rime == "oa" || rime == "oe" || rime == "uy") {
			return pos == 0 || pos == 1
		}
		if coda != "" {
			return pos == 1
		}
		// Prefer vowel with circumflex/breve/horn if only one has it.
		m0 := isMarkedVowelBase(rs[0])
		m1 := isMarkedVowelBase(rs[1])
		if m0 && !m1 {
			return pos == 0
		}
		if m1 && !m0 {
			return pos == 1
		}
		// Open diphthongs (ai, ao, au, ay, ia, iu, oi, ua, ui, ưu, uơ): tone sits on the first vowel
		// (except uơ where horn is on ơ, already handled above).
		return pos == 0
	}
	// Three-vowel rimes (iêu, yêu, oai, oao, oay, oeo, uây, uôi, ươi, ươu, uya, uyu, uêu, uyê):
	// tone sits on the middle vowel (index 1); for uyê with coda, it sits on ê (index 2).
	if rime == "uyê" {
		return pos == 2
	}
	return pos == 1
}

func isMarkedVowelBase(r rune) bool {
	return r == 'ă' || r == 'â' || r == 'ê' || r == 'ô' || r == 'ơ' || r == 'ư'
}

func (vc *vietnameseChecker) suggestSyllable(raw string, limit int) []string {
	if limit <= 0 {
		limit = defaultMaxSuggestions
	}
	query := strings.ToLower(norm.NFC.String(raw))
	if query == "" {
		return nil
	}

	cands := make(map[string]rankedCandidate, 16)
	addIfValid := func(w string, bonusDist int) {
		if w == query || !isValidVietnameseSyllable(w) {
			return
		}
		rank := len(vc.syllables) + 1000
		if r, ok := vc.sylRanks[w]; ok {
			rank = r
		}
		dist := damerauLevenshtein(query, w, 2) + bonusDist
		if dist > 3 {
			return
		}
		if prev, ok := cands[w]; !ok || dist < prev.dist || (dist == prev.dist && rank < prev.rank) {
			cands[w] = rankedCandidate{word: w, dist: dist, rank: rank}
		}
	}

	// Heuristic 1: deduplicate consecutive repeated letters (e.g. "ngườii" -> "người").
	for _, dedup := range dedupRepeated(query) {
		addIfValid(dedup, 0)
	}

	// Heuristic 2: common OCR swaps (e.g. "m" <-> "n", "l" <-> "i", "rn" -> "m").
	for _, swapped := range ocrVariants(query) {
		addIfValid(swapped, 0)
	}

	// Heuristic 3: SymSpell delete lookup against curated MIT Vietnamese syllable list.
	qRunes := []rune(query)
	qDels := make(map[string]struct{}, 24)
	qDels[query] = struct{}{}
	collectRuneDeletes(qRunes, 0, 2, qDels)
	for qd := range qDels {
		if _, ok := vc.sylRanks[qd]; ok {
			addIfValid(qd, 0)
		}
		if indices, ok := vc.sylDeletes[qd]; ok {
			for _, idx := range indices {
				addIfValid(vc.syllables[idx], 0)
			}
		}
	}

	if len(cands) == 0 {
		return nil
	}
	list := make([]rankedCandidate, 0, len(cands))
	for _, c := range cands {
		list = append(list, c)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].dist != list[j].dist {
			return list[i].dist < list[j].dist
		}
		return list[i].rank < list[j].rank
	})
	if len(list) > limit {
		list = list[:limit]
	}
	out := make([]string, len(list))
	for i, c := range list {
		out[i] = matchCase(raw, c.word)
	}
	return out
}

func collectRuneDeletes(runes []rune, depth, maxDist int, out map[string]struct{}) {
	if depth >= maxDist || len(runes) <= 1 {
		return
	}
	for i := range len(runes) {
		buf := make([]rune, 0, len(runes)-1)
		buf = append(buf, runes[:i]...)
		buf = append(buf, runes[i+1:]...)
		key := string(buf)
		if _, ok := out[key]; ok {
			continue
		}
		out[key] = struct{}{}
		if depth+1 < maxDist && len(buf) > 2 {
			collectRuneDeletes(buf, depth+1, maxDist, out)
		}
	}
}

func dedupRepeated(s string) []string {
	runes := []rune(s)
	var out []string
	for i := 0; i < len(runes)-1; i++ {
		if runes[i] == runes[i+1] {
			buf := make([]rune, 0, len(runes)-1)
			buf = append(buf, runes[:i+1]...)
			buf = append(buf, runes[i+2:]...)
			out = append(out, string(buf))
		}
	}
	return out
}

func ocrVariants(s string) []string {
	var out []string
	if strings.Contains(s, "mg") {
		out = append(out, strings.Replace(s, "mg", "ng", 1))
	}
	if strings.Contains(s, "rn") {
		out = append(out, strings.Replace(s, "rn", "m", 1))
	}
	// Try re-normalizing misplaced tone mark onto adjacent vowels (e.g. "trưòmg" -> "trường").
	runes := []rune(s)
	for i, r := range runes {
		if vi, ok := viVowelMap[r]; ok && vi.tone != toneNone {
			// Also try moving tone onto next vowel with horn/circumflex or replacing 'o' with 'ơ'.
			if vi.base == 'o' {
				cp := make([]rune, len(runes))
				copy(cp, runes)
				cp[i] = recomposeVowel('ơ', vi.tone)
				out = append(out, string(cp))
				if strings.Contains(string(cp), "mg") {
					out = append(out, strings.Replace(string(cp), "mg", "ng", 1))
				}
			}
		}
	}
	return out
}

func recomposeVowel(base rune, tone viTone) rune {
	for r, info := range viVowelMap {
		if info.base == base && info.tone == tone {
			return r
		}
	}
	return base
}
