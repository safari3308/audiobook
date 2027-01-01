import { useId, type FormEvent } from 'react';
import { Trans, useLingui } from '@lingui/react/macro';
import { CheckCircle2, LoaderCircle } from 'lucide-react';
import type { LlmSettings } from '../api/proofread';
import { useLlmSettings } from '../hooks/useLlmSettings';

interface Props {
  onSaved?: (settings: LlmSettings) => void;
}

/**
 * Optional Context Proofread (LLM) configuration section inside Studio Settings.
 * Presentational view backed by `useLlmSettings`.
 */
export function LlmSettingsSection({ onSaved }: Props) {
  const { t } = useLingui();
  const urlId = useId();
  const modelId = useId();
  const tokenId = useId();

  const settings = useLlmSettings({
    onSaved,
    savedMessage: t`LLM settings saved.`,
    connectedMessage: (model) => t`Connected to ${model}.`,
  });

  function handleSubmit(e: FormEvent) {
    e.preventDefault();
    void settings.save();
  }

  return (
    <section aria-labelledby={`${urlId}-heading`} className="grid gap-3 border-t border-surface-highest pt-3">
      <div>
        <h3 id={`${urlId}-heading`} className="text-sm font-semibold text-on-surface">
          <Trans>Context Proofread (LLM)</Trans>
        </h3>
        <p className="mt-0.5 text-xs text-on-surface-variant">
          <Trans>Optional OpenAI-compatible endpoint for contextual spelling checks. Offline Spell Check works without it.</Trans>
        </p>
      </div>

      {settings.loading ? (
        <p role="status" className="text-xs text-on-surface-variant">
          <Trans>Loading…</Trans>
        </p>
      ) : (
        <form onSubmit={handleSubmit} className="grid gap-2.5 text-xs">
          <label htmlFor={urlId} className="grid gap-1 text-on-surface-variant">
            <span>
              <Trans>Endpoint URL</Trans>
            </span>
            <input
              id={urlId}
              type="url"
              value={settings.llmUrl}
              onChange={(e) => settings.setLlmUrl(e.target.value)}
              placeholder="http://localhost:11434/v1"
              className="h-8 rounded-md border border-surface-highest bg-surface-low px-2.5 text-xs text-on-surface placeholder:text-outline focus:border-primary focus:outline-none"
            />
          </label>

          <label htmlFor={modelId} className="grid gap-1 text-on-surface-variant">
            <span>
              <Trans>Model</Trans>
            </span>
            <input
              id={modelId}
              type="text"
              value={settings.llmModel}
              onChange={(e) => settings.setLlmModel(e.target.value)}
              placeholder="qwen2.5:7b"
              className="h-8 rounded-md border border-surface-highest bg-surface-low px-2.5 text-xs text-on-surface placeholder:text-outline focus:border-primary focus:outline-none"
            />
          </label>

          <div className="grid gap-1">
            <label htmlFor={tokenId} className="grid gap-1 text-on-surface-variant">
              <span>
                <Trans>API token (optional)</Trans>
              </span>
              <input
                id={tokenId}
                type="password"
                autoComplete="new-password"
                disabled={settings.clearToken}
                value={settings.llmToken}
                onChange={(e) => settings.setLlmToken(e.target.value)}
                placeholder={settings.hasToken ? t`Saved (leave blank to keep)` : t`Not set`}
                className="h-8 rounded-md border border-surface-highest bg-surface-low px-2.5 text-xs text-on-surface placeholder:text-outline focus:border-primary focus:outline-none disabled:opacity-50"
              />
            </label>
            {settings.hasToken ? (
              <label className="inline-flex cursor-pointer items-center gap-1.5 text-[11px] text-on-surface-variant">
                <input
                  type="checkbox"
                  checked={settings.clearToken}
                  onChange={(e) => settings.setClearToken(e.target.checked)}
                  className="size-3 accent-primary"
                />
                <Trans>Remove saved token</Trans>
              </label>
            ) : null}
          </div>

          {settings.status ? (
            <p
              role={settings.status.kind === 'error' ? 'alert' : 'status'}
              className={`flex items-center gap-1.5 rounded-md px-2 py-1.5 text-xs ${
                settings.status.kind === 'error' ? 'bg-error/10 text-error' : 'bg-surface-high text-primary'
              }`}
            >
              {settings.status.kind === 'ok' ? <CheckCircle2 aria-hidden="true" className="size-3.5 shrink-0" /> : null}
              <span className="min-w-0 break-words">{settings.status.message}</span>
            </p>
          ) : null}

          <div className="flex items-center gap-2 pt-0.5">
            <button
              type="submit"
              disabled={settings.saving || settings.checking}
              className="inline-flex h-8 items-center gap-1.5 rounded-lg bg-primary px-3 text-xs font-semibold text-on-primary hover:opacity-90 focus-visible:outline focus-visible:outline-primary disabled:opacity-60"
            >
              {settings.saving ? <LoaderCircle aria-hidden="true" className="size-3.5 animate-spin" /> : null}
              <Trans>Save</Trans>
            </button>
            <button
              type="button"
              disabled={settings.checking || settings.saving}
              onClick={() => void settings.check()}
              className="inline-flex h-8 items-center gap-1.5 rounded-lg border border-surface-highest bg-surface-low px-3 text-xs font-medium text-on-surface hover:bg-surface-high focus-visible:outline focus-visible:outline-primary disabled:opacity-60"
            >
              {settings.checking ? <LoaderCircle aria-hidden="true" className="size-3.5 animate-spin" /> : null}
              <Trans>Test connection</Trans>
            </button>
          </div>
        </form>
      )}
    </section>
  );
}
