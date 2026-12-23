package activity

import (
	"encoding/base64"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Secrets is what must never be shown. Values are tokens and keys. A user name, password or query in URLs is
// a secret too. Dirs are folders whose paths would name the author's account.
type Secrets struct {
	Values []string
	URLs   []string
	Dirs   []string
}

const (
	gone = "…"
	// anywhere is the length from which a secret is removed wherever it stands. Shorter ones, down to wordOnly,
	// are removed only as a word of their own; below that, removing them would blank out ordinary text, and only
	// the rules about where secrets stand (headers, "Bearer", URLs) protect them.
	anywhere = 6
	wordOnly = 4
)

type scrubber struct {
	long, short []string // the secrets and the ways they are written, longest first
	cut         []string // those that could be found cut off at the end of a text
	dirs        []dirName
}

type dirName struct{ path, name string }

func newScrubber(s Secrets) scrubber {
	var sc scrubber
	seen := map[string]bool{}
	add := func(v string) {
		n := utf8.RuneCountInString(v)
		if n < wordOnly || seen[v] {
			return
		}
		seen[v] = true
		if n >= anywhere {
			sc.long = append(sc.long, v)
		} else {
			sc.short = append(sc.short, v)
		}
	}
	// variants are the ways a secret turns up in an error text: as it is, escaped in a URL or in JSON, or encoded.
	variants := func(v string) {
		if utf8.RuneCountInString(v) < wordOnly {
			return
		}
		add(v)
		sc.cut = append(sc.cut, v)
		for _, escaped := range []string{url.QueryEscape(v), url.PathEscape(v), url.User(v).String()} {
			add(escaped)
			add(lowerEscapes(escaped))
		}
		if j, err := json.Marshal(v); err == nil {
			add(strings.Trim(string(j), `"`))
		}
		// As a redirect writes it in a path: "/" and "+" stay, a space does not.
		path := (&url.URL{Path: v}).EscapedPath()
		add(path)
		add(lowerEscapes(path))
		add(strings.ReplaceAll(v, "/", `\/`))
		for _, enc := range []*base64.Encoding{base64.RawStdEncoding, base64.RawURLEncoding} {
			add(enc.EncodeToString([]byte(v)))
		}
		for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.URLEncoding} {
			add(enc.EncodeToString([]byte(v)))
		}
	}
	for _, v := range s.Values {
		variants(strings.TrimSpace(v))
	}
	for _, raw := range s.URLs {
		u, err := url.Parse(raw)
		if err != nil {
			continue
		}
		if u.User != nil {
			name := u.User.Username()
			if password, ok := u.User.Password(); ok {
				variants(password)
				variants(name + ":" + password)
			} else {
				variants(name) // a user name alone is a token
			}
		}
		for _, values := range u.Query() {
			for _, v := range values {
				variants(v)
			}
		}
	}
	longestFirst := func(a, b string) int { return len(b) - len(a) }
	slices.SortStableFunc(sc.long, longestFirst)
	slices.SortStableFunc(sc.short, longestFirst)

	home, _ := os.UserHomeDir()
	name := func(dir, as string) {
		if dir == "" {
			return
		}
		if abs, err := filepath.Abs(dir); err == nil && abs != string(filepath.Separator) {
			sc.dirs = append(sc.dirs, dirName{abs, as})
			if real, err := filepath.EvalSymlinks(abs); err == nil && real != abs {
				sc.dirs = append(sc.dirs, dirName{real, as})
			}
		}
	}
	for _, d := range s.Dirs {
		name(d, "<data>")
	}
	name(home, "~")
	slices.SortStableFunc(sc.dirs, func(a, b dirName) int { return len(b.path) - len(a.path) })
	return sc
}

var percent = regexp.MustCompile(`%[0-9A-F]{2}`)

func lowerEscapes(s string) string { return percent.ReplaceAllStringFunc(s, strings.ToLower) }

// known removes the configured secrets. It is all that is done to Studio's own values, such as a title or the
// passage being narrated, which must otherwise stay as they are.
func (sc scrubber) known(s string) string {
	s = strings.ToValidUTF8(s, "�")
	for _, v := range sc.long {
		s = strings.ReplaceAll(s, v, gone)
	}
	for _, v := range sc.short {
		s = replaceWord(s, v)
	}
	return s
}

// replaceWord removes v where no letter or digit stands next to it.
func replaceWord(s, v string) string {
	var b strings.Builder
	for from := 0; ; {
		i := strings.Index(s[from:], v)
		if i < 0 {
			b.WriteString(s[from:])
			return b.String()
		}
		start, end := from+i, from+i+len(v)
		before, _ := utf8.DecodeLastRuneInString(s[:start])
		after, _ := utf8.DecodeRuneInString(s[end:])
		b.WriteString(s[from:start])
		if wordRune(before) || wordRune(after) {
			b.WriteString(v)
		} else {
			b.WriteString(gone)
		}
		from = end
	}
}

func wordRune(r rune) bool { return r != utf8.RuneError && (unicode.IsLetter(r) || unicode.IsDigit(r)) }

var (
	// Elements of an object store's XML error that repeat what was signed. The body may be cut off.
	xmlSecrets = regexp.MustCompile(`(<(?:AWSAccessKeyId|SignatureProvided|StringToSign|StringToSignBytes|CanonicalRequest|CanonicalRequestBytes|Signature|Credential|SecurityToken|Token)>)[^<]*`)
	headers    = regexp.MustCompile(`(?i)\b(proxy-authorization|authorization|set-cookie|cookie|x-api-key)(\\?["']?[ \t]*[:=][ \t]*)[^\r\n]+`)
	bearer     = regexp.MustCompile(`(?i)\b(bearer)(\s+|%20|\+)[^\s"'\\,;<>]+`)
	basic      = regexp.MustCompile(`(?i)\b(basic)(\s+|%20|\+)([A-Za-z0-9+/_-]{6,})={0,2}`)
	keyValues  = regexp.MustCompile(`(?i)(x-amz-signature|x-amz-credential|x-amz-security-token|signature|credential|access[_-]?key(?:[_-]?id)?|secret[_-]?key|access_token|refresh_token|id_token|client_secret|api[_-]?key|token|secret|passwd|password)(\\?["']?[ \t]*(?:=|:|%3D)[ \t]*\\?["']?)[^\s"'\\&,;{}<>]+`)
	accessKeys = regexp.MustCompile(`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`)
	urls       = regexp.MustCompile("(?i)\\b[a-z][a-z0-9+.-]*://[^\\s\"'<>`]+")
	userAtHost = regexp.MustCompile(`[^\s/"'@=]+:[^\s/"'@]+@([A-Za-z0-9.-]+)`)
	paths      = regexp.MustCompile(`(^|[\s"'=(\[:])(?:~|<data>)?(?:/[^/\s"':,;()\[\]<>]+){2,}/?`)
)

// external cleans a text that came from outside Studio: an error, an answer of another service.
func (sc scrubber) external(s string) string {
	if s == "" {
		return ""
	}
	s = sc.known(s)
	s = sc.cutOff(s)
	s = xmlSecrets.ReplaceAllString(s, "${1}"+gone)
	s = headers.ReplaceAllString(s, "${1}${2}"+gone)
	s = bearer.ReplaceAllString(s, "${1}${2}"+gone)
	s = basic.ReplaceAllStringFunc(s, func(m string) string {
		// "Basic information" is ordinary text: only an encoded "user:password" goes.
		parts := basic.FindStringSubmatch(m)
		for _, enc := range []*base64.Encoding{base64.RawStdEncoding, base64.RawURLEncoding} {
			if b, err := enc.DecodeString(parts[3]); err == nil && strings.Contains(string(b), ":") {
				return parts[1] + " " + gone
			}
		}
		return m
	})
	s = keyValues.ReplaceAllString(s, "${1}${2}"+gone)
	s = accessKeys.ReplaceAllString(s, gone)

	// URLs lose their user name, password, query and fragment; their paths are not file paths.
	var b strings.Builder
	last := 0
	for _, at := range urls.FindAllStringIndex(s, -1) {
		b.WriteString(sc.plain(s[last:at[0]]))
		b.WriteString(cleanURL(s[at[0]:at[1]]))
		last = at[1]
	}
	b.WriteString(sc.plain(s[last:]))
	return b.String()
}

// plain cleans text outside URLs: "user:password@host" without a scheme, and file paths.
func (sc scrubber) plain(s string) string {
	s = userAtHost.ReplaceAllString(s, gone+"@${1}")
	for _, d := range sc.dirs {
		s = strings.ReplaceAll(s, d.path, d.name)
	}
	return paths.ReplaceAllStringFunc(s, func(m string) string {
		start := strings.IndexAny(m, "/~<")
		trimmed := strings.TrimRight(m, "/")
		return m[:start] + gone + trimmed[strings.LastIndex(trimmed, "/"):]
	})
}

func cleanURL(raw string) string {
	scheme, rest, _ := strings.Cut(raw, "://")
	trail := ""
	for rest != "" && strings.ContainsRune(":.,;)]", rune(rest[len(rest)-1])) {
		trail, rest = rest[len(rest)-1:]+trail, rest[:len(rest)-1]
	}
	end := strings.IndexAny(rest, "/?#")
	if end < 0 {
		end = len(rest)
	}
	authority := rest[:end]
	if at := strings.LastIndex(authority, "@"); at >= 0 {
		rest = rest[at+1:]
	} else if host, port, ok := strings.Cut(authority, ":"); ok && host != "" && strings.Trim(port, "0123456789") != "" && !strings.HasPrefix(host, "[") {
		// Not a port: a password with "/" or "?" in it, written without escapes.
		if at := strings.LastIndex(rest, "@"); at >= 0 {
			rest = rest[at+1:]
		}
	}
	if i := strings.IndexAny(rest, "?#"); i >= 0 {
		rest = rest[:i]
	}
	return scheme + "://" + rest + trail
}

// cutOff removes the start of a secret that a length limit cut in two, at the end of a text.
func (sc scrubber) cutOff(s string) string {
	end := strings.TrimRight(s, " \t\r\n\"'}]…�")
	for _, secret := range sc.cut {
		for n := min(len(secret)-1, len(end)); n >= anywhere; n-- {
			if strings.HasSuffix(end, secret[:n]) {
				return end[:len(end)-n] + gone + s[len(end):]
			}
		}
	}
	return s
}

// truncate keeps at most max characters, the last of them "…" when something was left out.
func truncate(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	n := 0
	for i := range s {
		if n == max-1 {
			return s[:i] + gone
		}
		n++
	}
	return s
}

// Hide removes only the given secret from s, however it is written, also when a length limit cut it in two at
// the end. Everything else stays as it is.
func Hide(secret, s string) string {
	sc := newScrubber(Secrets{Values: []string{secret}})
	return sc.cutOff(sc.known(s))
}
