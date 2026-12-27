import { useState } from 'react';
import { Trans, useLingui } from '@lingui/react/macro';
import { Check, Download, Loader2 } from 'lucide-react';
import type { PublishedManifest } from '../api/library';
import { downloadChapter, removeChapter } from '../lib/offline';

interface Props {
  manifest: PublishedManifest;
  chapterId: string;
  /** Whether the Chapter was stored when the page opened. The page reads the index once for all its rows. */
  initiallyDownloaded: boolean;
  /** Only the text is stored, and the Chapter has audio by now. */
  audioAvailable?: boolean;
  onChanged?: () => void;
}

/** Downloads a Chapter for offline listening, or removes the download. */
export function DownloadButton({ manifest, chapterId, initiallyDownloaded, audioAvailable = false, onChanged }: Props) {
  const { t } = useLingui();
  const [downloaded, setDownloaded] = useState(initiallyDownloaded);
  const [offered, setOffered] = useState(audioAvailable);
  const [progress, setProgress] = useState<[number, number] | null>(null);
  const [error, setError] = useState('');

  async function toggle() {
    setError('');
    try {
      if (downloaded && !offered) {
        await removeChapter(manifest, chapterId);
        setDownloaded(false);
      } else {
        setProgress([0, 1]);
        await downloadChapter(manifest, chapterId, (done, total) => setProgress([done, total]));
        setDownloaded(true);
        setOffered(false);
      }
      onChanged?.();
    } catch {
      setError(t`Could not download this chapter. Check the connection and try again.`);
    } finally {
      setProgress(null);
    }
  }

  const busy = progress !== null;
  return (
    <div className="flex flex-col items-end gap-1">
      <button
        type="button"
        onClick={toggle}
        disabled={busy}
        aria-label={offered ? t`Audio available: download it` : downloaded ? t`Remove download` : t`Download for offline`}
        className="flex min-h-11 min-w-11 items-center justify-center gap-1 rounded-full bg-surface-high px-3 text-sm disabled:opacity-60"
      >
        {busy ? <Loader2 size={18} className="animate-spin" aria-hidden /> : downloaded && !offered ? <Check size={18} aria-hidden /> : <Download size={18} aria-hidden />}
        {busy && progress ? (
          <span>
            {progress[0]}/{progress[1]}
          </span>
        ) : offered ? (
          <Trans>Audio available</Trans>
        ) : downloaded ? (
          <Trans>Saved</Trans>
        ) : null}
      </button>
      {error ? (
        <span role="alert" className="text-xs text-error">
          {error}
        </span>
      ) : null}
    </div>
  );
}
