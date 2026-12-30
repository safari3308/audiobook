import { useState } from 'react';
import { Link, useOutletContext } from 'react-router-dom';
import { Trans, useLingui } from '@lingui/react/macro';
import type { Me } from '../api/auth';
import { LanguageSwitch } from '../components/LanguageSwitch';
import { sizeClasses, useReaderSettings } from '../hooks/useReaderSettings';
import { useHostingSignOut } from '../hooks/useHostingSignOut';
import type { UILocale } from '../i18n';
import { CAP_MINUTES, loadCapMinutes, saveCapMinutes } from '../lib/timers';

interface Props {
  locale: UILocale;
  onLocaleChange: (next: UILocale) => void;
}

/** Text size, line spacing, language and inactivity cap for the reader, kept on this device. */
export function ReaderSettingsPage({ locale, onLocaleChange }: Props) {
  const { t } = useLingui();
  const [settings, update] = useReaderSettings();
  const [cap, setCap] = useState(loadCapMinutes);
  const { signOut, failed: signOutFailed } = useHostingSignOut();
  const me = (useOutletContext() as { me: Me | null } | null)?.me ?? null;
  const sizeLabels = [t`Small`, t`Medium`, t`Large`, t`Extra large`];
  const spacingLabels = [t`Tight`, t`Normal`, t`Relaxed`];
  return (
    <div className="grid gap-6">
      {me && me.sub !== 'dev' ? (
        <section className="flex flex-wrap items-center justify-between gap-3 rounded-xl bg-surface-low p-4">
          <span className="grid text-sm">
            <span className="font-medium">{me.name || me.email}</span>
            <span className="text-on-surface-variant">{me.email}</span>
          </span>
          <button
            type="button"
            onClick={signOut}
            className="min-h-11 rounded-full bg-surface-high px-4 text-sm"
          >
            <Trans>Sign out</Trans>
          </button>
          {signOutFailed ? (
            <span role="alert" className="w-full text-xs text-error">
              <Trans>Could not sign out. Check the connection.</Trans>
            </span>
          ) : null}
        </section>
      ) : null}
      {me?.role === 'admin' ? (
        <Link to="/admin" className="grid min-h-11 gap-1 rounded-xl bg-surface-low p-4 text-sm">
          <span className="font-medium">
            <Trans>Admin</Trans>
          </span>
          <span className="text-on-surface-variant">
            <Trans>Connect a Studio so it can publish books here.</Trans>
          </span>
        </Link>
      ) : null}
      <div className="flex items-center justify-between gap-3 text-sm">
        <span>
          <Trans>Language</Trans>
        </span>
        <LanguageSwitch locale={locale} onChange={onLocaleChange} />
      </div>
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
      <label className="grid gap-2 text-sm">
        <Trans>Pause when there is no activity for</Trans>
        <select
          aria-label={t`Pause when there is no activity for`}
          value={cap}
          onChange={(e) => {
            const minutes = Number(e.target.value);
            saveCapMinutes(minutes);
            setCap(minutes);
          }}
          className="min-h-11 rounded-xl bg-surface-high px-3"
        >
          {CAP_MINUTES.map((m) => (
            <option key={m} value={m}>
              {t`${m} minutes`}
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
