// Package config parses and validates the runtime configuration of the app.
package config

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
)

// Mode selects which half of the app a process runs.
type Mode string

const (
	// ModeStudio imports, narrates and publishes books on the author's machine.
	ModeStudio Mode = "studio"
	// ModeHosting serves published books to listeners.
	ModeHosting Mode = "hosting"
)

const (
	defaultStudioAddr  = "127.0.0.1:9393"
	defaultHostingAddr = "0.0.0.0:8080"
	defaultDataDir     = "./data"
	defaultTTSURL      = "http://127.0.0.1:8000"
	dataDirPerm        = 0o700
)

// Config is the validated runtime configuration.
type Config struct {
	Mode    Mode
	Addr    string
	DataDir string
	// TTSURL and TTSToken locate vieneu-tts-service; only Studio uses them. TTSToken is a secret.
	TTSURL   string
	TTSToken string
	// PublishURL is the Hosting base URL Studio publishes to (Studio only). PublishToken is the shared
	// secret: Studio sends it, Hosting requires it (empty on Hosting turns publish-receive off).
	PublishURL   string
	PublishToken string
	// Storage selects where Hosting keeps the Library (Hosting only).
	Storage Storage
	// DevNoAuth lets Listener routes work without sign-in. It is accepted only when Hosting listens on a
	// loopback address, and is meant for local development until OIDC sign-in exists.
	DevNoAuth bool
	// AllowInsecureLAN lets Studio listen beyond loopback, and then also answer to the names and addresses of a
	// home network.
	AllowInsecureLAN bool
}

// Storage kinds.
const (
	StorageFS = "fs"
	StorageS3 = "s3"
)

// Storage is the Library backend choice. The S3 keys are secrets.
type Storage struct {
	Kind      string
	Endpoint  string
	Region    string
	Bucket    string
	AccessKey string
	SecretKey string
	// RequestWarn is the daily request count that triggers a warning; 0 turns it off.
	RequestWarn int
}

// LoadStorage reads and validates the Storage settings from the environment. Errors never contain keys.
func LoadStorage(getenv func(string) string) (Storage, error) {
	st := Storage{
		Kind:      firstNonEmpty(strings.ToLower(strings.TrimSpace(getenv("AUDIOBOOK_STORAGE"))), StorageFS),
		Endpoint:  strings.TrimSpace(getenv("AUDIOBOOK_S3_ENDPOINT")),
		Region:    strings.TrimSpace(getenv("AUDIOBOOK_S3_REGION")),
		Bucket:    strings.TrimSpace(getenv("AUDIOBOOK_S3_BUCKET")),
		AccessKey: getenv("AUDIOBOOK_S3_ACCESS_KEY"),
		SecretKey: getenv("AUDIOBOOK_S3_SECRET_KEY"),
	}
	switch st.Kind {
	case StorageFS:
		return st, nil
	case StorageS3:
	default:
		return Storage{}, fmt.Errorf("invalid AUDIOBOOK_STORAGE %q: use fs or s3", st.Kind)
	}
	if v := strings.TrimSpace(getenv("AUDIOBOOK_S3_REQUEST_WARN")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			return Storage{}, errors.New("AUDIOBOOK_S3_REQUEST_WARN must be a number, 0 or more")
		}
		st.RequestWarn = n
	}
	for _, need := range []struct{ name, value string }{
		{"AUDIOBOOK_S3_ENDPOINT", st.Endpoint}, {"AUDIOBOOK_S3_REGION", st.Region}, {"AUDIOBOOK_S3_BUCKET", st.Bucket},
		{"AUDIOBOOK_S3_ACCESS_KEY", st.AccessKey}, {"AUDIOBOOK_S3_SECRET_KEY", st.SecretKey},
	} {
		if need.value == "" {
			return Storage{}, fmt.Errorf("%s is required when AUDIOBOOK_STORAGE=s3", need.name)
		}
	}
	if strings.ContainsAny(st.Endpoint, "/:@ ") {
		return Storage{}, errors.New("AUDIOBOOK_S3_ENDPOINT must be a host name without scheme, port or path (https is always used)")
	}
	return st, nil
}

// Load reads flags (taking precedence) and environment variables and validates them.
// getenv is os.Getenv in production and a map lookup in tests.
func Load(args []string, getenv func(string) string) (Config, error) {
	fs := flag.NewFlagSet("audiobook", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	var mode, addr, dataDir string
	fs.StringVar(&mode, "mode", "", "run mode: studio or hosting (env AUDIOBOOK_MODE)")
	fs.StringVar(&addr, "addr", "", "listen address (env AUDIOBOOK_ADDR)")
	fs.StringVar(&dataDir, "data-dir", "", "data directory (env AUDIOBOOK_DATA_DIR)")
	if err := fs.Parse(args); err != nil {
		return Config{}, fmt.Errorf("parse flags: %w", err)
	}

	mode = firstNonEmpty(mode, getenv("AUDIOBOOK_MODE"))
	m, err := parseMode(mode)
	if err != nil {
		return Config{}, err
	}

	addr = firstNonEmpty(addr, getenv("AUDIOBOOK_ADDR"))
	if addr == "" {
		addr = defaultAddr(m)
	}
	if _, _, err := net.SplitHostPort(addr); err != nil {
		return Config{}, fmt.Errorf("invalid listen address %q: %w", addr, err)
	}
	allowLAN := strings.EqualFold(getenv("AUDIOBOOK_ALLOW_INSECURE_LAN"), "true")
	if m == ModeStudio && !IsLoopback(addr) && !allowLAN {
		return Config{}, fmt.Errorf(
			"studio must listen on a loopback address, got %q (set AUDIOBOOK_ALLOW_INSECURE_LAN=true to override)", addr)
	}

	dataDir = firstNonEmpty(dataDir, getenv("AUDIOBOOK_DATA_DIR"), defaultDataDir)

	ttsURL := firstNonEmpty(getenv("AUDIOBOOK_TTS_URL"), defaultTTSURL)
	u, err := url.Parse(ttsURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return Config{}, fmt.Errorf("invalid AUDIOBOOK_TTS_URL %q: use an http(s) URL", ttsURL)
	}

	publishURL := strings.TrimRight(firstNonEmpty(getenv("AUDIOBOOK_PUBLISH_URL")), "/")
	if m == ModeStudio && publishURL != "" {
		if err := validatePublishURL(publishURL); err != nil {
			return Config{}, err
		}
	}

	var storage Storage
	if m == ModeHosting {
		if storage, err = LoadStorage(getenv); err != nil {
			return Config{}, err
		}
	}

	devNoAuth := strings.EqualFold(strings.TrimSpace(getenv("AUDIOBOOK_DEV_NO_AUTH")), "true")
	if devNoAuth && (m != ModeHosting || !IsLoopback(addr)) {
		return Config{}, errors.New("AUDIOBOOK_DEV_NO_AUTH=true is allowed only for Hosting on a loopback address")
	}

	return Config{
		AllowInsecureLAN: m == ModeStudio && allowLAN,

		DevNoAuth: devNoAuth,
		Storage:   storage,
		Mode:      m, Addr: addr, DataDir: dataDir,
		TTSURL: strings.TrimRight(ttsURL, "/"), TTSToken: getenv("AUDIOBOOK_TTS_TOKEN"),
		PublishURL: publishURL, PublishToken: getenv("AUDIOBOOK_PUBLISH_TOKEN"),
	}, nil
}

// EnsureDataDir creates the data directory with owner-only permissions.
func (c Config) EnsureDataDir() error {
	if err := os.MkdirAll(c.DataDir, dataDirPerm); err != nil {
		return fmt.Errorf("create data dir: %w", err)
	}
	return nil
}

func parseMode(s string) (Mode, error) {
	switch Mode(strings.ToLower(strings.TrimSpace(s))) {
	case ModeStudio:
		return ModeStudio, nil
	case ModeHosting:
		return ModeHosting, nil
	case "":
		return "", errors.New("mode is required: use --mode studio|hosting or AUDIOBOOK_MODE")
	default:
		return "", fmt.Errorf("unknown mode %q: use studio or hosting", s)
	}
}

func defaultAddr(m Mode) string {
	if m == ModeStudio {
		return defaultStudioAddr
	}
	return defaultHostingAddr
}

// IsLoopback reports whether the host part of addr is a loopback address or "localhost".
// An empty or unspecified host (":9393", "0.0.0.0") listens on every interface and is not loopback.
func IsLoopback(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// validatePublishURL requires https, or plain http only when the target is a loopback host. Error
// messages never echo the URL, which could carry credentials.
func validatePublishURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return errors.New("invalid AUDIOBOOK_PUBLISH_URL: use an https URL")
	}
	if u.User != nil {
		return errors.New("AUDIOBOOK_PUBLISH_URL must not contain credentials; use AUDIOBOOK_PUBLISH_TOKEN")
	}
	if u.Scheme == "http" && !IsLoopback(net.JoinHostPort(u.Hostname(), "0")) {
		return errors.New("AUDIOBOOK_PUBLISH_URL must use https (plain http is allowed only for localhost)")
	}
	return nil
}
