package secretbox

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testKey(t *testing.T) []byte {
	t.Helper()
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		t.Fatal(err)
	}
	return k
}

func envMap(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestSealAndOpenRoundTrip(t *testing.T) {
	b, err := New(testKey(t))
	if err != nil {
		t.Fatal(err)
	}
	s1, err := b.Seal("nas", "secretKey", "super-secret-value")
	if err != nil {
		t.Fatal(err)
	}
	s2, err := b.Seal("nas", "secretKey", "super-secret-value")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(s1, s2) {
		t.Fatal("expected distinct random nonces for identical plaintexts")
	}
	if bytes.Contains(s1, []byte("super-secret-value")) {
		t.Fatal("ciphertext must not contain plaintext")
	}
	got, err := b.Open("nas", "secretKey", s1)
	if err != nil || got != "super-secret-value" {
		t.Fatalf("Open = %q, %v", got, err)
	}
}

func TestOpenRejectsWrongRowOrField(t *testing.T) {
	b, err := New(testKey(t))
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := b.Seal("ab", "c", "value")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ storage, field string }{
		{"other", "c"},
		{"ab", "other"},
		{"a", "bc"},
	} {
		if _, err := b.Open(tc.storage, tc.field, sealed); !errors.Is(err, ErrDamaged) {
			t.Errorf("Open(%q, %q) = %v, want ErrDamaged", tc.storage, tc.field, err)
		}
	}
}

func TestOpenDistinguishesWrongKeyFromDamagedData(t *testing.T) {
	b1, err := New(testKey(t))
	if err != nil {
		t.Fatal(err)
	}
	b2, err := New(testKey(t))
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := b1.Seal("main", "accessKey", "AKIAEXAMPLE")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b2.Open("main", "accessKey", sealed); !errors.Is(err, ErrWrongKey) {
		t.Fatalf("wrong key: got %v, want ErrWrongKey", err)
	}

	corrupt := append([]byte(nil), sealed...)
	corrupt[len(corrupt)-1] ^= 0x01
	if _, err := b1.Open("main", "accessKey", corrupt); !errors.Is(err, ErrDamaged) {
		t.Fatalf("corrupt tail: got %v, want ErrDamaged", err)
	}

	badVer := append([]byte(nil), sealed...)
	badVer[0] = 99
	if _, err := b1.Open("main", "accessKey", badVer); !errors.Is(err, ErrDamaged) {
		t.Fatalf("bad version: got %v, want ErrDamaged", err)
	}

	if _, err := b1.Open("main", "accessKey", sealed[:5]); !errors.Is(err, ErrDamaged) {
		t.Fatalf("truncated: got %v, want ErrDamaged", err)
	}
}

func TestNewRejectsWrongLength(t *testing.T) {
	for _, n := range []int{0, 16, 31, 33} {
		if _, err := New(make([]byte, n)); err == nil {
			t.Errorf("len %d: expected error", n)
		}
	}
}

func TestLoadKeyFromEnv(t *testing.T) {
	if b, err := LoadKey(envMap(nil)); err != nil || b != nil {
		t.Fatalf("unset: got %v, %v", b, err)
	}
	raw := testKey(t)
	enc := base64.StdEncoding.EncodeToString(raw)
	b, err := LoadKey(envMap(map[string]string{MasterKeyEnv: "  " + enc + "\n"}))
	if err != nil || b == nil {
		t.Fatalf("valid env: %v, %v", b, err)
	}
	sealed, err := b.Seal("main", "k", "v")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := b.Open("main", "k", sealed); err != nil || got != "v" {
		t.Fatalf("round trip: %q, %v", got, err)
	}

	badSecret := "not-valid-base64!!!"
	if _, err := LoadKey(envMap(map[string]string{MasterKeyEnv: badSecret})); err == nil || strings.Contains(err.Error(), badSecret) {
		t.Fatalf("bad base64 err = %v", err)
	}
	short := base64.StdEncoding.EncodeToString(make([]byte, 16))
	if _, err := LoadKey(envMap(map[string]string{MasterKeyEnv: short})); err == nil || strings.Contains(err.Error(), short) {
		t.Fatalf("short key err = %v", err)
	}
}

func TestLoadKeyRejectsBothSources(t *testing.T) {
	enc := base64.StdEncoding.EncodeToString(testKey(t))
	if _, err := LoadKey(envMap(map[string]string{
		MasterKeyEnv:     enc,
		MasterKeyFileEnv: "/some/path",
	})); err == nil {
		t.Fatal("expected error when both env vars are set")
	}
}

func TestLoadKeyFromFile(t *testing.T) {
	dir := t.TempDir()
	enc := base64.StdEncoding.EncodeToString(testKey(t))

	for _, perm := range []os.FileMode{0o600, 0o400} {
		p := filepath.Join(dir, "key-ok")
		_ = os.Remove(p)
		if err := os.WriteFile(p, []byte(enc+"\n"), perm); err != nil {
			t.Fatal(err)
		}
		b, err := LoadKey(envMap(map[string]string{MasterKeyFileEnv: p}))
		if err != nil || b == nil {
			t.Fatalf("perm %o: got %v, %v", perm, b, err)
		}
	}

	for _, perm := range []os.FileMode{0o640, 0o644, 0o604, 0o620} {
		p := filepath.Join(dir, "key-bad")
		_ = os.Remove(p)
		if err := os.WriteFile(p, []byte(enc+"\n"), perm); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(p, perm); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadKey(envMap(map[string]string{MasterKeyFileEnv: p})); err == nil || !strings.Contains(err.Error(), "group or others") {
			t.Errorf("perm %o: got %v, want permission error", perm, err)
		}
	}

	if _, err := LoadKey(envMap(map[string]string{MasterKeyFileEnv: filepath.Join(dir, "missing")})); err == nil {
		t.Fatal("missing file: expected error")
	}
	if _, err := LoadKey(envMap(map[string]string{MasterKeyFileEnv: dir})); err == nil {
		t.Fatal("directory: expected error")
	}
	bigFile := filepath.Join(dir, "big")
	if err := os.WriteFile(bigFile, bytes.Repeat([]byte("a"), maxKeyFileSz+10), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadKey(envMap(map[string]string{MasterKeyFileEnv: bigFile})); err == nil {
		t.Fatal("oversized file: expected error")
	}
}
