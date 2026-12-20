import { t } from '@lingui/core/macro';
import { Trans } from '@lingui/react/macro';
import { useEffect, useState } from 'react';
import { lookupWord, type LookupResult } from '../api/dictionary';
import { SignInRequiredError } from '../api/library';

type State = { status: 'loading' } | { status: 'done'; result: LookupResult } | { status: 'signin' };

interface Props {
  lang: 'en' | 'vi';
  /** The word that was tapped. A new value starts a new lookup. */
  word: string;
  onClose: () => void;
}

/** A sheet with the definitions of a word. The word can be edited, so a Vietnamese phrase can be completed. */
export function DictionaryPanel({ lang, word, onClose }: Props) {
  const [query, setQuery] = useState(word);
  const [asked, setAsked] = useState(word);
  const [state, setState] = useState<State>({ status: 'loading' });

  useEffect(() => {
    setQuery(word);
    setAsked(word);
  }, [word]);

  useEffect(() => {
    const controller = new AbortController();
    setState({ status: 'loading' });
    lookupWord(lang, asked, controller.signal).then(
      (result) => setState({ status: 'done', result }),
      (e) => {
        if (controller.signal.aborted) return;
        setState(e instanceof SignInRequiredError ? { status: 'signin' } : { status: 'done', result: { kind: 'unavailable' } });
      }
    );
    return () => controller.abort();
  }, [lang, asked]);

  return (
    <section
      role="dialog"
      aria-label={t`Dictionary`}
      className="fixed inset-x-0 bottom-16 z-20 mx-auto max-h-[55vh] max-w-2xl overflow-y-auto rounded-t-2xl bg-surface p-4 shadow-2xl"
    >
      <div className="flex items-center gap-2">
        <form
          className="flex flex-1 gap-2"
          onSubmit={(e) => {
            e.preventDefault();
            if (query.trim()) setAsked(query.trim());
          }}
        >
          <input
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            aria-label={t`Word`}
            lang={lang}
            className="min-h-11 flex-1 rounded border border-outline bg-surface px-3 text-lg"
          />
          <button type="submit" className="min-h-11 rounded bg-accent px-3 text-sm font-semibold text-on-primary">
            <Trans>Look up</Trans>
          </button>
        </form>
        <button type="button" onClick={onClose} className="min-h-11 rounded px-3 text-sm" aria-label={t`Close dictionary`}>
          ✕
        </button>
      </div>
      <div role="status" className="mt-3 grid gap-3 text-sm">
        {state.status === 'loading' ? <p className="text-on-surface-variant"><Trans>Looking up…</Trans></p> : null}
        {state.status === 'signin' ? <p><Trans>Sign in to look up words.</Trans></p> : null}
        {state.status === 'done' ? <Result result={state.result} /> : null}
      </div>
    </section>
  );
}

function Result({ result }: { result: LookupResult }) {
  switch (result.kind) {
    case 'found':
      return (
        <>
          {result.entry.phonetic ? <p className="text-on-surface-variant">{result.entry.phonetic}</p> : null}
          {result.entry.meanings.map((m, i) => (
            <div key={i}>
              <p className="font-semibold italic">{m.partOfSpeech}</p>
              <ol className="ml-5 list-decimal">
                {m.definitions.map((d, j) => (
                  <li key={j}>{d}</li>
                ))}
              </ol>
              {m.example ? <p className="mt-1 text-on-surface-variant">“{m.example}”</p> : null}
            </div>
          ))}
          <p className="text-xs text-on-surface-variant">
            <Trans>Source: {result.entry.source}</Trans>
          </p>
        </>
      );
    case 'none':
      return <p><Trans>No definition found.</Trans></p>;
    case 'busy':
      return <p><Trans>Too many lookups. Try again in a moment.</Trans></p>;
    case 'offline':
      return <p><Trans>You are offline. Words can only be looked up online.</Trans></p>;
    default:
      return <p><Trans>The dictionary is not available right now.</Trans></p>;
  }
}
