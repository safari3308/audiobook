package activity

import (
	"encoding/base64"
	"net/url"
	"os"
	"strings"
	"testing"
)

const (
	ttsToken     = "tts-Sekret/Token+9=="
	publishToken = "pubTok_0123456789"
	password     = "p@ss w0rd/x"
)

func testLog() *Log {
	return New(Secrets{
		Values: []string{ttsToken, publishToken},
		URLs:   []string{"http://studio:" + url.PathEscape(password) + "@127.0.0.1:8000/?key=qsecret99"},
		Dirs:   []string{"/srv/My Books/data"},
	})
}

func TestSecretsNeverGetIn(t *testing.T) {
	l := testLog()
	b64 := base64.StdEncoding.EncodeToString
	home, _ := os.UserHomeDir()
	for name, c := range map[string]struct {
		in   string
		gone []string
		keep []string
	}{
		"wrapped":               {"synthesize chunk 1: tts service answered 401: bad token " + ttsToken + " refused", []string{ttsToken, "Sekret"}, []string{"synthesize chunk 1", "401", "refused"}},
		"escaped in query":      {"got " + url.QueryEscape(ttsToken) + " and " + url.PathEscape(publishToken), []string{url.QueryEscape(ttsToken), "0123456789"}, nil},
		"lower escapes":         {"got " + strings.ToLower(url.QueryEscape(password)), []string{"%2f", "w0rd"}, nil},
		"base64 pair":           {"sent " + b64([]byte("studio:"+password)) + " here", []string{b64([]byte("studio:" + password))}, []string{"here"}},
		"base64 token":          {"sent " + b64([]byte(publishToken)), []string{b64([]byte(publishToken))}, nil},
		"basic of others":       {"Authorization was Basic " + b64([]byte("someone:elses")), []string{b64([]byte("someone:elses"))}, nil},
		"basic words":           {"see Basic information about it", nil, []string{"Basic information"}},
		"bearer":                {"header Bearer abc.def-ghi rejected", []string{"abc.def"}, []string{"Bearer …", "rejected"}},
		"header line":           {"request:\nCookie: session=s3cr3t; theme=dark\nAuthorization: Token zzz999\nAccept: */*", []string{"s3cr3t", "zzz999"}, []string{"Accept: */*"}},
		"json body":             {`hosting answered 400: {"error":"no","token":"abc123xyz","api_key": "k-77","authorization":"Basic qqq"}`, []string{"abc123xyz", "k-77", "qqq"}, []string{`"error":"no"`}},
		"json escaped":          {`{"echo":"` + strings.ReplaceAll(ttsToken, "/", `\/`) + `"}`, []string{"Sekret"}, nil},
		"url parts":             {`Get "https://me:hunter2@host.example/books/b1?sig=abc#frag": dial tcp: refused`, []string{"hunter2", "me:", "sig=abc", "frag"}, []string{"https://host.example/books/b1", "dial tcp: refused"}},
		"url user only":         {"see http://onlyuser@host.example/x", []string{"onlyuser"}, []string{"http://host.example/x"}},
		"raw slash in password": {"bad http://me:pa/ss@host.example/x", []string{"pa/ss", "me:"}, []string{"host.example/x"}},
		"no scheme":             {"proxy me:hunter2@host.example failed", []string{"hunter2"}, []string{"host.example failed"}},
		"presigned": {`upload failed: Put "https://b.s3.example/k?X-Amz-Algorithm=AWS4-HMAC-SHA256&X-Amz-Credential=AKIAABCDEFGHIJKLMNOP%2F2026&X-Amz-Signature=deadbeef01": EOF`,
			[]string{"deadbeef01", "AKIAABCDEFGHIJKLMNOP", "X-Amz"}, []string{"https://b.s3.example/k", "EOF"}},
		"presigned fragment": {"bad query X-Amz-Signature=cafebabe&X-Amz-Credential=AKIAABCDEFGHIJKLMNOP/x", []string{"cafebabe", "AKIAABCDEFGHIJKLMNOP"}, nil},
		"encoded presigned":  {"next=https%3A%2F%2Fh%2Fk%3FX-Amz-Signature%3Dfeedface", []string{"feedface"}, nil},
		"xml body": {"object storage answered 403: <Error><AWSAccessKeyId>AK123456</AWSAccessKeyId><SignatureProvided>sigsig</SignatureProvided><StringToSign>AWS4 secretscope",
			[]string{"AK123456", "sigsig", "secretscope"}, []string{"403"}},
		"multi line":       {"panic\n  token=" + publishToken + "\n  at " + ttsToken, []string{publishToken, "Sekret"}, []string{"panic"}},
		"cut at the end":   {"tts service answered 500: invalid " + ttsToken[:11], []string{ttsToken[:11]}, []string{"invalid"}},
		"cut in a quote":   {`hosting answered 500: {"t":"` + publishToken[:8] + `…`, []string{publishToken[:8]}, nil},
		"data dir":         {"open /srv/My Books/data/books/b1/audio/x.m4a: no such file", []string{"/srv", "My Books"}, []string{"x.m4a", "no such file"}},
		"home":             {"open " + home + "/Some Folder/secret-name.txt: denied", []string{home}, []string{"denied"}},
		"other paths":      {`rename /var/folders/ab/cd/tmp123 /Volumes/Disk/me/file.wav: cross-device`, []string{"/var/folders", "/Volumes/Disk"}, []string{"tmp123", "file.wav", "cross-device"}},
		"relative is kept": {"upload audio/c1-1.m4a: EOF", nil, []string{"audio/c1-1.m4a"}},
	} {
		t.Run(name, func(t *testing.T) {
			for _, got := range []string{l.Clean(c.in), report(l, Entry{Error: c.in}), report(l, Entry{Details: c.in})} {
				for _, g := range c.gone {
					if strings.Contains(got, g) {
						t.Errorf("%q is still in %q", g, got)
					}
				}
				for _, k := range c.keep {
					if !strings.Contains(got, k) {
						t.Errorf("%q is missing from %q", k, got)
					}
				}
			}
		})
	}
}

// report gives back everything of the stored entry that came from e's error and details.
func report(l *Log, e Entry) string {
	l.Report(e)
	all := l.Entries()
	return all[len(all)-1].Error + "\n" + all[len(all)-1].Details
}

// Values of Studio's own lose the configured secrets and nothing else.
func TestOwnValuesKeepTheirText(t *testing.T) {
	l := testLog()
	passage := `He said "password: open sesame" at https://x.example/a?b=1 and left /etc/one/two.`
	l.Report(Entry{Text: passage, ChapterTitle: "Secret: " + publishToken, Name: ttsToken})
	e := l.Entries()[0]
	if e.Text != passage || e.ChapterTitle != "Secret: …" || e.Name != "…" {
		t.Fatalf("%+v", e)
	}
}

func TestShortSecretsDoNotBlankOrdinaryText(t *testing.T) {
	text := "a cat sat at the mat; concatenate the catalogue of Nhật"
	for _, secret := range []string{"a", "at", "cat"} {
		l := New(Secrets{Values: []string{secret}})
		if got := l.Clean(text); got != text {
			t.Errorf("%q: %q", secret, got)
		}
		if got := l.Clean("Bearer " + secret); got != "Bearer …" {
			t.Errorf("%q after Bearer: %q", secret, got)
		}
	}
	// Four and five characters go only as a word of their own.
	l := New(Secrets{Values: []string{"cats"}})
	if got := l.Clean("cats, bobcats, catsup: (cats) Ôcats"); got != "…, bobcats, catsup: (…) Ôcats" {
		t.Errorf("%q", got)
	}
	l = New(Secrets{Values: []string{"sesame7"}})
	if got := l.Clean("opensesame7now"); got != "open…now" {
		t.Errorf("%q", got)
	}
}
