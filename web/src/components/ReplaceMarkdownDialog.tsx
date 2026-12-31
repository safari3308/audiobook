import { useMemo, useRef, type KeyboardEvent } from 'react';
import { AlertTriangle } from 'lucide-react';
import { Plural, Trans, useLingui } from '@lingui/react/macro';
import { loginUrl } from '../api/auth';
import type { MarkdownDiffRow, MarkdownPreview, Paragraph } from '../api/books';
import type { MarkdownConflict } from '../hooks/useMarkdownRoundTrip';
import { useNumber } from '../hooks/useNumber';
import { focusables, useReturnFocus } from '../hooks/useReturnFocus';
import { charDelta, countMarkdown, filterDiffRows, inlineDiff, type InlineDiffPart } from '../lib/markdownDiff';

interface Props {
  chapterTitle: string;
  markdown: string;
  onMarkdownChange: (value: string) => void;
  preview: MarkdownPreview | null;
  previewedMarkdown: string;
  previewing: boolean;
  onPreview: () => void;
  showUnchanged: boolean;
  onShowUnchangedChange: (show: boolean) => void;
  applying: boolean;
  error: string;
  sessionExpired: boolean;
  conflict: MarkdownConflict | null;
  onResolveConflict: () => void;
  onApply: () => void;
  onClose: () => void;
}

function renderParts(parts: readonly InlineDiffPart[]) {
  return parts.map((part, idx) => {
    if (part.kind === 'removed') {
      return (
        <span key={idx} data-diff="removed" className="rounded-sm bg-error/25 px-0.5 text-error line-through">
          {part.text}
        </span>
      );
    }
    if (part.kind === 'added') {
      return (
        <span key={idx} data-diff="added" className="rounded-sm bg-emerald-500/25 px-0.5 text-emerald-200">
          {part.text}
        </span>
      );
    }
    return <span key={idx}>{part.text}</span>;
  });
}

function paragraphLabel(before?: number, after?: number): string {
  if (before !== undefined && after !== undefined && before === after) return `#${before + 1}`;
  if (before !== undefined && after !== undefined) return `#${before + 1} → #${after + 1}`;
  if (after !== undefined) return `#${after + 1}`;
  if (before !== undefined) return `#${before + 1}`;
  return '';
}

/**
 * Desktop-only modal for replacing a Chapter's body from proofread Markdown (spec 045 FR-6).
 * Presentational: all fetching, debouncing, and conflict state live in `useMarkdownRoundTrip`.
 */
export function ReplaceMarkdownDialog({
  chapterTitle,
  markdown,
  onMarkdownChange,
  preview,
  previewedMarkdown,
  previewing,
  onPreview,
  showUnchanged,
  onShowUnchangedChange,
  applying,
  error,
  sessionExpired,
  conflict,
  onResolveConflict,
  onApply,
  onClose,
}: Props) {
  const { t } = useLingui();
  const number = useNumber();
  const root = useRef<HTMLDivElement>(null);
  const textareaRef = useRef<HTMLTextAreaElement>(null);
  useReturnFocus(root, textareaRef);

  const counts = useMemo(() => countMarkdown(markdown), [markdown]);
  const rows = useMemo(() => (preview ? filterDiffRows(preview.diff, showUnchanged) : []), [preview, showUnchanged]);
  const delta = useMemo(
    () => (preview ? charDelta(preview.summary.beforeChars, preview.summary.afterChars) : null),
    [preview]
  );

  const kindLabel: Record<MarkdownDiffRow['kind'], string> = {
    unchanged: t`Unchanged`,
    modified: t`Modified`,
    added: t`Added`,
    removed: t`Removed`,
  };
  const blockLabel: Record<Paragraph['kind'], string> = {
    text: t`Text`,
    heading: t`Heading`,
    quote: t`Quote`,
    break: t`Scene break`,
  };

  const canApply =
    markdown.trim() !== '' &&
    preview !== null &&
    preview.summary.changed &&
    previewedMarkdown === markdown &&
    !previewing &&
    !applying &&
    !conflict &&
    !sessionExpired;

  function onKeyDown(e: KeyboardEvent) {
    e.stopPropagation();
    if (e.key === 'Escape') {
      e.preventDefault();
      if (!applying) onClose();
    } else if (e.key === 'Tab') {
      const list = focusables(root.current);
      const edge = e.shiftKey ? list[0] : list.at(-1);
      if (document.activeElement === edge) {
        e.preventDefault();
        (e.shiftKey ? list.at(-1) : list[0])?.focus();
      }
    }
  }

  const charCount = number(counts.chars);
  const wordCount = number(counts.words);
  const summary = preview?.summary;
  const warnings = preview?.warnings;
  const hasWarnings = Boolean(warnings && (warnings.paragraphCountChanged || warnings.largeShrink || warnings.audioOutdated));
  const deltaSign = delta && delta.delta > 0 ? '+' : '';
  const deltaText = delta ? `${deltaSign}${number(delta.delta)} (${deltaSign}${delta.percent}%)` : '';

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 p-4">
      <div
        ref={root}
        role="dialog"
        aria-modal="true"
        aria-labelledby="replace-markdown-title"
        onKeyDown={onKeyDown}
        className="flex max-h-[90vh] w-full max-w-5xl flex-col overflow-hidden rounded-2xl bg-surface-high shadow-2xl"
      >
        <div className="flex shrink-0 items-start justify-between gap-4 border-b border-surface-highest px-6 py-4">
          <div className="min-w-0">
            <h2 id="replace-markdown-title" className="text-lg font-semibold">
              <Trans>Replace from Markdown</Trans>
            </h2>
            <p className="mt-1 truncate text-sm text-on-surface-variant">
              <Trans>“{chapterTitle}” — the chapter title is kept unchanged.</Trans>
            </p>
          </div>
          <button
            type="button"
            disabled={applying}
            aria-label={t`Close`}
            onClick={onClose}
            className="min-h-9 rounded-lg px-2.5 text-sm text-on-surface-variant hover:bg-surface-highest disabled:opacity-50"
          >
            ✕
          </button>
        </div>

        <div className="grid min-h-0 flex-1 gap-4 overflow-y-auto px-6 py-4">
          <div className="grid gap-2">
            <div className="flex items-center justify-between gap-3">
              <label htmlFor="replace-markdown-input" className="text-sm font-medium">
                <Trans>Pasted Markdown</Trans>
              </label>
              <div className="flex items-center gap-3 text-xs tabular-nums text-on-surface-variant">
                <span>
                  <Plural value={counts.chars} one={`${charCount} character`} other={`${charCount} characters`} />
                </span>
                <span>
                  <Plural value={counts.words} one={`${wordCount} word`} other={`${wordCount} words`} />
                </span>
                <button
                  type="button"
                  disabled={markdown.trim() === '' || previewing || applying}
                  onClick={onPreview}
                  className="min-h-8 rounded-lg border border-surface-highest bg-surface-low px-3 text-xs font-medium text-on-surface hover:bg-surface-container disabled:opacity-50"
                >
                  {previewing ? <Trans>Previewing…</Trans> : <Trans>Preview changes</Trans>}
                </button>
              </div>
            </div>
            <textarea
              ref={textareaRef}
              id="replace-markdown-input"
              value={markdown}
              onChange={(e) => onMarkdownChange(e.target.value)}
              placeholder={t`Paste proofread Markdown here…`}
              rows={7}
              disabled={applying}
              className="w-full resize-y rounded-xl border border-surface-highest bg-surface-low p-3 font-mono text-sm leading-relaxed text-on-surface placeholder:text-outline focus:border-accent focus:outline-none disabled:opacity-60"
            />
          </div>

          {conflict ? (
            <div role="alert" data-testid="markdown-conflict" className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-error/50 bg-error/10 px-4 py-3 text-sm">
              <div className="min-w-0 flex-1 space-y-1">
                <p className="font-semibold text-error">
                  <Trans>Conflict: could not apply changes</Trans>
                </p>
                <p className="text-on-surface-variant">
                  {conflict.message}{' '}
                  <Trans>Your pasted Markdown is still here.</Trans>
                </p>
              </div>
              <button
                type="button"
                disabled={previewing || applying}
                onClick={onResolveConflict}
                className="min-h-9 shrink-0 rounded-lg bg-surface-container px-3.5 text-sm font-medium text-primary hover:bg-surface-highest disabled:opacity-50"
              >
                <Trans>Preview against latest</Trans>
              </button>
            </div>
          ) : null}

          {error ? (
            <div role="alert" className="rounded-xl border border-error/40 bg-error/10 px-4 py-2.5 text-sm text-error">
              <p>{error}</p>
              {sessionExpired ? (
                <div className="mt-2 flex flex-wrap items-center justify-between gap-3">
                  <p className="text-xs text-on-surface-variant">
                    <Trans>Your session ended. Sign in again in another tab — your pasted Markdown is kept here.</Trans>
                  </p>
                  <a
                    href={loginUrl}
                    target="_blank"
                    rel="noopener"
                    className="inline-flex min-h-8 shrink-0 items-center rounded-full bg-accent px-3.5 text-xs font-semibold text-on-primary hover:opacity-90"
                  >
                    <Trans>Sign in again</Trans>
                  </a>
                </div>
              ) : null}
            </div>
          ) : null}

          {preview && summary ? (
            <div className="grid gap-3">
              <div data-testid="markdown-summary" className="flex flex-wrap items-center justify-between gap-3 rounded-xl bg-surface-low px-4 py-2.5 text-xs">
                <div className="flex flex-wrap items-center gap-3 tabular-nums">
                  <span className="text-on-surface-variant">
                    <Trans>{number(summary.unchanged)} unchanged</Trans>
                  </span>
                  <span className="font-medium text-primary">
                    <Trans>{number(summary.modified)} modified</Trans>
                  </span>
                  <span className="font-medium text-emerald-300">
                    <Trans>{number(summary.added)} added</Trans>
                  </span>
                  <span className="font-medium text-error">
                    <Trans>{number(summary.removed)} removed</Trans>
                  </span>
                  <span className="text-on-surface-variant">
                    <Trans>
                      Paragraphs: {number(summary.beforeParagraphs)} → {number(summary.afterParagraphs)}
                    </Trans>
                  </span>
                  <span className="text-on-surface-variant">
                    <Trans>
                      Characters: {number(summary.beforeChars)} → {number(summary.afterChars)} ({deltaText})
                    </Trans>
                  </span>
                </div>
                <label className="flex items-center gap-2 text-on-surface-variant">
                  <input
                    type="checkbox"
                    checked={showUnchanged}
                    onChange={(e) => onShowUnchangedChange(e.target.checked)}
                    className="size-4 accent-accent"
                  />
                  <Trans>Show unchanged</Trans>
                </label>
              </div>

              {hasWarnings && warnings ? (
                <div data-testid="markdown-warnings" className="grid gap-2">
                  {warnings.paragraphCountChanged ? (
                    <p role="alert" className="flex items-start gap-2 rounded-xl border border-accent/50 bg-accent/10 px-4 py-2.5 text-sm text-primary">
                      <AlertTriangle aria-hidden="true" className="mt-0.5 size-4 shrink-0" />
                      <span>
                        <Trans>
                          Paragraph count changed ({number(summary.beforeParagraphs)} → {number(summary.afterParagraphs)}). Check for missing, split, or merged paragraphs.
                        </Trans>
                      </span>
                    </p>
                  ) : null}
                  {warnings.largeShrink ? (
                    <p role="alert" className="flex items-start gap-2 rounded-xl border border-error/50 bg-error/10 px-4 py-2.5 text-sm text-error">
                      <AlertTriangle aria-hidden="true" className="mt-0.5 size-4 shrink-0" />
                      <span>
                        <Trans>
                          Text shrank by more than 15% ({number(summary.beforeChars)} → {number(summary.afterChars)} characters). Check for accidental truncation.
                        </Trans>
                      </span>
                    </p>
                  ) : null}
                  {warnings.audioOutdated ? (
                    <p role="alert" className="flex items-start gap-2 rounded-xl border border-accent/50 bg-accent/10 px-4 py-2.5 text-sm text-primary">
                      <AlertTriangle aria-hidden="true" className="mt-0.5 size-4 shrink-0" />
                      <span>
                        <Trans>This chapter has narrated audio that will become outdated after applying these text changes.</Trans>
                      </span>
                    </p>
                  ) : null}
                </div>
              ) : null}

              {!summary.changed ? (
                <p role="status" className="rounded-xl bg-surface-low px-4 py-3 text-sm text-on-surface-variant">
                  <Trans>No changes found. The pasted Markdown matches the current chapter.</Trans>
                </p>
              ) : (
                <ul aria-label={t`Paragraph diff`} data-testid="markdown-diff-list" className="grid gap-2">
                  {rows.map((row, idx) => {
                    const diff = row.kind === 'modified' ? inlineDiff(row.before ?? '', row.after ?? '') : null;
                    const label = paragraphLabel(row.beforeIndex, row.afterIndex);
                    const kindChanged =
                      row.kind === 'modified' &&
                      row.beforeKind &&
                      row.afterKind &&
                      row.beforeKind !== row.afterKind;
                    const badgeClass =
                      row.kind === 'modified'
                        ? 'bg-accent/20 text-primary'
                        : row.kind === 'added'
                          ? 'bg-emerald-500/20 text-emerald-200'
                          : row.kind === 'removed'
                            ? 'bg-error/20 text-error'
                            : 'bg-surface-highest text-on-surface-variant';
                    return (
                      <li
                        key={`${row.kind}-${row.beforeIndex ?? 'x'}-${row.afterIndex ?? 'y'}-${idx}`}
                        data-diff-kind={row.kind}
                        className="grid gap-1.5 rounded-xl border border-surface-highest bg-surface-low px-3.5 py-2.5 text-sm"
                      >
                        <div className="flex flex-wrap items-center gap-2 text-xs">
                          <span className={`rounded px-1.5 py-0.5 font-medium ${badgeClass}`}>{kindLabel[row.kind]}</span>
                          {label ? <span className="tabular-nums text-on-surface-variant">{label}</span> : null}
                          {kindChanged && row.beforeKind && row.afterKind ? (
                            <span className="text-on-surface-variant">
                              {blockLabel[row.beforeKind]} → {blockLabel[row.afterKind]}
                            </span>
                          ) : row.afterKind && row.afterKind !== 'text' ? (
                            <span className="text-on-surface-variant">{blockLabel[row.afterKind]}</span>
                          ) : row.beforeKind && row.beforeKind !== 'text' ? (
                            <span className="text-on-surface-variant">{blockLabel[row.beforeKind]}</span>
                          ) : null}
                        </div>
                        {row.kind === 'modified' && diff ? (
                          <div className="grid gap-1 font-mono text-xs leading-relaxed whitespace-pre-wrap [overflow-wrap:anywhere]">
                            <p className="rounded bg-surface-container/70 px-2.5 py-1.5 text-on-surface-variant">
                              <span className="mr-2 select-none text-error">-</span>
                              {renderParts(diff.before)}
                            </p>
                            <p className="rounded bg-surface-container/70 px-2.5 py-1.5 text-on-surface">
                              <span className="mr-2 select-none text-emerald-300">+</span>
                              {renderParts(diff.after)}
                            </p>
                          </div>
                        ) : row.kind === 'removed' ? (
                          <p className="rounded bg-error/10 px-2.5 py-1.5 font-mono text-xs leading-relaxed whitespace-pre-wrap text-error [overflow-wrap:anywhere]">
                            <span className="mr-2 select-none">-</span>
                            {row.before}
                          </p>
                        ) : row.kind === 'added' ? (
                          <p className="rounded bg-emerald-500/10 px-2.5 py-1.5 font-mono text-xs leading-relaxed whitespace-pre-wrap text-emerald-200 [overflow-wrap:anywhere]">
                            <span className="mr-2 select-none">+</span>
                            {row.after}
                          </p>
                        ) : (
                          <p className="px-2.5 py-1 font-mono text-xs leading-relaxed whitespace-pre-wrap text-on-surface-variant/80 [overflow-wrap:anywhere]">
                            {row.after ?? row.before}
                          </p>
                        )}
                      </li>
                    );
                  })}
                </ul>
              )}
            </div>
          ) : null}
        </div>

        <div className="flex shrink-0 items-center justify-between gap-3 border-t border-surface-highest px-6 py-3.5">
          <p className="text-xs text-on-surface-variant">
            <Trans>Applying saves a Version snapshot first so you can undo.</Trans>
          </p>
          <div className="flex items-center gap-3">
            <button
              type="button"
              disabled={applying}
              onClick={onClose}
              className="min-h-9 rounded-lg px-4 text-sm hover:bg-surface-highest disabled:opacity-50"
            >
              <Trans>Cancel</Trans>
            </button>
            <button
              type="button"
              disabled={!canApply}
              onClick={onApply}
              className="min-h-9 rounded-lg bg-accent px-4 text-sm font-semibold text-on-primary disabled:opacity-50"
            >
              {applying ? <Trans>Applying…</Trans> : <Trans>Apply changes</Trans>}
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}
