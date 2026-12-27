import type { ReactNode, RefObject } from 'react';
import { Search } from 'lucide-react';
import { Trans, useLingui } from '@lingui/react/macro';
import type { ChapterChoice } from '../lib/chapterChoice';
import { NARRATE_REASON_ID } from './BookActionBar';
import { iconButton, Menu, type MenuAction } from './Menu';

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
}

/** The slim bar over a Chapter's text: find, narrate this Chapter, everything else in a menu. */
export function ChapterToolbar({ choice, again, blocked, onNarrate, findOpen, onFind, findButton, menu, shortcut, saving }: Props) {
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
