package library

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"github.com/safari3308/audiobook/internal/storage"
	s3driver "github.com/safari3308/audiobook/internal/storage/s3"
)

// S3Config holds the settings of an S3-compatible bucket. Secret fields never appear in errors.
type S3Config struct {
	Endpoint  string // host, without scheme, for example <namespace>.compat.objectstorage.<region>.oraclecloud.com
	Region    string
	Bucket    string
	AccessKey string
	SecretKey string
}

type minioAPI struct {
	c      *minio.Client
	bucket string
}

// AudioBucket is a further Storage: the name Books know it by and its bucket.
type AudioBucket struct {
	Name   string
	Config S3Config
	// Limit is how many bytes it may hold; 0 is no limit.
	Limit int64
}

func s3Driver(cfg S3Config) (storage.Driver, error) {
	return s3driver.New(storage.Config{
		"endpoint":  cfg.Endpoint,
		"region":    cfg.Region,
		"bucket":    cfg.Bucket,
		"accessKey": cfg.AccessKey,
		"secretKey": cfg.SecretKey,
	})
}

// NewMinioStore connects to the buckets with path-style addressing over https. cfg is the Main Storage, label
// and limit are as for WithMainStorage.
func NewMinioStore(cfg S3Config, requestWarn int, label string, limit int64, audio ...AudioBucket) (*S3Store, error) {
	drv, err := s3Driver(cfg)
	if err != nil {
		return nil, err
	}
	opts, err := audioOptions(audio)
	if err != nil {
		return nil, err
	}
	return NewS3Store(drv, requestWarn, append(opts, WithMainStorage(label, limit))...)
}

// audioOptions makes a driver for each further Storage. No request is made.
func audioOptions(audio []AudioBucket) ([]S3Option, error) {
	var opts []S3Option
	for _, a := range audio {
		drv, err := s3Driver(a.Config)
		if err != nil {
			return nil, fmt.Errorf("storage %q: %w", a.Name, err)
		}
		opts = append(opts, WithAudioStorage(a.Name, drv, a.Limit))
	}
	return opts, nil
}

// ObjectClient is the legacy object storage client used by scripts/s3spike.
type ObjectClient interface {
	List(ctx context.Context, prefix string) ([]ObjectInfo, error)
	Get(ctx context.Context, key string) (io.ReadCloser, error)
	Put(ctx context.Context, key string, data []byte) error
	Remove(ctx context.Context, key string) error
	PresignPut(ctx context.Context, key string, ttl time.Duration, sha256b64, contentType string) (string, map[string]string, error)
	PresignGet(ctx context.Context, key string, ttl time.Duration, contentType string) (string, error)
}

// NewObjectClient returns the client Hosting itself uses, so that a tool that checks a bucket lists, reads,
// writes and signs exactly as Hosting does.
func NewObjectClient(cfg S3Config) (ObjectClient, error) {
	api, err := newMinioAPI(cfg)
	if err != nil {
		return nil, err
	}
	return api, nil
}

func newMinioAPI(cfg S3Config) (*minioAPI, error) {
	c, err := minio.New(cfg.Endpoint, &minio.Options{
		Creds:        credentials.NewStaticV4(cfg.AccessKey, cfg.SecretKey, ""),
		Secure:       true,
		Region:       cfg.Region,
		BucketLookup: minio.BucketLookupPath,
	})
	if err != nil {
		return nil, fmt.Errorf("object storage client: %w", err)
	}
	return &minioAPI{c: c, bucket: cfg.Bucket}, nil
}

func notFound(err error) bool {
	var resp minio.ErrorResponse
	return errors.As(err, &resp) && (resp.StatusCode == http.StatusNotFound || resp.Code == "NoSuchKey")
}

func (m *minioAPI) List(ctx context.Context, prefix string) ([]ObjectInfo, error) {
	var out []ObjectInfo
	for o := range m.c.ListObjects(ctx, m.bucket, minio.ListObjectsOptions{Prefix: prefix, Recursive: true}) {
		if o.Err != nil {
			return nil, o.Err
		}
		progressed(ctx)
		out = append(out, ObjectInfo{Key: o.Key, Size: o.Size, ETag: o.ETag, LastModified: o.LastModified})
	}
	return out, nil
}

func (m *minioAPI) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	obj, err := m.c.GetObject(ctx, m.bucket, key, minio.GetObjectOptions{})
	if err != nil {
		return nil, err
	}
	if _, err := obj.Stat(); err != nil { // GetObject is lazy: surface a missing key now
		_ = obj.Close()
		if notFound(err) {
			return nil, ErrObjectNotFound
		}
		return nil, err
	}
	return obj, nil
}

func (m *minioAPI) Put(ctx context.Context, key string, data []byte) error {
	_, err := m.c.PutObject(ctx, m.bucket, key, bytes.NewReader(data), int64(len(data)), minio.PutObjectOptions{ContentType: "application/json"})
	return err
}

func (m *minioAPI) Remove(ctx context.Context, key string) error {
	return m.c.RemoveObject(ctx, m.bucket, key, minio.RemoveObjectOptions{})
}

func (m *minioAPI) PresignPut(ctx context.Context, key string, ttl time.Duration, sha256b64, contentType string) (string, map[string]string, error) {
	h := http.Header{"X-Amz-Checksum-Sha256": []string{sha256b64}, "Content-Type": []string{contentType}}
	u, err := m.c.PresignHeader(ctx, http.MethodPut, m.bucket, key, ttl, url.Values{}, h)
	if err != nil {
		return "", nil, err
	}
	// Both are signed: the uploader has to send exactly these.
	return u.String(), map[string]string{"x-amz-checksum-sha256": sha256b64, "content-type": contentType}, nil
}

func (m *minioAPI) PresignGet(ctx context.Context, key string, ttl time.Duration, contentType string) (string, error) {
	// Blobs uploaded before they carried a type, and every path that shares a blob, get the right one here.
	u, err := m.c.PresignedGetObject(ctx, m.bucket, key, ttl, url.Values{"response-content-type": {contentType}})
	if err != nil {
		return "", err
	}
	return u.String(), nil
}
