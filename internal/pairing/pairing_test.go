package pairing

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/iotest"
	"time"

	_ "modernc.org/sqlite"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time          { return c.t }
func (c *clock) advance(d time.Duration) { c.t = c.t.Add(d) }

func newClock() *clock { return &clock{t: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)} }

var written = regexp.MustCompile(`^[ABCDEFGHJKMNPQRSTUVWXYZ2-9]{4}-[ABCDEFGHJKMNPQRSTUVWXYZ2-9]{4}$`)

func create(t *testing.T, c *Codes) string {
	t.Helper()
	code, state, err := c.Create("Ann")
	if err != nil || state.State != CodeActive || state.SecondsLeft != 300 {
		t.Fatalf("create = %v %+v", err, state)
	}
	return code
}

func TestCodeShapeAndSource(t *testing.T) {
	c := NewCodes(nil)
	seen := map[string]bool{}
	for range 200 {
		code := create(t, c)
		if !written.MatchString(code) || strings.ContainsAny(code, "0O1IL") {
			t.Fatalf("code %q", code)
		}
		seen[code] = true
	}
	if len(seen) != 200 {
		t.Fatalf("codes repeat: %d", len(seen))
	}
	if NewCodes(nil).rand == nil {
		t.Fatal("no random source")
	}
	c.rand = iotest.ErrReader(errors.New("broken"))
	if _, _, err := c.Create("Ann"); err == nil {
		t.Fatal("a code without a random source")
	}
}

func TestCodeWorksOnceForFiveMinutes(t *testing.T) {
	clk := newClock()
	c := NewCodes(clk.now)
	if c.State().State != CodeNone {
		t.Fatal("a code before one was made")
	}
	if _, ok := c.Redeem(""); ok {
		t.Fatal("redeemed nothing")
	}

	code := create(t, c)
	clk.advance(4*time.Minute + 59*time.Second)
	typed := " " + strings.ToLower(strings.Replace(code, "-", " – ", 1)) + " "
	if by, ok := c.Redeem(typed); !ok || by != "Ann" {
		t.Fatalf("at 4:59 %q = %v %q", typed, ok, by)
	}
	if _, ok := c.Redeem(code); ok {
		t.Fatal("used twice")
	}
	if c.State().State != CodeUsed {
		t.Fatal(c.State())
	}

	code = create(t, c)
	clk.advance(5*time.Minute + time.Second)
	if _, ok := c.Redeem(code); ok || c.State().State != CodeExpired {
		t.Fatalf("at 5:01 %v %+v", ok, c.State())
	}
	code = create(t, c)
	clk.advance(CodeLifetime)
	if _, ok := c.Redeem(code); ok {
		t.Fatal("at 5:00 exactly")
	}
}

func TestANewCodeReplacesTheOldOne(t *testing.T) {
	c := NewCodes(nil)
	old := create(t, c)
	first := c.State().ID
	fresh := create(t, c)
	if c.State().ID == first {
		t.Fatal("same id")
	}
	if _, ok := c.Redeem(old); ok {
		t.Fatal("the replaced code works")
	}
	if _, ok := c.Redeem(fresh); !ok {
		t.Fatal("the new code does not work")
	}
	// A restart is a new holder: the code is gone, and no later code has the id of an earlier one.
	restarted := NewCodes(nil)
	if restarted.State().ID != "" {
		t.Fatal("an id before the first code")
	}
	create(t, restarted)
	if restarted.State().ID == first {
		t.Fatal("the ids start again after a restart")
	}
	code := create(t, c)
	if _, ok := NewCodes(nil).Redeem(code); ok {
		t.Fatal("a code survived a restart")
	}
}

func TestTheFifthWrongTryCancels(t *testing.T) {
	c := NewCodes(nil)
	code := create(t, c)
	for i := range 4 {
		if _, ok := c.Redeem("AAAA-AAAA"); ok || c.State().State != CodeActive {
			t.Fatalf("try %d: %v %+v", i+1, ok, c.State())
		}
	}
	if _, ok := c.Redeem(code); !ok {
		t.Fatal("the right code after four wrong tries")
	}
	code = create(t, c)
	for range 5 {
		c.Redeem("AAAA-AAAA")
	}
	if _, ok := c.Redeem(code); ok || c.State().State != CodeCancelled {
		t.Fatalf("after five: %v %+v", ok, c.State())
	}
}

func TestTwoTriesAtTheSameMomentHaveOneWinner(t *testing.T) {
	c := NewCodes(nil)
	for range 100 {
		code := create(t, c)
		var won atomic.Int32
		var wg sync.WaitGroup
		start := make(chan struct{})
		for range 2 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				if _, ok := c.Redeem(code); ok {
					won.Add(1)
				}
			}()
		}
		close(start)
		wg.Wait()
		if won.Load() != 1 {
			t.Fatalf("%d winners", won.Load())
		}
	}
}

func openDB(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestTokensExpireNinetyDaysAfterTheLastUse(t *testing.T) {
	ctx, clk := context.Background(), newClock()
	store, err := NewStore(openDB(t, filepath.Join(t.TempDir(), "app.db")), clk.now)
	if err != nil {
		t.Fatal(err)
	}
	token, err := store.Issue(ctx, "  Mac\x00 mini‮  ", "Ann")
	if err != nil || len(token) < 43 { // 32 bytes
		t.Fatalf("%v %d", err, len(token))
	}
	day := 24 * time.Hour
	clk.advance(89 * day)
	until, err := store.Use(ctx, token)
	if err != nil || !until.Equal(clk.now().Add(90*day)) {
		t.Fatalf("day 89: %v %v", err, until)
	}
	// Within the hour the time is not written again.
	clk.advance(30 * time.Minute)
	if again, _ := store.Use(ctx, token); !again.Equal(until) {
		t.Fatalf("written within the hour: %v", again)
	}
	clk.advance(30 * time.Minute)
	if again, _ := store.Use(ctx, token); !again.Equal(until.Add(time.Hour)) {
		t.Fatalf("not written after an hour: %v", again)
	}
	list, err := store.List(ctx)
	if err != nil || len(list) != 1 || list[0].Name != "Mac mini" || list[0].CreatedBy != "Ann" || list[0].Expired {
		t.Fatalf("%v %+v", err, list)
	}
	clk.advance(91 * day)
	if _, err := store.Use(ctx, token); !errors.Is(err, ErrUnknown) {
		t.Fatalf("day 91: %v", err)
	}
	if list, _ := store.List(ctx); !list[0].Expired {
		t.Fatal("not marked as expired")
	}
	if ok, err := store.Revoke(ctx, list[0].ID); !ok || err != nil {
		t.Fatalf("remove expired: %v %v", ok, err)
	}
	if ok, _ := store.Revoke(ctx, list[0].ID); ok {
		t.Fatal("removed twice")
	}
}

func TestRevokedTokensAndNoTokenInTheDatabase(t *testing.T) {
	ctx, dir := context.Background(), t.TempDir()
	db := openDB(t, filepath.Join(dir, "app.db"))
	store, err := NewStore(db, nil)
	if err != nil {
		t.Fatal(err)
	}
	one, _ := store.Issue(ctx, "one", "Ann")
	two, _ := store.Issue(ctx, "two", "Ann")
	if one == two {
		t.Fatal("same token")
	}
	if ok, err := store.RevokeToken(ctx, one); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if _, err := store.Use(ctx, one); !errors.Is(err, ErrUnknown) {
		t.Fatalf("revoked: %v", err)
	}
	if _, err := store.Use(ctx, two); err != nil {
		t.Fatalf("the other one: %v", err)
	}
	for _, bad := range []string{"", "nope", two + "x"} {
		if _, err := store.Use(ctx, bad); !errors.Is(err, ErrUnknown) {
			t.Fatalf("%q: %v", bad, err)
		}
	}
	_ = db.Close()
	files, _ := os.ReadDir(dir)
	for _, f := range files {
		data, err := os.ReadFile(filepath.Join(dir, f.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(data, []byte(one)) || bytes.Contains(data, []byte(two)) {
			t.Fatalf("%s holds a token", f.Name())
		}
	}
	if _, err := store.Use(ctx, two); err == nil || errors.Is(err, ErrUnknown) {
		t.Fatalf("a closed database must not look like a refused token: %v", err)
	}
	if _, err := store.List(ctx); err == nil {
		t.Fatal("list on a closed database")
	}
	if _, err := store.Issue(ctx, "x", "y"); err == nil {
		t.Fatal("issue on a closed database")
	}
	if _, err := store.Revoke(ctx, "x"); err == nil {
		t.Fatal("revoke on a closed database")
	}
	if _, err := NewStore(db, nil); err == nil {
		t.Fatal("open on a closed database")
	}
}

func TestCleanName(t *testing.T) {
	if CleanName(" \n ") != "Studio" || len([]rune(CleanName(strings.Repeat("ạ", 200)))) != maxName {
		t.Fatal(CleanName(" \n "))
	}
}
