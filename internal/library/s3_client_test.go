package library

import "testing"

func TestNewObjectClient(t *testing.T) {
	cfg := S3Config{Endpoint: "s3.example.com", Region: "us-east-1", Bucket: "b", AccessKey: "a", SecretKey: "s"}
	if c, err := NewObjectClient(cfg); err != nil || c == nil {
		t.Fatalf("client %v, error %v", c, err)
	}
	cfg.Endpoint = "not a host"
	if c, err := NewObjectClient(cfg); err == nil || c != nil {
		t.Fatalf("client %v, error %v", c, err)
	}
}
