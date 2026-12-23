package setup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"golang.org/x/term"
)

// Terminal is where the questions are asked. The caller supplies it, so tests need no real terminal.
type Terminal interface {
	io.Writer
	// Line prints prompt and reads one line.
	Line(ctx context.Context, prompt string) (string, error)
	// Secret prints prompt and reads one line without showing it.
	Secret(ctx context.Context, prompt string) (string, error)
}

// TTY is a Terminal on two open files.
type TTY struct {
	In  *os.File
	Out *os.File
}

// IsTerminal reports whether questions may be asked: both files are terminals and the process can read, which
// a background job cannot.
func (t TTY) IsTerminal() bool {
	fd := int(t.In.Fd())
	return term.IsTerminal(fd) && term.IsTerminal(int(t.Out.Fd())) && inForeground(fd)
}

func (t TTY) Write(p []byte) (int, error) { return t.Out.Write(p) }

// Line implements Terminal.
func (t TTY) Line(ctx context.Context, prompt string) (string, error) {
	fmt.Fprint(t.Out, prompt)
	return t.wait(ctx, func() (string, error) { return readLine(t.In) })
}

// Secret implements Terminal. The terminal shows what is typed again however the read ends, also when ctx
// is cancelled by Ctrl-C while nothing has been read.
func (t TTY) Secret(ctx context.Context, prompt string) (string, error) {
	fd := int(t.In.Fd())
	state, err := term.GetState(fd)
	if err != nil {
		return "", fmt.Errorf("read a hidden answer: %w", err)
	}
	// Ctrl-\ would end the program while the terminal hides what is typed; here it counts as Ctrl-C.
	ctx, stop := signal.NotifyContext(ctx, syscall.SIGQUIT)
	defer stop()
	fmt.Fprint(t.Out, prompt)
	answer, err := t.wait(ctx, func() (string, error) {
		b, err := term.ReadPassword(fd)
		return string(b), err
	})
	if err != nil {
		_ = term.Restore(fd, state)
		return "", err
	}
	fmt.Fprintln(t.Out) // the Enter was not shown either
	return answer, nil
}

// wait runs read, which cannot be interrupted, and gives up on it when ctx ends.
func (t TTY) wait(ctx context.Context, read func() (string, error)) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	type result struct {
		text string
		err  error
	}
	done := make(chan result, 1)
	go func() {
		text, err := read()
		done <- result{text, err}
	}()
	select {
	case <-ctx.Done():
		fmt.Fprintln(t.Out)
		return "", ctx.Err()
	case r := <-done:
		if r.err != nil {
			fmt.Fprintln(t.Out)
		}
		return r.text, r.err
	}
}

// readLine reads byte by byte, so nothing typed ahead is taken from the next question.
func readLine(r io.Reader) (string, error) {
	var line strings.Builder
	b := make([]byte, 1)
	for {
		n, err := r.Read(b)
		if n == 1 {
			if b[0] == '\n' {
				return strings.TrimSuffix(line.String(), "\r"), nil
			}
			line.WriteByte(b[0])
		}
		if errors.Is(err, io.EOF) {
			return "", io.EOF
		}
		if err != nil {
			return "", err
		}
	}
}
