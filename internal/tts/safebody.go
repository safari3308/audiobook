package tts

import (
	"encoding/json"
	"strings"
	"unicode/utf8"
)

// echoLength is how many characters in a row of the sent text make an answer count as repeating it.
const echoLength = 20

// safeBody is what may be shown of the answer to a synthesis request that failed. Such an answer can repeat
// the text that was sent, which is text of the Book: of a JSON answer only the messages are kept, and nothing
// that repeats the text.
func safeBody(body, sent string) string {
	trimmed := strings.TrimSpace(body)
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		var answer struct {
			Detail json.RawMessage `json:"detail"`
			Error  string          `json:"error"`
		}
		if json.Unmarshal([]byte(trimmed), &answer) != nil {
			return "" // cut off or not an object: there is no telling what it holds
		}
		var messages []string
		var one string
		var many []struct {
			Msg string `json:"msg"`
		}
		switch {
		case json.Unmarshal(answer.Detail, &one) == nil:
			messages = append(messages, one)
		case json.Unmarshal(answer.Detail, &many) == nil:
			for _, m := range many {
				messages = append(messages, m.Msg)
			}
		}
		messages = append(messages, answer.Error)
		trimmed = strings.Trim(strings.Join(messages, "; "), "; ")
	}
	if repeats(trimmed, sent) {
		return ""
	}
	return trimmed
}

// repeats reports whether answer holds the sent text, or a long stretch of it.
func repeats(answer, sent string) bool {
	if sent == "" || answer == "" {
		return false
	}
	runes := []rune(sent)
	if len(runes) <= echoLength {
		return utf8.RuneCountInString(sent) >= 4 && strings.Contains(answer, sent)
	}
	for i := 0; i+echoLength <= len(runes); i++ {
		if strings.Contains(answer, string(runes[i:i+echoLength])) {
			return true
		}
	}
	return false
}
