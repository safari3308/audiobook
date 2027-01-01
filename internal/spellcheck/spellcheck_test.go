package spellcheck

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestEnglishCheckingAndSuggestions(t *testing.T) {
	chk, err := DefaultChecker()
	if err != nil {
		t.Fatalf("DefaultChecker: %v", err)
	}

	okText := "The quick brown fox jumped over the lazy dog's fence. " +
		"We didn't miss well-known details, colour schemes, or the API endpoint. " +
		"See https://example.com/path?a=1 and mail@example.com in chapter IV on page 42 (v2)."
	if got := chk.CheckParagraph(okText, CheckOptions{Language: "en"}, 0); len(got) != 0 {
		t.Fatalf("expected no issues on valid English text, got %+v", got)
	}

	badText := "She recieve a seperate letter and definatly liked teh book."
	got := chk.CheckParagraph(badText, CheckOptions{Language: "en", ChapterID: "ch1"}, 2)
	wantOrig := []string{"recieve", "seperate", "definatly", "teh"}
	if len(got) != len(wantOrig) {
		t.Fatalf("got %d issues %+v, want %d", len(got), got, len(wantOrig))
	}
	for i, w := range wantOrig {
		if got[i].Original != w {
			t.Errorf("issue[%d].Original = %q, want %q", i, got[i].Original, w)
		}
		if got[i].Source != SourceOffline || got[i].Kind != KindSpelling {
			t.Errorf("issue[%d] source/kind = %q/%q, want offline/spelling", i, got[i].Source, got[i].Kind)
		}
		if got[i].ChapterID != "ch1" || got[i].ParagraphIndex != 2 {
			t.Errorf("issue[%d] location = %s/%d, want ch1/2", i, got[i].ChapterID, got[i].ParagraphIndex)
		}
		if sliceUTF16(badText, got[i].Start, got[i].End) != w {
			t.Errorf("issue[%d] UTF-16 slice = %q, want %q", i, sliceUTF16(badText, got[i].Start, got[i].End), w)
		}
		if len(got[i].Suggestions) == 0 {
			t.Errorf("issue[%d] (%q) returned no suggestions", i, w)
		}
	}
	if !slices.Contains(got[0].Suggestions, "receive") {
		t.Errorf("suggestions for recieve = %v, want receive", got[0].Suggestions)
	}
	if !slices.Contains(got[1].Suggestions, "separate") {
		t.Errorf("suggestions for seperate = %v, want separate", got[1].Suggestions)
	}
	if !slices.Contains(got[2].Suggestions, "definitely") {
		t.Errorf("suggestions for definatly = %v, want definitely", got[2].Suggestions)
	}
	if !slices.Contains(got[3].Suggestions, "the") {
		t.Errorf("suggestions for teh = %v, want the", got[3].Suggestions)
	}

	// Contractions with curly apostrophe and casing preservation.
	curly := "He don\u2019t know Recieve from Teh."
	cGot := chk.CheckParagraph(curly, CheckOptions{Language: "en"}, 0)
	if len(cGot) != 2 || cGot[0].Original != "Recieve" || cGot[1].Original != "Teh" {
		t.Fatalf("curly apostrophe check got %+v", cGot)
	}
	if len(cGot[0].Suggestions) == 0 || cGot[0].Suggestions[0] != "Receive" {
		t.Errorf("expected capitalized Receive, got %v", cGot[0].Suggestions)
	}
}

func TestVietnameseValidSyllablesAndVariants(t *testing.T) {
	valid := []string{
		"xin", "chào", "việt", "nam", "người", "trường", "nước", "được", "một",
		"chuyện", "truyện", "tiếng", "biết", "việc", "những", "ngày", "tháng",
		"già", "giá", "gió", "giáo", "giao", "giàu", "giỏi", "giếng", "giết", "giường", "giữa", "giữ",
		"gì", "gìn",
		"quốc", "quận", "quyền", "quyết", "quý", "quýt", "quỳnh", "quanh", "quen", "quê", "quà",
		"anh", "bánh", "cạnh", "lạnh", "hành", "mạnh", "suýt", "huỳnh", "quỵu", "quỷu",
		"nghề", "nghệ", "nghĩ", "nghỉ", "nghiêng", "nghĩa", "ghế", "ghi", "ghét",
		"khỏe", "khoẻ", "hòa", "hoà", "hóa", "hoá", "hỏa", "hoả", "hõa", "hoã", "họa", "hoạ",
		"thúy", "thuý", "túy", "tuý", "hòe", "hoè", "lũy", "luỹ",
		"kĩ", "kỹ", "bác", "sĩ", "sỹ", "mĩ", "mỹ", "lí", "lý",
		"rượu", "tươi", "bươu", "hươu", "khuya", "khuỷu", "huơ", "khuơ", "thuở",
		"oẳn", "hoặc", "xoắn", "toét", "loét", "xoong", "kế", "hoạch", "nguệch",
		"mắt", "mặt", "học", "độc", "sách", "tập", "cấp", "đẹp", "giúp", "cách", "lịch",
	}
	for _, s := range valid {
		if !isValidVietnameseSyllable(s) {
			t.Errorf("expected valid Vietnamese syllable %q, got invalid", s)
		}
	}

	invalid := []string{
		"ngườii", "trưòmg", "kgo", "tiengs", "gìa", "qùa",
		"ge", "gê", "nge", "ngê", "ngi", "gha", "ngha",
		"ce", "ci", "ka", "ko", "ku",
		"hoc", "mat", "sach", "tap", // missing stop-coda tone
		"cuơ", "iêu", "tyên", "baba",
		"file", "web", "java", "zone", "api",
	}
	for _, s := range invalid {
		if isValidVietnameseSyllable(s) {
			t.Errorf("expected invalid Vietnamese syllable %q, got valid", s)
		}
	}

	// Stacked combining marks must fail.
	if isValidVietnameseSyllable("a\u0301\u0300") {
		t.Error("expected stacked combining marks to be rejected")
	}
}

func TestVietnameseCheckingMixedModeAndConfusions(t *testing.T) {
	chk, err := DefaultChecker()
	if err != nil {
		t.Fatalf("DefaultChecker: %v", err)
	}

	// Spec 046 acceptance test #1:
	text := "Một ngườii đi đến trưòmg để sử lý hòa hoà kĩ kỹ API."
	got := chk.CheckParagraph(text, CheckOptions{Language: "vi", AllowEnglish: true}, 0)
	var origs []string
	for _, iss := range got {
		origs = append(origs, iss.Original)
		if sliceUTF16(text, iss.Start, iss.End) != iss.Original {
			t.Errorf("offset mismatch for %q: slice=%q", iss.Original, sliceUTF16(text, iss.Start, iss.End))
		}
	}
	want := []string{"ngườii", "trưòmg", "sử lý"}
	if !slices.Equal(origs, want) {
		t.Fatalf("VI allowEnglish=true got %v (%+v), want %v", origs, got, want)
	}
	if !slices.Contains(got[0].Suggestions, "người") {
		t.Errorf("suggestions for ngườii = %v, want người", got[0].Suggestions)
	}
	if !slices.Contains(got[1].Suggestions, "trường") {
		t.Errorf("suggestions for trưòmg = %v, want trường", got[1].Suggestions)
	}
	if got[2].Kind != KindConfusion || len(got[2].Suggestions) == 0 || got[2].Suggestions[0] != "xử lý" {
		t.Errorf("confusion issue = %+v, want kind=confusion suggestion='xử lý'", got[2])
	}
	if got[2].Reason == "" {
		t.Errorf("expected reason on confusion issue")
	}

	// Hyphenated Vietnamese words are accepted when every part is valid.
	hyphOK := "Uống cà-phê, đi ô-tô, đeo ba-lô, mua xà-phòng ở Hà-Nội, Việt-Nam, tự-do, tiểu-thuyết."
	if hyphGot := chk.CheckParagraph(hyphOK, CheckOptions{Language: "vi", AllowEnglish: true}, 0); len(hyphGot) != 0 {
		t.Fatalf("expected hyphenated Vietnamese words to pass, got %+v", hyphGot)
	}
	// Hyphenated token with an invalid part is still flagged.
	if badHyph := chk.CheckParagraph("Mua cà-ngườii mới.", CheckOptions{Language: "vi", AllowEnglish: true}, 0); len(badHyph) != 1 || badHyph[0].Original != "cà-ngườii" {
		t.Fatalf("expected invalid hyphenated word flagged, got %+v", badHyph)
	}

	// ASCII Vietnamese typo with AllowEnglish=true merges both EN and VI suggestions.
	asciiVI := chk.CheckParagraph("Học tiengs Việt.", CheckOptions{Language: "vi", AllowEnglish: true}, 0)
	if len(asciiVI) != 1 || asciiVI[0].Original != "tiengs" {
		t.Fatalf("expected tiengs flagged, got %+v", asciiVI)
	}
	if !slices.Contains(asciiVI[0].Suggestions, "tiếng") {
		t.Errorf("expected Vietnamese suggestion 'tiếng' for ASCII typo 'tiengs', got %v", asciiVI[0].Suggestions)
	}

	// Spec 046 acceptance test #2: allowEnglish=false flags API.
	gotNoEN := chk.CheckParagraph(text, CheckOptions{Language: "vi", AllowEnglish: false}, 0)
	var noENOrigs []string
	for _, iss := range gotNoEN {
		noENOrigs = append(noENOrigs, iss.Original)
	}
	if !slices.Contains(noENOrigs, "API") {
		t.Fatalf("expected API to be flagged with AllowEnglish=false, got %v", noENOrigs)
	}

	// Capitalized confusion preserves leading uppercase.
	capGot := chk.CheckParagraph("Sử lý công việc đúng hạn.", CheckOptions{Language: "vi", AllowEnglish: true}, 0)
	if len(capGot) != 1 || capGot[0].Suggestions[0] != "Xử lý" {
		t.Fatalf("expected capitalized Xử lý, got %+v", capGot)
	}

	// Adjacent confusion separated by comma should NOT trigger.
	punctGot := chk.CheckParagraph("sử, lý", CheckOptions{Language: "vi", AllowEnglish: true}, 0)
	for _, iss := range punctGot {
		if iss.Kind == KindConfusion {
			t.Fatalf("punctuation should prevent confusion match, got %+v", iss)
		}
	}
}

func TestDictionariesAndUTF16EmojiOffsets(t *testing.T) {
	chk, err := DefaultChecker()
	if err != nil {
		t.Fatalf("DefaultChecker: %v", err)
	}

	bookDict := DictSet([]string{"Kaelor", "sử lý"})
	studioDict := DictSet([]string{"Vocadock"})

	text := "Kaelor opened Vocadock and wrote sử lý and xzyq."
	got := chk.CheckParagraph(text, CheckOptions{
		Language:     "vi",
		AllowEnglish: true,
		BookDict:     bookDict,
		StudioDict:   studioDict,
	}, 0)
	if len(got) != 1 || got[0].Original != "xzyq" {
		t.Fatalf("expected only xzyq after dict filtering, got %+v", got)
	}

	// Emoji (surrogate pair in UTF-16: length 2) before misspelled word.
	emojiText := "😀 teh cat"
	eGot := chk.CheckParagraph(emojiText, CheckOptions{Language: "en"}, 0)
	if len(eGot) != 1 {
		t.Fatalf("expected 1 issue, got %+v", eGot)
	}
	wantUnits := utf16.Encode([]rune(emojiText))
	if string(utf16.Decode(wantUnits[eGot[0].Start:eGot[0].End])) != "teh" {
		t.Fatalf("UTF-16 offsets [%d:%d] decoded to %q, want 'teh'",
			eGot[0].Start, eGot[0].End, string(utf16.Decode(wantUnits[eGot[0].Start:eGot[0].End])))
	}
	if eGot[0].Start != 3 || eGot[0].End != 6 {
		t.Errorf("emoji offsets = [%d:%d], want [3:6]", eGot[0].Start, eGot[0].End)
	}
}

func TestCheckParagraphsTruncationAndSkipRules(t *testing.T) {
	chk, err := DefaultChecker()
	if err != nil {
		t.Fatalf("DefaultChecker: %v", err)
	}

	res := chk.CheckParagraphs([]string{
		"teh teh teh",
		"seperate recieve",
	}, CheckOptions{Language: "en", ChapterID: "c1", MaxIssues: 4})
	if res.Total != 4 || !res.Truncated {
		t.Fatalf("expected Total=4 Truncated=true, got Total=%d Truncated=%v", res.Total, res.Truncated)
	}

	// URLs, emails, numbers, Roman numerals, mixed alphanumeric codes are skipped.
	skipped := "Visit https://example.org/foo_bar www.test.com a@b.co 12345 3.14 v2 mp3 XII IV MCMXCIX A I."
	if got := chk.CheckParagraph(skipped, CheckOptions{Language: "en"}, 0); len(got) != 0 {
		t.Fatalf("expected skipped tokens to yield 0 issues, got %+v", got)
	}
}

func TestEdgeCasesAndHelpers(t *testing.T) {
	chk, err := DefaultChecker()
	if err != nil {
		t.Fatalf("DefaultChecker: %v", err)
	}
	if got := chk.CheckParagraph("", CheckOptions{Language: "en"}, 0); len(got) != 0 {
		t.Errorf("empty paragraph yielded %+v", got)
	}
	if got := chk.CheckParagraph("... !!! ---", CheckOptions{Language: "en"}, 0); len(got) != 0 {
		t.Errorf("punctuation-only paragraph yielded %+v", got)
	}
	if got := chk.CheckParagraph("   unbelievable rewriting happiness", CheckOptions{Language: "en"}, 0); len(got) != 0 {
		t.Errorf("affixed English words yielded %+v", got)
	}
	if got := chk.CheckParagraph("TEH", CheckOptions{Language: "en"}, 0); len(got) != 1 || got[0].Suggestions[0] != "THE" {
		t.Errorf("all-caps suggestion = %+v, want THE", got)
	}
	if NormalizeDictWord("  Ánh   Sáng  ") != "ánh sáng" {
		t.Errorf("NormalizeDictWord failed")
	}
	if got := damerauLevenshtein("", "abc", 3); got != 3 {
		t.Errorf("dl('', 'abc') = %d, want 3", got)
	}
	if got := damerauLevenshtein("abc", "", 3); got != 3 {
		t.Errorf("dl('abc', '') = %d, want 3", got)
	}
	if got := damerauLevenshtein("abcd", "wxyz", 2); got <= 2 {
		t.Errorf("dl('abcd', 'wxyz', 2) = %d, want >2", got)
	}
	if got := sliceUTF16("abc", 10, 12); got != "" {
		t.Errorf("out-of-range sliceUTF16 = %q, want empty", got)
	}
	if got := chk.vi.suggestSyllable("ngườii", 3); !slices.Contains(got, "người") {
		t.Errorf("vi suggest ngườii = %v", got)
	}
	if got := chk.vi.suggestSyllable("trưòmg", 3); !slices.Contains(got, "trường") {
		t.Errorf("vi suggest trưòmg = %v", got)
	}
	if got := chk.en.suggest("xyzzyq", 3); len(got) > 3 {
		t.Errorf("expected at most 3 suggestions, got %v", got)
	}
	if got := chk.en.suggest("cat", 3); len(got) == 0 {
		t.Errorf("expected suggestions for cat")
	}
	if !strings.EqualFold(matchCase("Hello", "world"), "world") || matchCase("Hello", "world") != "World" {
		t.Errorf("matchCase failed")
	}
}

func BenchmarkCheckBookVietnamese(b *testing.B) {
	chk, err := DefaultChecker()
	if err != nil {
		b.Fatal(err)
	}
	para := "Một buổi sáng mùa thu, người tác giả ngồi bên cửa sổ đọc lại từng chương sách đã viết. " +
		"Những câu chuyện cũ vẫn rõ ràng trong ký ức, nhưng anh muốn xử lý mọi chi tiết thật cẩn thận và sử dụng API mới."
	paras := make([]string, 200)
	for i := range paras {
		paras[i] = para
	}
	opts := CheckOptions{Language: "vi", AllowEnglish: true, ChapterID: "bench"}
	b.ResetTimer()
	for range b.N {
		chk.CheckParagraphs(paras, opts)
	}
}
