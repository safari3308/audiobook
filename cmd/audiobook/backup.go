package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/safari3308/audiobook/internal/backup"
	"github.com/safari3308/audiobook/internal/config"
	"github.com/safari3308/audiobook/internal/disk"
	"github.com/safari3308/audiobook/internal/setup"
)

const (
	backupUsage  = "usage: audiobook backup [--book ID]... [--with-cache] [--data-dir DIR] [--addr HOST:PORT] [file.zip]"
	restoreUsage = "usage: audiobook restore [--dry-run] [--data-dir DIR] [--addr HOST:PORT] file.zip"
)

// holdDataDir takes the data folder for a Studio and finishes a restore that was interrupted. A folder that
// cannot be locked at all does not keep Studio from starting; one that another process holds does.
func holdDataDir(dataDir string, out io.Writer) (release func(), err error) {
	release, err = disk.Lock(dataDir)
	if errors.Is(err, disk.ErrLocked) {
		return nil, fmt.Errorf("%s: %w; only one can use a data folder", dataDir, err)
	}
	if err != nil && backup.Pending(dataDir) {
		// Starting would show a list without the Book that waits to be put back.
		return nil, fmt.Errorf("a restore did not finish in %s, and it can only be put right with the folder locked: %w", dataDir, err)
	}
	if err != nil {
		fmt.Fprintf(out, "warning: %v; do not run another Studio, `audiobook backup` or `audiobook restore` on this folder meanwhile\n", err)
		return func() {}, nil
	}
	done, err := backup.Recover(dataDir)
	for _, line := range done {
		fmt.Fprintln(out, line)
	}
	if err != nil {
		fmt.Fprintf(out, "warning: %v\n", err)
	}
	return release, nil
}

// commandArgs are the arguments of backup and restore, in any order.
type commandArgs struct {
	books             []string
	withCache, dryRun bool
	configArgs, files []string
}

func parseCommand(restore bool, args []string) (commandArgs, error) {
	var c commandArgs
	usage := backupUsage
	fs := flag.NewFlagSet("audiobook", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	if restore {
		usage = restoreUsage
		fs.BoolVar(&c.dryRun, "dry-run", false, "")
	} else {
		fs.Func("book", "", func(id string) error { c.books = append(c.books, id); return nil })
		fs.BoolVar(&c.withCache, "with-cache", false, "")
	}
	for _, name := range []string{"data-dir", "addr"} {
		fs.Func(name, "", func(v string) error { c.configArgs = append(c.configArgs, "--"+name, v); return nil })
	}
	for {
		if err := fs.Parse(args); err != nil {
			return c, fmt.Errorf("%w\n%s", err, usage)
		}
		if fs.NArg() == 0 {
			break
		}
		c.files = append(c.files, fs.Arg(0))
		args = fs.Args()[1:]
	}
	if len(c.files) > 1 || restore && len(c.files) == 0 {
		return c, errors.New(usage)
	}
	return c, nil
}

func commandConfig(c commandArgs, getenv func(string) string, out io.Writer) (config.Config, error) {
	cfg, err := config.Load(c.configArgs, getenv)
	if err != nil {
		return cfg, err
	}
	if cfg.Mode != config.ModeStudio {
		return cfg, errors.New("backup and restore are for Studio; see deploy/backup.sh for Hosting")
	}
	printNotices(out, cfg)
	fmt.Fprintf(out, "Data folder: %s\n", cfg.DataDir)
	return cfg, nil
}

// takeDataDir locks the data folder for a command. A Studio from before the lock is found by asking the
// address Studio listens on. A dry run changes nothing: without a lock file no Studio that locks ever used the
// folder, and none is made.
func takeDataDir(ctx context.Context, cfg config.Config, con console, dryRun bool) (release func(), err error) {
	release = func() {}
	_, statErr := os.Lstat(filepath.Join(cfg.DataDir, disk.LockName))
	if !dryRun || statErr == nil {
		release, err = disk.Lock(cfg.DataDir)
	}
	if errors.Is(err, disk.ErrLocked) {
		return nil, fmt.Errorf("Studio is running on %s, or another backup or restore is; stop it and try again", cfg.DataDir)
	}
	if err != nil {
		return nil, err
	}
	running := con.studioRunning
	if running == nil {
		running = setup.StudioAnswers
	}
	if running(ctx, cfg.Addr) {
		release()
		return nil, fmt.Errorf("a Studio is running on %s; stop it and try again", cfg.Addr)
	}
	return release, nil
}

func runBackup(ctx context.Context, args []string, getenv func(string) string, con console, out io.Writer) error {
	c, err := parseCommand(false, args)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(out, backupHelp)
		return nil
	}
	if err != nil {
		return err
	}
	cfg, err := commandConfig(c, getenv, out)
	if err != nil {
		return err
	}
	if _, err := os.Stat(cfg.DataDir); errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("there is no Book to back up in %s", cfg.DataDir)
	}
	release, err := takeDataDir(ctx, cfg, con, false)
	if err != nil {
		return err
	}
	defer release()
	if err := recoverData(cfg.DataDir, out); err != nil {
		return err
	}

	file := "audiobook-backup-" + time.Now().Format("20060102-150405") + ".zip"
	if len(c.files) == 1 {
		file = c.files[0]
	}
	res, err := backup.Write(ctx, backup.Options{DataDir: cfg.DataDir, File: file, Books: c.books, WithCache: c.withCache})
	for _, w := range res.Warnings {
		fmt.Fprintln(out, "warning:", w)
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Backed up %d Book(s) to %s (%.1f MB), and read the file again to compare it.\n",
		len(res.Titles), file, float64(res.Bytes)/(1<<20))
	for _, t := range res.Titles {
		fmt.Fprintf(out, "  %q\n", t)
	}
	fmt.Fprintln(out, "Settings and tokens are not in the file. It holds the full text and audio of these Books: keep it private.")
	if res.Incomplete {
		return errors.New("the Backup is incomplete: see the Books marked LEFT OUT above")
	}
	return nil
}

func recoverData(dataDir string, out io.Writer) error {
	done, err := backup.Recover(dataDir)
	for _, line := range done {
		fmt.Fprintln(out, line)
	}
	return err
}

func runRestore(ctx context.Context, args []string, getenv func(string) string, con console, out io.Writer) error {
	c, err := parseCommand(true, args)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(out, restoreHelp)
		return nil
	}
	if err != nil {
		return err
	}
	cfg, err := commandConfig(c, getenv, out)
	if err != nil {
		return err
	}

	// The whole file is checked before anything is touched.
	fmt.Fprintln(out, "Checking the file...")
	archive, err := backup.Open(ctx, c.files[0])
	if err != nil {
		return fmt.Errorf("nothing was changed: %w", err)
	}
	defer func() { _ = archive.Close() }()

	_, statErr := os.Stat(cfg.DataDir)
	if !c.dryRun {
		if err := cfg.EnsureDataDir(); err != nil {
			return err
		}
	}
	if !c.dryRun || statErr == nil {
		release, err := takeDataDir(ctx, cfg, con, c.dryRun)
		if err != nil {
			return err
		}
		defer release()
	}
	if !c.dryRun {
		if err := recoverData(cfg.DataDir, out); err != nil {
			return err
		}
	} else if backup.Pending(cfg.DataDir) {
		fmt.Fprintln(out, "An earlier restore did not finish. It is put right before the next restore or Studio start, which may change the list below.")
	}

	plan, err := backup.Plan(ctx, archive, cfg.DataDir)
	if err != nil {
		return err
	}
	for _, it := range plan.Items {
		fmt.Fprintf(out, "  %q (%s): %s\n", it.Title, it.ID, it.Label())
	}
	if c.dryRun {
		fmt.Fprintln(out, "Dry run: nothing was changed.")
		return nil
	}

	writes, unanswered := 0, 0
	for i := range plan.Items {
		it := &plan.Items[i]
		if it.Action == backup.Ask {
			if con.terminal == nil {
				unanswered++
			} else if it.Take, err = askReplace(ctx, con.terminal, *it); err != nil {
				return fmt.Errorf("nothing was changed: %w", err)
			}
		}
		if it.Writes() {
			writes++
		}
	}
	if writes > 0 && con.terminal != nil {
		yes, err := confirm(ctx, con.terminal, fmt.Sprintf("Restore %d Book(s)? [y/N]: ", writes), "y", "n")
		if err != nil {
			return fmt.Errorf("nothing was changed: %w", err)
		}
		if !yes {
			fmt.Fprintln(out, "Nothing was changed.")
			return nil
		}
	}

	done, err := plan.Apply(ctx)
	for _, n := range done.Notes {
		fmt.Fprintln(out, "warning:", n)
	}
	for _, it := range done.Added {
		fmt.Fprintf(out, "Added %q.\n", it.Title)
	}
	for _, it := range done.Replaced {
		if it.Unsaved {
			fmt.Fprintf(out, "Replaced %q. The Book as it was had changes that are in no Backup: it is in %s and stays there until you delete it.\n", it.Title, it.Kept)
		} else {
			fmt.Fprintf(out, "Replaced %q. The Book as it was is in %s\n", it.Title, it.Kept)
		}
	}
	if err != nil {
		if len(done.Added)+len(done.Replaced) == 0 {
			return fmt.Errorf("the restore stopped: %w", err)
		}
		return fmt.Errorf("the restore stopped after the Books above; every Book is whole, run it again for the rest: %w", err)
	}
	if writes == 0 {
		fmt.Fprintln(out, "No Book was changed.")
	}
	if unanswered > 0 {
		return fmt.Errorf("%d Book(s) marked \"ask\" above were kept as they are: run restore in a terminal to choose", unanswered)
	}
	return nil
}

func askReplace(ctx context.Context, t setup.Terminal, it backup.Item) (bool, error) {
	return confirm(ctx, t, fmt.Sprintf("%q: keep mine, or replace it with the one in the file? [K/r]: ", it.Title), "r", "k")
}

// confirm asks until the answer is one of the two letters or their words. Enter is no.
func confirm(ctx context.Context, t setup.Terminal, question, yes, no string) (bool, error) {
	words := map[string]string{"y": "yes", "n": "no", "r": "replace", "k": "keep"}
	for {
		answer, err := t.Line(ctx, question)
		if err != nil {
			return false, err
		}
		switch strings.ToLower(strings.TrimSpace(answer)) {
		case yes, words[yes]:
			return true, nil
		case "", no, words[no]:
			return false, nil
		}
		fmt.Fprintf(t, "Type %s or %s.\n", yes, no)
	}
}
