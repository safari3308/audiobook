package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/safari3308/audiobook/internal/config"
	"github.com/safari3308/audiobook/internal/library"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestRunStorageUsageAndValidation(t *testing.T) {
	ctx := context.Background()
	var out bytes.Buffer
	cases := map[string][]string{
		"no args":      {},
		"unknown":      {"sync"},
		"missing flag": {"migrate", "--from", "fs"},
		"bad kind":     {"migrate", "--from", "fs", "--to", "gcs"},
		"bad flag":     {"migrate", "--bogus"},
	}
	for name, args := range cases {
		if err := runStorage(ctx, args, env(nil), &out); err == nil {
			t.Errorf("%s: want error", name)
		}
	}
	if err := runStorage(ctx, []string{"migrate", "--from", "FS", "--to", "fs"}, env(nil), &out); !errors.Is(err, library.ErrSameStorage) {
		t.Fatalf("same storage: %v", err)
	}
}

func TestRunStorageNeedsS3Settings(t *testing.T) {
	dir := t.TempDir()
	err := runStorage(context.Background(), []string{"migrate", "--from", "fs", "--to", "s3", "--data-dir", dir}, env(nil), &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "destination") || !strings.Contains(err.Error(), "AUDIOBOOK_S3_ENDPOINT") {
		t.Fatalf("%v", err)
	}
	err = runStorage(context.Background(), []string{"migrate", "--from", "s3", "--to", "fs", "--data-dir", dir}, env(map[string]string{"AUDIOBOOK_S3_SECRET_KEY": "shh"}), &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "source") || strings.Contains(err.Error(), "shh") {
		t.Fatalf("%v", err)
	}
}

func TestOpenStorageFS(t *testing.T) {
	st, err := openStorage(config.Storage{Kind: config.StorageFS}, t.TempDir())
	if err != nil || st.Stats().Kind != "fs" {
		t.Fatalf("%v", err)
	}
	if _, err := openStorage(config.Storage{Kind: config.StorageFS}, "/dev/null/x"); err == nil {
		t.Fatal("unwritable data dir")
	}
}

func TestGCLoopStopsWithContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	st, _ := openStorage(config.Storage{Kind: config.StorageFS}, t.TempDir())
	go func() { gcLoop(ctx, st); close(done) }()
	cancel()
	<-done
}
