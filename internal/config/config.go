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
	"path/filepath"
	"strconv"
	"strings"

	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/tts"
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
	// LegacyDataDir is Hosting's default data folder, and where Studio kept its Books before ~/.audiobook.
	LegacyDataDir = "./data"
	// DefaultTTSURL is where the TTS service listens when nothing says otherwise.
	DefaultTTSURL = "http://127.0.0.1:8000"
	dataDirPerm   = 0o700
)

// Config is the validated runtime configuration.
type Config struct {
	Mode    Mode
	Addr    string
	DataDir string
	// TTSURL and TTSToken locate the TTS Service; only Studio uses them. TTSToken is a secret. TTSAPI is the
	// API it speaks, and TTSModel the model to ask an OpenAI-compatible one for.
	TTSURL   string
	TTSToken string
	TTSAPI   string
	TTSModel string
	// PublishURL is the Hosting base URL Studio publishes to (Studio only). PublishToken is what Studio sends:
	// the shared secret, or its Studio Token. On Hosting it is the shared secret, which is optional: without it
	// only paired Studios can publish (spec 027).
	PublishURL   string
	PublishToken string
	// The next fields say where the two above come from in Studio (spec 027). PublishPaired: the token is the
	// saved Studio Token. The Saved values are that pairing, whether or not it is used.
	PublishPaired     bool
	PublishEnvURL     bool
	PublishEnvToken   bool
	SavedPublishURL   string
	SavedPublishToken string
	// Storage selects where Hosting keeps the Library (Hosting only).
	Storage Storage
	// DevNoAuth lets Listener routes work without sign-in. It is accepted only when Hosting listens on a
	// loopback address, and is meant for local development until OIDC sign-in exists.
	DevNoAuth bool
	// SettingsFile is Studio's settings file, empty for Hosting or without a home folder. HasSettings reports
	// that it exists.
	SettingsFile string
	HasSettings  bool
	// LegacyData reports that DataDir is the old "./data", because the Books are still there.
	LegacyData bool
	// Notices are lines to print before Studio starts. They never hold a secret.
	Notices []string
	// SignIn holds the settings of Studio's sign-in that are there, by the name of their environment variable
	// (spec 029). It holds secrets.
	SignIn map[string]string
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

// FlagDataDir is the value of --data-dir in args, or "".
func FlagDataDir(args []string) string {
	fs, _, _, dataDir := flags()
	if fs.Parse(args) != nil {
		return ""
	}
	return *dataDir
}

func flags() (*flag.FlagSet, *string, *string, *string) {
	fs := flag.NewFlagSet("audiobook", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return fs,
		fs.String("mode", "", "run mode: studio (default) or hosting (env AUDIOBOOK_MODE)"),
		fs.String("addr", "", "listen address (env AUDIOBOOK_ADDR)"),
		fs.String("data-dir", "", "data directory (env AUDIOBOOK_DATA_DIR)")
}

// Load reads flags, environment variables and, for Studio, the settings file, and validates them. Each
// setting comes from the first of these that has it, then from the default. Without a mode the app is Studio.
// getenv is os.Getenv in production and a map lookup in tests.
func Load(args []string, getenv func(string) string) (Config, error) {
	fs, modeFlag, addrFlag, dataDirFlag := flags()
	if err := fs.Parse(args); err != nil {
		return Config{}, fmt.Errorf("parse flags: %w", err)
	}

	mode := firstNonEmpty(*modeFlag, getenv("AUDIOBOOK_MODE"), string(ModeStudio))
	m, err := parseMode(mode)
	if err != nil {
		return Config{}, err
	}
	if m == ModeStudio && fs.NArg() > 0 {
		// The argument is not quoted: it could be a pasted secret.
		return Config{}, errors.New("unexpected argument; the commands are backup, restore, setup, storage and tts, and come first")
	}

	addr := firstNonEmpty(*addrFlag, getenv("AUDIOBOOK_ADDR"))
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

	cfg := Config{Mode: m, Addr: addr, TTSToken: getenv("AUDIOBOOK_TTS_TOKEN")}
	if m == ModeStudio {
		if err := cfg.loadStudio(*dataDirFlag, getenv); err != nil {
			return Config{}, err
		}
	} else {
		// Hosting takes everything from flags and environment and never reads the settings file.
		cfg.DataDir = firstNonEmpty(*dataDirFlag, getenv("AUDIOBOOK_DATA_DIR"), LegacyDataDir)
		ttsURL := firstNonEmpty(getenv("AUDIOBOOK_TTS_URL"), DefaultTTSURL)
		u, err := url.Parse(ttsURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return Config{}, errors.New("invalid AUDIOBOOK_TTS_URL: use an http(s) URL")
		}
		cfg.TTSURL = strings.TrimRight(ttsURL, "/")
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

	cfg.DevNoAuth, cfg.Storage = devNoAuth, storage
	cfg.PublishURL, cfg.PublishToken = publishURL, getenv("AUDIOBOOK_PUBLISH_TOKEN")
	if m == ModeStudio {
		cfg.resolvePublish()
	}
	cfg.AllowInsecureLAN = m == ModeStudio && allowLAN
	return cfg, nil
}

// loadStudio fills the settings that Studio also takes from the settings file.
func (c *Config) loadStudio(flagDataDir string, getenv func(string) string) error {
	home := HomeDir(getenv)
	var saved Settings
	if home != "" {
		var err error
		path := SettingsPath(home)
		if saved, err = ReadSettings(path); err != nil {
			return err
		}
		c.SettingsFile, c.HasSettings, c.Notices = path, saved.Answered(), saved.Warnings
		if saved.Exists {
			fixed, err := SecureSettings(path)
			if err != nil {
				return err
			}
			if fixed {
				c.Notices = append(c.Notices, "others could read "+path+"; it is now private (0600)")
			}
		}
	}

	c.DataDir = firstNonEmpty(flagDataDir, DataDirFromEnv(firstNonEmpty(getenv("AUDIOBOOK_DATA_DIR")), home),
		ExpandHome(saved.Values[SettingDataDir], home))
	if c.DataDir == "" {
		if home == "" {
			return errors.New("no home folder: give the folder for the Books with --data-dir")
		}
		c.DataDir = DefaultDataDir(home)
		// An update must never show an empty list instead of the Books that are in ./data.
		if !saved.Answered() && !book.HasBooks(c.DataDir) && book.HasBooks(LegacyDataDir) {
			c.DataDir, c.LegacyData = LegacyDataDir, true
		}
	}

	// With settings there is no copy any more, so say where the Books are instead of only showing none.
	if saved.Answered() && !book.HasBooks(c.DataDir) && book.HasBooks(LegacyDataDir) {
		old, err := filepath.Abs(LegacyDataDir)
		if err != nil {
			return fmt.Errorf("old data folder: %w", err)
		}
		c.Notices = append(c.Notices, fmt.Sprintf(
			"%s has no Books, and %s has some; to use those, run `audiobook setup` and give that folder for the Books",
			c.DataDir, old))
	}

	c.SavedPublishURL, c.SavedPublishToken = saved.Values[SettingPublishURL], saved.Values[SettingPublishToken]
	c.SignIn = loadSignIn(saved, getenv)

	endpoint, notices, err := resolveTTS(saved, getenv, tts.Endpoint{Token: c.TTSToken})
	if err != nil {
		return err
	}
	c.TTSURL, c.TTSToken, c.TTSAPI, c.TTSModel = endpoint.URL, endpoint.Token, endpoint.API, endpoint.Model
	c.Notices = append(c.Notices, notices...)
	return nil
}

// resolvePublish mixes the Hosting settings of the environment with the saved pairing. The environment wins,
// and a saved Studio Token is used only for the address it was paired with.
func (c *Config) resolvePublish() {
	c.PublishEnvURL, c.PublishEnvToken = c.PublishURL != "", c.PublishToken != ""
	if c.PublishURL == "" {
		c.PublishURL = strings.TrimRight(c.SavedPublishURL, "/")
	}
	if c.PublishEnvToken || c.SavedPublishToken == "" {
		return
	}
	if c.PublishURL != "" && SameAddress(c.PublishURL, c.SavedPublishURL) {
		c.PublishToken, c.PublishPaired = c.SavedPublishToken, true
		return
	}
	c.Notices = append(c.Notices, "the saved Studio Token is not used: it was saved for another address than AUDIOBOOK_PUBLISH_URL")
}

// resolveTTS chooses each setting of the TTS Service from given, the environment, the settings file and the
// default, in this order. given.Token is the token of the environment.
func resolveTTS(saved Settings, getenv func(string) string, given tts.Endpoint) (tts.Endpoint, []string, error) {
	out := tts.Endpoint{Token: given.Token}
	ttsURL := firstNonEmpty(given.URL, getenv("AUDIOBOOK_TTS_URL"), saved.Values[SettingTTSURL], DefaultTTSURL)
	if err := ValidateTTSURL(ttsURL); err != nil {
		name := "AUDIOBOOK_TTS_URL" // the file's own value is already checked
		if given.URL != "" {
			name = "--url"
		}
		return out, nil, fmt.Errorf("invalid %s: it %w", name, err)
	}
	out.URL = strings.TrimRight(ttsURL, "/")

	out.API = firstNonEmpty(given.API, getenv("AUDIOBOOK_TTS_API"), saved.Values[SettingTTSAPI], tts.APIAudiobook)
	if err := ValidateTTSAPI(out.API); err != nil {
		name := "AUDIOBOOK_TTS_API"
		if given.API != "" {
			name = "--api"
		}
		return out, nil, fmt.Errorf("invalid %s: it %w", name, err)
	}
	out.Model = firstNonEmpty(given.Model, getenv("AUDIOBOOK_TTS_MODEL"), saved.Values[SettingTTSModel])
	if err := ValidateTTSModel(out.Model); err != nil {
		name := "AUDIOBOOK_TTS_MODEL"
		if given.Model != "" {
			name = "--model"
		}
		return out, nil, fmt.Errorf("invalid %s: it %w", name, err)
	}

	// A saved token is sent only to the address it was saved with.
	var notices []string
	if token := saved.Values[SettingTTSToken]; out.Token == "" && token != "" {
		if SameAddress(out.URL, firstNonEmpty(saved.Values[SettingTTSURL], DefaultTTSURL)) {
			out.Token = token
		} else {
			other := "AUDIOBOOK_TTS_URL"
			if given.URL != "" {
				other = "--url"
			}
			notices = append(notices, "the saved TTS token is not used: it was saved for another address than "+other)
		}
	}
	return out, notices, nil
}

// CheckTTSSettings reports what is missing to use the TTS Service. It is asked only when the Studio starts,
// after the first-run questions had their chance.
func (c Config) CheckTTSSettings() error {
	if c.TTSAPI == tts.APIOpenAI && c.TTSModel == "" {
		return errors.New("the OpenAI-compatible TTS API needs a model: run `audiobook setup` or set AUDIOBOOK_TTS_MODEL")
	}
	return nil
}

// LoadTTS resolves the settings of the TTS Service alone, for `audiobook tts check`. The empty fields of
// given come from the environment and the settings file; the token never comes from given.
func LoadTTS(getenv func(string) string, given tts.Endpoint) (tts.Endpoint, []AddedVoice, []string, error) {
	var saved Settings
	if home := HomeDir(getenv); home != "" {
		var err error
		if saved, err = ReadSettings(SettingsPath(home)); err != nil {
			return tts.Endpoint{}, nil, nil, err
		}
	}
	given.Token = getenv("AUDIOBOOK_TTS_TOKEN")
	out, notices, err := resolveTTS(saved, getenv, given)
	return out, saved.Voices, notices, err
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
