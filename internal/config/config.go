// Package config holds the configuration helpers shared by Studio and Hosting.
package config

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	// LegacyDataDir is Hosting's default data folder, and where Studio kept its Books before ~/.audiobook.
	LegacyDataDir = "./data"
	// DataDirPerm is the permission mode used when creating data and settings folders.
	DataDirPerm = 0o700
)

// Flags returns the common FlagSet for a binary. The legacy --mode flag is accepted so it can be checked
// against the binary; help text is printed by the caller and does not list it.
func Flags(name string) (fs *flag.FlagSet, modeFlag, addrFlag, dataDirFlag *string) {
	fs = flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return fs,
		fs.String("mode", "", ""),
		fs.String("addr", "", "listen address (env AUDIOBOOK_ADDR)"),
		fs.String("data-dir", "", "data directory (env AUDIOBOOK_DATA_DIR)")
}

// FlagDataDir is the value of --data-dir in args, or "".
func FlagDataDir(args []string) string {
	fs, _, _, dataDir := Flags("audiobook")
	if fs.Parse(args) != nil {
		return ""
	}
	return *dataDir
}

// PeekMode returns the legacy mode selected by --mode or AUDIOBOOK_MODE, or "" when neither is set.
func PeekMode(args []string, getenv func(string) string) string {
	fs, modeFlag, _, _ := Flags("audiobook")
	_ = fs.Parse(args)
	return strings.ToLower(strings.TrimSpace(FirstNonEmpty(*modeFlag, getenv("AUDIOBOOK_MODE"))))
}

// CheckMode validates a legacy --mode / AUDIOBOOK_MODE value for a binary that serves only want.
// An empty value or want is accepted; other refuses with otherMsg; anything else is an error.
func CheckMode(mode, want, other, otherMsg string) error {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "", want:
		return nil
	case other:
		return errors.New(otherMsg)
	default:
		return fmt.Errorf("unknown mode %q: use studio or hosting", mode)
	}
}

// HomeDir returns the user's home folder, or "" when there is none. It reads only getenv, so a test never
// reaches the real one by accident.
func HomeDir(getenv func(string) string) string {
	name := "HOME"
	if runtime.GOOS == "windows" {
		name = "USERPROFILE"
	}
	if dir := getenv(name); filepath.IsAbs(dir) {
		return filepath.Clean(dir)
	}
	return ""
}

// EnsureDataDir creates dir with owner-only permissions.
func EnsureDataDir(dir string) error {
	if err := os.MkdirAll(dir, DataDirPerm); err != nil {
		return fmt.Errorf("create data dir: %w", err)
	}
	return nil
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

// FirstNonEmpty returns the first trimmed non-empty string.
func FirstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
