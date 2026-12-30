import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { Outlet, Route, Routes } from 'react-router-dom';
import type { AdminStorage, StorageKind, StorageSettingsStatus } from '../api/admin';
import { activateLocale } from '../i18n';
import { buildStorageInput, createAddDraft, formatLimitGb, hasClearsSecretsChange, parseLimitGb } from '../lib/storageSettings';
import { renderWithProviders, routeFetch } from '../test/helpers';
import { MoveForm } from '../components/MoveForm';
import { MoveList } from '../components/MoveList';
import { MoveReason } from '../components/MoveReason';
import { AdminPage } from './AdminPage';
import { LibraryPage } from './LibraryPage';

beforeEach(() => activateLocale('en'));
afterEach(() => vi.unstubAllGlobals());

const kinds: StorageKind[] = [
  {
    id: 'folder',
    fields: [{ name: 'folder', label: 'Folder', required: true, secret: false, changesLocation: true }],
  },
  {
    id: 's3',
    fields: [
      { name: 'endpoint', label: 'Endpoint', required: true, secret: false, clearsSecrets: true, changesLocation: true },
      { name: 'region', label: 'Region', required: true, secret: false },
      { name: 'bucket', label: 'Bucket', required: true, secret: false, clearsSecrets: true, changesLocation: true },
      { name: 'accessKey', label: 'Access key', required: true, secret: true },
      { name: 'secretKey', label: 'Secret key', required: true, secret: true },
    ],
  },
];

const studios = { '/api/admin/studios': { studios: [], code: { id: '', state: 'none', secondsLeft: 0 }, sharedToken: false } };

const readyStatus = (over: Partial<StorageSettingsStatus> = {}): StorageSettingsStatus => ({
  state: 'ready',
  readOnly: false,
  hasMasterKey: true,
  ...over,
});

const storageItem = (over: Partial<AdminStorage> = {}): AdminStorage => ({
  name: 'cloud',
  label: 'Cloud',
  kind: 's3',
  main: true,
  state: 'ready',
  reachable: true,
  configured: true,
  counted: true,
  usedBytes: 1_500_000_000,
  limitBytes: 0,
  freeingBytes: 0,
  retiringBytes: 0,
  takesAudio: true,
  fields: { endpoint: 's3.example.com', region: 'us-east-1', bucket: 'books' },
  hasSecrets: { accessKey: true, secretKey: true },
  ...over,
});

const show = () => renderWithProviders(<AdminPage />);

describe('storageSettings helpers', () => {
  it('parses and formats decimal GB limits', () => {
    expect(parseLimitGb('')).toBe(0);
    expect(parseLimitGb('2.5')).toBe(2_500_000_000);
    expect(parseLimitGb('-1')).toBeNull();
    expect(parseLimitGb('abc')).toBeNull();
    expect(formatLimitGb(0)).toBe('');
    expect(formatLimitGb(20_000_000_000)).toBe('20');
    expect(formatLimitGb(2_500_000_000)).toBe('2.5');
  });

  it('prefers folder when master key is missing and detects clearsSecrets changes', () => {
    const draft = createAddDraft([kinds[1], kinds[0]], true, false);
    expect(draft.kind).toBe('folder');
    expect(draft.name).toBe('main');

    const orig = storageItem();
    expect(hasClearsSecretsChange({ ...draft, kind: 's3', fields: { endpoint: 's3.example.com', bucket: 'books' } }, kinds[1], orig)).toBe(false);
    expect(hasClearsSecretsChange({ ...draft, kind: 's3', fields: { endpoint: 'other.example.com', bucket: 'books' } }, kinds[1], orig)).toBe(true);
    expect(buildStorageInput({ ...draft, limitGb: '-2' }, kinds[0])).toBeNull();
  });
});

describe('Admin storage settings', () => {
  it('guides first set-up when state is none and completes takeover confirmation', async () => {
    let addedBody: Record<string, unknown> | null = null;
    let state: StorageSettingsStatus['state'] = 'none';
    const fetch = routeFetch({
      ...studios,
      '/api/admin/storage-kinds': { kinds },
      '/api/admin/storages': () => ({
        storages: state === 'none' ? [] : [storageItem({ name: 'main', kind: 'folder', fields: { folder: 'main' }, hasSecrets: {}, freeBytes: 50_000_000_000 })],
        status: readyStatus({ state }),
      }),
      '/api/admin/books': () =>
        state === 'none'
          ? new Response(JSON.stringify({ error: 'no storage', code: 'library_none' }), { status: 503 })
          : { books: [] },
      'POST /api/admin/storages/check': () => ({ ok: true, existingLibrary: { id: 'lib1', bookCount: 4 } }),
      'POST /api/admin/storages': (init?: RequestInit) => {
        addedBody = JSON.parse(String(init?.body)) as Record<string, unknown>;
        if (!addedBody.takeOver) {
          return new Response(
            JSON.stringify({ error: 'existing', code: 'takeover_required', existingLibrary: { id: 'lib1', bookCount: 4 } }),
            { status: 409 },
          );
        }
        state = 'ready';
        return { name: 'main', label: 'Main disk', kind: 'folder', main: true };
      },
    });

    show();
    expect(await screen.findByText('No Storage is set up yet.')).toBeTruthy();
    expect(screen.queryByText('Could not reach the server.')).toBeNull();

    await userEvent.click(screen.getByRole('button', { name: 'Add first Storage' }));
    expect(screen.getByText(/passes through Hosting and uses the server's bandwidth/)).toBeTruthy();
    await userEvent.type(screen.getByLabelText('Label'), 'Main disk');
    await userEvent.type(screen.getByLabelText(/^Folder/), 'main');

    await userEvent.click(screen.getByRole('button', { name: 'Check' }));
    expect(await screen.findByText(/already holds a Library with 4 book/)).toBeTruthy();

    await userEvent.click(screen.getByRole('button', { name: 'Save Storage' }));
    const dialog = within(await screen.findByRole('alertdialog'));
    expect(dialog.getByText(/4 book\(s\)/)).toBeTruthy();
    await userEvent.click(dialog.getByRole('button', { name: 'Take over Library' }));

    expect(await screen.findByText('50 GB free on disk')).toBeTruthy();
    expect(addedBody).toMatchObject({ name: 'main', label: 'Main disk', kind: 'folder', fields: { folder: 'main' }, takeOver: true });
    expect(fetch).toHaveBeenCalledWith('/api/admin/storages', expect.objectContaining({ method: 'POST' }));
  });

  it('shows env-vars-removable banner and missing-master-key read-only notice', async () => {
    routeFetch({
      ...studios,
      '/api/admin/storage-kinds': { kinds },
      '/api/admin/storages': {
        storages: [storageItem()],
        status: readyStatus({
          readOnly: true,
          readOnlyReason: 'master_key_missing',
          hasMasterKey: false,
          removableEnvVars: ['AUDIOBOOK_S3_ENDPOINT', 'AUDIOBOOK_S3_BUCKET'],
        }),
      },
      '/api/admin/books': { books: [] },
    });
    show();
    expect(await screen.findByText(/cannot be changed until a master key/)).toBeTruthy();
    expect(screen.getByText('AUDIOBOOK_S3_ENDPOINT')).toBeTruthy();
    expect(screen.getByText('AUDIOBOOK_S3_BUCKET')).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Add Storage' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Edit Cloud' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Remove Cloud' })).toBeNull();
  });

  it('shows missing master key notice without read-only and blocks saving S3', async () => {
    routeFetch({
      ...studios,
      '/api/admin/storage-kinds': { kinds },
      '/api/admin/storages': {
        storages: [],
        status: readyStatus({ state: 'none', hasMasterKey: false }),
      },
      '/api/admin/books': new Response(JSON.stringify({ code: 'library_none' }), { status: 503 }),
    });
    show();
    expect(await screen.findByText(/No master key is set/)).toBeTruthy();
    await userEvent.click(screen.getByRole('button', { name: 'Add first Storage' }));
    await userEvent.selectOptions(screen.getByLabelText('Kind'), 's3');
    expect(screen.getByText(/Set AUDIOBOOK_MASTER_KEY or AUDIOBOOK_MASTER_KEY_FILE/)).toBeTruthy();
    expect((screen.getByRole('button', { name: 'Save Storage' }) as HTMLButtonElement).disabled).toBe(true);
  });

  it('shows write-only secret inputs with autocomplete off, one is set, clearsSecrets warning, and edit/check errors', async () => {
    let updatedBody: Record<string, unknown> | null = null;
    let checkCalls = 0;
    routeFetch({
      ...studios,
      '/api/admin/storage-kinds': { kinds },
      '/api/admin/storages': {
        storages: [storageItem(), storageItem({ name: 'nas', label: 'NAS', main: false, state: 'locked', reachable: false, takesAudio: false })],
        status: readyStatus(),
      },
      '/api/admin/books': { books: [] },
      'POST /api/admin/storages/check': () => {
        checkCalls++;
        if (checkCalls === 1) {
          return new Response(JSON.stringify({ error: 'check failed at step "write": access denied', code: 'check_failed', step: 'write' }), { status: 422 });
        }
        return { ok: true };
      },
      'PUT /api/admin/storages/cloud': (init?: RequestInit) => {
        updatedBody = JSON.parse(String(init?.body)) as Record<string, unknown>;
        return storageItem({ label: 'Cloud Updated' });
      },
    });
    show();
    expect(await screen.findByText('Locked')).toBeTruthy();
    expect(screen.getByText('Does not take new audio.')).toBeTruthy();

    await userEvent.click(screen.getByRole('button', { name: 'Edit Cloud' }));
    const secretInput = screen.getByLabelText(/Secret key/) as HTMLInputElement;
    expect(secretInput.type).toBe('password');
    expect(secretInput.autocomplete).toBe('off');
    expect(screen.getAllByText('One is set')).toHaveLength(2);

    // Changing endpoint shows clearsSecrets notice.
    const endpoint = screen.getByLabelText('Endpoint');
    await userEvent.clear(endpoint);
    await userEvent.type(endpoint, 'new-s3.example.com');
    expect(screen.getByText(/You changed the address or bucket/)).toBeTruthy();

    // Check failure displays step.
    await userEvent.click(screen.getByRole('button', { name: 'Check' }));
    expect(await screen.findByText(/Check failed at step "write"/)).toBeTruthy();

    // Enter replacement secrets and save.
    await userEvent.type(screen.getByLabelText(/Access key/), 'NEW_AK');
    await userEvent.type(secretInput, 'NEW_SK');
    await userEvent.click(screen.getByRole('button', { name: 'Check' }));
    expect(await screen.findByText(/Check passed/)).toBeTruthy();
    await userEvent.click(screen.getByRole('button', { name: 'Save changes' }));
    expect(updatedBody).toMatchObject({
      fields: { endpoint: 'new-s3.example.com', region: 'us-east-1', bucket: 'books' },
      secrets: { accessKey: 'NEW_AK', secretKey: 'NEW_SK' },
    });
  });

  it('shows storage_in_use reasons on remove and deletes when free', async () => {
    let blocked = true;
    routeFetch({
      ...studios,
      '/api/admin/storage-kinds': { kinds },
      '/api/admin/storages': () => ({ storages: [storageItem({ name: 'nas', label: 'NAS', main: false })], status: readyStatus() }),
      '/api/admin/books': { books: [] },
      'DELETE /api/admin/storages/nas': () => {
        if (blocked) {
          return new Response(
            JSON.stringify({ error: 'in use', code: 'storage_in_use', storage: 'NAS', reasons: ['2 book(s) keep their audio here'] }),
            { status: 409 },
          );
        }
        return 204;
      },
    });
    show();
    await userEvent.click(await screen.findByRole('button', { name: 'Remove NAS' }));
    const dialog = within(screen.getByRole('alertdialog'));
    await userEvent.click(dialog.getByRole('button', { name: 'Remove' }));
    expect(await dialog.findByText('2 book(s) keep their audio here')).toBeTruthy();

    blocked = false;
    await userEvent.click(dialog.getByRole('button', { name: 'Remove' }));
    expect(screen.queryByRole('alertdialog')).toBeNull();
  });

  it('guides Admin and informs Basic Listener on LibraryPage when not ready', async () => {
    const renderLib = (role: string, code: string) => {
      routeFetch({
        '/api/library': () => new Response(JSON.stringify({ error: 'not ready', code }), { status: 503 }),
      });
      return renderWithProviders(
        <Routes>
          <Route element={<Outlet context={{ me: { role } }} />}>
            <Route index element={<LibraryPage />} />
          </Route>
        </Routes>,
      );
    };

    const admin = renderLib('admin', 'library_none');
    expect((await screen.findByRole('link', { name: 'Set up Storage' })).getAttribute('href')).toBe('/admin');
    admin.unmount();

    const adminLocked = renderLib('admin', 'library_locked');
    expect(await screen.findByText(/Main Storage is locked/)).toBeTruthy();
    adminLocked.unmount();

    const basic = renderLib('basic', 'library_none');
    expect(await screen.findByText('The Library is not ready yet. Please try again later.')).toBeTruthy();
    expect(screen.queryByRole('link', { name: 'Set up Storage' })).toBeNull();
    basic.unmount();
  });

  it('covers form validation, error states, and cancel actions', async () => {
    let addResp: () => Response = () => new Response(JSON.stringify({ code: 'storage_exists' }), { status: 409 });
    routeFetch({
      ...studios,
      '/api/admin/storage-kinds': { kinds },
      '/api/admin/storages': { storages: [storageItem()], status: readyStatus() },
      '/api/admin/books': { books: [] },
      'POST /api/admin/storages': () => addResp(),
    });
    show();
    await userEvent.click(await screen.findByRole('button', { name: 'Add Storage' }));
    await userEvent.type(await screen.findByLabelText(/^Name/), 'nas');
    await userEvent.type(screen.getByLabelText('Label'), 'NAS');
    await userEvent.type(screen.getByLabelText(/^Folder/), 'nas');

    // Invalid limit caught client-side.
    await userEvent.type(screen.getByLabelText(/Limit/), '-5');
    await userEvent.click(screen.getByRole('button', { name: 'Save Storage' }));
    expect(await screen.findByText('Limit must be 0 or a positive number.')).toBeTruthy();

    await userEvent.clear(screen.getByLabelText(/Limit/));
    await userEvent.click(screen.getByLabelText(/Takes audio/));

    for (const [resp, want] of [
      [() => new Response(JSON.stringify({ code: 'storage_exists' }), { status: 409 }), 'A Storage with this name already exists.'],
      [() => new Response(JSON.stringify({ code: 'master_key_required' }), { status: 400 }), 'A master key is required for this Storage kind.'],
      [() => new Response(JSON.stringify({ code: 'storage_read_only' }), { status: 409 }), 'Storage settings are read-only until a master key is set.'],
      [() => new Response(JSON.stringify({ code: 'invalid_storage', error: 'folder overlaps' }), { status: 400 }), 'folder overlaps'],
      [() => new Response(JSON.stringify({ error: 'boom' }), { status: 500 }), 'Could not save the Storage. Try again.'],
    ] as [() => Response, string][]) {
      addResp = resp;
      await userEvent.click(screen.getByRole('button', { name: 'Save Storage' }));
      expect(await screen.findByText(want)).toBeTruthy();
    }

    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    expect(screen.queryByRole('form')).toBeNull();
  });

  it('keeps focus inside remove dialog on error, clears takeover on error, handles locked edit, kindsError, Escape, MoveForm/MoveList/MoveReason', async () => {
    // 1. Failed remove keeps focus in ConfirmDialog so Escape still closes it (Major 5).
    routeFetch({
      ...studios,
      '/api/admin/storage-kinds': { kinds },
      '/api/admin/storages': { storages: [storageItem({ name: 'nas', label: 'NAS', main: false })], status: readyStatus() },
      '/api/admin/books': { books: [] },
      'DELETE /api/admin/storages/nas': () =>
        new Response(JSON.stringify({ error: 'in use', code: 'storage_in_use', storage: 'NAS', reasons: ['1 book(s)'] }), { status: 409 }),
    });
    const r1 = renderWithProviders(<AdminPage />);
    await userEvent.click(await screen.findByRole('button', { name: 'Remove NAS' }));
    const dialog = within(screen.getByRole('alertdialog'));
    await userEvent.click(dialog.getByRole('button', { name: 'Remove' }));
    expect(await dialog.findByText('1 book(s)')).toBeTruthy();
    expect(screen.getByRole('alertdialog').contains(document.activeElement)).toBe(true);
    await userEvent.keyboard('{Escape}');
    expect(screen.queryByRole('alertdialog')).toBeNull();
    r1.unmount();

    // 2. Error after takeover confirmation closes takeover modal so the error is visible (Major 6).
    let postCalls = 0;
    routeFetch({
      ...studios,
      '/api/admin/storage-kinds': { kinds },
      '/api/admin/storages': { storages: [], status: readyStatus({ state: 'none' }) },
      '/api/admin/books': new Response(JSON.stringify({ code: 'library_none' }), { status: 503 }),
      'POST /api/admin/storages': () => {
        postCalls++;
        if (postCalls === 1) {
          return new Response(JSON.stringify({ code: 'takeover_required', existingLibrary: { bookCount: 2 } }), { status: 409 });
        }
        return new Response(JSON.stringify({ code: 'check_failed', step: 'write', error: 'access denied' }), { status: 422 });
      },
    });
    const r2 = renderWithProviders(<AdminPage />);
    await userEvent.click(await screen.findByRole('button', { name: 'Add first Storage' }));
    expect(screen.getByText(/Subfolder name below the storage root/)).toBeTruthy();
    await userEvent.type(screen.getByLabelText('Label'), 'Main');
    await userEvent.type(screen.getByLabelText(/^Folder/), 'main');
    await userEvent.click(screen.getByRole('button', { name: 'Save Storage' }));
    await userEvent.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Take over Library' }));
    expect(await screen.findByText(/Check failed at step "write"\. access denied/)).toBeTruthy();
    expect(screen.queryByRole('alertdialog')).toBeNull();
    // Escape closes inline form (UX 4).
    await userEvent.keyboard('{Escape}');
    expect(screen.queryByRole('form')).toBeNull();
    r2.unmount();

    // 3. Locked Storage edit form hides "One is set" and requires secrets; kindsError shows retry (Minor 8).
    let kindsFail = true;
    routeFetch({
      ...studios,
      '/api/admin/storage-kinds': () => (kindsFail ? 500 : { kinds }),
      '/api/admin/storages': {
        storages: [storageItem({ name: 'cloud', label: 'Cloud', state: 'locked', reachable: false, hasSecrets: { accessKey: true, secretKey: true } })],
        status: readyStatus({ state: 'locked' }),
      },
      '/api/admin/books': new Response(JSON.stringify({ code: 'library_locked' }), { status: 503 }),
    });
    const r3 = renderWithProviders(<AdminPage />);
    expect(await screen.findByText('Could not load available Storage kinds.')).toBeTruthy();
    kindsFail = false;
    await userEvent.click(screen.getByRole('button', { name: 'Try again' }));
    await userEvent.click(await screen.findByRole('button', { name: 'Edit Cloud' }));
    expect(screen.getByText(/This Storage is locked\. Enter all secrets again/)).toBeTruthy();
    expect(screen.queryByText('One is set')).toBeNull();
    expect((screen.getByLabelText(/Secret key/) as HTMLInputElement).required).toBe(true);
    r3.unmount();

    // 4. MoveForm excludes takesAudio: false (Major 2), MoveReason translates no_audio, MoveList resolves custom Main name (Major 1).
    const r4 = renderWithProviders(
      <>
        <MoveForm
          books={[]}
          storages={[
            storageItem({ name: 'cloud', label: 'Cloud', main: true, takesAudio: true }),
            storageItem({ name: 'archive', label: 'Archive', main: false, takesAudio: false }),
            storageItem({ name: 'nas', label: 'NAS', main: false, takesAudio: true }),
          ]}
          starting={false}
          refused={[]}
          titles={[]}
          onMove={() => {}}
        />
        <MoveReason error="" code="no_audio" storage="Archive" />
        <MoveList
          enabled
          unanswered={false}
          starting={false}
          refused={[]}
          cancelling={[]}
          failed={null}
          reload={async () => {}}
          start={async () => {}}
          resume={async () => {}}
          cancel={async () => {}}
          heading={{ current: null }}
          storages={[
            storageItem({ name: 'cloud', label: 'Cloud', main: true }),
            storageItem({ name: 'nas', label: 'NAS', main: false }),
          ]}
          moves={[{ id: 1, book: 'b1', title: 'Book', from: 'main', to: 'nas', state: 'queued', filesDone: 0, filesTotal: 1, bytesDone: 0, bytesTotal: 100 }]}
        />
      </>,
    );
    expect(screen.queryByRole('option', { name: 'Archive' })).toBeNull();
    expect(screen.getByRole('option', { name: 'NAS' })).toBeTruthy();
    expect(screen.getByText('Archive does not take audio.')).toBeTruthy();
    expect(screen.getByText('From Cloud to NAS')).toBeTruthy();
    r4.unmount();
  });

  it('renders non-ready banners in Vietnamese', async () => {
    await activateLocale('vi');
    routeFetch({
      ...studios,
      '/api/admin/storage-kinds': { kinds },
      '/api/admin/storages': { storages: [], status: readyStatus({ state: 'none' }) },
      '/api/admin/books': new Response(JSON.stringify({ code: 'library_none' }), { status: 503 }),
    });
    show();
    expect(await screen.findByRole('button', { name: 'Thêm kho đầu tiên' })).toBeTruthy();
  });
});
