// Package pairing is how Hosting connects a Studio (ADR-0010): the short code an Admin creates and the token
// the Studio gets for it. Only Hosting uses it.
package pairing

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"io"
	"math/big"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	// CodeLifetime is how long a Pairing Code works.
	CodeLifetime = 5 * time.Minute
	// maxWrong is the wrong try that cancels a code.
	maxWrong = 5
	// codeAlphabet has no 0, O, 1, I or L, which look alike.
	codeAlphabet = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"
	codeLength   = 8
)

// The states of the code.
const (
	CodeNone      = "none"
	CodeActive    = "active"
	CodeUsed      = "used"
	CodeExpired   = "expired"
	CodeCancelled = "cancelled" // by wrong tries
)

// CodeState is what is known about the newest code. It never holds the code.
type CodeState struct {
	// ID tells codes apart, so that a page sees that its own was replaced or forgotten. It is random: a number
	// would start again with Hosting. It is empty before the first code.
	ID          string `json:"id"`
	State       string `json:"state"`
	SecondsLeft int    `json:"secondsLeft"`
}

// Codes holds the one Pairing Code, in memory only: a restart cancels it.
type Codes struct {
	now  func() time.Time
	rand io.Reader

	mu      sync.Mutex
	id      string
	digest  [sha256.Size]byte
	by      string
	expires time.Time
	wrong   int
	state   string
}

// NewCodes returns an empty holder. A nil now is time.Now.
func NewCodes(now func() time.Time) *Codes {
	if now == nil {
		now = time.Now
	}
	return &Codes{now: now, rand: rand.Reader, state: CodeNone}
}

// Create replaces whatever code there is with a new one, for the Admin named by, and returns it written for
// a person: "ABCD-EFGH".
func (c *Codes) Create(by string) (string, CodeState, error) {
	var code strings.Builder
	size := big.NewInt(int64(len(codeAlphabet)))
	for range codeLength {
		n, err := rand.Int(c.rand, size)
		if err != nil {
			return "", CodeState{}, fmt.Errorf("random source: %w", err)
		}
		code.WriteByte(codeAlphabet[n.Int64()])
	}
	plain := code.String()
	id := make([]byte, 8)
	if _, err := io.ReadFull(c.rand, id); err != nil {
		return "", CodeState{}, fmt.Errorf("random source: %w", err)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.id = hex.EncodeToString(id)
	c.digest = sha256.Sum256([]byte(plain))
	c.by, c.expires, c.wrong, c.state = by, c.now().Add(CodeLifetime), 0, CodeActive
	return plain[:codeLength/2] + "-" + plain[codeLength/2:], c.snapshot(), nil
}

// State is the state of the newest code.
func (c *Codes) State() CodeState {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.snapshot()
}

func (c *Codes) snapshot() CodeState {
	s := CodeState{ID: c.id, State: c.state}
	if s.State != CodeActive {
		return s
	}
	left := c.expires.Sub(c.now())
	if left <= 0 {
		c.state, s.State = CodeExpired, CodeExpired
		return s
	}
	s.SecondsLeft = int((left + time.Second - 1) / time.Second)
	return s
}

// Redeem uses the code up when typed is it, and returns who created it. Anything else is a wrong try, and the
// fifth one cancels the code. Case, spaces and dashes do not matter.
func (c *Codes) Redeem(typed string) (by string, ok bool) {
	digest := sha256.Sum256([]byte(normalize(typed)))
	c.mu.Lock()
	defer c.mu.Unlock()
	// Compared even without an active code, so that the time taken says less.
	match := subtle.ConstantTimeCompare(digest[:], c.digest[:]) == 1
	if c.snapshot().State != CodeActive {
		return "", false
	}
	if !match {
		if c.wrong++; c.wrong >= maxWrong {
			c.state = CodeCancelled
		}
		return "", false
	}
	c.state = CodeUsed
	return c.by, true
}

func normalize(typed string) string {
	return strings.ToUpper(strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || unicode.Is(unicode.Pd, r) {
			return -1
		}
		return r
	}, typed))
}
