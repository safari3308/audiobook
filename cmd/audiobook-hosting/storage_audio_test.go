package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/safari3308/audiobook/internal/audiomove"
	hostingcfg "github.com/safari3308/audiobook/internal/config/hosting"
	"github.com/safari3308/audiobook/internal/library"
	"github.com/safari3308/audiobook/internal/progress"
)

func TestAudioBuckets(t *testing.T) {
	got := audioBuckets([]hostingcfg.NamedS3{{Name: "nas", Endpoint: "nas.example.com", Region: "r", Bucket: "b", AccessKey: "a", SecretKey: "s", Limit: 1}})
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

// idleMoves is a Library with nothing to move.
type idleMoves struct{}

func (idleMoves) QueueMove(context.Context, string, string, func(library.MoveBook) error) error {
	return nil
}

func (idleMoves) MoveAudio(context.Context, string, string, func(library.MoveProgress)) error {
	return nil
}

func (idleMoves) QueueMoves(context.Context, []string, string, func(string, library.MoveBook) error) []error {
	return nil
}

func (idleMoves) SetMoves(library.Moves) {}

func TestStartMovesStops(t *testing.T) {
	prog, err := progress.Open(filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer prog.Close()
	moves, err := audiomove.New(prog.DB(), idleMoves{})
	if err != nil {
		t.Fatal(err)
	}
	startMoves(context.Background(), moves)()
}
