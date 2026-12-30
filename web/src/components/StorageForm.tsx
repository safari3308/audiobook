import { useEffect, useRef, type FormEvent, type KeyboardEvent } from 'react';
import { Trans, useLingui } from '@lingui/react/macro';
import type { AdminStorage, StorageCheckResult, StorageKind } from '../api/admin';
import type { StorageFormError } from '../hooks/useStorageSettings';
import { hasClearsSecretsChange, kindHasSecrets, type StorageDraft } from '../lib/storageSettings';

interface Props {
  mode: 'add' | 'edit';
  editing: AdminStorage | null;
  draft: StorageDraft;
  kinds: StorageKind[];
  hasMasterKey: boolean;
  isFirst: boolean;
  busy: boolean;
  checking: boolean;
  checkResult: StorageCheckResult | null;
  error: StorageFormError | null;
  onChangeKind: (kindId: string) => void;
  onUpdateMeta: (patch: Partial<Pick<StorageDraft, 'name' | 'label' | 'limitGb' | 'takesAudio'>>) => void;
  onUpdateField: (name: string, value: string) => void;
  onUpdateSecret: (name: string, value: string) => void;
  onCheck: () => void;
  onSubmit: () => void;
  onCancel: () => void;
  /** Hides the inline heading when hosted inside StorageDrawer (which renders its own header). */
  hideHeading?: boolean;
  /** Custom aria-labelledby id when the heading is rendered externally. */
  labelledBy?: string;
}

/** Dynamic Storage form driven purely by the fields declared by each Storage kind. */
export function StorageForm({
  mode,
  editing,
  draft,
  kinds,
  hasMasterKey,
  isFirst,
  busy,
  checking,
  checkResult,
  error,
  onChangeKind,
  onUpdateMeta,
  onUpdateField,
  onUpdateSecret,
  onCheck,
  onSubmit,
  onCancel,
  hideHeading = false,
  labelledBy,
}: Props) {
  const { t } = useLingui();
  const formRef = useRef<HTMLFormElement>(null);
  const headingRef = useRef<HTMLHeadingElement>(null);
  useEffect(() => {
    if (hideHeading) return;
    headingRef.current?.focus();
    if (typeof formRef.current?.scrollIntoView === 'function') {
      formRef.current.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
    }
  }, [hideHeading, mode, editing?.name]);

  const activeKind = kinds.find((k) => k.id === draft.kind);
  const needsMasterKey = kindHasSecrets(activeKind) && !hasMasterKey;
  const isLocked = mode === 'edit' && editing?.state === 'locked';
  const clearsSecretsChanged = activeKind ? hasClearsSecretsChange(draft, activeKind, mode === 'edit' ? editing : null) : false;

  function handleSubmit(e: FormEvent) {
    e.preventDefault();
    onSubmit();
  }

  function handleKeyDown(e: KeyboardEvent<HTMLFormElement>) {
    if (e.key === 'Escape' && !busy && !e.nativeEvent.isComposing) {
      e.preventDefault();
      onCancel();
    }
  }

  return (
    <form
      ref={formRef}
      onSubmit={handleSubmit}
      onKeyDown={handleKeyDown}
      className={hideHeading ? 'grid gap-4 text-sm' : 'grid scroll-mb-28 gap-4 rounded-xl bg-surface-low p-4 text-sm'}
      aria-labelledby={labelledBy ?? 'storage-form-title'}
    >
      {hideHeading ? null : (
        <h4 id="storage-form-title" ref={headingRef} tabIndex={-1} className="font-semibold focus:outline-none">
          {mode === 'add' ? isFirst ? <Trans>Add first Storage</Trans> : <Trans>Add Storage</Trans> : <Trans>Edit Storage</Trans>}
        </h4>
      )}

      <div className="grid items-start gap-3 sm:grid-cols-2">
        <label className="grid min-w-0 gap-1">
          <span className="text-on-surface-variant">
            <Trans>Kind</Trans>
          </span>
          {mode === 'add' ? (
            <select
              value={draft.kind}
              onChange={(e) => onChangeKind(e.target.value)}
              className="min-h-11 w-full min-w-0 rounded-lg bg-surface-high px-3 text-on-surface"
            >
              {kinds.map((k) => (
                <option key={k.id} value={k.id}>
                  {k.id}
                </option>
              ))}
            </select>
          ) : (
            <input
              type="text"
              readOnly
              value={draft.kind}
              className="min-h-11 w-full min-w-0 rounded-lg bg-surface-high px-3 text-on-surface-variant"
            />
          )}
        </label>

        <label className="grid min-w-0 gap-1">
          <span className="text-on-surface-variant">
            <Trans>Name</Trans>
          </span>
          <input
            type="text"
            required
            readOnly={mode === 'edit'}
            value={draft.name}
            onChange={(e) => onUpdateMeta({ name: e.target.value })}
            placeholder="nas"
            autoComplete="off"
            aria-describedby="storage-name-hint"
            className="min-h-11 w-full min-w-0 rounded-lg bg-surface-high px-3 text-on-surface read-only:text-on-surface-variant"
          />
          {mode === 'add' ? (
            <span id="storage-name-hint" className="text-xs text-on-surface-variant">
              <Trans>1–20 lower-case letters and digits, starting with a letter. Fixed after saving.</Trans>
            </span>
          ) : (
            <span id="storage-name-hint" className="sr-only">
              <Trans>Fixed after saving.</Trans>
            </span>
          )}
        </label>
      </div>

      <div className="grid items-start gap-3 sm:grid-cols-2">
        <label className="grid min-w-0 gap-1">
          <span className="text-on-surface-variant">
            <Trans>Label</Trans>
          </span>
          <input
            type="text"
            required
            maxLength={64}
            value={draft.label}
            onChange={(e) => onUpdateMeta({ label: e.target.value })}
            placeholder={t`My storage`}
            autoComplete="off"
            className="min-h-11 w-full min-w-0 rounded-lg bg-surface-high px-3 text-on-surface"
          />
        </label>

        <label className="grid min-w-0 gap-1">
          <span className="text-on-surface-variant">
            <Trans>Limit (GB, optional)</Trans>
          </span>
          <input
            type="text"
            inputMode="decimal"
            value={draft.limitGb}
            onChange={(e) => onUpdateMeta({ limitGb: e.target.value })}
            placeholder={t`No limit`}
            autoComplete="off"
            className="min-h-11 w-full min-w-0 rounded-lg bg-surface-high px-3 text-on-surface"
          />
        </label>
      </div>

      {draft.kind === 'folder' ? (
        <p className="rounded-lg bg-surface-high p-3 text-xs text-on-surface-variant">
          <Trans>Audio stored in a folder passes through Hosting and uses the server's bandwidth.</Trans>
        </p>
      ) : null}

      {needsMasterKey ? (
        <p role="alert" className="rounded-lg bg-surface-high p-3 text-xs text-error">
          <Trans>Set AUDIOBOOK_MASTER_KEY or AUDIOBOOK_MASTER_KEY_FILE and restart Hosting before saving a Storage with secrets.</Trans>
        </p>
      ) : null}

      {isLocked ? (
        <p role="alert" className="rounded-lg bg-surface-high p-3 text-xs text-error">
          <Trans>This Storage is locked. Enter all secrets again to unlock it.</Trans>
        </p>
      ) : null}

      {clearsSecretsChanged ? (
        <p role="status" className="rounded-lg bg-surface-high p-3 text-xs text-on-surface-variant">
          <Trans>You changed the address or bucket. Enter all secrets again so saved secrets are not sent to another server.</Trans>
        </p>
      ) : null}

      {activeKind ? (
        <div className="grid items-start gap-3 sm:grid-cols-2">
          {activeKind.fields.map((field) => {
            const inputId = `storage-field-${field.name}`;
            const hasSaved = Boolean(mode === 'edit' && !isLocked && editing?.hasSecrets?.[field.name]);
            const isRequired = field.secret ? field.required && (mode === 'add' || isLocked || clearsSecretsChanged || !hasSaved) : field.required;
            const isFolderField = !field.secret && field.name === 'folder';
            const hintId = isFolderField ? `${inputId}-hint` : undefined;
            return (
              <label key={field.name} htmlFor={inputId} className="grid min-w-0 gap-1">
                <span className="flex flex-wrap items-center gap-2 text-on-surface-variant">
                  <span>{field.label}</span>
                  {field.secret && hasSaved ? (
                    <span className="rounded-full bg-surface-highest px-2 py-0.5 text-xs text-on-surface">
                      <Trans>One is set</Trans>
                    </span>
                  ) : null}
                </span>
                <input
                  id={inputId}
                  type={field.secret ? 'password' : 'text'}
                  required={isRequired}
                  autoComplete="off"
                  aria-describedby={hintId}
                  value={field.secret ? (draft.secrets[field.name] ?? '') : (draft.fields[field.name] ?? '')}
                  placeholder={field.secret && hasSaved ? t`Enter a new value to replace` : isFolderField ? 'audiobooks' : undefined}
                  onChange={(e) => (field.secret ? onUpdateSecret(field.name, e.target.value) : onUpdateField(field.name, e.target.value))}
                  className="min-h-11 w-full min-w-0 rounded-lg bg-surface-high px-3 text-on-surface"
                />
                {isFolderField ? (
                  <span id={hintId} className="text-xs text-on-surface-variant">
                    <Trans>Subfolder name below the storage root (not a path).</Trans>
                  </span>
                ) : null}
              </label>
            );
          })}
        </div>
      ) : null}

      <label className="flex min-h-11 items-center gap-3">
        <input
          type="checkbox"
          className="size-5 shrink-0 accent-accent"
          checked={draft.takesAudio}
          onChange={(e) => onUpdateMeta({ takesAudio: e.target.checked })}
        />
        <span>
          <Trans>Takes audio for new books and moves</Trans>
        </span>
      </label>

      {checkResult ? (
        <p role="status" className="rounded-lg bg-surface-high p-3 text-xs text-on-surface">
          {checkResult.existingLibrary ? (
            <Trans>
              Check passed. This Storage already holds a Library with {checkResult.existingLibrary.bookCount} book(s).
            </Trans>
          ) : (
            <Trans>Check passed. The Storage responded and passed write, read and delete tests.</Trans>
          )}
        </p>
      ) : null}

      {error ? (
        <p role="alert" className="text-sm text-error">
          <FormErrorText error={error} />
        </p>
      ) : null}

      <div className="flex flex-wrap items-center gap-3">
        <button
          type="submit"
          disabled={busy || checking || needsMasterKey}
          className="min-h-11 rounded-full bg-accent px-5 text-sm font-semibold text-on-primary disabled:opacity-50"
        >
          {busy ? <Trans>Saving…</Trans> : mode === 'add' ? <Trans>Save Storage</Trans> : <Trans>Save changes</Trans>}
        </button>
        <button
          type="button"
          disabled={busy || checking || needsMasterKey}
          onClick={onCheck}
          className="min-h-11 rounded-full bg-surface-high px-5 text-sm disabled:opacity-50"
        >
          {checking ? <Trans>Checking…</Trans> : <Trans>Check</Trans>}
        </button>
        <button type="button" disabled={busy} onClick={onCancel} className="min-h-11 rounded-full px-4 text-sm text-on-surface-variant">
          <Trans>Cancel</Trans>
        </button>
      </div>
    </form>
  );
}

function FormErrorText({ error }: { error: StorageFormError }) {
  const { t } = useLingui();
  const stepLabel = (step?: string) => {
    switch (step) {
      case 'connect':
        return t`connect`;
      case 'write':
        return t`write`;
      case 'read':
        return t`read`;
      case 'delete':
        return t`delete`;
      case 'ownership':
        return t`ownership`;
      default:
        return step ?? '';
    }
  };
  switch (error.kind) {
    case 'invalid_limit':
      return <Trans>Limit must be 0 or a positive number.</Trans>;
    case 'master_key':
      return <Trans>A master key is required for this Storage kind.</Trans>;
    case 'read_only':
      return <Trans>Storage settings are read-only until a master key is set.</Trans>;
    case 'exists':
      return <Trans>A Storage with this name already exists.</Trans>;
    case 'check_failed': {
      const step = stepLabel(error.step);
      const detail = error.message ?? '';
      return (
        <>
          <Trans>Check failed at step "{step}".</Trans>
          {detail ? ` ${detail}` : ''}
        </>
      );
    }
    case 'invalid':
      return error.message ? <>{error.message}</> : <Trans>Check the Storage settings and try again.</Trans>;
    default:
      return <Trans>Could not save the Storage. Try again.</Trans>;
  }
}
