// Command s3spike checks that an S3-compatible bucket (Oracle Cloud Object Storage) supports what
// pluggable Storage needs: presigned PUT and GET, ETag equal to MD5, Range, overwrite, delete and CORS.
//
// Credentials come from an env file passed with -env (S3_ACCESS_KEY, S3_SECRET_KEY, S3_REGION,
// S3_BUCKET, optional S3_NAMESPACE). Nothing secret is printed; the output is pass/fail per check.
//
//	go run ./scripts/s3spike -env .env -namespace <namespace>
package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

func main() {
	envFile := flag.String("env", "", "path to the env file with S3_* variables")
	namespace := flag.String("namespace", "", "Object Storage namespace (or S3_NAMESPACE in the env file)")
	origin := flag.String("origin", "https://audiobook.example.com", "Origin header used for the CORS check")
	flag.Parse()

	vars, err := readEnv(*envFile)
	if err != nil {
		fail("read env file", err)
	}
	ns := firstNonEmpty(*namespace, vars["S3_NAMESPACE"])
	for _, k := range []string{"S3_ACCESS_KEY", "S3_SECRET_KEY", "S3_REGION", "S3_BUCKET"} {
		if vars[k] == "" {
			fail("config", fmt.Errorf("%s is missing in the env file", k))
		}
	}
	if ns == "" {
		fail("config", fmt.Errorf("namespace is missing: pass -namespace or set S3_NAMESPACE"))
	}
	region, bucket := vars["S3_REGION"], vars["S3_BUCKET"]
	endpoint := fmt.Sprintf("%s.compat.objectstorage.%s.oraclecloud.com", ns, region)

	client, err := minio.New(endpoint, &minio.Options{
		Creds:        credentials.NewStaticV4(vars["S3_ACCESS_KEY"], vars["S3_SECRET_KEY"], ""),
		Secure:       true,
		Region:       region,
		BucketLookup: minio.BucketLookupPath,
	})
	if err != nil {
		fail("client", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	fmt.Printf("endpoint host: %s  bucket: %s\n", endpoint, bucket)
	ok := true
	check := func(name string, err error, detail string) {
		if err != nil {
			ok = false
			fmt.Printf("FAIL  %-34s %v\n", name, err)
			return
		}
		fmt.Printf("PASS  %-34s %s\n", name, detail)
	}

	exists, err := client.BucketExists(ctx, bucket)
	if err == nil && !exists {
		err = fmt.Errorf("bucket not found or no permission")
	}
	check("bucket reachable", err, "")
	if err != nil {
		os.Exit(1)
	}

	data := make([]byte, 1<<20)
	_, _ = rand.Read(data)
	sum := md5.Sum(data)
	wantETag := hex.EncodeToString(sum[:])
	key := "spike/" + wantETag[:12]

	putURL, err := client.PresignedPutObject(ctx, bucket, key, 10*time.Minute)
	check("presign PUT", err, "")
	if err != nil {
		os.Exit(1)
	}
	status, _, err := do(ctx, http.MethodPut, putURL.String(), data, nil)
	if err == nil && status/100 != 2 {
		err = fmt.Errorf("status %d", status)
	}
	check("presigned PUT upload (1 MiB)", err, "")

	info, err := client.StatObject(ctx, bucket, key, minio.StatObjectOptions{})
	if err == nil {
		got := strings.Trim(info.ETag, `"`)
		if got != wantETag {
			err = fmt.Errorf("ETag is not the MD5 of the content")
		} else if info.Size != int64(len(data)) {
			err = fmt.Errorf("size mismatch")
		}
	}
	check("HEAD: size and ETag equal MD5", err, "")

	getURL, err := client.PresignedGetObject(ctx, bucket, key, 10*time.Minute, url.Values{})
	check("presign GET", err, "")
	if err == nil {
		status, body, err := do(ctx, http.MethodGet, getURL.String(), nil, map[string]string{"Range": "bytes=10-109"})
		if err == nil && (status != http.StatusPartialContent || !bytes.Equal(body, data[10:110])) {
			err = fmt.Errorf("status %d, Range not honoured", status)
		}
		check("presigned GET with Range", err, "206")

		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, getURL.String(), nil)
		req.Header.Set("Origin", *origin)
		resp, err := http.DefaultClient.Do(req)
		if err == nil {
			_ = resp.Body.Close()
			acao := resp.Header.Get("Access-Control-Allow-Origin")
			if acao == "" {
				err = fmt.Errorf("no Access-Control-Allow-Origin header (CORS not configured or unsupported)")
			}
			check("CORS header on GET", err, acao)
		} else {
			check("CORS header on GET", err, "")
		}
	}

	// Hosting asks for the type of a published file this way; WebKit plays no audio without one. A store that
	// ignores the parameter still works, through the reader's second try. One that refuses it breaks every
	// download of a published file.
	typed, err := client.PresignedGetObject(ctx, bucket, key, 10*time.Minute, url.Values{"response-content-type": {"audio/mp4"}})
	answered := ""
	if err == nil {
		var resp *http.Response
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, typed.String(), nil)
		req.Header.Set("Range", "bytes=0-1")
		if resp, err = http.DefaultClient.Do(req); err == nil {
			_ = resp.Body.Close()
			if answered = resp.Header.Get("Content-Type"); resp.StatusCode/100 != 2 {
				err = fmt.Errorf("status %d: %s", resp.StatusCode, doNotDeploy)
			}
		} else {
			err = redact(err)
		}
	}
	if err == nil && answered != "audio/mp4" {
		fmt.Printf("WARN  %-34s answered %q: the parameter is ignored; the reader fetches such a Part twice\n", "GET with response-content-type", answered)
	} else {
		check("GET with response-content-type", err, answered)
	}

	// The same presign the Hosting backend uses: PUT with a signed x-amz-checksum-sha256 and Content-Type.
	shaRaw := sha256.Sum256(data)
	good := base64.StdEncoding.EncodeToString(shaRaw[:])
	bad := base64.StdEncoding.EncodeToString(make([]byte, 32))
	signedPut := func(sum string) (int, error) {
		h := http.Header{"X-Amz-Checksum-Sha256": []string{sum}, "Content-Type": []string{"audio/mp4"}}
		u, err := client.PresignHeader(ctx, http.MethodPut, bucket, key+"-signed", 10*time.Minute, url.Values{}, h)
		if err != nil {
			return 0, err
		}
		status, _, err := do(ctx, http.MethodPut, u.String(), data, map[string]string{"x-amz-checksum-sha256": sum, "content-type": "audio/mp4"})
		return status, err
	}
	status, err = signedPut(good)
	if err == nil && status/100 != 2 {
		err = fmt.Errorf("status %d: %s", status, doNotDeploy)
	}
	check("signed PUT with type, right body", err, "")
	if err == nil {
		stored, err := client.StatObject(ctx, bucket, key+"-signed", minio.StatObjectOptions{})
		if err == nil && stored.ContentType != "audio/mp4" {
			fmt.Printf("WARN  %-34s stored %q: playback relies on response-content-type\n", "type stored by signed PUT", stored.ContentType)
		} else {
			check("type stored by signed PUT", err, stored.ContentType)
		}
	}
	status, err = signedPut(bad)
	if err == nil && status/100 == 2 {
		err = fmt.Errorf("a wrong checksum was accepted")
	}
	check("signed-checksum PUT, wrong body", err, fmt.Sprintf("rejected with %d", status))

	// Overwrite and delete (manifest flip, garbage collection).
	_, err = client.PutObject(ctx, bucket, key, bytes.NewReader([]byte("v2")), 2, minio.PutObjectOptions{})
	check("overwrite existing object", err, "")
	n := 0
	for o := range client.ListObjects(ctx, bucket, minio.ListObjectsOptions{Prefix: "spike/", Recursive: true}) {
		if o.Err != nil {
			err = o.Err
			break
		}
		n++
		if derr := client.RemoveObject(ctx, bucket, o.Key, minio.RemoveObjectOptions{}); derr != nil {
			err = derr
		}
	}
	check("list and delete (cleanup)", err, fmt.Sprintf("%d objects", n))

	if !ok {
		os.Exit(1)
	}
}

// doNotDeploy ends a failure that would stop publishing or playing.
const doNotDeploy = "do not deploy this version against this storage"

func do(ctx context.Context, method, target string, body []byte, headers map[string]string) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, nil, redact(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	return resp.StatusCode, b, nil
}

// redact keeps URLs (which carry signatures) out of error output.
func redact(err error) error {
	if ue, ok := err.(*url.Error); ok {
		return fmt.Errorf("%s request failed: %v", ue.Op, ue.Err)
	}
	return err
}

func readEnv(path string) (map[string]string, error) {
	if path == "" {
		return nil, fmt.Errorf("-env is required")
	}
	fh, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer fh.Close()
	out := map[string]string{}
	sc := bufio.NewScanner(fh)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		out[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"'`)
	}
	return out, sc.Err()
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func fail(what string, err error) {
	fmt.Fprintf(os.Stderr, "%s: %v\n", what, redact(err))
	os.Exit(1)
}
