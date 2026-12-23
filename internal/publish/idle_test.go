package publish

import (
	"errors"
	"testing"
)

// While a change runs no publish can start, and while one of the Book runs no change does.
func TestWhileIdle(t *testing.T) {
	m := &Manager{}
	ran := false
	if err := m.WhileIdle("a", func() error {
		ran = true
		if m.mu.TryLock() {
			m.mu.Unlock()
			return errors.New("the manager is not held")
		}
		return nil
	}); err != nil || !ran {
		t.Fatal(err)
	}
	m.job = &Job{BookID: "a", State: JobRunning}
	if err := m.WhileIdle("a", func() error { t.Fatal("ran beside a publish"); return nil }); !errors.Is(err, ErrBusy) {
		t.Fatalf("while publishing: %v", err)
	}
	for _, other := range []*Job{{BookID: "b", State: JobRunning}, {BookID: "a", State: JobDone}} {
		m.job = other
		if err := m.WhileIdle("a", func() error { return nil }); err != nil {
			t.Fatalf("%+v: %v", other, err)
		}
	}
}
