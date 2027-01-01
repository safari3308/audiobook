import { useEffect, useId, useState, type FormEvent } from 'react';
import { Trans, useLingui } from '@lingui/react/macro';
import { CheckCircle2, LoaderCircle } from 'lucide-react';
import { proofreadApi, type LlmSettings } from '../api/proofread';

interface Props {
  onSaved?: (settings: LlmSettings) => void;
}

/**
 * Optional Context Proofread (LLM) configuration section inside Studio Settings.
 * `llmToken` is strictly write-only: it is never echoed back from the API and cleared after saving.
 */
export function LlmSettingsSection({ onSaved }: Props) {
  const { t } = useLingui();
  const urlId = useId();
  const modelId = useId();
  const tokenId = useId();

  const [loading, setLoading] = useState(true);
  const [llmUrl, setLlmUrl] = useState('');
  const [llmModel, setLlmModel] = useState('');
  const [llmToken, setLlmToken] = useState('');
  const [hasToken, setHasToken] = useState(false);
  const [clearToken, setClearToken] = useState(false);
  const [saving, setSaving] = useState(false);
  const [checking, setChecking] = useState(false);
  const [status, setStatus] = useState<{ kind: 'ok' | 'error'; message: string } | null>(null);

  useEffect(() => {
    const ctrl = new AbortController();
    void proofreadApi
      .getSettings(ctrl.signal)
      .then((res) => {
        if (ctrl.signal.aborted) return;
        setLlmUrl(res.llmUrl);
        setLlmModel(res.llmModel);
        setHasToken(res.hasToken);
      })
      .catch((err: unknown) => {
        if (ctrl.signal.aborted || (err instanceof DOMException && err.name === 'AbortError')) return;
        setStatus({ kind: 'error', message: err instanceof Error ? err.message : String(err) });
      })
      .finally(() => {
        if (!ctrl.signal.aborted) setLoading(false);
      });
    return () => ctrl.abort();
  }, []);

  async function handleSave(e: FormEvent) {
    e.preventDefault();
    setSaving(true);
    setStatus(null);
    try {
      const updated = await proofreadApi.updateSettings({
        llmUrl: llmUrl.trim(),
        llmModel: llmModel.trim(),
        ...(llmToken !== '' ? { llmToken } : {}),
        ...(clearToken ? { clearToken: true } : {}),
      });
      setLlmUrl(updated.llmUrl);
      setLlmModel(updated.llmModel);
      setHasToken(updated.hasToken);
      setLlmToken('');
      setClearToken(false);
      setStatus({ kind: 'ok', message: t`LLM settings saved.` });
      onSaved?.(updated);
    } catch (err) {
      setStatus({ kind: 'error', message: err instanceof Error ? err.message : String(err) });
    } finally {
      setSaving(false);
    }
  }

  async function handleCheck() {
    setChecking(true);
    setStatus(null);
    try {
      const res = await proofreadApi.checkConnection({
        llmUrl: llmUrl.trim(),
        llmModel: llmModel.trim(),
        ...(llmToken !== '' ? { llmToken } : {}),
      });
      setStatus({ kind: 'ok', message: t`Connected to ${res.model}.` });
    } catch (err) {
      setStatus({ kind: 'error', message: err instanceof Error ? err.message : String(err) });
    } finally {
      setChecking(false);
    }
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

      {loading ? (
        <p role="status" className="text-xs text-on-surface-variant">
          <Trans>Loading…</Trans>
        </p>
      ) : (
        <form onSubmit={(e) => void handleSave(e)} className="grid gap-2.5 text-xs">
          <label htmlFor={urlId} className="grid gap-1 text-on-surface-variant">
            <span>
              <Trans>Endpoint URL</Trans>
            </span>
            <input
              id={urlId}
              type="url"
              value={llmUrl}
              onChange={(e) => setLlmUrl(e.target.value)}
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
              value={llmModel}
              onChange={(e) => setLlmModel(e.target.value)}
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
                disabled={clearToken}
                value={llmToken}
                onChange={(e) => setLlmToken(e.target.value)}
                placeholder={hasToken ? t`Saved (leave blank to keep)` : t`Not set`}
                className="h-8 rounded-md border border-surface-highest bg-surface-low px-2.5 text-xs text-on-surface placeholder:text-outline focus:border-primary focus:outline-none disabled:opacity-50"
              />
            </label>
            {hasToken ? (
              <label className="inline-flex cursor-pointer items-center gap-1.5 text-[11px] text-on-surface-variant">
                <input
                  type="checkbox"
                  checked={clearToken}
                  onChange={(e) => {
                    setClearToken(e.target.checked);
                    if (e.target.checked) setLlmToken('');
                  }}
                  className="size-3 accent-primary"
                />
                <Trans>Remove saved token</Trans>
              </label>
            ) : null}
          </div>

          {status ? (
            <p
              role={status.kind === 'error' ? 'alert' : 'status'}
              className={`flex items-center gap-1.5 rounded-md px-2 py-1.5 text-xs ${
                status.kind === 'error' ? 'bg-error/10 text-error' : 'bg-surface-high text-primary'
              }`}
            >
              {status.kind === 'ok' ? <CheckCircle2 aria-hidden="true" className="size-3.5 shrink-0" /> : null}
              <span className="min-w-0 break-words">{status.message}</span>
            </p>
          ) : null}

          <div className="flex items-center gap-2 pt-0.5">
            <button
              type="submit"
              disabled={saving || checking}
              className="inline-flex h-8 items-center gap-1.5 rounded-lg bg-primary px-3 text-xs font-semibold text-on-primary hover:opacity-90 focus-visible:outline focus-visible:outline-primary disabled:opacity-60"
            >
              {saving ? <LoaderCircle aria-hidden="true" className="size-3.5 animate-spin" /> : null}
              <Trans>Save</Trans>
            </button>
            <button
              type="button"
              disabled={checking || saving}
              onClick={() => void handleCheck()}
              className="inline-flex h-8 items-center gap-1.5 rounded-lg border border-surface-highest bg-surface-low px-3 text-xs font-medium text-on-surface hover:bg-surface-high focus-visible:outline focus-visible:outline-primary disabled:opacity-60"
            >
              {checking ? <LoaderCircle aria-hidden="true" className="size-3.5 animate-spin" /> : null}
              <Trans>Test connection</Trans>
            </button>
          </div>
        </form>
      )}
    </section>
  );
}
