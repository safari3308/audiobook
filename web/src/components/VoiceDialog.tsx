import { useRef, useState, type FormEvent, type KeyboardEvent } from 'react';
import { Trans, useLingui } from '@lingui/react/macro';
import type { AddedVoice } from '../api/narration';
import { focusables, useReturnFocus } from '../hooks/useReturnFocus';
import { useVoicePreview } from '../hooks/useVoicePreview';

interface Props {
  /** The voice to edit; null adds one. */
  voice: AddedVoice | null;
  /** The Book's language: ticked for a new voice, and preferred for the sample. */
  bookLanguage: string;
  speed: number;
  /** The TTS service answers, so a sample can be made. */
  canPreview: boolean;
  /** Resolves with '' or with why the voice was not saved. */
  onSave: (voice: AddedVoice) => Promise<string>;
  onClose: () => void;
}

/** The form of an added voice. Preview works with what is in the form, saved or not. */
export function VoiceDialog({ voice, bookLanguage, speed, canPreview, onSave, onClose }: Props) {
  const { t } = useLingui();
  const [code, setCode] = useState(voice?.code ?? '');
  const [languages, setLanguages] = useState<string[]>(voice?.languages ?? [bookLanguage]);
  const [name, setName] = useState(voice?.name ?? '');
  const [gender, setGender] = useState<AddedVoice['gender']>(voice?.gender ?? '');
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const preview = useVoicePreview();
  const root = useRef<HTMLDivElement>(null);
  const first = useRef<HTMLInputElement>(null);
  useReturnFocus(root, first);

  const complete = code.trim() !== '' && languages.length > 0;
  const previewOff = preview.busy || !code.trim() || !languages.length || !canPreview;
  const saveOff = saving || !complete;

  function onKeyDown(e: KeyboardEvent) {
    e.stopPropagation(); // what is behind the dialog must not react to its keys
    if (e.key === 'Escape' && !e.nativeEvent.isComposing) {
      e.preventDefault();
      onClose();
    } else if (e.key === 'Tab') {
      const list = focusables(root.current);
      const edge = e.shiftKey ? list[0] : list.at(-1);
      if (document.activeElement === edge) {
        e.preventDefault();
        (e.shiftKey ? list.at(-1) : list[0])?.focus();
      }
    }
  }

  async function submit(e: FormEvent) {
    e.preventDefault();
    if (saveOff) return;
    setSaving(true);
    setError('');
    const refused = await onSave({ code: code.trim(), languages, name: name.trim(), gender });
    setSaving(false);
    if (refused) setError(refused);
    else onClose();
  }

  const tick = (lang: string, on: boolean) => setLanguages((now) => ['vi', 'en'].filter((l) => (l === lang ? on : now.includes(l))));
  const sample = () => void preview.play(code.trim(), languages.includes(bookLanguage) ? bookLanguage : languages[0], speed);
  const field = 'min-h-9 w-full min-w-0 rounded-lg bg-surface-highest px-3 text-sm read-only:opacity-70';
  const button = 'min-h-11 rounded-full px-4 text-sm aria-disabled:cursor-not-allowed aria-disabled:opacity-50';
  const shown = error || preview.error;

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 p-4">
      <div ref={root} role="dialog" aria-modal="true" aria-labelledby="voice-title" onKeyDown={onKeyDown} className="max-h-full w-full max-w-sm overflow-y-auto rounded-2xl bg-surface-high p-6">
        <h2 id="voice-title" className="text-lg font-semibold">
          {voice ? <Trans>Edit voice</Trans> : <Trans>Add a voice</Trans>}
        </h2>
        <form onSubmit={(e) => void submit(e)} className="mt-4 grid gap-4 text-sm">
          <label className="grid gap-1">
            <Trans>Voice code</Trans>
            <input ref={first} value={code} onChange={(e) => setCode(e.target.value)} readOnly={voice !== null} required maxLength={100} autoComplete="off" spellCheck={false} className={`${field} font-mono`} />
            {voice ? (
              <span className="text-xs text-outline">
                <Trans>The code cannot be changed, because books refer to it.</Trans>
              </span>
            ) : null}
          </label>
          <fieldset className="grid gap-1">
            <legend className="mb-1">
              <Trans>Languages</Trans>
            </legend>
            <div className="flex gap-4">
              {(['vi', 'en'] as const).map((lang) => (
                <label key={lang} className="flex min-h-9 items-center gap-2">
                  <input type="checkbox" checked={languages.includes(lang)} onChange={(e) => tick(lang, e.target.checked)} className="size-4 accent-accent" />
                  {lang === 'vi' ? <Trans>Vietnamese</Trans> : <Trans>English</Trans>}
                </label>
              ))}
            </div>
            {languages.length === 0 ? (
              <p id="voice-languages" className="text-xs text-error">
                <Trans>Tick at least one language to save the voice.</Trans>
              </p>
            ) : null}
            <p className="text-xs text-outline">
              <Trans>Tick only what the voice really speaks. A service may answer with audio for another language, and Studio cannot notice that.</Trans>
            </p>
          </fieldset>
          <label className="grid gap-1">
            <Trans>Display name (optional)</Trans>
            <input value={name} onChange={(e) => setName(e.target.value)} maxLength={100} autoComplete="off" className={field} />
          </label>
          <label className="grid gap-1">
            <Trans>Gender (optional)</Trans>
            <select value={gender} onChange={(e) => setGender(e.target.value as AddedVoice['gender'])} className={field}>
              <option value="">{t`Not said`}</option>
              <option value="female">{t`Female`}</option>
              <option value="male">{t`Male`}</option>
            </select>
          </label>
          {shown ? (
            <p role="alert" className="text-sm text-error">
              {shown}
            </p>
          ) : null}
          <div className="flex flex-wrap justify-end gap-3 whitespace-nowrap">
            <button type="button" aria-disabled={previewOff} onClick={() => !previewOff && sample()} className={`${button} mr-auto bg-surface-highest`}>
              <Trans>Preview voice</Trans>
            </button>
            <button type="button" onClick={onClose} className={button}>
              <Trans>Cancel</Trans>
            </button>
            <button type="submit" aria-disabled={saveOff} aria-describedby={languages.length === 0 ? 'voice-languages' : undefined} className={`${button} bg-accent font-semibold text-on-primary`}>
              <Trans>Save voice</Trans>
            </button>
          </div>
        </form>
      </div>
    </div>
  );
}
