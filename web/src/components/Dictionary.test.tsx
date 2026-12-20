import { beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { lookupWord } from '../api/dictionary';
import { SignInRequiredError } from '../api/library';
import { activateLocale } from '../i18n';
import { renderWithProviders, routeFetch } from '../test/helpers';
import { DictionaryPanel } from './DictionaryPanel';
import { Reader, tokens } from './Reader';
import { loadReaderSettings } from '../hooks/useReaderSettings';
import { useState } from 'react';

const defaultSettings = loadReaderSettings();

beforeEach(() => activateLocale('en'));

const entry = {
  word: 'run', lang: 'en', source: 'dictionaryapi.dev', phonetic: '/rʌn/',
  meanings: [{ partOfSpeech: 'verb', definitions: ['To move fast.', 'To operate.'], example: 'I run daily.' }],
};

describe('lookupWord', () => {
  it('maps every answer', async () => {
    const f = routeFetch({
      '/api/dictionary?lang=en&word=run': { entry },
      '/api/dictionary?lang=en&word=none': new Response('{}', { status: 404 }),
      '/api/dictionary?lang=en&word=busy': new Response('{}', { status: 429 }),
      '/api/dictionary?lang=en&word=down': new Response('{}', { status: 502 }),
      '/api/dictionary?lang=en&word=bad': new Response('{}', { status: 400 }),
      '/api/dictionary?lang=en&word=in': new Response('{}', { status: 401 }),
      '/api/dictionary?lang=en&word=empty': {},
      '/api/dictionary?lang=en&word=junk': new Response('<html>', { status: 200 }),
    });
    expect(await lookupWord('en', 'run')).toEqual({ kind: 'found', entry });
    expect(await lookupWord('en', 'none')).toEqual({ kind: 'none' });
    expect(await lookupWord('en', 'busy')).toEqual({ kind: 'busy' });
    expect(await lookupWord('en', 'down')).toEqual({ kind: 'unavailable' });
    expect(await lookupWord('en', 'bad')).toEqual({ kind: 'none' });
    expect(await lookupWord('en', 'empty')).toEqual({ kind: 'unavailable' });
    expect(await lookupWord('en', 'junk')).toEqual({ kind: 'offline' });
    await expect(lookupWord('en', 'in')).rejects.toBeInstanceOf(SignInRequiredError);
    f.mockRejectedValueOnce(new TypeError('offline'));
    expect(await lookupWord('en', 'run')).toEqual({ kind: 'offline' });
    f.mockRejectedValueOnce(new DOMException('x', 'AbortError'));
    await expect(lookupWord('en', 'run')).rejects.toThrow();
    routeFetch({ '/api/dictionary?lang=vi&word=m%C3%A8o': { entry: { ...entry, lang: 'vi' } } });
    expect((await lookupWord('vi', 'mèo')).kind).toBe('found');
  });
});

describe('DictionaryPanel', () => {
  it('shows definitions and lets the word be edited', async () => {
    const f = routeFetch({
      '/api/dictionary?lang=en&word=run': { entry },
      '/api/dictionary?lang=en&word=running': new Response('{}', { status: 404 }),
    });
    const onClose = vi.fn();
    renderWithProviders(<DictionaryPanel lang="en" request={{ word: "run", n: 1 }} onClose={onClose} />);
    expect(await screen.findByText('To move fast.')).toBeTruthy();
    expect(screen.getByText('verb')).toBeTruthy();
    expect(screen.getByText('/rʌn/')).toBeTruthy();
    expect(screen.getByText(/I run daily/)).toBeTruthy();
    expect(screen.getByText(/Source: dictionaryapi.dev/)).toBeTruthy();

    const input = screen.getByRole('textbox', { name: 'Word' });
    await userEvent.clear(input);
    await userEvent.type(input, 'running');
    await userEvent.click(screen.getByRole('button', { name: 'Look up' }));
    expect(await screen.findByText('No definition found.')).toBeTruthy();
    expect(f).toHaveBeenCalledTimes(2);

    await userEvent.click(screen.getByRole('button', { name: 'Close dictionary' }));
    expect(onClose).toHaveBeenCalled();
  });

  it.each([
    ['busy', 429, 'Too many lookups. Try again in a moment.'],
    ['down', 502, 'The dictionary is not available right now.'],
    ['in', 401, 'Sign in to look up words.'],
  ])('explains %s', async (word, status, message) => {
    routeFetch({ [`/api/dictionary?lang=en&word=${word}`]: new Response('{}', { status }) });
    renderWithProviders(<DictionaryPanel lang="en" request={{ word, n: 1 }} onClose={() => {}} />);
    expect(await screen.findByText(message)).toBeTruthy();
  });

  it('says so when offline', async () => {
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new TypeError('offline')));
    renderWithProviders(<DictionaryPanel lang="en" request={{ word: "run", n: 1 }} onClose={() => {}} />);
    expect(await screen.findByText('You are offline. Words can only be looked up online.')).toBeTruthy();
  });

  it('starts a new lookup when another word is tapped', async () => {
    routeFetch({
      '/api/dictionary?lang=en&word=run': { entry },
      '/api/dictionary?lang=en&word=walk': { entry: { ...entry, word: 'walk', meanings: [{ partOfSpeech: 'verb', definitions: ['To go on foot.'] }] } },
    });
    function Harness() {
      const [word, setWord] = useState('run');
      return (
        <>
          <button onClick={() => setWord('walk')}>swap</button>
          <DictionaryPanel lang="en" request={{ word, n: 1 }} onClose={() => {}} />
        </>
      );
    }
    renderWithProviders(<Harness />);
    await screen.findByText('To move fast.');
    await userEvent.click(screen.getByRole('button', { name: 'swap' }));
    await waitFor(() => expect(screen.getByText('To go on foot.')).toBeTruthy());
    expect((screen.getByRole('textbox', { name: 'Word' }) as HTMLInputElement).value).toBe('walk');
  });
});

describe('DictionaryPanel re-tap and stale answers', () => {
  it('tapping the same word again resets an edited query', async () => {
    const f = routeFetch({ '/api/dictionary?lang=en&word=run': { entry }, '/api/dictionary?lang=en&word=x': new Response('{}', { status: 404 }) });
    function Harness() {
      const [req, setReq] = useState({ word: 'run', n: 1 });
      return (
        <>
          <button onClick={() => setReq((r) => ({ word: 'run', n: r.n + 1 }))}>tap</button>
          <DictionaryPanel lang="en" request={req} onClose={() => {}} />
        </>
      );
    }
    renderWithProviders(<Harness />);
    await screen.findByText('To move fast.');
    const input = screen.getByRole('textbox', { name: 'Word' }) as HTMLInputElement;
    await userEvent.clear(input);
    await userEvent.type(input, 'x');
    await userEvent.click(screen.getByRole('button', { name: 'Look up' }));
    await screen.findByText('No definition found.');
    await userEvent.click(screen.getByRole('button', { name: 'tap' }));
    expect(await screen.findByText('To move fast.')).toBeTruthy();
    expect(input.value).toBe('run');
    expect(f).toHaveBeenCalledTimes(3);
  });

  it('ignores an answer that arrives after a newer lookup', async () => {
    let releaseSlow: (r: Response) => void = () => {};
    const slow = new Promise<Response>((r) => (releaseSlow = r));
    vi.stubGlobal('fetch', vi.fn((url: string) => (url.endsWith('word=slow') ? slow : Promise.resolve(new Response(JSON.stringify({ entry }), { status: 200 })))));
    function Harness() {
      const [word, setWord] = useState('slow');
      return (
        <>
          <button onClick={() => setWord('run')}>swap</button>
          <DictionaryPanel lang="en" request={{ word, n: 1 }} onClose={() => {}} />
        </>
      );
    }
    renderWithProviders(<Harness />);
    await userEvent.click(screen.getByRole('button', { name: 'swap' }));
    await screen.findByText('To move fast.');
    releaseSlow(new Response(JSON.stringify({ entry: { ...entry, meanings: [{ partOfSpeech: 'noun', definitions: ['LATE ANSWER'] }] } }), { status: 200 }));
    await new Promise((r) => setTimeout(r, 20));
    expect(screen.queryByText('LATE ANSWER')).toBeNull();
    expect(screen.getByText('To move fast.')).toBeTruthy();
  });
});

describe('Reader word taps', () => {
  const text = { paragraphs: [{ kind: 'text', sentences: [{ id: 's1', text: 'Con mèo, don’t run!' }] }] } as never;

  it('splits text into words and the rest', () => {
    expect(tokens('Con mèo, don’t run!')).toEqual([
      { word: true, text: 'Con' }, { word: false, text: ' ' }, { word: true, text: 'mèo' }, { word: false, text: ', ' },
      { word: true, text: 'don’t' }, { word: false, text: ' ' }, { word: true, text: 'run' }, { word: false, text: '!' },
    ]);
    expect(tokens('')).toEqual([]);
  });

  it('looks a word up instead of seeking, and still seeks between words', async () => {
    const onSeek = vi.fn();
    const onWord = vi.fn();
    renderWithProviders(<Reader text={text} activeId={null} settings={defaultSettings} onSeek={onSeek} onWord={onWord} />);
    await userEvent.click(screen.getByText('mèo'));
    expect(onWord).toHaveBeenCalledWith('mèo');
    expect(onSeek).not.toHaveBeenCalled();
    screen.getByText('run').focus();
    await userEvent.keyboard('{Enter}');
    expect(onWord).toHaveBeenCalledWith('run');
    await userEvent.keyboard(' ');
    expect(onWord).toHaveBeenCalledTimes(3);
    expect(onSeek).not.toHaveBeenCalled();
    const sentence = document.getElementById('s-s1') as HTMLElement;
    await userEvent.click(sentence);
    expect(onSeek).toHaveBeenCalledWith('s1');
  });

  it('keeps plain text when lookup is off', () => {
    renderWithProviders(<Reader text={text} activeId={null} settings={defaultSettings} onSeek={() => {}} />);
    expect(document.querySelector('[data-word]')).toBeNull();
  });
});
