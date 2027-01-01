import type { ReactNode, RefObject } from 'react';
import { LoaderCircle, Search, Sparkles, X } from 'lucide-react';
import { Trans, useLingui } from '@lingui/react/macro';
import type { ChapterChoice } from '../lib/chapterChoice';
import type { ProofreadBatchProgress } from '../hooks/useProofread';
import { NARRATE_REASON_ID } from './BookActionBar';
import { iconButton, Menu, type MenuAction } from './Menu';

export interface ToolbarProofread {
  running: boolean;
  batch: ProofreadBatchProgress | null;
  onStart: () => void;
  onCancel: () => void;
}

interface Props {
  choice: ChapterChoice;
  /** The Chapter has audio, which narrating replaces. */
  again: boolean;
  /** Why narration cannot start; empty when it can. */
  blocked: string;
  onNarrate: () => void;
  findOpen: boolean;
  onFind: () => void;
  findButton: RefObject<HTMLButtonElement | null>;
  menu: () => MenuAction[];
  /** The platform's find shortcut, e.g. "Cmd+F". */
  shortcut: string;
  /** Whether the typed text is saved. */
  saving: ReactNode;
  /** Optional Context Proofread (LLM) action for the open Chapter. */
  proofread?: ToolbarProofread;
}

/** The slim bar over a Chapter's text: find, narrate this Chapter, everything else in a menu. */
export function ChapterToolbar({ choice, again, blocked, onNarrate, findOpen, onFind, findButton, menu, shortcut, saving, proofread }: Props) {
  const { t } = useLingui();
  const silent = choice !== 'narrate';
  const off = blocked !== '' || silent;
  return (
    <div role="toolbar" aria-label={t`Chapter`} className="flex h-10 shrink-0 items-center gap-1 border-b border-surface-high px-3">
      {silent ? (
        <p id="chapter-choice" className="min-w-0 truncate text-xs text-on-surface-variant">
          {choice === 'text' ? <Trans>Text only: published, not narrated.</Trans> : <Trans>Leave out: not narrated or published.</Trans>}
        </p>
      ) : null}
      <p role="status" className="ml-auto min-w-0 truncate text-xs text-on-surface-variant">
        {saving}
      </p>
      <button ref={findButton} type="button" aria-label={t`Find in chapter`} title={t`Find in chapter (${shortcut})`} aria-expanded={findOpen} onClick={onFind} className={`${iconButton} ${findOpen ? 'bg-surface-high text-primary' : ''}`}>
        <Search aria-hidden="true" className="size-4" />
      </button>
      {proofread ? (
        proofread.running ? (
          <button
            type="button"
            onClick={proofread.onCancel}
            aria-label={t`Cancel Context Proofread`}
            className="inline-flex min-h-8 items-center gap-1.5 rounded-md border border-sky-400/50 bg-sky-500/15 px-2.5 text-xs font-medium text-sky-300 hover:bg-sky-500/25 focus-visible:outline focus-visible:outline-primary"
          >
            <LoaderCircle aria-hidden="true" className="size-3.5 animate-spin" />
            {proofread.batch && proofread.batch.total > 0 ? (
              <span>
                <Trans>Batch {proofread.batch.current} / {proofread.batch.total}</Trans>
              </span>
            ) : (
              <Trans>Proofreading…</Trans>
            )}
            <X aria-hidden="true" className="size-3.5" />
          </button>
        ) : (
          <button
            type="button"
            onClick={proofread.onStart}
            title={t`Context Proofread (LLM)`}
            className="inline-flex min-h-8 items-center gap-1.5 rounded-md border border-surface-highest bg-surface-low px-2.5 text-xs font-medium text-on-surface hover:bg-surface-high focus-visible:outline focus-visible:outline-primary"
          >
            <Sparkles aria-hidden="true" className="size-3.5 text-sky-400" />
            <Trans>Context Proofread</Trans>
          </button>
        )
      ) : null}
      <button
        type="button"
        aria-disabled={off}
        aria-describedby={silent ? 'chapter-choice' : blocked ? NARRATE_REASON_ID : undefined}
        title={blocked || undefined}
        onClick={() => !off && onNarrate()}
        className="min-h-8 rounded-md border border-surface-highest bg-surface-low px-3 text-sm hover:bg-surface-high aria-disabled:cursor-not-allowed aria-disabled:opacity-50"
      >
        {again ? <Trans>Narrate again</Trans> : <Trans>Narrate</Trans>}
      </button>
      <Menu label={t`Chapter actions`} actions={menu} />
    </div>
  );
}
