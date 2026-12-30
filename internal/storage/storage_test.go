package storage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestCheckError(t *testing.T) {
	err := &CheckError{Step: CheckStepWrite, Err: ErrAccessDenied}
	if !errors.Is(err, ErrAccessDenied) {
		t.Fatalf("expected errors.Is(err, ErrAccessDenied)")
	}
	if got := err.Error(); !strings.Contains(got, CheckStepWrite) || !strings.Contains(got, ErrAccessDenied.Error()) {
		t.Fatalf("unexpected error string: %q", got)
	}
}

func TestRangeResolve(t *testing.T) {
	cases := []struct {
		name    string
		r       *Range
		size    int64
		start   int64
		length  int64
		wantErr error
	}{
		{name: "nil full empty", r: nil, size: 0, start: 0, length: 0},
		{name: "nil full non-empty", r: nil, size: 10, start: 0, length: 10},
		{name: "nil negative size", r: nil, size: -1, wantErr: ErrInvalidRange},
		{name: "single byte", r: &Range{Start: 0, End: 0}, size: 10, start: 0, length: 1},
		{name: "middle", r: &Range{Start: 2, End: 5}, size: 10, start: 2, length: 4},
		{name: "open end", r: &Range{Start: 6, End: -1}, size: 10, start: 6, length: 4},
		{name: "clamped end", r: &Range{Start: 6, End: 99}, size: 10, start: 6, length: 4},
		{name: "empty object open range", r: &Range{Start: 0, End: -1}, size: 0, wantErr: ErrInvalidRange},
		{name: "empty object zero byte", r: &Range{Start: 0, End: 0}, size: 0, wantErr: ErrInvalidRange},
		{name: "start at size", r: &Range{Start: 10, End: -1}, size: 10, wantErr: ErrInvalidRange},
		{name: "start past size", r: &Range{Start: 12, End: -1}, size: 10, wantErr: ErrInvalidRange},
		{name: "negative start", r: &Range{Start: -1, End: 4}, size: 10, wantErr: ErrInvalidRange},
		{name: "end before start", r: &Range{Start: 5, End: 3}, size: 10, wantErr: ErrInvalidRange},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			start, length, err := tc.r.Resolve(tc.size)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("Resolve err = %v, want %v", err, tc.wantErr)
			}
			if tc.wantErr == nil && (start != tc.start || length != tc.length) {
				t.Fatalf("Resolve = (%d, %d), want (%d, %d)", start, length, tc.start, tc.length)
			}
		})
	}
}

func TestValidKeyAndPrefix(t *testing.T) {
	validKeys := []string{"library.json", "blobs/abc", "books/b1/book.json", "a/b/c.m4a"}
	for _, k := range validKeys {
		if !ValidKey(k) {
			t.Errorf("ValidKey(%q) = false, want true", k)
		}
		if !ValidPrefix(k) {
			t.Errorf("ValidPrefix(%q) = false, want true", k)
		}
	}
	invalidKeys := []string{"", "/", "/abs", "dir/", "a//b", "a/./b", "a/../b", "..", ".", `a\b`, "a\x00b"}
	for _, k := range invalidKeys {
		if ValidKey(k) {
			t.Errorf("ValidKey(%q) = true, want false", k)
		}
	}
	validPrefixes := []string{"", "blobs/", "books/b1/", "library.json"}
	for _, p := range validPrefixes {
		if !ValidPrefix(p) {
			t.Errorf("ValidPrefix(%q) = false, want true", p)
		}
	}
	invalidPrefixes := []string{"/", "/blobs/", "blobs//", "../", "a/../", `a\`, "a\x00"}
	for _, p := range invalidPrefixes {
		if ValidPrefix(p) {
			t.Errorf("ValidPrefix(%q) = true, want false", p)
		}
	}
}

func TestValidSHA256(t *testing.T) {
	sum := sha256.Sum256([]byte("hello"))
	good := hex.EncodeToString(sum[:])
	if !ValidSHA256(good) {
		t.Fatalf("ValidSHA256(%q) = false", good)
	}
	bad := []string{"", "abc", strings.ToUpper(good), strings.Repeat("g", 64), good + "0"}
	for _, s := range bad {
		if ValidSHA256(s) {
			t.Errorf("ValidSHA256(%q) = true, want false", s)
		}
	}
}

type stubListDriver struct {
	Driver
	pages [][]Object
	err   error
}

func (s stubListDriver) List(_ context.Context, _ string, fn func([]Object) error) error {
	for _, p := range s.pages {
		if err := fn(p); err != nil {
			return err
		}
	}
	return s.err
}

func TestListAll(t *testing.T) {
	now := time.Now()
	d := stubListDriver{
		pages: [][]Object{
			{{Key: "a", Size: 1, LastModified: now}},
			{{Key: "b", Size: 2, LastModified: now}, {Key: "c", Size: 3, LastModified: now}},
		},
	}
	objs, err := ListAll(context.Background(), d, "")
	if err != nil {
		t.Fatalf("ListAll: %v", err)
	}
	if len(objs) != 3 || objs[0].Key != "a" || objs[2].Key != "c" {
		t.Fatalf("unexpected objects: %+v", objs)
	}

	dErr := stubListDriver{err: ErrUnavailable}
	if _, err := ListAll(context.Background(), dErr, ""); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("expected ErrUnavailable, got %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ListAll(ctx, d, ""); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func TestKindAndRegistry(t *testing.T) {
	reg := newRegistry()
	var gotCfg Config
	var gotEnv Env
	openFn := func(cfg Config, env Env) (Driver, error) {
		gotCfg, gotEnv = cfg, env
		return stubListDriver{}, nil
	}

	reg.register(Kind{
		ID: "s3test",
		Fields: []Field{
			{Name: "endpoint", Label: "Endpoint", Required: true, ClearsSecrets: true},
			{Name: "region", Label: "Region"},
			{Name: "secretKey", Label: "Secret key", Required: true, Secret: true},
		},
		Open: openFn,
	})
	reg.register(Kind{
		ID: "foldertest",
		Fields: []Field{
			{Name: "folder", Label: "Folder", Required: true},
		},
		Open: openFn,
	})

	list := reg.list()
	if len(list) != 2 || list[0].ID != "foldertest" || list[1].ID != "s3test" {
		t.Fatalf("unexpected sorted kinds: %+v", list)
	}
	// Mutating returned copy must not affect registry.
	list[1].Fields[0].Name = "mutated"
	k, ok := reg.lookup("s3test")
	if !ok {
		t.Fatalf("lookup s3test failed")
	}
	if k.Fields[0].Name != "endpoint" {
		t.Fatalf("registry state mutated: %+v", k.Fields)
	}
	if !k.HasSecrets() {
		t.Fatalf("s3test should report HasSecrets() = true")
	}
	if f, ok := k.Field("secretKey"); !ok || !f.Secret {
		t.Fatalf("Field(secretKey) = (%+v, %v)", f, ok)
	}
	if _, ok := k.Field("missing"); ok {
		t.Fatalf("Field(missing) unexpectedly found")
	}
	folder, ok := reg.lookup("foldertest")
	if !ok || folder.HasSecrets() {
		t.Fatalf("foldertest should report HasSecrets() = false")
	}
	if _, ok := reg.lookup("unknown"); ok {
		t.Fatalf("unknown kind should not be found")
	}

	// Validation.
	if err := k.Validate(Config{"endpoint": " ", "secretKey": "x"}); err == nil {
		t.Fatalf("expected error for blank required non-secret field")
	}
	if err := k.Validate(Config{"endpoint": "https://s3.test", "secretKey": ""}); err == nil {
		t.Fatalf("expected error for empty required secret field")
	}
	if err := k.Validate(Config{"endpoint": "https://s3.test", "secretKey": "s", "bogus": "1"}); err == nil {
		t.Fatalf("expected error for unknown field")
	}
	// Secret with whitespace-only is allowed as non-empty.
	if _, err := reg.open("s3test", Config{"endpoint": "https://s3.test", "secretKey": " "}, Env{StorageRoot: "/root"}); err != nil {
		t.Fatalf("open s3test: %v", err)
	}
	if gotCfg["endpoint"] != "https://s3.test" || gotEnv.StorageRoot != "/root" {
		t.Fatalf("unexpected open args: cfg=%v env=%v", gotCfg, gotEnv)
	}
	if _, err := reg.open("nope", Config{}, Env{}); err == nil {
		t.Fatalf("expected error for unknown kind")
	}
	if _, err := reg.open("s3test", Config{}, Env{}); err == nil {
		t.Fatalf("expected validation error from open")
	}
}

func TestRegistryPanics(t *testing.T) {
	openFn := func(Config, Env) (Driver, error) { return stubListDriver{}, nil }
	cases := []struct {
		name string
		fn   func(*registry)
	}{
		{name: "empty id", fn: func(r *registry) { r.register(Kind{Open: openFn}) }},
		{name: "nil open", fn: func(r *registry) { r.register(Kind{ID: "x"}) }},
		{name: "empty field name", fn: func(r *registry) {
			r.register(Kind{ID: "x", Fields: []Field{{}}, Open: openFn})
		}},
		{name: "duplicate field", fn: func(r *registry) {
			r.register(Kind{ID: "x", Fields: []Field{{Name: "a"}, {Name: "a"}}, Open: openFn})
		}},
		{name: "duplicate id", fn: func(r *registry) {
			r.register(Kind{ID: "dup", Open: openFn})
			r.register(Kind{ID: "dup", Open: openFn})
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatalf("expected panic for %s", tc.name)
				}
			}()
			tc.fn(newRegistry())
		})
	}
}

func TestPackageRegistryHelpers(t *testing.T) {
	id := "pkg-registry-test-" + t.Name()
	Register(Kind{
		ID:     id,
		Fields: []Field{{Name: "dir", Required: true}},
		Open:   func(Config, Env) (Driver, error) { return stubListDriver{}, nil },
	})
	if _, ok := Lookup(id); !ok {
		t.Fatalf("Lookup(%q) failed", id)
	}
	found := false
	for _, k := range Kinds() {
		if k.ID == id {
			found = true
		}
	}
	if !found {
		t.Fatalf("Kinds() missing %q", id)
	}
	if _, err := Open(id, Config{"dir": "a"}, Env{}); err != nil {
		t.Fatalf("Open(%q): %v", id, err)
	}
}
