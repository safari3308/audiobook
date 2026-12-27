import { useEffect, useRef } from 'react';
import { ChevronDown, ChevronRight } from 'lucide-react';
import { Trans, useLingui } from '@lingui/react/macro';
import type { FrontField } from '../api/books';
import type { DetailRow, Front } from '../lib/frontPages';

interface Props {
  front: Front;
  /** Folded, only the heading shows. */
  open: boolean;
  onToggle: () => void;
  onTickPage: (id: string, on: boolean) => void;
  onTickDetail: (row: DetailRow, on: boolean) => void;
  /** Why nothing can be applied now; empty when it can. */
  blocked: string;
  onApply: () => void;
}

/** The pages before the first numbered Chapter: which not to narrate, and the details read from them. */
export function FrontPages({ front, open, onToggle, onTickPage, onTickDetail, blocked, onApply }: Props) {
  const { t } = useLingui();
  const fields: Record<FrontField, string> = { title: t`Title`, author: t`Author`, translator: t`Translator`, editor: t`Editor`, source: t`Source (added to Credits)` };
  const nothing = !front.pages.some((p) => p.ticked) && !front.details.some((d) => d.ticked);
  const why = blocked || (nothing ? t`Tick what you want to apply.` : '');
  const toggle = useRef<HTMLButtonElement>(null);
  // Folding after Apply takes that button away: its focus goes to the heading.
  useEffect(() => {
    if (!open && document.activeElement === document.body) toggle.current?.focus({ preventScroll: true });
  }, [open]);
  return (
    <section aria-labelledby="front-pages" className="shrink-0 border-b border-surface-high px-4 pb-2 text-sm">
      {/* Stays in view while the list scrolls, so Apply is never out of sight. */}
      <div className="sticky top-0 z-10 flex flex-wrap items-center gap-3 bg-surface py-2">
        <h3 id="front-pages" className="text-xs font-semibold text-on-surface-variant">
          <button ref={toggle} type="button" aria-expanded={open} onClick={onToggle} className="flex min-h-9 items-center gap-1 rounded-lg px-1 hover:bg-surface-high">
            {open ? <ChevronDown aria-hidden="true" className="size-4" /> : <ChevronRight aria-hidden="true" className="size-4" />}
            <Trans>Front pages</Trans>
          </button>
        </h3>
        {open ? (
          <>
            <button
              type="button"
              aria-disabled={why !== ''}
              aria-describedby={why ? 'front-reason' : undefined}
              onClick={() => why === '' && onApply()}
              className="min-h-9 rounded-lg bg-accent px-4 font-semibold text-on-primary aria-disabled:opacity-50"
            >
              <Trans>Apply</Trans>
            </button>
            {why ? (
              <p id="front-reason" className="text-on-surface-variant">
                {why}
              </p>
            ) : null}
          </>
        ) : null}
      </div>
      <ul hidden={!open} className="mt-1 grid gap-2 [&[hidden]]:hidden">
        {front.pages.map((p) => (
          <li key={p.id} className="grid gap-0.5">
            <label className="flex min-h-7 items-center gap-2">
              <input type="checkbox" checked={p.ticked} onChange={(e) => onTickPage(p.id, e.target.checked)} className="size-4 shrink-0 accent-accent" />
              <span className="min-w-0 wrap-anywhere font-medium">
                {p.choice === 'text' ? <Trans>Set “{p.title}” to Text only</Trans> : <Trans>Set “{p.title}” to Leave out</Trans>}
              </span>
              <span className="shrink-0 text-xs text-on-surface-variant">{p.kind === 'contents' ? <Trans>Contents list</Trans> : <Trans>Information page</Trans>}</span>
            </label>
            <p className="truncate pl-6 text-xs text-on-surface-variant">{p.snippet}</p>
            {p.prose ? (
              <p className="pl-6 text-xs text-on-surface-variant">
                <Trans>Holds other text too, so it is not ticked.</Trans>
              </p>
            ) : null}
            {p.ads.length > 0 ? (
              <ul aria-label={t`Advertising on this page, not used`} className="grid gap-0.5 pl-6 text-xs text-outline">
                {p.ads.map((line, i) => (
                  <li key={i} className="break-all">
                    {line}
                  </li>
                ))}
              </ul>
            ) : null}
          </li>
        ))}
      </ul>
      {front.details.length > 0 ? (
        <ul hidden={!open} aria-label={t`Details found`} className="mt-2 grid gap-1 [&[hidden]]:hidden">
          {front.details.map((d) => {
            const field = fields[d.field];
            return (
              <li key={d.key}>
                <label className="flex items-start gap-2">
                  <input type="checkbox" checked={d.ticked} onChange={(e) => onTickDetail(d, e.target.checked)} className="mt-0.5 size-4 shrink-0 accent-accent" />
                  <span className="min-w-0 wrap-anywhere">
                    <span className="font-medium">
                      {field}: {d.value}
                    </span>
                    <span className="block text-xs text-on-surface-variant">
                      {d.present ? <Trans>Now: {d.present}</Trans> : <Trans>Now: empty</Trans>}
                      {d.flagged ? (
                        <>
                          {' · '}
                          <Trans>Has a web address, a phone number or an offer, so it is not ticked.</Trans>
                        </>
                      ) : null}
                      {d.mixed ? (
                        <>
                          {' · '}
                          <Trans>May hold more than one detail, so it is not ticked.</Trans>
                        </>
                      ) : null}
                    </span>
                  </span>
                </label>
              </li>
            );
          })}
        </ul>
      ) : null}
    </section>
  );
}
