package activity

import (
	"strings"
	"sync"
	"testing"
)

func TestAddSecretCleansWhatIsReportedAfterwards(t *testing.T) {
	const old, added = "old-secret-value", "new-token-value-123"
	l := New(Secrets{Values: []string{old}})
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() { // reports run while the secret is added
			defer wg.Done()
			l.Report(Entry{Kind: "k", Name: "x"})
		}()
	}
	l.AddSecret(added)
	l.AddSecret("")
	wg.Wait()
	l.Report(Entry{Kind: "k", Name: added, Error: "refused " + added + " and " + old})
	got := l.Entries()
	last := got[len(got)-1]
	if text := last.Name + last.Error + last.Details + l.Clean(added+old); strings.Contains(text, added) || strings.Contains(text, old) {
		t.Fatalf("a secret is shown: %q", text)
	}
	var none *Log
	none.AddSecret(added)
}
