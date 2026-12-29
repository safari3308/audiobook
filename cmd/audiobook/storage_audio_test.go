package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/safari3308/audiobook/internal/config"
	"github.com/safari3308/audiobook/internal/library"
)

func TestAudioBuckets(t *testing.T) {
	got := audioBuckets([]config.NamedS3{{Name: "nas", Endpoint: "nas.example.com", Region: "r", Bucket: "b", AccessKey: "a", SecretKey: "s", Limit: 1}})
	want := []library.AudioBucket{{Name: "nas", Limit: 1, Config: library.S3Config{Endpoint: "nas.example.com", Region: "r", Bucket: "b", AccessKey: "a", SecretKey: "s"}}}
	if !reflect.DeepEqual(got, want) || len(audioBuckets(nil)) != 0 {
		t.Fatalf("%d buckets", len(got))
	}
}

func TestMigrateRefusesFurtherStorages(t *testing.T) {
	getenv := func(k string) string {
		return map[string]string{"AUDIOBOOK_AUDIO_STORAGES": "nas", "AUDIOBOOK_STORAGE": "s3"}[k]
	}
	for _, dir := range [][2]string{{"fs", "s3"}, {"s3", "fs"}} {
		data := filepath.Join(t.TempDir(), "data")
		err := runStorage(context.Background(), []string{"migrate", "--from", dir[0], "--to", dir[1], "--data-dir", data}, getenv, &bytes.Buffer{})
		if err == nil || !strings.Contains(err.Error(), "AUDIOBOOK_AUDIO_STORAGES names further Storages") {
			t.Fatalf("%v: %v", dir, err)
		}
		if _, err := os.Stat(data); !os.IsNotExist(err) {
			t.Fatal("no side may be opened")
		}
	}
}
