package library

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

// sizes returns the bytes of the audio of p and of the rest, each blob once.
func sizes(p pkg) (audio, rest int64) {
	seen := map[string]bool{}
	for _, f := range p.files {
		if seen[f.SHA256] {
			continue
		}
		seen[f.SHA256] = true
		if audioRe.MatchString(f.Path) {
			audio += f.Size
		} else {
			rest += f.Size
		}
	}
	return audio, rest
}

func limited(t *testing.T, main, nas int64) twoStorages {
	t.Helper()
	two := newTwo(t)
	two.label, two.mainLimit, two.nasLimit = "Cloud", main, nas
	two.restart(t)
	return two
}

func full(t *testing.T, err error, storage string) {
	t.Helper()
	var se *StorageError
	if !errors.Is(err, ErrStorageFull) || !errors.As(err, &se) || se.Storage != storage {
		t.Fatalf("err = %v, want %q full", err, storage)
	}
}

const otherID = "bbbbbbbbbbbb"

func TestPlanThatExactlyFitsAndOneByteOver(t *testing.T) {
	p := withMD5(newPkg("T", strings.Repeat("a", 900), strings.Repeat("b", 600)))
	audio, rest := sizes(p)
	for name, tc := range map[string]struct {
		main, nas int64
		storage   string
		full      string
		message   string
	}{
		"main exactly":    {audio + rest, 0, "", "", ""},
		"main one over":   {audio + rest - 1, 0, "", "Cloud", `storage "Cloud" is full: this publish needs 1.6 kB and 1.5 kB is free`},
		"both exactly":    {rest, audio, "nas", "", ""},
		"audio one over":  {rest, audio - 1, "nas", "nas", `storage "nas" is full: this publish needs 1.5 kB and 1.4 kB is free`},
		"text one over":   {rest - 1, audio, "nas", "Cloud", ""},
		"small audio":     {0, 10, "nas", "nas", `storage "nas" is full: this publish needs 1.5 kB and 10 B is free`},
		"no limit at all": {0, 0, "nas", "", ""},
	} {
		two := limited(t, tc.main, tc.nas)
		plan, err := two.s.Plan(bookID, p.files, false, tc.storage)
		if tc.full == "" {
			if err != nil || len(plan.Need) != len(p.files) {
				t.Fatalf("%s: %d %v", name, len(plan.Need), err)
			}
			continue
		}
		full(t, err, tc.full)
		if tc.message != "" && err.Error() != tc.message {
			t.Fatalf("%s: %q", name, err)
		}
		if len(plan.Uploads) != 0 {
			t.Fatalf("%s: no upload URL may be given out", name)
		}
	}
}

func TestBlobsAlreadyThereNeedNoRoom(t *testing.T) {
	p := withMD5(newPkg("T", strings.Repeat("a", 900), strings.Repeat("b", 600)))
	audio, rest := sizes(p)
	two := limited(t, 0, audio+5)
	two.publish(t, p, false, "nas")

	// A new title and one small new audio file: only that has to fit.
	next := withMD5(newPkg("T2", strings.Repeat("a", 900), "12345"))
	two.publish(t, p, true, "nas") // nothing to send
	if _, err := two.s.Plan(bookID, next.files, true, ""); err != nil {
		t.Fatalf("five bytes fit: %v", err)
	}
	_, err := two.s.Plan(bookID, withMD5(newPkg("T3", strings.Repeat("a", 900), "123456")).files, true, "")
	full(t, err, "nas")

	// A limit that was lowered below what is there refuses only what adds to it.
	two.nasLimit, two.mainLimit = 1, rest
	two.restart(t)
	if _, err := two.s.Plan(bookID, p.files, true, ""); err != nil {
		t.Fatalf("nothing to send: %v", err)
	}
	_, err = two.s.Plan(bookID, next.files, true, "")
	full(t, err, "nas")
	if err.Error() != `storage "nas" is full: this publish needs 5 B and 0 B is free` {
		t.Fatal(err)
	}
}

func TestRunningPlansCountAsUsed(t *testing.T) {
	a := withMD5(newPkg("A", strings.Repeat("a", 500), "a-second"))
	b := withMD5(newPkg("B", strings.Repeat("c", 500), "b-second"))
	aBytes, _ := sizes(a)
	bBytes, _ := sizes(b)
	two := limited(t, 0, aBytes+bBytes-1)
	planA, err := two.s.Plan(bookID, a.files, false, "nas")
	if err != nil {
		t.Fatal(err)
	}
	_, err = two.s.Plan(otherID, b.files, false, "nas")
	full(t, err, "nas")
	// The same Book again does not count against itself.
	if _, err := two.s.Plan(bookID, a.files, false, "nas"); err != nil {
		t.Fatal(err)
	}
	// What has arrived is counted once, from the listing.
	two.upload(t, a, planA, two.nas)
	two.nasLimit = aBytes + bBytes
	two.restart(t)
	if _, err := two.s.Plan(bookID, a.files, false, "nas"); err != nil {
		t.Fatal(err)
	}
	if _, err := two.s.Plan(otherID, b.files, false, "nas"); err != nil {
		t.Fatalf("exactly full: %v", err)
	}
	// An expired plan needs nothing any more.
	two = limited(t, 0, aBytes+bBytes-1)
	if _, err := two.s.Plan(bookID, a.files, false, "nas"); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(planTTL + time.Minute)
	two.s.now = func() time.Time { return later }
	if _, err := two.s.Plan(otherID, b.files, false, "nas"); err != nil {
		t.Fatal(err)
	}
}

func TestRefusedPlanReservesNothing(t *testing.T) {
	big := withMD5(newPkg("A", strings.Repeat("a", 800), "a-second"))
	small := withMD5(newPkg("B", strings.Repeat("c", 100), "b-second"))
	smallBytes, _ := sizes(small)
	two := limited(t, 0, smallBytes)
	_, err := two.s.Plan(bookID, big.files, false, "nas")
	full(t, err, "nas")
	if _, err := two.s.Plan(otherID, small.files, false, "nas"); err != nil {
		t.Fatal(err)
	}
}

func TestSharedBlobCountsOncePerStorage(t *testing.T) {
	shared := strings.Repeat("s", 500)
	a := withMD5(newPkg("A", shared, "only-a"))
	b := withMD5(newPkg("B", shared, "only-b"))
	c := withMD5(newPkg("C", shared, "only-c"))
	two := limited(t, 0, int64(len(shared)+len("only-a")+len("only-b")+len("only-c")))
	for id, p := range map[string]pkg{bookID: a, otherID: b, "cccccccccccc": c} {
		if _, err := two.s.Plan(id, p.files, false, "nas"); err != nil {
			t.Fatal(err)
		}
	}
	// What is on its way to one Storage takes no room in another, the same content included.
	audio, rest := sizes(b)
	two = limited(t, audio+rest, int64(len(shared)+len("only-a")))
	if _, err := two.s.Plan(bookID, a.files, false, "nas"); err != nil {
		t.Fatal(err)
	}
	if _, err := two.s.Plan(otherID, b.files, false, ""); err != nil {
		t.Fatalf("exactly full: %v", err)
	}
	_, err := two.s.Plan("cccccccccccc", c.files, false, "")
	full(t, err, "Cloud")
}

func TestTwoPlansAtOnceDoNotBothFit(t *testing.T) {
	a := withMD5(newPkg("A", strings.Repeat("a", 500), "a-second"))
	b := withMD5(newPkg("B", strings.Repeat("c", 500), "b-second"))
	aBytes, _ := sizes(a)
	bBytes, _ := sizes(b)
	for range 20 {
		two := limited(t, 0, aBytes+bBytes-1)
		two.publish(t, withMD5(newPkg("seed", "x", "y")), false, "nas")
		if err := two.s.Delete(bookID); err != nil {
			t.Fatal(err)
		}
		for k := range two.nas.objs {
			if strings.HasPrefix(k, blobPrefix) {
				delete(two.nas.objs, k)
			}
		}
		var wg sync.WaitGroup
		errs := make([]error, 2)
		for i, p := range []pkg{a, b} {
			wg.Go(func() { _, errs[i] = two.s.Plan([]string{bookID, otherID}[i], p.files, false, "nas") })
		}
		wg.Wait()
		if (errs[0] == nil) == (errs[1] == nil) {
			t.Fatalf("exactly one must fit: %v / %v", errs[0], errs[1])
		}
		if err := two.s.GC(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
}

func TestMainStorageLabel(t *testing.T) {
	p := withMD5(newPkg("T", "a1", "a2"))
	two := limited(t, 0, 0)
	two.publish(t, p, false, "")
	if _, err := two.s.Plan(bookID, p.files, true, "nas"); err == nil || !strings.Contains(err.Error(), `"Cloud"`) {
		t.Fatal(err)
	}
	two.label = ""
	two.restart(t)
	if two.s.main.getLabel() != "main" {
		t.Fatal("the default label is main")
	}
}

func TestBytesText(t *testing.T) {
	for _, tc := range []struct {
		n    int64
		up   bool
		want string
	}{
		{999, true, "999 B"}, {1000, false, "1.0 kB"}, {1001, true, "1.1 kB"}, {1099, false, "1.0 kB"},
		{2_500_000, true, "2.5 MB"}, {19_999_999_999, false, "19.9 GB"}, {19_999_999_999, true, "20.0 GB"},
	} {
		if got := bytesText(tc.n, tc.up); got != tc.want {
			t.Errorf("%d: %q, want %q", tc.n, got, tc.want)
		}
	}
}
