import { useState, type RefObject } from 'react';
import { Trans, useLingui } from '@lingui/react/macro';
import type { TtsVoice } from '../api/narration';
import { useAddedVoices } from '../hooks/useAddedVoices';
import { useVoicePreview } from '../hooks/useVoicePreview';
import { speaks } from '../lib/voices';
import { AddedVoiceActions } from './AddedVoiceActions';
import { RemoveVoiceDialog } from './RemoveVoiceDialog';
import { Popover } from './Popover';
import { VoiceDialog } from './VoiceDialog';
import { VoiceList } from './VoiceList';

interface Props {
  /** The saved voice and speed. */
  voice: string;
  speed: number;
  language: string;
  voices: TtsVoice[];
  /** The voices have been asked for and answered, so a saved voice that is not listed is really missing. */
  loaded: boolean;
  /** A job runs: the voice cannot change, but it can be heard. */
  running: boolean;
  /** The TTS service answers, so a sample can be made. */
  canPreview: boolean;
  /** With "openai" the voices are added here, since the service lists none. */
  api?: 'audiobook' | 'openai';
  /** Why the added voices could not be read. */
  voicesError?: string;
  /** An added voice was saved or removed. */
  onVoicesChanged?: () => void;
  /** Saves the voice; resolves with '' or with why it was refused. */
  onSave: (voice: string, speed: number) => Promise<string>;
  onClose: () => void;
  trigger: RefObject<HTMLElement | null>;
}

/** Voice, speed, Preview voice and Save. Mounted only while open, so an unsaved choice is dropped when it closes. */
export function VoicePopover({ voice: saved, speed: savedSpeed, language, voices, loaded, running, canPreview, api = 'audiobook', voicesError, onVoicesChanged, onSave, onClose, trigger }: Props) {
  const { t } = useLingui();
  const [voice, setVoice] = useState(saved);
  const [speed, setSpeed] = useState(savedSpeed);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const preview = useVoicePreview();
  const added = useAddedVoices(onVoicesChanged);
  const dirty = voice !== saved || speed !== savedSpeed;
  const openai = api === 'openai';
  const chosen = voices.find((v) => v.id === voice);
  // Listed so that it can be edited, but it cannot narrate this Book.
  const wrongLanguage = openai && chosen !== undefined && !speaks(chosen, language);
  // The server says nothing about a language, so a voice for another one is heard in its own.
  const sampleLanguage = wrongLanguage ? (chosen.languages[0] ?? language) : language;
  const reason = running ? 'voice-reason' : undefined;
  const button = 'min-h-9 rounded-lg px-4 text-sm aria-disabled:cursor-not-allowed aria-disabled:opacity-50';

  // Never `disabled`: a button that is disabled while it has the focus drops it to the page.
  const previewOff = preview.busy || !voice || !canPreview;
  const saveOff = saving || !dirty || !voice || running || wrongLanguage;

  async function save() {
    setSaving(true);
    setError('');
    const refused = await onSave(voice, speed);
    setSaving(false);
    if (refused) setError(refused);
    else onClose();
  }

  return (
    <Popover label={t`Narrator voice`} onClose={onClose} trigger={trigger} className="w-96">
      <div className="grid grid-cols-[minmax(0,1fr)] gap-4">
        <VoiceList voices={voices} value={voice} onChange={setVoice} language={language} disabled={running} describedBy={reason} missing={loaded && saved && !voices.some((v) => v.id === saved) ? saved : ''} />
        {openai ? (
          <AddedVoiceActions
            chosen={chosen}
            empty={loaded && voices.length === 0 && !voicesError}
            onAdd={added.add}
            onEdit={added.edit}
            onRemove={(v) => void added.askRemove(v)}
          />
        ) : null}
        {wrongLanguage ? (
          <p className="text-xs text-on-surface-variant">
            <Trans>This voice does not speak the language of the book.</Trans>
          </p>
        ) : null}
        <label className="grid gap-1 text-sm">
          <span className="flex justify-between">
            <Trans>Speed</Trans>
            <span className="font-mono text-xs text-on-surface-variant">{speed.toFixed(2)}×</span>
          </span>
          <input type="range" aria-label={t`Speed`} min={0.5} max={1.5} step={0.05} value={speed} onChange={(e) => setSpeed(Number(e.target.value))} disabled={running} aria-describedby={reason} className="w-full accent-accent disabled:opacity-50" />
        </label>
        <div className="flex gap-2">
          <button type="button" aria-disabled={previewOff} onClick={() => !previewOff && void preview.play(voice, sampleLanguage, speed)} className={`${button} flex-1 bg-surface-high hover:bg-surface-highest`}>
            <Trans>Preview voice</Trans>
          </button>
          <button type="button" aria-disabled={saveOff} aria-describedby={reason} onClick={() => !saveOff && void save()} className={`${button} bg-accent font-semibold text-on-primary`}>
            <Trans>Save</Trans>
          </button>
        </div>
        {running ? (
          <p id="voice-reason" className="text-xs text-on-surface-variant">
            <Trans>Pause narration to change the voice.</Trans>
          </p>
        ) : null}
        {voicesError ? (
          <p role="alert" className="text-sm text-error">
            {voicesError}
          </p>
        ) : null}
        {error || preview.error || added.error ? (
          <p role="alert" className="text-sm text-error">
            {error || preview.error || added.error}
          </p>
        ) : null}
      </div>
      {added.form ? (
        <VoiceDialog
          voice={added.form.voice}
          bookLanguage={language}
          speed={speed}
          canPreview={canPreview}
          onSave={async (v) => {
            const refused = await added.save(v);
            // A new voice for this Book is chosen at once; it is saved for the Book only with Save.
            if (!refused && !running && v.languages.includes(language)) setVoice(v.code);
            return refused;
          }}
          onClose={added.close}
        />
      ) : null}
      {added.removing ? (
        <RemoveVoiceDialog
          label={added.removing.label}
          books={added.removing.books}
          onCancel={added.cancelRemove}
          onConfirm={() => {
            if (voice === added.removing?.code) setVoice(saved);
            void added.remove();
          }}
        />
      ) : null}
    </Popover>
  );
}
