import { useEffect, useLayoutEffect, useRef, type ReactNode } from 'react';
import { useVirtualizer } from '@tanstack/react-virtual';
import { BookText } from 'lucide-react';
import { Link } from 'react-router-dom';
import { Trans, useLingui } from '@lingui/react/macro';
import type { ChapterStat } from '../api/books';
import { formatDuration, type ChapterNarration, type NarrationJob } from '../api/narration';
import { useChoiceNames } from '../hooks/useChoiceNames';
import { choiceOf } from '../lib/chapterChoice';
import type { Gaps } from '../lib/chapterGaps';
import { chapterRow, type Dot, type RowText } from '../lib/chapterRow';
import { Menu, type MenuAction } from './Menu';
import { StateDot } from './StateDot';

interface Props {
  bookId: string;
  /** The rows to show, already filtered, in Book order. */
  rows: ChapterStat[];
  narration?: Map<string, ChapterNarration>;
  /** The current narration job, for the running Chapter's progress. */
  job?: NarrationJob | null;
  /** Given while the Number gaps filter is on: a row after a jump says what is missing instead of its state. */
  gaps?: Gaps;
  /** Chapter to keep in view (the one open in the editor). */
  currentId?: string;
  selected: ReadonlySet<string>;
  /** Selects or deselects a Chapter; `range` covers every row since the last one. */
  onSelect: (chapterId: string, range: boolean) => void;
  /** A plain click on a row opens the Chapter as a transient tab instead of following the link. */
  onOpen: (chapterId: string) => void;
  /** A double click on a row opens the Chapter as a pinned tab. */
  onPin: (chapterId: string) => void;
  /** The items of a row's menu, worked out when it opens. */
  actions: (chapter: ChapterStat) => MenuAction[];
}

/** Fixed row height in px: the virtual list needs it. */
export const ROW_HEIGHT = 36;

const TEXT_COLOUR: Record<RowText['kind'], string> = {
  duration: 'text-on-surface-variant',
  percent: 'text-primary',
  failed: 'text-error',
  outdated: 'text-primary',
  'text-only': 'text-on-surface-variant',
  'leave-out': 'text-outline',
  missing: 'text-error',
  repeats: 'text-error',
};

function Says({ text }: { text: RowText }) {
  switch (text.kind) {
    case 'duration':
      return <>{formatDuration(text.seconds)}</>;
    case 'percent':
      return <>{text.value}%</>;
    case 'failed':
      return <Trans>Failed</Trans>;
    case 'outdated':
      return <Trans>Outdated</Trans>;
    case 'text-only':
      return <Trans>Text only</Trans>;
    case 'leave-out':
      return <Trans>Leave out</Trans>;
    case 'missing':
      return text.from === text.to ? <Trans>Missing {text.from}</Trans> : <Trans>Missing {text.from}–{text.to}</Trans>;
    default:
      return <Trans>Repeats {text.number}</Trans>;
  }
}

/** The Chapters of a Book, one line each, with one checkbox for selecting. Presentational. */
export function ChapterList({ bookId, rows, narration, job, gaps, currentId, selected, onSelect, onOpen, onPin, actions }: Props) {
  const { t } = useLingui();
  const dotNames: Record<Dot, string> = { none: t`Not narrated`, ready: t`Narrated`, running: t`Narrating`, failed: t`Failed`, outdated: t`Outdated` };
  const choiceNames = useChoiceNames();
  const selecting = selected.size > 0;

  const renderRow = (c: ChapterStat) => {
    const { dot, text } = chapterRow({ id: c.id, choice: choiceOf(c), status: narration?.get(c.id), job, gaps });
    const open = c.id === currentId;
    const state = c.excluded && dot === 'none' ? choiceNames[choiceOf(c)] : dotNames[dot];
    // Hovering a row swaps its dot for the checkbox, so the title of the row is where a mouse can read the state.
    const tip = [c.title, text?.kind === 'failed' && text.error ? `${state}: ${text.error}` : state].join('\n');
    // The text on the right already says some states; anything else is said here, also while the dot is hidden.
    const said = text !== null && (text.kind === dot || text.kind === 'text-only' || text.kind === 'leave-out' || text.kind === 'failed');
    const checked = selected.has(c.id);
    return (
      <div
        role="listitem"
        aria-current={open ? 'true' : undefined}
        onDoubleClick={(e) => {
          // Double clicking a checkbox or a button is two quick uses of it, not a request to pin.
          if (!(e.target as HTMLElement).closest('button, input')) onPin(c.id);
        }}
        className={`group relative flex h-9 select-none items-center gap-2 px-2 ${checked ? 'bg-primary/10' : open ? 'bg-surface-high' : 'hover:bg-surface-container'}`}
      >
        {open ? <span aria-hidden="true" className="absolute inset-y-0 left-0 w-0.5 bg-accent" /> : null}
        <span className="relative flex size-5 shrink-0 items-center justify-center">
          <span className={selecting ? 'invisible' : 'group-hover:invisible group-has-[:focus-visible]:invisible'}>
            <StateDot dot={dot} />
          </span>
          <input
            type="checkbox"
            checked={checked}
            aria-label={t`Select ${c.title}`}
            title={t`Select`}
            onChange={(e) => onSelect(c.id, (e.nativeEvent as MouseEvent).shiftKey === true)}
            className={`absolute inset-0.5 size-4 accent-accent ${selecting ? '' : 'opacity-0 group-hover:opacity-100 group-has-[:focus-visible]:opacity-100'}`}
          />
        </span>
        {c.kind === 'introduction' ? (
          <span title={t`Introduction`} className="shrink-0 text-on-surface-variant">
            <BookText aria-hidden="true" className="size-4" />
            <span className="sr-only">{t`Introduction`}</span>
          </span>
        ) : null}
        <Link
          to={`/books/${bookId}/chapters/${c.id}`}
          title={tip}
          draggable={false}
          onClick={(e) => {
            // Modified clicks keep the browser's own behaviour (new tab, new window).
            if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
            e.preventDefault();
            onOpen(c.id);
          }}
          className={`min-w-0 flex-1 truncate text-sm leading-9 focus-visible:outline focus-visible:-outline-offset-2 focus-visible:outline-primary ${choiceOf(c) === 'leaveOut' ? 'text-outline' : c.excluded ? 'text-on-surface-variant' : open ? 'font-medium text-on-surface' : 'text-on-surface'}`}
        >
          {c.title}
        </Link>
        {said ? null : <span className="sr-only">{state}</span>}
        <span className="grid shrink-0 items-center justify-items-end [&>*]:col-start-1 [&>*]:row-start-1">
          {text ? (
            // It fades out over the menu button, which has to get the clicks.
            <span className={`pointer-events-none whitespace-nowrap text-xs group-hover:opacity-0 group-has-[:focus-visible]:opacity-0 group-has-[[aria-expanded=true]]:opacity-0 ${TEXT_COLOUR[text.kind]}`}>
              <Says text={text} />
            </span>
          ) : null}
          <Menu
            label={t`Actions for ${c.title}`}
            title={t`More actions`}
            actions={() => actions(c)}
            // Without a width until it is needed, so a long title can use the whole row.
            className="flex h-7 w-0 items-center justify-center rounded-md text-on-surface-variant opacity-0 hover:bg-surface-highest focus-visible:outline focus-visible:outline-primary group-hover:w-7 group-hover:opacity-100 group-has-[:focus-visible]:w-7 group-has-[:focus-visible]:opacity-100 aria-expanded:w-7 aria-expanded:opacity-100"
          />
        </span>
      </div>
    );
  };
  return <WindowedRows rows={rows} currentId={currentId} render={renderRow} />;
}

interface WindowProps {
  rows: ChapterStat[];
  /** The row to keep in view; the list scrolls only when this changes, not when typing moves the row. */
  currentId?: string;
  render: (chapter: ChapterStat) => ReactNode;
}

/** Renders only the rows in view (plus a small overscan) so thousands of Chapters stay fast. */
function WindowedRows({ rows, currentId, render }: WindowProps) {
  const { t } = useLingui();
  const scroller = useRef<HTMLDivElement>(null);
  const virtual = useVirtualizer({ count: rows.length, getScrollElement: () => scroller.current, estimateSize: () => ROW_HEIGHT, getItemKey: (i) => rows[i].id, overscan: 8 });
  useEffect(() => {
    const index = currentId ? rows.findIndex((c) => c.id === currentId) : -1;
    if (index >= 0) virtual.scrollToIndex(index, { align: 'auto' });
    // Only when the open Chapter changes; scrolling by hand or typing in the search box must not move the list.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [currentId]);

  // A row that leaves the list (a filter, a merge) takes the focus with it: keep it in the list instead of on the page.
  const focused = useRef<Element | null>(null);
  useLayoutEffect(() => {
    if (!focused.current || focused.current.isConnected) return;
    focused.current = null;
    if (!document.activeElement || document.activeElement === document.body) scroller.current?.focus({ preventScroll: true });
  });
  return (
    <div
      ref={scroller}
      tabIndex={-1}
      onFocus={(e) => {
        focused.current = e.target === scroller.current ? null : e.target;
      }}
      onBlur={(e) => {
        if (e.relatedTarget) focused.current = null;
      }}
      className="min-h-0 flex-1 overflow-y-auto outline-none focus-visible:ring-1 focus-visible:ring-inset focus-visible:ring-primary"
      data-testid="chapter-scroller"
    >
      <div role="list" aria-label={t`Chapters`} className="relative w-full" style={{ height: virtual.getTotalSize() }}>
        {virtual.getVirtualItems().map((v) => (
          <div key={v.key} role="presentation" className="absolute inset-x-0 top-0 h-9" style={{ transform: `translateY(${v.start}px)` }}>
            {render(rows[v.index])}
          </div>
        ))}
      </div>
    </div>
  );
}
