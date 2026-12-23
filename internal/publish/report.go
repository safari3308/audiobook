package publish

import (
	"context"
	"errors"

	"github.com/safari3308/audiobook/internal/activity"
	"github.com/safari3308/audiobook/internal/book"
)

// The kinds the Console gets about publishing.
const (
	KindStarted         = "publish-started"
	KindChecked         = "publish-checked"
	KindFiles           = "publish-files"
	KindRetry           = "publish-retry"
	KindDone            = "publish-done"
	KindFailed          = "publish-failed"
	KindCancelled       = "publish-cancelled"
	KindConflict        = "publish-conflict"
	KindUnpublished     = "publish-unpublished"
	KindUnpublishFailed = "publish-unpublish-failed"
)

// UseReporter makes the Manager report to r, the Console of this Studio. Call it before the first job.
func (m *Manager) UseReporter(r activity.Reporter) { m.reporter = r }

func (m *Manager) report(bookID string, e activity.Entry) {
	if m.reporter == nil {
		return
	}
	e.Source, e.BookID = activity.SourcePublish, bookID
	m.reporter.Report(e)
}

// reportFailure reports why a publish did not happen. A refusal because another runs, or because there is no
// such Book, is answered to the caller and is not news.
func (m *Manager) reportFailure(bookID, kind string, err error) {
	if errors.Is(err, ErrBusy) || errors.Is(err, book.ErrNotFound) {
		return
	}
	m.report(bookID, activity.Entry{Kind: kind, Level: activity.Error, Error: err.Error()})
}

type retryKey struct{}

// onRetry returns a context whose requests call f before each further attempt.
func onRetry(ctx context.Context, f func(attempt int, why error)) context.Context {
	return context.WithValue(ctx, retryKey{}, f)
}

func retried(ctx context.Context, attempt int, why error) {
	if f, ok := ctx.Value(retryKey{}).(func(int, error)); ok {
		f(attempt, why)
	}
}
