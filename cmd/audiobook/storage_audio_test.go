package main

import (
	"reflect"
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
