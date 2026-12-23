import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { Route, Routes } from 'react-router-dom';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type { TtsStatus, TtsVoice } from '../api/narration';
import { activateLocale } from '../i18n';
import { FakeEventSource } from '../test/fakeEventSource';
import { renderWithProviders, routeFetch } from '../test/helpers';
import { openVoice } from '../test/studio';
import { BookPage } from './BookPage';

const book = {
  id: 'b1', title: 'T', author: '', language: 'vi', voice: '', speed: 1, sourceFormat: 'txt', sourceFileName: 'a.txt',
  hasCover: false, chapterCount: 1, createdAt: '', updatedAt: '1',
  chapters: [{ id: 'c1', title: 'Chương 1', excluded: false, paragraphCount: 1, characterCount: 10 }],
};
const added = (id: string, over: Partial<TtsVoice> = {}): TtsVoice => ({ id, name: '', gender: '', description: '', languages: ['vi'], source: 'added', ...over });

let voices: TtsVoice[];
let status: Partial<TtsStatus>;
let sent: { method: string; url: string; body: string }[];
let usage = 0;

function app(over: Record<string, unknown> = {}, shown: object = book) {
  const record = (method: string, url: string, answer: (body: string) => unknown) => ({
    [`${method} ${url}`]: (init?: RequestInit) => {
      const body = String(init?.body ?? '');
      sent.push({ method, url, body });
      return answer(body);
    },
  });
  const fetchMock = routeFetch({
    '/api/info': { name: 'audiobook', version: 't', mode: 'studio' },
    '/api/studio/books/b1': shown,
    '/api/studio/books/b1/narration': { job: null, chapters: [] },
    '/api/studio/tts?lang=vi': () => ({ reachable: true, ffmpeg: true, api: 'openai', voices, ...status }),
    ...record('POST', '/api/studio/tts/voices', (body) => {
      const v = JSON.parse(body) as { code: string; languages: string[]; name: string };
      if (voices.some((x) => x.id === v.code)) return new Response(JSON.stringify({ error: 'there is already a voice with this code' }), { status: 409 });
      voices = [...voices, added(v.code, { displayName: v.name, languages: v.languages })];
      return { saved: true };
    }),
    ...record('PUT', '/api/studio/tts/voices', (body) => {
      const v = JSON.parse(body) as { code: string; languages: string[]; name: string };
      voices = voices.map((x) => (x.id === v.code ? added(v.code, { displayName: v.name, languages: v.languages }) : x));
      return { saved: true };
    }),
    '/api/studio/tts/voices/usage?code=Freya': () => ({ books: usage }),
    ...record('DELETE', '/api/studio/tts/voices?code=Freya', () => {
      voices = voices.filter((x) => x.id !== 'Freya');
      return { saved: true };
    }),
    ...record('POST', '/api/studio/tts/preview', () => new Response(new Blob(['RIFF']), { status: 200 })),
    ...over,
  });
  renderWithProviders(
    <Routes>
      <Route path="books/:id" element={<BookPage />} />
    </Routes>,
    '/books/b1'
  );
  return fetchMock;
}

const list = () => screen.getByRole('listbox', { name: /Narrator voice|Giọng đọc/ });
const options = () => within(list()).queryAllByRole('option').map((o) => o.textContent);

beforeEach(() => {
  activateLocale('en');
  voices = [];
  status = {};
  sent = [];
  usage = 0;
  vi.stubGlobal('EventSource', FakeEventSource);
  vi.stubGlobal('Audio', class {
    addEventListener() {}
    pause() {}
    play() { return Promise.resolve(); }
  });
  URL.createObjectURL = vi.fn(() => 'blob:x');
  URL.revokeObjectURL = vi.fn();
  localStorage.clear();
});
afterEach(() => vi.unstubAllGlobals());

describe('added voices', () => {
  it('explains an empty list, and adds, previews, edits and removes a voice by keyboard', async () => {
    app();
    await screen.findByRole('button', { name: 'Book actions' });
    await userEvent.click(screen.getByRole('button', { name: /^Narrator voice/ }));
    expect(await screen.findByText(/No voice has been added/)).toBeTruthy();
    expect(screen.getByRole('link', { name: 'About voice codes' }).getAttribute('href')).toContain('docs/tts-api.md');
    expect(screen.getByRole('button', { name: 'Edit' }).getAttribute('aria-disabled')).toBe('true');
    expect(screen.getByText('Add a voice for the language of this book first')).toBeTruthy();

    screen.getByRole('button', { name: 'Add a voice' }).focus();
    await userEvent.keyboard('{Enter}');
    let dialog = screen.getByRole('dialog', { name: 'Add a voice' });
    expect(document.activeElement).toBe(within(dialog).getByRole('textbox', { name: 'Voice code' }));
    expect((within(dialog).getByRole('checkbox', { name: 'Vietnamese' }) as HTMLInputElement).checked).toBe(true);
    // Nothing to hear or save without a code.
    await userEvent.keyboard('{Enter}');
    expect(sent).toHaveLength(0);
    await userEvent.keyboard('Freya');
    within(dialog).getByRole('button', { name: 'Preview voice' }).focus();
    await userEvent.keyboard('{Enter}');
    await waitFor(() => expect(sent[0]?.body).toBe('{"voice":"Freya","language":"vi","speed":1}'));
    await userEvent.click(within(dialog).getByRole('checkbox', { name: 'English' }));
    await userEvent.type(within(dialog).getByRole('textbox', { name: 'Display name (optional)' }), 'Sea');
    await userEvent.selectOptions(within(dialog).getByRole('combobox', { name: 'Gender (optional)' }), 'female');
    await userEvent.type(within(dialog).getByRole('textbox', { name: 'Voice code' }), '{Enter}');
    await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Add a voice' })).toBeNull());
    expect(sent[1].body).toBe('{"code":"Freya","languages":["vi","en"],"name":"Sea","gender":"female"}');
    // Focus is back on the button, the popover stays and the new voice is chosen.
    expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Add a voice' }));
    await waitFor(() => expect(within(list()).getByRole('option', { selected: true }).textContent).toContain('Sea'));

    screen.getByRole('button', { name: 'Edit' }).focus();
    await userEvent.keyboard('{Enter}');
    dialog = screen.getByRole('dialog', { name: 'Edit voice' });
    expect((within(dialog).getByRole('textbox', { name: /Voice code/ }) as HTMLInputElement).readOnly).toBe(true);
    await userEvent.click(within(dialog).getByRole('checkbox', { name: 'Vietnamese' }));
    await userEvent.click(within(dialog).getByRole('button', { name: 'Save voice' }));
    await waitFor(() => expect(within(screen.getByRole('group', { name: 'Other languages' })).getAllByRole('option')).toHaveLength(1));
    expect(screen.getByText('This voice does not speak the language of the book.')).toBeTruthy();

    usage = 2;
    screen.getByRole('button', { name: 'Remove' }).focus();
    await userEvent.keyboard('{Enter}');
    let ask = await screen.findByRole('alertdialog');
    expect(ask.textContent).toContain('2 books use it');
    await userEvent.keyboard('{Escape}');
    expect(screen.queryByRole('alertdialog')).toBeNull();
    expect(screen.getByRole('listbox', { name: 'Narrator voice' })).toBeTruthy();
    expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Remove' }));
    await userEvent.keyboard('{Enter}');
    ask = await screen.findByRole('alertdialog');
    await userEvent.click(within(ask).getByRole('button', { name: 'Remove voice' }));
    await waitFor(() => expect(options()).toEqual([]));
  });

  it('keeps the form open with why a voice was refused, and closes it with Escape', async () => {
    voices = [added('Freya')];
    app();
    await screen.findByRole('button', { name: 'Book actions' });
    await openVoice();
    await userEvent.click(screen.getByRole('button', { name: 'Add a voice' }));
    await userEvent.keyboard('Freya{Enter}');
    expect((await screen.findByRole('alert')).textContent).toBe('There is already a voice with this code.');
    await userEvent.keyboard('{Escape}');
    expect(screen.queryByRole('dialog', { name: 'Add a voice' })).toBeNull();
    expect(screen.getByRole('listbox', { name: 'Narrator voice' })).toBeTruthy();
  });

  it('says so when the voice of the book is gone, and asks for another', async () => {
    voices = [added('Other')];
    app({}, { ...book, voice: 'Freya' });
    expect(await screen.findByRole('button', { name: 'Choose a voice' })).toBeTruthy();
    expect(screen.getByText('The voice of this book is not available now. Choose another voice.')).toBeTruthy();
    expect(screen.getByRole('button', { name: /^Narrator voice/ }).textContent).toContain('Not available now');
  });

  it('says that the token was refused', async () => {
    voices = [added('Freya')];
    status = { refused: true, error: 'The TTS service refused the token.' };
    app({}, { ...book, voice: 'Freya' });
    expect(await screen.findByText(/refused the token. Run audiobook setup/)).toBeTruthy();
  });

  it('shows why the voice could not be asked about or removed', async () => {
    voices = [added('Freya')];
    app({
      '/api/studio/tts/voices/usage?code=Freya': () => new Response(JSON.stringify({ error: 'usage failed' }), { status: 500 }),
    });
    await screen.findByRole('button', { name: 'Book actions' });
    await openVoice();
    await userEvent.click(within(list()).getByRole('option'));
    await userEvent.click(screen.getByRole('button', { name: 'Remove' }));
    expect((await screen.findByRole('alert')).textContent).toContain('usage failed');
  });

  it('is in Vietnamese too', async () => {
    activateLocale('vi');
    app();
    await userEvent.click(await screen.findByRole('button', { name: /^Giọng đọc/ }));
    await userEvent.click(screen.getByRole('button', { name: 'Thêm giọng' }));
    expect(screen.getByRole('dialog', { name: 'Thêm giọng' })).toBeTruthy();
  });
  it('shows that the settings file is the problem and does not offer narration', async () => {
    status = { voicesError: 'settings file x, line 3: broken' };
    app({}, { ...book, voice: 'Freya' });
    expect(await screen.findByText(/added voices cannot be read.*line 3: broken/)).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Narrate remaining' })?.getAttribute('aria-disabled') ?? 'true').toBe('true');
    await userEvent.click(screen.getByRole('button', { name: /^Narrator voice/ }));
    expect((await screen.findByRole('alert')).textContent).toContain('line 3: broken');
    expect(screen.queryByText(/No voice has been added/)).toBeNull();
  });

  it('plays a voice of another language in that language', async () => {
    voices = [added('Freya', { languages: ['en'] })];
    app({}, { ...book, voice: 'Freya' });
    await screen.findByRole('button', { name: 'Book actions' });
    await openVoice();
    await userEvent.click(screen.getByRole('button', { name: 'Preview voice' }));
    await waitFor(() => expect(sent[0]?.body).toBe('{"voice":"Freya","language":"en","speed":1}'));
  });

  it('says why a voice without a language cannot be saved', async () => {
    app();
    await screen.findByRole('button', { name: 'Book actions' });
    await userEvent.click(screen.getByRole('button', { name: /^Narrator voice/ }));
    await userEvent.click(await screen.findByRole('button', { name: 'Add a voice' }));
    const dialog = screen.getByRole('dialog', { name: 'Add a voice' });
    await userEvent.click(within(dialog).getByRole('checkbox', { name: 'Vietnamese' }));
    const save = within(dialog).getByRole('button', { name: 'Save voice' });
    expect(document.getElementById(save.getAttribute('aria-describedby') ?? '')?.textContent).toContain('at least one language');
  });

  it('words a voice that is gone in Vietnamese', async () => {
    activateLocale('vi');
    voices = [added('Freya')];
    app({ 'PUT /api/studio/tts/voices': () => new Response(JSON.stringify({ error: 'no added voice has this code' }), { status: 404 }) });
    await userEvent.click(await screen.findByRole('button', { name: /^Giọng đọc/ }));
    await userEvent.click(within(list()).getByRole('option'));
    await userEvent.click(screen.getByRole('button', { name: 'Sửa' }));
    await userEvent.click(screen.getByRole('button', { name: 'Lưu giọng' }));
    expect((await screen.findByRole('alert')).textContent).toContain('không còn');
  });
});
