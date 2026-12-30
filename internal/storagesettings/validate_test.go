package storagesettings

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/safari3308/audiobook/internal/storage"
)

func TestValidateNameAndLabel(t *testing.T) {
	for _, good := range []string{"a", "nas", "disk1", "abcdefghijklmnopqrst"} {
		if err := ValidateName(good, false); err != nil {
			t.Errorf("valid name %q: %v", good, err)
		}
	}
	for _, bad := range []string{"", "Main", "1abc", "a-b", "a_b", "abcdefghijklmnopqrstu"} {
		if err := ValidateName(bad, false); !errors.Is(err, ErrInvalid) {
			t.Errorf("bad name %q: %v", bad, err)
		}
	}
	if err := ValidateName("main", false); !errors.Is(err, ErrInvalid) {
		t.Fatal("main must be reserved when not first")
	}
	if err := ValidateName("main", true); err != nil {
		t.Fatalf("main allowed when first: %v", err)
	}
	if _, err := ValidateLabel("  "); !errors.Is(err, ErrInvalid) {
		t.Fatal("blank label must fail")
	}
	if _, err := ValidateLabel(strings.Repeat("x", maxLabelLen+1)); !errors.Is(err, ErrInvalid) {
		t.Fatal("long label must fail")
	}
	if _, err := ValidateLabel("bad\nlabel"); !errors.Is(err, ErrInvalid) {
		t.Fatal("control char label must fail")
	}
	if got, err := ValidateLabel("  Cloud  "); err != nil || got != "Cloud" {
		t.Fatalf("got %q err=%v", got, err)
	}
}

func TestValidateNewAndDuplicatePlaces(t *testing.T) {
	root := t.TempDir()
	env := storage.Env{StorageRoot: root}
	box := testBox(t)

	// Secret kind requires master key.
	_, err := validateNew(Input{
		Name: "cloud", Label: "Cloud", Kind: "s3",
		Fields:  map[string]string{"endpoint": "s3.example.com", "region": "r", "bucket": "b"},
		Secrets: map[string]string{"accessKey": "a", "secretKey": "s"},
	}, true, nil, env, nil)
	if !errors.Is(err, ErrMasterKeyRequired) {
		t.Fatalf("missing key: %v", err)
	}

	// Folder kind needs no master key.
	_, err = validateNew(Input{
		Name: "local", Label: "Local", Kind: "folder",
		Fields: map[string]string{"folder": "books"},
	}, true, nil, env, nil)
	if err != nil {
		t.Fatalf("folder without key: %v", err)
	}

	// Passing a secret inside Fields is rejected.
	_, err = validateNew(Input{
		Name: "cloud", Label: "Cloud", Kind: "s3",
		Fields: map[string]string{"endpoint": "s3.example.com", "region": "r", "bucket": "b", "secretKey": "s"},
	}, true, nil, env, box)
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("secret in fields: %v", err)
	}

	// Duplicate S3 bucket (ignoring endpoint case and trailing dot).
	existing := []Record{
		{Name: "one", Kind: "s3", Fields: map[string]string{"endpoint": "S3.Example.com.", "region": "r", "bucket": "b1"}},
		{Name: "loc", Kind: "folder", Fields: map[string]string{"folder": "main"}},
	}
	_, err = validateNew(Input{
		Name: "two", Label: "Two", Kind: "s3",
		Fields:  map[string]string{"endpoint": "s3.example.com", "region": "r", "bucket": "b1"},
		Secrets: map[string]string{"accessKey": "a", "secretKey": "s"},
	}, false, existing, env, box)
	if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "already uses this bucket") {
		t.Fatalf("dup bucket: %v", err)
	}

	// Duplicate name rejected before checking remote place.
	_, err = validateNew(Input{
		Name: "loc", Label: "Dup Name", Kind: "folder",
		Fields: map[string]string{"folder": "another"},
	}, false, existing, env, box)
	if !errors.Is(err, ErrExists) {
		t.Fatalf("dup name: got %v, want ErrExists", err)
	}

	// Same / case-colliding folder rejected.
	_, err = validateNew(Input{
		Name: "loc2", Label: "Loc2", Kind: "folder",
		Fields: map[string]string{"folder": "MAIN"},
	}, false, existing, env, box)
	if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "overlaps") {
		t.Fatalf("dup folder: %v", err)
	}

	// Symlink pointing to existing folder rejected as overlapping.
	realDir := filepath.Join(root, "main")
	if err := os.MkdirAll(realDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(realDir, filepath.Join(root, "alias")); err != nil {
		t.Fatal(err)
	}
	_, err = validateNew(Input{
		Name: "loc3", Label: "Loc3", Kind: "folder",
		Fields: map[string]string{"folder": "alias"},
	}, false, existing, env, box)
	if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "overlaps") {
		t.Fatalf("symlink folder: %v", err)
	}
}

func TestValidateUpdateMetaOnlyAndClearsSecrets(t *testing.T) {
	env := storage.Env{StorageRoot: t.TempDir()}
	box := testBox(t)
	cur := Record{
		Name:       "cloud",
		Label:      "Cloud",
		Kind:       "s3",
		Fields:     map[string]string{"endpoint": "s3.example.com", "region": "r", "bucket": "b1"},
		Secrets:    map[string]string{"accessKey": "enc1", "secretKey": "enc2"},
		TakesAudio: true,
		Main:       true,
	}

	// Renaming or changing kind refused.
	if _, err := validateUpdate(cur, Input{Name: "other", Label: "Cloud"}, []Record{cur}, env, box, nil); !errors.Is(err, ErrInvalid) {
		t.Fatal("rename must fail")
	}
	if _, err := validateUpdate(cur, Input{Kind: "folder", Label: "Cloud"}, []Record{cur}, env, box, nil); !errors.Is(err, ErrInvalid) {
		t.Fatal("kind change must fail")
	}

	// Meta-only change skips check and needs no decryption.
	prep, err := validateUpdate(cur, Input{Label: "Renamed", LimitBytes: 42, TakesAudio: false}, []Record{cur}, env, nil, func(Record) (map[string]string, error) {
		t.Fatal("decrypt must not be called for meta-only change")
		return nil, nil
	})
	if err != nil || prep.needsCheck {
		t.Fatalf("meta-only: prep=%+v err=%v", prep, err)
	}

	// Changing endpoint (ClearsSecrets) without re-entering secrets MUST fail (FR-10).
	_, err = validateUpdate(cur, Input{
		Label:  "Cloud",
		Fields: map[string]string{"endpoint": "evil.example.com", "region": "r", "bucket": "b1"},
	}, []Record{cur}, env, box, func(Record) (map[string]string, error) {
		t.Fatal("saved secrets must never be decrypted for a new endpoint")
		return nil, nil
	})
	if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "entered again") {
		t.Fatalf("clearsSecrets without secrets: %v", err)
	}

	// Providing secrets with new endpoint succeeds with addressChanged=true.
	prep, err = validateUpdate(cur, Input{
		Label:   "Cloud",
		Fields:  map[string]string{"endpoint": "new.example.com", "region": "r", "bucket": "b1"},
		Secrets: map[string]string{"accessKey": "new-a", "secretKey": "new-s"},
	}, []Record{cur}, env, box, nil)
	if err != nil || !prep.needsCheck || !prep.addressChanged {
		t.Fatalf("new endpoint with secrets: prep=%+v err=%v", prep, err)
	}

	// Rotating region only reuses saved secrets.
	prep, err = validateUpdate(cur, Input{
		Label:  "Cloud",
		Fields: map[string]string{"endpoint": "s3.example.com", "region": "eu-west-1", "bucket": "b1"},
	}, []Record{cur}, env, box, func(Record) (map[string]string, error) {
		return map[string]string{"accessKey": "old-a", "secretKey": "old-s"}, nil
	})
	if err != nil || !prep.needsCheck || prep.addressChanged || prep.mergedCfg["accessKey"] != "old-a" {
		t.Fatalf("region change: prep=%+v err=%v", prep, err)
	}

	// Changing a folder Storage's folder name sets addressChanged=true (FR-7).
	fCur := Record{
		Name: "local", Label: "Local", Kind: "folder",
		Fields: map[string]string{"folder": "old"}, TakesAudio: true, Main: true,
	}
	fPrep, err := validateUpdate(fCur, Input{
		Label: "Local", Fields: map[string]string{"folder": "new"}, TakesAudio: true,
	}, []Record{fCur}, env, nil, nil)
	if err != nil || !fPrep.needsCheck || !fPrep.addressChanged || fPrep.clearsSecrets {
		t.Fatalf("folder change: prep=%+v err=%v", fPrep, err)
	}
}
