package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"

	"github.com/safari3308/audiobook/internal/config"
	"github.com/safari3308/audiobook/internal/setup"
)

// runSetup handles `audiobook setup [--data-dir DIR] [--addr HOST:PORT]`: it asks the questions again and
// does not start Studio.
func runSetup(ctx context.Context, args []string, getenv func(string) string, con console, out io.Writer) error {
	if slices.ContainsFunc(args, func(a string) bool { return a == "-h" || a == "-help" || a == "--help" }) {
		fmt.Fprintln(out, setupHelp)
		return nil
	}
	if con.terminal == nil {
		return errors.New("audiobook setup asks questions and needs a terminal (both its input and output), in the foreground")
	}
	// Before Load, whose advice about --data-dir would not help here.
	if config.HomeDir(getenv) == "" {
		return errors.New("setup needs a home folder for its settings; there is none")
	}
	cfg, err := config.Load(args, getenv)
	if err != nil {
		return err
	}
	if cfg.Mode != config.ModeStudio {
		return errors.New("audiobook setup is for Studio; Hosting takes its settings from flags and environment")
	}
	printNotices(out, cfg)
	if err := askSettings(ctx, args, cfg, getenv, con); err != nil {
		return err
	}
	fmt.Fprintln(out, "A Studio that is running uses them after a restart.")
	return nil
}

func askSettings(ctx context.Context, args []string, cfg config.Config, getenv func(string) string, con console) error {
	return setup.Run(ctx, setup.Options{
		Terminal: con.terminal, Getenv: getenv, Addr: cfg.Addr, FlagDataDir: config.FlagDataDir(args),
		CheckTTS: con.checkTTS, StudioRunning: con.studioRunning,
	})
}

func printNotices(out io.Writer, cfg config.Config) {
	for _, n := range cfg.Notices {
		fmt.Fprintln(out, n)
	}
}
