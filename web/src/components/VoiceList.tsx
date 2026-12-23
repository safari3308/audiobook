import { useEffect, useId, useMemo, useRef, useState, type KeyboardEvent, type ReactNode } from 'react';
import { Check } from 'lucide-react';
import { useLingui as useI18n } from '@lingui/react';
import { Plural, Trans, useLingui } from '@lingui/react/macro';
import type { TtsVoice } from '../api/narration';
import { filterVoices, groupVoices, voiceDetails, voiceLabel, type GenderFilter } from '../lib/voices';

interface Props {
  voices: TtsVoice[];
  /** Id of the chosen voice; '' for none. */
  value: string;
  onChange: (id: string) => void;
  /** The Book's language: region and speaking rate are per language. */
  language: string;
  /** The voice cannot change now; the list can still be read and searched. */
  disabled: boolean;
  describedBy?: string;
  /** Id of the saved voice when the service no longer lists it; '' otherwise. */
  missing: string;
}

/** One quiet line about a voice: gender, region, style and speaking rate, whatever is known. */
function Details({ voice, language }: { voice: TtsVoice; language: string }) {
  const { t } = useLingui();
  const { i18n } = useI18n();
  const d = voiceDetails(voice, language);
  const regions: Record<string, string> = {
    north: t`Northern`,
    central: t`Central`,
    south: t`Southern`,
    us: t`American`,
    uk: t`British`,
    au: t`Australian`,
    other: t`Other accent`,
  };
  const rate = d.rate === undefined ? '' : i18n.number(d.rate, { maximumFractionDigits: 1 });
  const parts = [
    d.gender === 'female' ? t`Female` : d.gender === 'male' ? t`Male` : '',
    d.region ? (regions[d.region] ?? d.region) : '',
    d.text ?? '',
    rate ? (language === 'vi' ? t`${rate} syllables/s` : t`${rate} words/s`) : '',
  ].filter(Boolean);
  return parts.length > 0 ? <span className="block truncate text-xs text-on-surface-variant">{parts.join(' · ')}</span> : null;
}

/**
 * Chooses a Narrator Voice: a search field, a gender filter and a listbox. In the list the arrow keys, Home and
 * End choose; Down in the search field moves there. Nothing is saved by choosing.
 */
export function VoiceList({ voices, value, onChange, language, disabled, describedBy, missing }: Props) {
  const { t } = useLingui();
  const [query, setQuery] = useState('');
  const [gender, setGender] = useState<GenderFilter>('all');
  const id = useId();
  const box = useRef<HTMLDivElement>(null);
  const groups = useMemo(() => groupVoices(filterVoices(voices, query, gender), language), [voices, query, gender, language]);
  // The order shown, which is what the arrow keys follow.
  const order = [...(missing ? [missing] : []), ...groups.flatMap((g) => g.voices.map((v) => v.id))];
  const optionId = (voiceId: string) => `${id}-${order.indexOf(voiceId)}`;
  const genders: Record<GenderFilter, string> = { all: t`All`, female: t`Female`, male: t`Male` };

  useEffect(() => {
    box.current?.querySelector('[aria-selected="true"]')?.scrollIntoView?.({ block: 'nearest' });
  }, [value]);

  function onKeyDown(e: KeyboardEvent) {
    if (e.altKey || e.ctrlKey || e.metaKey) return;
    const at = order.indexOf(value);
    let to: number;
    if (e.key === 'ArrowDown') to = Math.min(at + 1, order.length - 1);
    else if (e.key === 'ArrowUp') to = at < 0 ? order.length - 1 : Math.max(at - 1, 0);
    else if (e.key === 'Home') to = 0;
    else if (e.key === 'End') to = order.length - 1;
    else return;
    e.preventDefault();
    if (!disabled && order[to] !== undefined) onChange(order[to]);
  }

  const option = (voiceId: string, body: ReactNode) => {
    const chosen = voiceId === value;
    return (
      <div
        key={voiceId}
        id={optionId(voiceId)}
        role="option"
        aria-selected={chosen}
        aria-disabled={disabled || undefined}
        onClick={() => !disabled && onChange(voiceId)}
        className={`flex items-center gap-2 px-3 py-1.5 ${chosen ? 'bg-primary/10' : disabled ? '' : 'hover:bg-surface-high'} ${disabled ? '' : 'cursor-pointer'}`}
      >
        <span className="min-w-0 flex-1">{body}</span>
        {chosen ? <Check aria-hidden="true" className="size-4 shrink-0 text-primary" /> : null}
      </div>
    );
  };

  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-2">
      <div className="flex gap-2">
        <input
          type="search"
          aria-label={t`Search voices`}
          placeholder={t`Search voices…`}
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          onKeyDown={(e) => {
            if (e.key !== 'ArrowDown') return;
            e.preventDefault();
            box.current?.focus();
          }}
          className="min-h-9 min-w-0 flex-1 rounded-lg bg-surface-high px-3 text-sm"
        />
        <select aria-label={t`Gender`} value={gender} onChange={(e) => setGender(e.target.value as GenderFilter)} className="min-h-9 rounded-lg bg-surface-high px-2 text-sm">
          {(['all', 'female', 'male'] as const).map((g) => (
            <option key={g} value={g}>
              {genders[g]}
            </option>
          ))}
        </select>
      </div>
      <div
        ref={box}
        role="listbox"
        tabIndex={0}
        aria-label={t`Narrator voice`}
        aria-disabled={disabled || undefined}
        aria-describedby={describedBy}
        aria-activedescendant={order.includes(value) ? optionId(value) : undefined}
        onKeyDown={onKeyDown}
        className={`h-64 overflow-y-auto rounded-lg border border-surface-highest bg-surface-low py-1 text-sm focus-visible:outline focus-visible:outline-primary ${disabled ? 'opacity-60' : ''}`}
      >
        {missing
          ? option(
              missing,
              <>
                <span className="block truncate">{missing}</span>
                <span className="block text-xs text-error">
                  <Trans>Not available now</Trans>
                </span>
              </>
            )
          : null}
        {groups.map((g) => {
          const heading = g.kind === 'own' ? t`Your voices` : g.kind === 'built-in' ? t`Built-in` : g.kind === 'other' ? t`Other languages` : '';
          return (
            <div key={g.kind ?? 'all'} role={heading ? 'group' : 'presentation'} aria-label={heading || undefined}>
              {heading ? (
                <p aria-hidden="true" className="px-3 pb-1 pt-2 text-xs font-semibold text-outline">
                  {heading}
                </p>
              ) : null}
              {g.voices.map((v) => {
                const label = voiceLabel(v);
                return option(
                  v.id,
                  <>
                    <span className="flex items-baseline gap-2">
                      <span className="truncate">{label}</span>
                      {label === v.id ? null : <span className="max-w-32 shrink-0 truncate font-mono text-xs text-outline">{v.id}</span>}
                      {v.default ? (
                        <span className="ml-auto shrink-0 text-xs text-primary">
                          <Trans>Default</Trans>
                        </span>
                      ) : null}
                    </span>
                    <Details voice={v} language={language} />
                  </>
                );
              })}
            </div>
          );
        })}
      </div>
      <p role="status" className="text-xs text-outline">
        {voices.length > 0 ? <Plural value={order.length - (missing ? 1 : 0)} _0="No voices match." one="# voice" other="# voices" /> : null}
      </p>
    </div>
  );
}
