import { useCallback, useEffect, useState } from 'react';
import { proofreadApi, type LlmSettings } from '../api/proofread';

export interface UseLlmSettingsOptions {
  onSaved?: (settings: LlmSettings) => void;
  savedMessage?: string;
  connectedMessage?: (model: string) => string;
}

/**
 * Manages optional Context Proofread (LLM) settings state and API requests.
 * `llmToken` is strictly write-only: cleared after saving and never read back.
 */
export function useLlmSettings({ onSaved, savedMessage = 'LLM settings saved.', connectedMessage }: UseLlmSettingsOptions = {}) {
  const [loading, setLoading] = useState(true);
  const [llmUrl, setLlmUrl] = useState('');
  const [llmModel, setLlmModel] = useState('');
  const [llmToken, setLlmToken] = useState('');
  const [hasToken, setHasToken] = useState(false);
  const [clearToken, setClearTokenState] = useState(false);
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

  const setClearToken = useCallback((next: boolean) => {
    setClearTokenState(next);
    if (next) setLlmToken('');
  }, []);

  const save = useCallback(async () => {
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
      setClearTokenState(false);
      setStatus({ kind: 'ok', message: savedMessage });
      onSaved?.(updated);
      return updated;
    } catch (err) {
      setStatus({ kind: 'error', message: err instanceof Error ? err.message : String(err) });
      return null;
    } finally {
      setSaving(false);
    }
  }, [llmUrl, llmModel, llmToken, clearToken, onSaved, savedMessage]);

  const check = useCallback(async () => {
    setChecking(true);
    setStatus(null);
    try {
      const res = await proofreadApi.checkConnection({
        llmUrl: llmUrl.trim(),
        llmModel: llmModel.trim(),
        ...(llmToken !== '' ? { llmToken } : {}),
      });
      const message = connectedMessage ? connectedMessage(res.model) : `Connected to ${res.model}.`;
      setStatus({ kind: 'ok', message });
      return res;
    } catch (err) {
      setStatus({ kind: 'error', message: err instanceof Error ? err.message : String(err) });
      return null;
    } finally {
      setChecking(false);
    }
  }, [llmUrl, llmModel, llmToken, connectedMessage]);

  return {
    loading,
    llmUrl,
    setLlmUrl,
    llmModel,
    setLlmModel,
    llmToken,
    setLlmToken,
    hasToken,
    clearToken,
    setClearToken,
    saving,
    checking,
    status,
    save,
    check,
  };
}
