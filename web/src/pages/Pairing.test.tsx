import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { i18n } from '@lingui/core';
import { activateLocale } from '../i18n';
import { consoleMessage } from '../lib/consoleMessage';
import { routeFetch } from '../test/helpers';
import { choose, renderStudio } from '../test/studio';

beforeEach(() => activateLocale('en'));
afterEach(() => vi.unstubAllGlobals());

const detail = {
  id: 'b1', title: 'A book', author: 'Someone', language: 'vi', voice: '', speed: 1, sourceFormat: 'txt', sourceFileName: 'a.txt',
  hasCover: false, chapterCount: 1, createdAt: '', updatedAt: '1',
  chapters: [{ id: 'c1', title: 'One', excluded: false, paragraphCount: 3, characterCount: 120 }],
};
const base = {
  '/api/studio/books/b1': detail,
  '/api/studio/books/b1/narration': { job: null, chapters: [] },
  '/api/studio/tts?lang=vi': { reachable: true, ffmpeg: true, voices: [] },
};
const connection = (state: string, over: object = {}) => ({ state, host: '', address: '', fixedAddress: false, name: 'my-mac', ...over });
const linked = { host: 'books.example.com', address: 'https://books.example.com' };
const configured = { configured: true, target: 'books.example.com' };
const bare = { configured: false, target: '' };
const status = { state: 'none', target: 'books.example.com', job: null };
const failure = (code: string) => () => new Response(JSON.stringify({ error: 'x', code }), { status: 400 });

async function app(routes: Record<string, unknown>) {
  routeFetch({ ...base, '/api/studio/books/b1/publish': status, ...routes });
  renderStudio('/books/b1');
  await choose('Book actions', 'Publish');
}

async function fill(code = 'ABCD-EFGH') {
  await userEvent.type(await screen.findByLabelText('Code'), code);
  await userEvent.click(screen.getByRole('button', { name: 'Connect' }));
}

describe('pairing in the Publish drawer', () => {
  it('connects with a code and then offers Publish', async () => {
    let connected = false;
    let sent = '';
    await app({
      '/api/studio/publish': () => (connected ? configured : bare),
      '/api/studio/pairing': () => connection(connected ? 'connected' : 'not-connected', connected ? linked : {}),
      'POST /api/studio/pairing': (init?: RequestInit) => {
        sent = String(init?.body);
        connected = true;
        return 204;
      },
    });
    const address = await screen.findByLabelText('Hosting address');
    expect((screen.getByLabelText('Name of this computer') as HTMLInputElement).value).toBe('my-mac');
    await userEvent.type(address, 'books.example.com');
    await fill();
    await waitFor(() => expect(screen.getByRole('button', { name: 'Publish' })).toBeTruthy());
    expect(JSON.parse(sent)).toEqual({ address: 'books.example.com', code: 'ABCD-EFGH', name: 'my-mac' });
    expect(screen.getByText('Hosting: books.example.com')).toBeTruthy();
    expect(document.activeElement).toBe(screen.getByRole('heading', { name: 'Publish' }));
    expect(screen.getByRole('button', { name: 'Hosting connection' })).toBeTruthy();
  });

  it.each([
    ['invalid-code', 'This code is not valid. Create a new one on Hosting.'],
    ['too-old', 'This Hosting is too old to connect. Update it first.'],
    ['unreachable', 'Hosting cannot be reached. Check the address and the connection.'],
    ['bad-address', /must start with https/],
    ['not-hosting', /not an audiobook Hosting/],
    ['redirected', /sends visitors to another one/],
    ['bad-answer', /did not answer as expected/],
    ['publishing', /Connect after it has finished/],
    ['switching', /already connecting/],
    ['environment', /come from the environment/],
    ['not-saved', /could not be saved/],
    ['anything', /^Could not connect/],
  ])('says why it could not connect: %s', async (code, words) => {
    await app({
      '/api/studio/publish': bare,
      '/api/studio/pairing': connection('not-connected', { address: 'https://books.example.com', fixedAddress: true }),
      'POST /api/studio/pairing': code === 'anything' ? () => Promise.reject(new Error('down')) : failure(code),
    });
    await fill();
    const alert = await screen.findByRole('alert');
    expect(alert.textContent).toMatch(words instanceof RegExp ? words : new RegExp(words.replace(/\./g, '\\.')));
    expect((screen.getByLabelText(/Hosting address/) as HTMLInputElement).readOnly).toBe(true);
  });

  it('asks to connect again after a revoke, with the address filled in', async () => {
    await app({ '/api/studio/publish': configured, '/api/studio/pairing': connection('refused', linked) });
    expect(await screen.findByText(/no longer accepts this Studio/)).toBeTruthy();
    expect((screen.getByLabelText('Hosting address') as HTMLInputElement).value).toBe('https://books.example.com');
    expect(screen.queryByRole('button', { name: 'Publish' })).toBeNull();
  });

  it('goes to the form when a publish is refused', async () => {
    let refused = false;
    const job = { bookId: 'b1', state: 'failed', code: 'connection-refused', error: 'x', filesDone: 0, filesTotal: 0, bytesDone: 0, bytesTotal: 0 };
    await app({
      '/api/studio/publish': configured,
      '/api/studio/pairing': () => connection(refused ? 'refused' : 'connected', linked),
      '/api/studio/books/b1/publish': () => (refused ? { ...status, job } : status),
      'POST /api/studio/books/b1/publish': () => {
        refused = true;
        return { started: true };
      },
    });
    const button = await screen.findByRole('button', { name: 'Publish' });
    await waitFor(() => expect((button as HTMLButtonElement).disabled).toBe(false));
    await userEvent.click(button);
    expect(await screen.findByRole('form', { name: 'Connect to Hosting' })).toBeTruthy();
  });

  it('shows why a publish failed when the connection state cannot be asked', async () => {
    const job = { bookId: 'b1', state: 'failed', code: 'connection-refused', error: 'x', filesDone: 0, filesTotal: 0, bytesDone: 0, bytesTotal: 0 };
    await app({ '/api/studio/publish': configured, '/api/studio/books/b1/publish': { ...status, job } });
    expect(await screen.findByText(/expired or was revoked/)).toBeTruthy();
  });

  it('reports an unreachable Hosting as that, and asks again', async () => {
    let state = 'unreachable';
    await app({ '/api/studio/publish': configured, '/api/studio/pairing': () => connection(state, linked) });
    expect(await screen.findByText('Hosting cannot be reached right now.')).toBeTruthy();
    expect(screen.queryByRole('form', { name: 'Connect to Hosting' })).toBeNull();
    state = 'connected';
    await userEvent.click(screen.getByRole('button', { name: 'Try again' }));
    await waitFor(() => expect(screen.queryByText('Hosting cannot be reached right now.')).toBeNull());
  });

  it('says that a Hosting is too old', async () => {
    await app({ '/api/studio/publish': configured, '/api/studio/pairing': connection('too-old', linked) });
    expect(await screen.findByText('This Hosting is too old to connect. Update it first.')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Hosting connection' })).toBeTruthy();
  });

  it('has no form or Disconnect when the environment gives the settings', async () => {
    await app({ '/api/studio/publish': configured, '/api/studio/pairing': connection('environment', linked) });
    expect(await screen.findByText('The Hosting settings come from the environment.')).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Hosting connection' })).toBeNull();
    expect(screen.queryByRole('form', { name: 'Connect to Hosting' })).toBeNull();
  });

  it.each([
    [true, null],
    [false, /Also revoke this computer on the Admin page/],
  ])('disconnects from the menu (revoked: %s)', async (revoked, words) => {
    let connected = true;
    await app({
      '/api/studio/publish': () => (connected ? configured : bare),
      '/api/studio/pairing': () => (connected ? connection('connected', linked) : connection('not-connected')),
      'DELETE /api/studio/pairing': () => {
        connected = false;
        return { revoked };
      },
    });
    await screen.findByRole('button', { name: 'Hosting connection' });
    await choose('Hosting connection', 'Disconnect');
    const dialog = within(screen.getByRole('alertdialog'));
    await userEvent.click(dialog.getByRole('button', { name: 'Disconnect' }));
    const address = await screen.findByLabelText('Hosting address');
    await waitFor(() => expect(document.activeElement).toBe(address));
    if (words) expect(screen.getByRole('alert').textContent).toMatch(words);
    else expect(screen.queryByRole('alert')).toBeNull();
  });

  it('says when disconnecting failed, and keeps the dialog to cancel', async () => {
    await app({ '/api/studio/publish': configured, '/api/studio/pairing': connection('connected', linked), 'DELETE /api/studio/pairing': failure('anything') });
    await screen.findByRole('button', { name: 'Hosting connection' });
    await choose('Hosting connection', 'Disconnect');
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Cancel' }));
    await choose('Hosting connection', 'Disconnect');
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Disconnect' }));
    expect(await screen.findByText('Could not disconnect. Try again.')).toBeTruthy();
  });

  it.each([
    ['publishing', 'A publish is running. Disconnect after it has finished.'],
    ['not-saved', 'The settings could not be saved on this computer. Studio is still connected.'],
  ])('says why it could not disconnect: %s', async (code, words) => {
    await app({ '/api/studio/publish': configured, '/api/studio/pairing': connection('connected', linked), 'DELETE /api/studio/pairing': failure(code) });
    await screen.findByRole('button', { name: 'Hosting connection' });
    await choose('Hosting connection', 'Disconnect');
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Disconnect' }));
    expect(await screen.findByText(words)).toBeTruthy();
  });

  it.each([
    ['loopback-only', 'To connect, open Studio on the computer it runs on, at 127.0.0.1.'],
    ['anything', 'Could not check the connection to Hosting.'],
  ])('does not name the environment variables when the connection cannot be asked: %s', async (code, words) => {
    let fail = true;
    await app({ '/api/studio/publish': bare, '/api/studio/pairing': () => (fail ? failure(code)() : connection('not-connected')) });
    expect(await screen.findByText(words)).toBeTruthy();
    expect(screen.queryByText(/AUDIOBOOK_PUBLISH_TOKEN/)).toBeNull();
    fail = false;
    await userEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(await screen.findByLabelText('Code')).toBeTruthy();
  });
});

describe('the Console', () => {
  it.each([
    ['connection-connected', 'Connected to books.example.com.'],
    ['connection-disconnected', 'Disconnected from books.example.com.'],
    ['connection-refused', 'books.example.com no longer accepts this Studio. Connect again.'],
  ])('words %s', (kind, words) => {
    expect(consoleMessage(i18n, { seq: 1, at: '', level: 'info', source: 'publish', kind, name: 'books.example.com' })).toBe(words);
  });
});
