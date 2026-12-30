import { useCallback, useEffect, useState } from 'react';
import {
  adminApi,
  AdminError,
  type AdminStorage,
  type ExistingLibrary,
  type StorageCheckResult,
  type StorageInput,
  type StorageKind,
  type StorageSettingsStatus,
} from '../api/admin';
import { buildStorageInput, createAddDraft, createEditDraft, type StorageDraft } from '../lib/storageSettings';

export interface StorageFormError {
  kind: 'invalid_limit' | 'check_failed' | 'master_key' | 'read_only' | 'exists' | 'invalid' | 'other';
  step?: string;
  message?: string;
}

export interface RemovePromptError {
  kind: 'in_use' | 'read_only' | 'not_ready' | 'other';
  reasons?: string[];
  message?: string;
}

export interface StorageSettingsController {
  kinds: StorageKind[];
  kindsError: boolean;
  mode: 'closed' | 'add' | 'edit';
  editing: AdminStorage | null;
  draft: StorageDraft | null;
  busy: boolean;
  checking: boolean;
  checkResult: StorageCheckResult | null;
  error: StorageFormError | null;
  takeOverPrompt: { input: StorageInput; existing: ExistingLibrary } | null;
  removeTarget: AdminStorage | null;
  removeError: RemovePromptError | null;
  openAdd: () => Promise<void>;
  openEdit: (storage: AdminStorage) => Promise<void>;
  closeForm: () => void;
  changeKind: (kindId: string) => void;
  updateMeta: (patch: Partial<Pick<StorageDraft, 'name' | 'label' | 'limitGb' | 'takesAudio'>>) => void;
  updateField: (name: string, value: string) => void;
  updateSecret: (name: string, value: string) => void;
  runCheck: () => Promise<void>;
  submit: () => Promise<void>;
  confirmTakeOver: () => Promise<void>;
  cancelTakeOver: () => void;
  askRemove: (storage: AdminStorage) => void;
  cancelRemove: () => void;
  confirmRemove: () => Promise<boolean>;
  retryKinds: () => Promise<StorageKind[]>;
}

function toFormError(err: unknown): StorageFormError {
  if (err instanceof AdminError) {
    switch (err.code) {
      case 'check_failed':
        return { kind: 'check_failed', step: err.step, message: err.reason };
      case 'master_key_required':
        return { kind: 'master_key', message: err.reason };
      case 'storage_read_only':
        return { kind: 'read_only', message: err.reason };
      case 'storage_exists':
        return { kind: 'exists', message: err.reason };
      case 'invalid_storage':
        return { kind: 'invalid', message: err.reason };
      default:
        return { kind: 'other', message: err.reason };
    }
  }
  return { kind: 'other' };
}

function toRemoveError(err: unknown): RemovePromptError {
  if (err instanceof AdminError) {
    switch (err.code) {
      case 'storage_in_use':
        return { kind: 'in_use', reasons: err.reasons, message: err.reason };
      case 'storage_read_only':
        return { kind: 'read_only', message: err.reason };
      case 'library_starting':
      case 'library_none':
      case 'library_locked':
      case 'library_unreachable':
        return { kind: 'not_ready', message: err.reason };
      default:
        return { kind: 'other', message: err.reason };
    }
  }
  return { kind: 'other' };
}

/** Manages the Storage add/edit/check/remove/takeover flow on Hosting's Admin page. */
export function useStorageSettings(
  storages: AdminStorage[] | null,
  status: StorageSettingsStatus | null,
  onChanged: () => Promise<void>,
): StorageSettingsController {
  const [kinds, setKinds] = useState<StorageKind[]>([]);
  const [kindsError, setKindsError] = useState(false);
  const [mode, setMode] = useState<'closed' | 'add' | 'edit'>('closed');
  const [editing, setEditing] = useState<AdminStorage | null>(null);
  const [draft, setDraft] = useState<StorageDraft | null>(null);
  const [busy, setBusy] = useState(false);
  const [checking, setChecking] = useState(false);
  const [checkResult, setCheckResult] = useState<StorageCheckResult | null>(null);
  const [error, setError] = useState<StorageFormError | null>(null);
  const [takeOverPrompt, setTakeOverPrompt] = useState<{ input: StorageInput; existing: ExistingLibrary } | null>(null);
  const [removeTarget, setRemoveTarget] = useState<AdminStorage | null>(null);
  const [removeError, setRemoveError] = useState<RemovePromptError | null>(null);

  const loadKinds = useCallback(async (): Promise<StorageKind[]> => {
    try {
      const loaded = await adminApi.storageKinds();
      const list = Array.isArray(loaded) ? loaded : [];
      setKinds(list);
      setKindsError(false);
      return list;
    } catch {
      setKindsError(true);
      return [];
    }
  }, []);

  useEffect(() => {
    let active = true;
    queueMicrotask(() => {
      if (active) void loadKinds();
    });
    return () => {
      active = false;
    };
  }, [loadKinds]);

  const openAdd = useCallback(async () => {
    const available = kinds.length > 0 ? kinds : await loadKinds();
    const isFirst = (storages?.filter((s) => s.configured).length ?? 0) === 0;
    const hasMasterKey = status?.hasMasterKey ?? true;
    setEditing(null);
    setDraft(createAddDraft(available, isFirst, hasMasterKey));
    setCheckResult(null);
    setError(null);
    setTakeOverPrompt(null);
    setMode('add');
  }, [kinds, loadKinds, storages, status]);

  const openEdit = useCallback(
    async (storage: AdminStorage) => {
      if (kinds.length === 0) await loadKinds();
      setEditing(storage);
      setDraft(createEditDraft(storage));
      setCheckResult(null);
      setError(null);
      setTakeOverPrompt(null);
      setMode('edit');
    },
    [kinds.length, loadKinds],
  );

  const closeForm = useCallback(() => {
    setMode('closed');
    setEditing(null);
    setDraft(null);
    setCheckResult(null);
    setError(null);
    setTakeOverPrompt(null);
  }, []);

  const changeKind = useCallback((kindId: string) => {
    setDraft((cur) => (cur ? { ...cur, kind: kindId, fields: {}, secrets: {} } : cur));
    setCheckResult(null);
    setError(null);
  }, []);

  const updateMeta = useCallback((patch: Partial<Pick<StorageDraft, 'name' | 'label' | 'limitGb' | 'takesAudio'>>) => {
    setDraft((cur) => (cur ? { ...cur, ...patch } : cur));
    setCheckResult(null);
    setError(null);
  }, []);

  const updateField = useCallback((name: string, value: string) => {
    setDraft((cur) => (cur ? { ...cur, fields: { ...cur.fields, [name]: value } } : cur));
    setCheckResult(null);
    setError(null);
  }, []);

  const updateSecret = useCallback((name: string, value: string) => {
    setDraft((cur) => (cur ? { ...cur, secrets: { ...cur.secrets, [name]: value } } : cur));
    setCheckResult(null);
    setError(null);
  }, []);

  const buildCurrent = useCallback((): StorageInput | null => {
    if (!draft) return null;
    const kind = kinds.find((k) => k.id === draft.kind);
    if (!kind) {
      setError({ kind: 'other' });
      return null;
    }
    const input = buildStorageInput(draft, kind);
    if (!input) {
      setError({ kind: 'invalid_limit' });
      return null;
    }
    return input;
  }, [draft, kinds]);

  const runCheck = useCallback(async () => {
    const input = buildCurrent();
    if (!input) return;
    setChecking(true);
    setCheckResult(null);
    setError(null);
    try {
      const res = await adminApi.checkStorage(input, mode === 'edit' ? editing?.name : undefined);
      setCheckResult(res);
    } catch (err) {
      setError(toFormError(err));
    } finally {
      setChecking(false);
    }
  }, [buildCurrent, mode, editing]);

  const saveAdd = useCallback(
    async (input: StorageInput, takeOver: boolean) => {
      setBusy(true);
      setError(null);
      try {
        await adminApi.addStorage(input, takeOver);
        setTakeOverPrompt(null);
        closeForm();
        await onChanged();
      } catch (err) {
        if (err instanceof AdminError && err.code === 'takeover_required' && err.existingLibrary) {
          setTakeOverPrompt({ input, existing: err.existingLibrary });
        } else {
          setTakeOverPrompt(null);
          setError(toFormError(err));
        }
      } finally {
        setBusy(false);
      }
    },
    [closeForm, onChanged],
  );

  const submit = useCallback(async () => {
    const input = buildCurrent();
    if (!input) return;
    if (mode === 'add') {
      await saveAdd(input, false);
      return;
    }
    if (!editing) return;
    setBusy(true);
    setError(null);
    try {
      await adminApi.updateStorage(editing.name, input);
      closeForm();
      await onChanged();
    } catch (err) {
      setError(toFormError(err));
    } finally {
      setBusy(false);
    }
  }, [buildCurrent, mode, editing, saveAdd, closeForm, onChanged]);

  const confirmTakeOver = useCallback(async () => {
    if (!takeOverPrompt) return;
    await saveAdd(takeOverPrompt.input, true);
  }, [takeOverPrompt, saveAdd]);

  const cancelTakeOver = useCallback(() => {
    setTakeOverPrompt(null);
  }, []);

  const askRemove = useCallback((storage: AdminStorage) => {
    setRemoveTarget(storage);
    setRemoveError(null);
  }, []);

  const cancelRemove = useCallback(() => {
    setRemoveTarget(null);
    setRemoveError(null);
  }, []);

  const confirmRemove = useCallback(async (): Promise<boolean> => {
    if (!removeTarget) return false;
    setBusy(true);
    setRemoveError(null);
    try {
      await adminApi.removeStorage(removeTarget.name);
      setRemoveTarget(null);
      await onChanged();
      return true;
    } catch (err) {
      setRemoveError(toRemoveError(err));
      return false;
    } finally {
      setBusy(false);
    }
  }, [removeTarget, onChanged]);

  return {
    kinds,
    kindsError,
    mode,
    editing,
    draft,
    busy,
    checking,
    checkResult,
    error,
    takeOverPrompt,
    removeTarget,
    removeError,
    openAdd,
    openEdit,
    closeForm,
    changeKind,
    updateMeta,
    updateField,
    updateSecret,
    runCheck,
    submit,
    confirmTakeOver,
    cancelTakeOver,
    askRemove,
    cancelRemove,
    confirmRemove,
    retryKinds: loadKinds,
  };
}
