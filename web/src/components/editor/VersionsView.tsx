import { useEffect, useMemo, useRef, useState } from 'react';
import { Trans, useLingui } from '@lingui/react/macro';
import type { VersionInfo } from '../../api/books';
import { useChapterVersions } from '../../hooks/useChapterVersions';
import { blockOf, changedParagraphs, type Block } from '../../lib/editorText';
import { pieces } from '../../lib/marks';
import { marked, SceneBreak } from '../MarkedText';

interface Props {
  bookId: string;
  chapterId: string;
  /** The present text, to mark what differs from it. */
  present: Block[];
  /** Resolves to why the Version could not be put back, or to '' when it was. */
  onRestore: (n: number) => Promise<string>;
  onClose: () => void;
  /** Why a restore was refused just before this list was shown. */
  refused?: string;
}

/** The kept Versions of a Chapter and the text of the chosen one. */
export function VersionsView({ bookId, chapterId, present, onRestore, onClose, refused = '' }: Props) {
  const { t, i18n } = useLingui();
  const { list, chosen, choose, error, setError } = useChapterVersions(bookId, chapterId, refused);
  const [busy, setBusy] = useState(false);
  const back = useRef<HTMLButtonElement>(null);

  useEffect(() => {
    back.current?.focus();
  }, []);

  async function restore(n: number) {
    if (busy) return;
    setBusy(true);
    setError(await onRestore(n));
    setBusy(false);
  }

  const blocks = useMemo(() => chosen?.paragraphs.map(blockOf) ?? [], [chosen]);
  const changed = useMemo(() => changedParagraphs(blocks, present), [blocks, present]);
  const time = (v: VersionInfo) => new Intl.DateTimeFormat(i18n.locale, { dateStyle: 'medium', timeStyle: 'short' }).format(new Date(v.time));

  return (
    <div
      role="region"
      aria-label={t`Versions`}
      onKeyDown={(e) => {
        if (e.key !== 'Escape') return;
        e.preventDefault();
        e.stopPropagation();
        onClose();
      }}
      className="flex min-h-0 flex-1 flex-col"
    >
      <div className="flex h-10 shrink-0 items-center gap-3 border-b border-surface-high px-3">
        <button ref={back} type="button" onClick={onClose} className="min-h-8 rounded-md px-2 text-sm text-primary hover:bg-surface-high">
          <Trans>Back to the text</Trans>
        </button>
        <h2 className="text-sm font-semibold">
          <Trans>Versions</Trans>
        </h2>
      </div>
      {error ? (
        <p role="alert" className="shrink-0 px-4 py-2 text-sm text-error">
          {error}
        </p>
      ) : null}
      <div className="flex min-h-0 flex-1">
        <ul aria-label={t`Versions`} className="w-52 shrink-0 overflow-y-auto border-r border-surface-high p-2">
          {list?.map((v) => (
            <li key={v.n}>
              <button
                type="button"
                aria-current={chosen?.n === v.n ? 'true' : undefined}
                onClick={() => choose(v.n)}
                className={`w-full rounded-md px-2 py-1.5 text-left text-sm hover:bg-surface-high ${chosen?.n === v.n ? 'bg-surface-high' : ''}`}
              >
                <span className="block">{time(v)}</span>
                <span className="block truncate text-xs text-on-surface-variant">{v.title}</span>
              </button>
            </li>
          ))}
          {list && list.length === 0 ? (
            <li className="p-2 text-sm text-on-surface-variant">
              <Trans>No versions yet. One is kept when you start editing.</Trans>
            </li>
          ) : null}
        </ul>
        <div tabIndex={0} className="min-h-0 min-w-0 flex-1 overflow-y-auto p-4">
          {chosen ? (
            <div className="mx-auto grid max-w-[720px] gap-3 [overflow-wrap:anywhere]">
              <div className="flex flex-wrap items-center justify-between gap-3">
                <p className="text-xs text-on-surface-variant">
                  <Trans>Marked paragraphs differ from the present text.</Trans>
                </p>
                <button type="button" aria-disabled={busy} onClick={() => void restore(chosen.n)} className="min-h-9 rounded-lg bg-accent px-4 text-sm font-semibold text-on-primary aria-disabled:opacity-50">
                  <Trans>Restore</Trans>
                </button>
              </div>
              <h3 className="text-2xl font-semibold">{chosen.title}</h3>
              {blocks.map((b, i) => {
                // A heading that only repeats the title is already shown above.
                if (i === 0 && !changed[0] && b.kind === 'heading' && b.text === chosen.title) return null;
                const Tag = b.kind === 'break' ? 'div' : b.kind === 'quote' ? 'blockquote' : 'p';
                const look = b.kind === 'heading' ? 'text-lg font-semibold' : 'leading-relaxed';
                const side = changed[i] ? 'border-l-4 border-primary bg-surface-high' : b.kind === 'quote' ? 'border-l-[3px] border-outline-variant pl-4' : '';
                return (
                  <Tag key={i} data-changed={changed[i] || undefined} className={`rounded px-2 ${look} ${side}`}>
                    {changed[i] ? (
                      <span className="sr-only">
                        <Trans>Changed:</Trans>{' '}
                      </span>
                    ) : null}
                    {b.kind === 'break' ? <SceneBreak /> : b.marks ? pieces(b.text, b.marks).map((p, n) => marked(p, p.text, n)) : b.text}
                  </Tag>
                );
              })}
            </div>
          ) : (
            <p className="text-sm text-on-surface-variant">
              <Trans>Choose a version to see its text.</Trans>
            </p>
          )}
        </div>
      </div>
    </div>
  );
}
