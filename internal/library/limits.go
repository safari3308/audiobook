package library

// A Storage can have a limit on the bytes of its blobs (spec 037, FR-8), because S3 has no call for free space.

import (
	"errors"
	"fmt"
)

// ErrStorageFull says that a publish does not fit the limit of a Storage. The error that wraps it is a
// *StorageError.
var ErrStorageFull = errors.New("storage full")

// WithMainStorage sets the name of the Main Storage that people see, and the bytes it may hold; 0 is no limit.
func WithMainStorage(label string, limit int64) S3Option {
	return func(s *S3Store) {
		if label != "" {
			s.main.label = label
		}
		s.main.limit = limit
	}
}

// wantedBlobs are the blobs a plan asks to be sent to each bucket, with their sizes.
type wantedBlobs map[*bucket]map[string]int64

// reserve refuses a plan that does not fit, and otherwise counts what it still has to send as used for the
// plans after it. have is what the buckets held when the plan looked. A blob that several plans still have to
// send to a bucket counts once.
func (s *S3Store) reserve(id string, buckets []*bucket, want wantedBlobs, have map[*bucket]map[string]ObjectInfo) error {
	s.op.Lock()
	defer s.op.Unlock()
	for _, b := range buckets {
		if b.limit == 0 || len(want[b]) == 0 {
			continue
		}
		if err := s.fits(b, have[b], id, want[b], "this publish"); err != nil {
			return err
		}
	}
	if p, ok := s.plans[id]; ok {
		p.sending = want
		s.plans[id] = p
	}
	return nil
}

// fits refuses to send want to b, which holds have, when the limit of b does not allow it. skip is the Book whose
// plan this replaces, and what names who needs the space. The caller holds op.
func (s *S3Store) fits(b *bucket, have map[string]ObjectInfo, skip string, want map[string]int64, what string) error {
	if b.limit == 0 || len(want) == 0 {
		return nil
	}
	var needed, used int64
	for _, size := range want {
		needed += size
	}
	for sha, o := range have {
		if _, again := want[sha]; !again { // sent again, it replaces what is there
			used += o.Size
		}
	}
	used += s.unsent(b, have, skip, want)
	if free := b.limit - used; needed > free {
		return &StorageError{Storage: b.label, kind: ErrStorageFull,
			reason: fmt.Sprintf("is full: %s needs %s and %s is free", what, bytesText(needed, true), bytesText(max(free, 0), false))}
	}
	return nil
}

// unsent is how many bytes running plans, other than the one of skip, and running moves still have to send to b,
// which holds have.
// A blob counts once, and not at all when mine has it. The caller holds op.
func (s *S3Store) unsent(b *bucket, have map[string]ObjectInfo, skip string, mine map[string]int64) int64 {
	var total int64
	counted := map[string]bool{}
	var running []wantedBlobs
	for id, p := range s.plans {
		if id != skip && s.now().Before(p.expires) {
			running = append(running, p.sending)
		}
	}
	for p := range s.holds {
		running = append(running, p.sending)
	}
	for _, sending := range running {
		for sha, size := range sending[b] {
			_, wanted := mine[sha]
			o, there := have[sha]
			if wanted || counted[sha] || (there && o.Size == size) {
				continue
			}
			counted[sha] = true
			total += size
		}
	}
	return total
}

// bytesText writes n in decimal units with one decimal. up rounds what is needed up and what is free down, so
// that a refusal never shows two equal numbers the wrong way round.
func bytesText(n int64, up bool) string {
	unit, name := int64(1_000_000_000), "GB"
	switch {
	case n < 1000:
		return fmt.Sprintf("%d B", n)
	case n < 1_000_000:
		unit, name = 1000, "kB"
	case n < 1_000_000_000:
		unit, name = 1_000_000, "MB"
	}
	tenth := unit / 10
	tenths := n / tenth
	if up && n%tenth != 0 {
		tenths++
	}
	return fmt.Sprintf("%d.%d %s", tenths/10, tenths%10, name)
}
