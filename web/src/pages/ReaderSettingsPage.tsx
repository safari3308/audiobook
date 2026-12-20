import { Trans, useLingui } from '@lingui/react/macro';
import { sizeClasses, useReaderSettings } from '../hooks/useReaderSettings';

/** Text size and line spacing for the reader, kept on this device. */
export function ReaderSettingsPage() {
  const { t } = useLingui();
  const [settings, update] = useReaderSettings();
  const sizeLabels = [t`Small`, t`Medium`, t`Large`, t`Extra large`];
  const spacingLabels = [t`Tight`, t`Normal`, t`Relaxed`];
  return (
    <div className="grid gap-6">
      <label className="grid gap-2 text-sm">
        <Trans>Text size</Trans>
        <select
          aria-label={t`Text size`}
          value={settings.size}
          onChange={(e) => update({ size: Number(e.target.value) })}
          className="min-h-11 rounded-xl bg-surface-high px-3"
        >
          {sizeLabels.map((label, i) => (
            <option key={i} value={i}>
              {label}
            </option>
          ))}
        </select>
      </label>
      <label className="grid gap-2 text-sm">
        <Trans>Line spacing</Trans>
        <select
          aria-label={t`Line spacing`}
          value={settings.spacing}
          onChange={(e) => update({ spacing: Number(e.target.value) })}
          className="min-h-11 rounded-xl bg-surface-high px-3"
        >
          {spacingLabels.map((label, i) => (
            <option key={i} value={i}>
              {label}
            </option>
          ))}
        </select>
      </label>
      <p className={`rounded-xl bg-surface-low p-4 ${sizeClasses[settings.size]}`}>
        <Trans>The quick brown fox jumps over the lazy dog.</Trans>
      </p>
    </div>
  );
}
