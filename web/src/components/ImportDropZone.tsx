import { useRef, useState, type DragEvent, type RefObject } from 'react';
import { Trans } from '@lingui/react/macro';

interface Props {
  busy: boolean;
  onFile: (file: File) => void;
  /** Lets the page open the same file picker from its own button. */
  inputRef?: RefObject<HTMLInputElement | null>;
}

/** Click or drop one file; the parent decides what to do with it. */
export function ImportDropZone({ busy, onFile, inputRef }: Props) {
  const own = useRef<HTMLInputElement>(null);
  const input = inputRef ?? own;
  const [over, setOver] = useState(false);

  function onDrop(e: DragEvent) {
    e.preventDefault();
    setOver(false);
    const file = e.dataTransfer.files[0];
    if (file && !busy) onFile(file);
  }

  return (
    <div
      onDragOver={(e) => {
        e.preventDefault();
        setOver(true);
      }}
      onDragLeave={() => setOver(false)}
      onDrop={onDrop}
      className={`flex flex-col items-center gap-3 rounded-2xl border-2 border-dashed p-8 text-center ${
        over ? 'border-primary bg-surface-high' : 'border-outline-variant'
      }`}
    >
      <p className="text-sm text-on-surface-variant">
        <Trans>Drop an EPUB, PDF, TXT or Markdown file here</Trans>
      </p>
      <button
        type="button"
        disabled={busy}
        onClick={() => input.current?.click()}
        className="min-h-11 rounded-full bg-accent px-5 text-sm font-semibold text-on-primary disabled:opacity-50"
      >
        {busy ? <Trans>Importing…</Trans> : <Trans>Import a book</Trans>}
      </button>
      <input
        ref={input}
        type="file"
        accept=".epub,.pdf,.txt,.md,.markdown"
        hidden
        data-testid="import-input"
        onChange={(e) => {
          const file = e.target.files?.[0];
          e.target.value = '';
          if (file) onFile(file);
        }}
      />
    </div>
  );
}
