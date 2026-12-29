// Command s3spike checks that an S3-compatible bucket (Oracle Cloud Object Storage, RustFS, ...) does what
// Hosting relies on: presigned PUT with an enforced checksum, ETag equal to MD5, presigned GET with Range and
// response-content-type, CORS for a browser, no anonymous access, paged listing, overwrite and delete.
//
// It uses the client and the uploader of the app, so a pass means the app's requests work. It makes its objects
// under spike/<random>/ and removes only those. On a disk that syncs every write, the listing over 1,000 keys and
// its removal take an hour or more; -quick leaves that one check out.
//
// Credentials come from an env file passed with -env (S3_ACCESS_KEY, S3_SECRET_KEY, S3_REGION, S3_BUCKET,
// optional S3_ENDPOINT or S3_NAMESPACE). Nothing secret and no signed URL is printed; the output is one line
// per check, and the exit status is 1 when a check fails.
//
//	go run ./scripts/s3spike -env .env -endpoint s3.example.com -origin https://book.example.com
//	go run ./scripts/s3spike -env .env -namespace <Oracle namespace> -origin https://book.example.com
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/safari3308/audiobook/internal/library"
)

func main() {
	signals := make(chan os.Signal, 2)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	// A third interrupt ends the process at once.
	ctx, quit := interrupts(signals, func() { signal.Stop(signals) })
	os.Exit(run(ctx, quit, os.Args[1:], os.Stdout))
}

// interrupts turns signals into two contexts: the first signal ends ctx, which stops the checks and starts the
// cleanup, and the second ends quit, which stops the cleanup. after is called then.
func interrupts(signals <-chan os.Signal, after func()) (ctx, quit context.Context) {
	ctx, stop := context.WithCancel(context.Background())
	quit, giveUp := context.WithCancel(context.Background())
	go func() {
		<-signals
		stop()
		<-signals
		giveUp()
		after()
	}()
	return ctx, quit
}

// run parses the flags and runs the checks. It returns the exit status.
func run(ctx, quit context.Context, args []string, out io.Writer) int {
	fs := flag.NewFlagSet("s3spike", flag.ContinueOnError)
	fs.SetOutput(out)
	envFile := fs.String("env", "", "path to the env file with S3_* variables")
	endpoint := fs.String("endpoint", "", "S3 host, optionally with a port, without https:// (or S3_ENDPOINT in the env file)")
	namespace := fs.String("namespace", "", "Oracle Object Storage namespace, used when there is no endpoint (or S3_NAMESPACE)")
	origin := fs.String("origin", "https://audiobook.example.com", "the address of Hosting, for the CORS checks")
	sizeMiB := fs.Int("size-mib", 1, "size of the test upload in MiB, 1 to 200; a large one shows upload limits and timeouts")
	quick := fs.Bool("quick", false, "leave out the listing over 1,000 keys, which takes long on a slow disk")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	cfg, err := config(*envFile, *endpoint, *namespace)
	if err == nil && (*sizeMiB < 1 || *sizeMiB > library.MaxAudioBytes>>20) {
		err = fmt.Errorf("-size-mib must be from 1 to %d", library.MaxAudioBytes>>20)
	}
	if err != nil {
		fmt.Fprintf(out, "config: %v\n", err)
		return 1
	}
	api, err := library.NewObjectClient(cfg)
	if err != nil {
		fmt.Fprintf(out, "client: check the endpoint and region\n")
		return 1
	}
	// No limit on the whole run: a slow store that works must not fail. Each request and each long piece of work
	// has its own.
	s := newSpike(api, cfg, strings.TrimRight(*origin, "/"), *sizeMiB<<20, out)
	s.quick = *quick
	s.print("endpoint host: %s  bucket: %s", cfg.Endpoint, cfg.Bucket)
	if !s.run(ctx, quit) {
		return 1
	}
	return 0
}

// config reads the env file and works out the endpoint. Errors name variables, never values.
func config(envFile, endpoint, namespace string) (library.S3Config, error) {
	vars, err := readEnv(envFile)
	if err != nil {
		return library.S3Config{}, err
	}
	for _, k := range []string{"S3_ACCESS_KEY", "S3_SECRET_KEY", "S3_REGION", "S3_BUCKET"} {
		if vars[k] == "" {
			return library.S3Config{}, fmt.Errorf("%s is missing in the env file", k)
		}
	}
	cfg := library.S3Config{
		Endpoint:  firstNonEmpty(endpoint, vars["S3_ENDPOINT"]),
		Region:    vars["S3_REGION"],
		Bucket:    vars["S3_BUCKET"],
		AccessKey: vars["S3_ACCESS_KEY"],
		SecretKey: vars["S3_SECRET_KEY"],
	}
	if cfg.Endpoint == "" {
		ns := firstNonEmpty(namespace, vars["S3_NAMESPACE"])
		if ns == "" {
			return library.S3Config{}, errors.New("pass -endpoint, or for Oracle -namespace (or set S3_ENDPOINT or S3_NAMESPACE)")
		}
		cfg.Endpoint = fmt.Sprintf("%s.compat.objectstorage.%s.oraclecloud.com", ns, cfg.Region)
	}
	if strings.ContainsAny(cfg.Endpoint, "/@?") {
		return library.S3Config{}, errors.New("the endpoint is a host, optionally with a port: no https://, path or credentials")
	}
	return cfg, nil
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
