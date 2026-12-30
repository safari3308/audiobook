// Command audiobook runs the Studio or Hosting half of the audiobook app.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/safari3308/audiobook/internal/activity"
	"github.com/safari3308/audiobook/internal/audiomove"
	"github.com/safari3308/audiobook/internal/auth"
	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/bookmark"
	"github.com/safari3308/audiobook/internal/config"
	hostingcfg "github.com/safari3308/audiobook/internal/config/hosting"
	studiocfg "github.com/safari3308/audiobook/internal/config/studio"
	"github.com/safari3308/audiobook/internal/dictionary"
	"github.com/safari3308/audiobook/internal/narrate"
	"github.com/safari3308/audiobook/internal/pairing"
	"github.com/safari3308/audiobook/internal/progress"
	"github.com/safari3308/audiobook/internal/server/hosting"
	"github.com/safari3308/audiobook/internal/server/studio"
	"github.com/safari3308/audiobook/internal/setup"
	"github.com/safari3308/audiobook/internal/tts"
	"github.com/safari3308/audiobook/internal/version"
	"github.com/safari3308/audiobook/web"
)

const shutdownTimeout = 5 * time.Second

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	webFS, err := web.DistFS()
	if err != nil {
		fmt.Fprintln(os.Stderr, "audiobook:", err)
		os.Exit(1)
	}
	con := console{}
	if tty := (setup.TTY{In: os.Stdin, Out: os.Stdout}); tty.IsTerminal() {
		con.terminal = tty
	}
	if err := runWith(ctx, os.Args[1:], os.Getenv, con, os.Stdout, webFS); err != nil {
		fmt.Fprintln(os.Stderr, "audiobook:", err)
		os.Exit(1)
	}
}

// console is how questions are asked.
type console struct {
	// terminal is nil when nobody can answer.
	terminal setup.Terminal
	// Replaced by tests.
	checkTTS      func(ctx context.Context, service tts.Endpoint) error
	studioRunning func(ctx context.Context, addr string) bool
}

// run starts the server without anyone to ask.
func run(ctx context.Context, args []string, getenv func(string) string, out io.Writer, webFS fs.FS) error {
	return runWith(ctx, args, getenv, console{}, out, webFS)
}

// runWith starts the server and blocks until ctx is cancelled or the server fails.
func runWith(ctx context.Context, args []string, getenv func(string) string, con console, out io.Writer, webFS fs.FS) error {
	if len(args) > 0 {
		switch args[0] {
		case "storage":
			return runStorage(ctx, args[1:], getenv, out)
		case "setup":
			return runSetup(ctx, args[1:], getenv, con, out)
		case "tts":
			return runTTS(ctx, args[1:], getenv, out)
		case "backup":
			return runBackup(ctx, args[1:], getenv, con, out)
		case "restore":
			return runRestore(ctx, args[1:], getenv, con, out)
		}
	}
	if config.PeekMode(args, getenv) == "hosting" {
		return runHosting(ctx, args, getenv, out, webFS)
	}
	cfg, err := studiocfg.Load(args, getenv)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(out, mainHelp)
		return nil
	}
	if err != nil {
		return err
	}
	if con.terminal != nil && cfg.SettingsFile != "" && !cfg.HasSettings {
		if err := askSettings(ctx, args, cfg, getenv, con); err != nil {
			return err
		}
		if cfg, err = studiocfg.Load(args, getenv); err != nil {
			return err
		}
	}
	if err := cfg.CheckTTSSettings(); err != nil {
		return err
	}
	signIn, err := studioSignIn(cfg)
	if err != nil {
		return err
	}
	printNotices(out, cfg)
	if cfg.LegacyData {
		fmt.Fprintf(out, "using ./data, which has Books; run `audiobook setup` in this folder to copy them to %s\n",
			studiocfg.DefaultDataDir(config.HomeDir(getenv)))
	}
	if err := cfg.EnsureDataDir(); err != nil {
		return err
	}
	release, err := holdDataDir(cfg.DataDir, out)
	if err != nil {
		return err
	}
	defer release()

	ln, err := net.Listen("tcp", cfg.Addr)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}

	var deps studio.Deps
	deps.Activity = studio.NewActivity(cfg)
	deps.Activity.Report(activity.Entry{Source: activity.SourceStudio, Kind: studio.KindStudioStarted, Name: version.Version})
	store, err := book.NewStore(filepath.Join(cfg.DataDir, "books"))
	if err != nil {
		return err
	}
	deps.Books = store
	if signIn != nil {
		deps.Auth = auth.New(*signIn)
	}
	client, voices := ttsService(cfg, tts.NewMonitor(deps.Activity))
	enc := narrate.FFmpeg{}
	narration := narrate.NewManager(store, client, enc)
	deps.Narration = &studio.Narration{TTS: client, Manager: narration, FFmpegAvailable: enc.Available, Voices: voices}
	deps.Publish, deps.Connection = hostingConnection(cfg, store, narration, deps.Activity)
	srv := &http.Server{Handler: studio.New(cfg, webFS, version.Version, deps), ReadHeaderTimeout: 10 * time.Second}
	fmt.Fprintf(out, "audiobook %s (studio) listening on %s\n", version.Version, ln.Addr())
	if signIn != nil {
		fmt.Fprintf(out, "sign-in is on: open Studio at %s\n", signIn.PublicURL)
	}
	if !config.IsLoopback(cfg.Addr) {
		fmt.Fprintln(out, "warning: Studio is reachable from the network; it has no login")
	}

	errCh := make(chan error, 1)
	go func() { errCh <- srv.Serve(ln) }()

	select {
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		if deps.Activity != nil {
			deps.Activity.CloseSubscribers() // open Studio tabs must not hold Shutdown back
		}
		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			_ = srv.Close()
			return fmt.Errorf("shutdown: %w", err)
		}
		return nil
	}
}

func runHosting(ctx context.Context, args []string, getenv func(string) string, out io.Writer, webFS fs.FS) error {
	cfg, err := hostingcfg.Load(args, getenv)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(out, mainHelp)
		return nil
	}
	if err != nil {
		return err
	}
	if err := cfg.EnsureDataDir(); err != nil {
		return err
	}
	ln, err := net.Listen("tcp", cfg.Addr)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}

	var deps hosting.Deps
	lib, err := openStorage(cfg.Storage, cfg.DataDir)
	if err != nil {
		return fmt.Errorf("open %s storage: %w", cfg.Storage.Kind, err)
	}
	deps.Library, deps.PublishToken = lib, cfg.PublishToken
	prog, err := progress.Open(filepath.Join(cfg.DataDir, "app.db"))
	if err != nil {
		return fmt.Errorf("open progress database: %w", err)
	}
	defer func() { _ = prog.Close() }()
	deps.Progress = prog
	// Only several Storages have moves, and the queue must be there before the cleanup starts.
	if mover, ok := lib.(audiomove.Library); ok && len(cfg.Storage.Audio) > 0 {
		moves, err := audiomove.New(prog.DB(), mover)
		if err != nil {
			return err
		}
		defer startMoves(ctx, moves)() // before app.db closes
		deps.Moves = moves
	}
	if deps.Bookmarks, err = bookmark.NewStore(prog.DB(), nil); err != nil {
		return err
	}
	tokens, err := pairing.NewStore(prog.DB(), nil)
	if err != nil {
		return err
	}
	deps.Pairing = &hosting.HostingPairing{Codes: pairing.NewCodes(nil), Tokens: tokens}
	dict, err := dictionary.Open(filepath.Join(cfg.DataDir, "dictionary.db"))
	if err != nil {
		return fmt.Errorf("open dictionary cache: %w", err)
	}
	defer func() { _ = dict.Close() }()
	deps.Dictionary = dict
	authCfg, err := auth.LoadConfig(getenv)
	if err != nil {
		return err
	}
	if authCfg != nil {
		deps.Auth = auth.New(*authCfg)
	} else if !cfg.DevNoAuth {
		fmt.Fprintln(out, "warning: sign-in is not configured (AUDIOBOOK_OIDC_ISSUER); the Library is closed")
	}
	gcCtx, stopGC := context.WithCancel(ctx)
	gcDone := make(chan struct{})
	go func() { defer close(gcDone); gcLoop(gcCtx, lib) }()
	defer func() { stopGC(); <-gcDone }() // stopping aborts the delete in progress
	srv := &http.Server{Handler: hosting.New(cfg, webFS, version.Version, deps), ReadHeaderTimeout: 10 * time.Second}
	fmt.Fprintf(out, "audiobook %s (hosting) listening on %s\n", version.Version, ln.Addr())

	errCh := make(chan error, 1)
	go func() { errCh <- srv.Serve(ln) }()

	select {
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			_ = srv.Close()
			return fmt.Errorf("shutdown: %w", err)
		}
		return nil
	}
}

// studioSignIn is the sign-in Studio starts with, nil when it is off. A half setup, or an address that others
// on the network can reach, stops the start: Studio never starts open because of it (spec 029).
func studioSignIn(cfg studiocfg.Config) (*auth.Config, error) {
	if !cfg.SignInOn() {
		return nil, nil
	}
	if !config.IsLoopback(cfg.Addr) || cfg.AllowInsecureLAN {
		return nil, errors.New("with sign-in Studio listens on a loopback address only: remove AUDIOBOOK_ALLOW_INSECURE_LAN " +
			"and use a loopback --addr or AUDIOBOOK_ADDR, or turn sign-in off with `audiobook setup`")
	}
	return auth.LoadStudioConfig(cfg.SignInValue)
}
