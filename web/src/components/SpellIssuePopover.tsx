import { useEffect, useRef } from 'react';
import { Trans, useLingui } from '@lingui/react/macro';
import { BookPlus, Check, EyeOff, Globe, X } from 'lucide-react';
import type { SpellIssue } from '../api/spellcheck';

interface Props {
  issue: SpellIssue;
  anchorRect: { left: number; top: number; bottom: number; width?: number };
  onAccept: (issue: SpellIssue, suggestion: string) => void;
  onIgnore: (issue: SpellIssue) => void;
  onDismiss?: (issue: SpellIssue) => void;
  onAddBookWord: (word: string) => void;
  onAddStudioWord: (word: string) => void;
  onClose: () => void;
}

const POPOVER_WIDTH = 280;
const POPOVER_MARGIN = 8;

function clampPosition(rect: { left: number; top: number; bottom: number }) {
  const vw = typeof window !== 'undefined' ? window.innerWidth : 1024;
  const vh = typeof window !== 'undefined' ? window.innerHeight : 768;
  const left = Math.max(POPOVER_MARGIN, Math.min(rect.left, vw - POPOVER_WIDTH - POPOVER_MARGIN));
  const below = rect.bottom + 6;
  const top = below + 220 <= vh ? below : Math.max(POPOVER_MARGIN, rect.top - 180);
  return { left, top };
}

/**
 * Inline popover opened when clicking an underlined Spell Check issue inside TipTap.
 * Presentational only: mutations are delegated through callbacks.
 */
export function SpellIssuePopover({
  issue,
  anchorRect,
  onAccept,
  onIgnore,
  onDismiss,
  onAddBookWord,
  onAddStudioWord,
  onClose,
}: Props) {
  const { t } = useLingui();
  const root = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const onPointerDown = (e: PointerEvent) => {
      if (!root.current?.contains(e.target as Node)) onClose();
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault();
        e.stopPropagation();
        onClose();
      }
    };
    document.addEventListener('pointerdown', onPointerDown, true);
    document.addEventListener('keydown', onKeyDown, true);
    return () => {
      document.removeEventListener('pointerdown', onPointerDown, true);
      document.removeEventListener('keydown', onKeyDown, true);
    };
  }, [onClose]);

  const { left, top } = clampPosition(anchorRect);
  const isContext = issue.source === 'llm';

  return (
    <div
      ref={root}
      role="dialog"
      aria-label={t`Spell check suggestions`}
      style={{ left, top }}
      className="fixed z-40 w-[280px] rounded-lg border border-outline-variant bg-surface-container p-3 text-sm text-on-surface shadow-xl"
    >
      <div className="flex items-start justify-between gap-2">
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-1.5">
            <span className="truncate font-semibold text-on-surface">{issue.original}</span>
            <span
              className={`rounded px-1.5 py-0.5 text-[10px] font-semibold uppercase tracking-wide ${
                isContext ? 'bg-sky-500/20 text-sky-300' : 'bg-red-500/20 text-red-300'
              }`}
            >
              {isContext ? <Trans>Context</Trans> : <Trans>Spelling</Trans>}
            </span>
          </div>
          {issue.reason ? <p className="mt-1 text-xs text-on-surface-variant">{issue.reason}</p> : null}
        </div>
        <button
          type="button"
          aria-label={t`Close suggestions`}
          onClick={onClose}
          className="inline-flex size-6 shrink-0 items-center justify-center rounded text-on-surface-variant hover:bg-surface-high focus-visible:outline focus-visible:outline-primary"
        >
          <X aria-hidden="true" className="size-3.5" />
        </button>
      </div>

      <div className="mt-2.5">
        {issue.suggestions.length > 0 ? (
          <div className="grid gap-1" role="group" aria-label={t`Suggestions`}>
            {issue.suggestions.map((suggestion) => (
              <button
                key={suggestion}
                type="button"
                onClick={() => onAccept(issue, suggestion)}
                className="flex w-full items-center justify-between gap-2 rounded bg-surface-high px-2.5 py-1.5 text-left text-sm font-medium text-primary hover:bg-surface-highest focus-visible:outline focus-visible:outline-primary"
              >
                <span className="truncate">{suggestion}</span>
                <Check aria-hidden="true" className="size-3.5 shrink-0" />
              </button>
            ))}
          </div>
        ) : (
          <p className="text-xs text-outline">
            <Trans>No suggestions available.</Trans>
          </p>
        )}
      </div>

      <div className="mt-2.5 grid gap-1 border-t border-surface-high pt-2 text-xs">
        <button
          type="button"
          onClick={() => (isContext && onDismiss ? onDismiss(issue) : onIgnore(issue))}
          className="flex w-full items-center gap-2 rounded px-2 py-1 text-left text-on-surface-variant hover:bg-surface-high hover:text-on-surface focus-visible:outline focus-visible:outline-primary"
        >
          <EyeOff aria-hidden="true" className="size-3.5 shrink-0" />
          {isContext ? <Trans>Dismiss</Trans> : <Trans>Ignore</Trans>}
        </button>
        <button
          type="button"
          onClick={() => onAddBookWord(issue.original)}
          className="flex w-full items-center gap-2 rounded px-2 py-1 text-left text-on-surface-variant hover:bg-surface-high hover:text-on-surface focus-visible:outline focus-visible:outline-primary"
        >
          <BookPlus aria-hidden="true" className="size-3.5 shrink-0" />
          <Trans>Add to Book dictionary</Trans>
        </button>
        <button
          type="button"
          onClick={() => onAddStudioWord(issue.original)}
          className="flex w-full items-center gap-2 rounded px-2 py-1 text-left text-on-surface-variant hover:bg-surface-high hover:text-on-surface focus-visible:outline focus-visible:outline-primary"
        >
          <Globe aria-hidden="true" className="size-3.5 shrink-0" />
          <Trans>Add to Studio dictionary</Trans>
        </button>
      </div>
    </div>
  );
}
