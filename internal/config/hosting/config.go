// Package hosting parses and validates the runtime configuration of Hosting.
package hosting

import (
	"errors"
	"fmt"
	"net"
	"strings"

	"github.com/safari3308/audiobook/internal/config"
)

const (
	defaultAddr = "0.0.0.0:8080"
	// RefusedStudioMode is returned when the legacy mode selects Studio.
	RefusedStudioMode = "Studio is now a program of its own: audiobook"
)

// Config is the validated runtime configuration of Hosting.
type Config struct {
	Addr    string
	DataDir string
	// PublishToken is the optional shared secret; without it only paired Studios can publish (spec 027).
	PublishToken string
	// Storage selects where Hosting keeps the Library.
	Storage Storage
	// DevNoAuth lets Listener routes work without sign-in. It is accepted only when Hosting listens on a
	// loopback address, and is meant for local development until OIDC sign-in exists.
	DevNoAuth bool
}

// Load reads flags and environment variables for Hosting and validates them, including legacy
// Storage environment settings. It never reads Studio's settings file.
func Load(args []string, getenv func(string) string) (Config, error) {
	cfg, err := LoadBase(args, getenv)
	if err != nil {
		return Config{}, err
	}
	storage, err := LoadStorage(getenv)
	if err != nil {
		return Config{}, err
	}
	cfg.Storage = storage
	return cfg, nil
}

// LoadBase reads flags and non-Storage environment variables for Hosting (addr, data dir,
// publish token, dev flag). Storage settings are loaded separately from app.db or env (ADR-0015).
func LoadBase(args []string, getenv func(string) string) (Config, error) {
	fs, modeFlag, addrFlag, dataDirFlag := config.Flags("audiobook-hosting")
	if err := fs.Parse(args); err != nil {
		return Config{}, fmt.Errorf("parse flags: %w", err)
	}
	mode := config.FirstNonEmpty(*modeFlag, getenv("AUDIOBOOK_MODE"))
	if err := config.CheckMode(mode, "hosting", "studio", RefusedStudioMode); err != nil {
		return Config{}, err
	}
	if fs.NArg() > 0 {
		// The argument is not quoted: it could be a pasted secret.
		return Config{}, errors.New("unexpected argument; the command is storage, and comes first")
	}

	addr := config.FirstNonEmpty(*addrFlag, getenv("AUDIOBOOK_ADDR"), defaultAddr)
	if _, _, err := net.SplitHostPort(addr); err != nil {
		return Config{}, fmt.Errorf("invalid listen address %q: %w", addr, err)
	}

	dataDir := config.FirstNonEmpty(*dataDirFlag, getenv("AUDIOBOOK_DATA_DIR"), config.LegacyDataDir)
	devNoAuth := strings.EqualFold(strings.TrimSpace(getenv("AUDIOBOOK_DEV_NO_AUTH")), "true")
	if devNoAuth && !config.IsLoopback(addr) {
		return Config{}, errors.New("AUDIOBOOK_DEV_NO_AUTH=true is allowed only for Hosting on a loopback address")
	}

	return Config{
		Addr:         addr,
		DataDir:      dataDir,
		PublishToken: getenv("AUDIOBOOK_PUBLISH_TOKEN"),
		DevNoAuth:    devNoAuth,
	}, nil
}

// EnsureDataDir creates the data directory with owner-only permissions.
func (c Config) EnsureDataDir() error { return config.EnsureDataDir(c.DataDir) }
