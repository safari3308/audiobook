import { Fragment, useEffect, useLayoutEffect, useRef, useState, type ReactNode, type RefObject } from 'react';
import { useVirtualizer } from '@tanstack/react-virtual';
import { Scissors } from 'lucide-react';
import { useLingui } from '@lingui/react/macro';
import type { Block } from '../../lib/editorText';
import { highlightRanges } from '../../lib/fastView';
import { pieces } from '../../lib/marks';
import { highlightSpellSegments } from '../../lib/spellcheck';
import { between, SceneBreak } from '../MarkedText';
import { iconButton } from '../Menu';
import type { FindMarks } from './extensions';

export interface FastSpellJump {
  blockIndex: number;
  start: number;
  end: number;
  nonce: number;
}

interface Props {
  blocks: Block[];
  scrollElement: RefObject<HTMLDivElement | null>;
  find: FindMarks;
  /** Changes when the current match should be scrolled into view. */
  reveal: number;
  canSplitAt: (index: number) => boolean;
  onSplitAt: (index: number) => void;
  busy: boolean;
  frozen: boolean;
  /** Jumped Spell Check issue span inside this read-only view (without mounting TipTap). */
  spellJump?: FastSpellJump | null;
}

function renderBlockContent(block: Block, re: RegExp | null, spellSpan: { start: number; end: number } | null): ReactNode {
  if (!block.text) return null;
  const ranges = highlightSpellSegments(block.text, highlightRanges(block.text, re), spellSpan);
  const formatted = block.marks?.length ? pieces(block.text, block.marks) : null;
  return ranges.map((seg, i) => {
    const inner = formatted ? between(formatted, seg.from, seg.to) : block.text.slice(seg.from, seg.to);
    if (seg.spell) {
      return (
        <mark
          key={i}
          data-spell-jump=""
          className="rounded bg-red-500/25 text-inherit underline decoration-red-400 decoration-wavy underline-offset-2"
        >
          {inner}
        </mark>
      );
    }
    return seg.matched ? (
      <mark key={i} className="rounded bg-accent/40 text-inherit">
        {inner}
      </mark>
    ) : (
      <Fragment key={i}>{inner}</Fragment>
    );
  });
}

function renderBlock(block: Block, re: RegExp | null, spellSpan: { start: number; end: number } | null): ReactNode {
  if (block.kind === 'break') {
    return (
      <div className="flex h-9 items-center justify-center">
        <SceneBreak />
      </div>
    );
  }
  const content = renderBlockContent(block, re, spellSpan);
  if (block.kind === 'heading') {
    return <h2 className="text-lg font-semibold leading-snug">{content}</h2>;
  }
  if (block.kind === 'quote') {
    return <blockquote className="border-l-[3px] border-outline-variant pl-4 leading-relaxed">{content}</blockquote>;
  }
  return <p className="leading-relaxed">{content}</p>;
}

/**
 * Virtualized read-only view for large Chapters (spec 042).
 * Reuses the Chapter column scroll container via `scrollMargin` to avoid nested vertical scrollbars.
 */
export function FastChapterView({ blocks, scrollElement, find, reveal, canSplitAt, onSplitAt, busy, frozen, spellJump = null }: Props) {
  const { t } = useLingui();
  const listRef = useRef<HTMLDivElement>(null);
  const [scrollMargin, setScrollMargin] = useState(0);

  useLayoutEffect(() => {
    const listEl = listRef.current;
    const scroller = scrollElement.current;
    if (!listEl || !scroller) return;

    const measure = () => {
      const next = Math.max(0, Math.round(listEl.getBoundingClientRect().top - scroller.getBoundingClientRect().top + scroller.scrollTop));
      setScrollMargin((prev) => (prev === next ? prev : next));
    };

    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(scroller);
    if (listEl.parentElement) observer.observe(listEl.parentElement);
    return () => observer.disconnect();
  }, [scrollElement, blocks.length]);

  const virtualizer = useVirtualizer({
    count: blocks.length,
    getScrollElement: () => scrollElement.current,
    estimateSize: () => 48,
    overscan: 12,
    scrollMargin,
    initialRect: { width: 800, height: 800 },
  });

  const shown = useRef(0);
  useEffect(() => {
    if (shown.current === reveal || find.active === null) return;
    if (find.active < 0 || find.active >= blocks.length) return;
    shown.current = reveal;
    virtualizer.scrollToIndex(find.active, { align: 'center' });
  }, [reveal, find.active, blocks.length, virtualizer]);

  const jumpedNonce = useRef(0);
  useEffect(() => {
    if (!spellJump || jumpedNonce.current === spellJump.nonce) return;
    if (spellJump.blockIndex < 0 || spellJump.blockIndex >= blocks.length) return;
    jumpedNonce.current = spellJump.nonce;
    virtualizer.scrollToIndex(spellJump.blockIndex, { align: 'center' });
  }, [spellJump, blocks.length, virtualizer]);

  const splitLabel = t`Split chapter here`;

  return (
    <div
      ref={listRef}
      data-testid="fast-chapter-view"
      className="relative whitespace-pre-wrap [font-variant-ligatures:none] [overflow-wrap:anywhere]"
      style={{ height: virtualizer.getTotalSize() }}
    >
      {virtualizer.getVirtualItems().map((v) => {
        const block = blocks[v.index];
        const isCurrent = find.re !== null && v.index === find.active;
        const splittable = canSplitAt(v.index);
        return (
          <div
            key={v.key}
            data-index={v.index}
            ref={virtualizer.measureElement}
            className="group/row absolute inset-x-0 top-0 pl-10 pr-10"
            style={{ transform: `translateY(${v.start - virtualizer.options.scrollMargin}px)` }}
          >
            {splittable ? (
              <div className="absolute left-1 top-1.5 opacity-0 focus-within:opacity-100 group-hover/row:opacity-100">
                <button
                  type="button"
                  aria-label={splitLabel}
                  title={splitLabel}
                  disabled={busy || frozen}
                  onClick={() => onSplitAt(v.index)}
                  className={`${iconButton} size-7 disabled:opacity-40`}
                >
                  <Scissors aria-hidden="true" className="size-3.5" />
                </button>
              </div>
            ) : null}
            <div className={`rounded-lg py-1.5 ${isCurrent ? 'find-current ring-2 ring-primary' : ''}`}>
              {renderBlock(
                block,
                find.re,
                spellJump && spellJump.blockIndex === v.index ? { start: spellJump.start, end: spellJump.end } : null
              )}
            </div>
          </div>
        );
      })}
    </div>
  );
}
