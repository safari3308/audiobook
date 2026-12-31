// Command audiobook-hosting runs the Hosting half of the audiobook app.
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
	"sync"
	"syscall"
	"time"

	"github.com/safari3308/audiobook/internal/audiomove"
	"github.com/safari3308/audiobook/internal/auth"
	"github.com/safari3308/audiobook/internal/bookmark"
	hostingcfg "github.com/safari3308/audiobook/internal/config/hosting"
	"github.com/safari3308/audiobook/internal/dictionary"
	"github.com/safari3308/audiobook/internal/pairing"
	"github.com/safari3308/audiobook/internal/progress"
	"github.com/safari3308/audiobook/internal/secretbox"
	"github.com/safari3308/audiobook/internal/server/hosting"
	"github.com/safari3308/audiobook/internal/storage"
	"github.com/safari3308/audiobook/internal/storagesettings"
	"github.com/safari3308/audiobook/internal/version"
	"github.com/safari3308/audiobook/web"
)

const shutdownTimeout = 5 * time.Second

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	webFS, err := web.DistFS()
	if err != nil {
		fmt.Fprintln(os.Stderr, "audiobook-hosting:", err)
		os.Exit(1)
	}
	if err := run(ctx, os.Args[1:], os.Getenv, os.Stdout, webFS); err != nil {
		fmt.Fprintln(os.Stderr, "audiobook-hosting:", err)
		os.Exit(1)
	}
}

// run starts Hosting and blocks until ctx is cancelled or the server fails.
func run(ctx context.Context, args []string, getenv func(string) string, out io.Writer, webFS fs.FS) error {
	if len(args) > 0 {
		switch args[0] {
		case "storage":
			return runStorage(ctx, args[1:], getenv, out)
		case "setup", "tts", "backup", "restore":
			return fmt.Errorf("%s is a command of audiobook", args[0])
		}
	}
	cfg, err := hostingcfg.LoadBase(args, getenv)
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

	authCfg, err := auth.LoadConfig(getenv)
	if err != nil {
		return err
	}
	signer, err := buildUploadSigner(getenv, authCfg, cfg, ln.Addr().String())
	if err != nil {
		return err
	}
	box, err := secretbox.LoadKey(getenv)
	if err != nil {
		return err
	}
	prog, err := progress.Open(filepath.Join(cfg.DataDir, "app.db"))
	if err != nil {
		return fmt.Errorf("open progress database: %w", err)
	}
	defer func() { _ = prog.Close() }()

	mgr, err := storagesettings.NewManager(storagesettings.Options{
		DB:      prog.DB(),
		Box:     box,
		Env:     storage.Env{StorageRoot: storageRoot(getenv, cfg.DataDir)},
		DataDir: cfg.DataDir,
		Getenv:  getenv,
		Signer:  signer,
	})
	if err != nil {
		return fmt.Errorf("open storage settings: %w", err)
	}
	defer func() { _ = mgr.Close() }() // before app.db closes

	moves, err := audiomove.New(prog.DB(), mgr.MoveLibrary())
	if err != nil {
		return err
	}
	mgr.SetMoves(moves)

	events := hosting.NewAdminEvents()
	var seenDoneMu sync.Mutex
	seenDone := map[int64]bool{}
	moves.SetOnChange(func(list []audiomove.Move) {
		events.EmitMoves(list)
		newlyDone := false
		seenDoneMu.Lock()
		for _, m := range list {
			if m.State == audiomove.Done && !seenDone[m.ID] {
				seenDone[m.ID] = true
				newlyDone = true
			}
		}
		seenDoneMu.Unlock()
		if newlyDone {
			events.WakeFreeing()
		}
	})
	mgr.SetOnStateChange(func() {
		events.EmitInvalidation(hosting.EventStorages)
		events.WakeFreeing()
	})
	watchCtx, stopWatch := context.WithCancel(ctx)
	watchDone := make(chan struct{})
	go func() {
		defer close(watchDone)
		events.WatchFreeing(watchCtx.Done(), mgr.Library().Freeing, 0)
	}()
	defer func() {
		stopWatch()
		<-watchDone
	}()

	var deps hosting.Deps
	deps.Library = mgr.Library()
	deps.Moves = moves
	deps.StorageAdmin = mgr
	deps.Events = events
	deps.PublishToken = cfg.PublishToken
	deps.UploadSigner = signer
	deps.Progress = prog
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
	if authCfg != nil {
		deps.Auth = auth.New(*authCfg)
	} else if !cfg.DevNoAuth {
		fmt.Fprintln(out, "warning: sign-in is not configured (AUDIOBOOK_OIDC_ISSUER); the Library is closed")
	}
	mgr.Start(ctx)
	srv := &http.Server{Handler: hosting.New(cfg, webFS, version.Version, deps), ReadHeaderTimeout: 10 * time.Second}
	fmt.Fprintf(out, "audiobook-hosting %s listening on %s\n", version.Version, ln.Addr())

	errCh := make(chan error, 1)
	go func() { errCh <- srv.Serve(ln) }()

	select {
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		events.Close()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			_ = srv.Close()
			return fmt.Errorf("shutdown: %w", err)
		}
		return nil
	}
}
