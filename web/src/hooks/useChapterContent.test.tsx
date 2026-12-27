import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { renderHook, waitFor } from '@testing-library/react';
import { OFFLINE_CACHE, fileUrl, type ChapterRef } from '../api/library';
import { useChapterContent } from './useChapterContent';

const textUrl = fileUrl('b1', 'chapters/c1.json');
const chapter: ChapterRef = {
  id: 'c1', title: 'One', durationSeconds: 10,
  parts: [{ index: 1, audio: 'audio/c1-1.m4a', timing: 'timing/c1-1.json', durationSeconds: 10, size: 1, firstSentence: '', lastSentence: '' }],
};
const text = (words: string) => ({ id: 'c1', paragraphs: [{ kind: 'text', sentences: [{ id: 's1', text: words }] }] });
const timing = { part: 1, durationSeconds: 10, sentences: [{ id: 's1', start: 0, end: 10 }] };

/** Only the text is downloaded, from before the Chapter had audio. */
function downloaded(textOnly = true) {
  localStorage.setItem('audiobook.downloads', JSON.stringify({ b1: { title: 'B', author: 'A', chapters: { c1: { title: 'One', bytes: 1, at: '', textOnly } } } }));
  vi.stubGlobal('caches', {
    open: async (name: string) => ({
      match: async (url: string) => (name === OFFLINE_CACHE && url === textUrl ? new Response(JSON.stringify(text('stored'))) : undefined),
    }),
  });
}

async function load() {
  const { result } = renderHook(() => useChapterContent('b1', chapter));
  await waitFor(() => expect(result.current.status).not.toBe('loading'));
  return result.current;
}
const words = (state: Awaited<ReturnType<typeof load>>) => (state.status === 'ready' ? state.data.text.paragraphs[0].sentences[0].text : state.status);

beforeEach(() => localStorage.clear());
afterEach(() => vi.unstubAllGlobals());

describe('a Chapter downloaded as text whose audio has arrived', () => {
  it('reads the text from the network, where the new times belong', async () => {
    downloaded();
    vi.stubGlobal('fetch', vi.fn(async (url: string) => new Response(JSON.stringify(url === textUrl ? text('published now') : timing))));
    const state = await load();
    expect(words(state)).toBe('published now');
    expect(state.status === 'ready' && state.data.sentences).toHaveLength(1);
  });

  it('shows the stored text offline, without times', async () => {
    downloaded();
    vi.stubGlobal('fetch', vi.fn(async () => { throw new TypeError('Failed to fetch'); }));
    const state = await load();
    expect(words(state)).toBe('stored');
    expect(state.status === 'ready' && state.data.sentences).toEqual([]);
  });

  it('shows the stored text when the server refuses', async () => {
    downloaded();
    vi.stubGlobal('fetch', vi.fn(async (url: string) => (url === textUrl ? new Response('', { status: 500 }) : new Response(JSON.stringify(timing)))));
    expect(words(await load())).toBe('stored');
  });

  it('still fails when a Chapter downloaded with audio has no times', async () => {
    downloaded(false);
    vi.stubGlobal('fetch', vi.fn(async () => { throw new TypeError('Failed to fetch'); }));
    expect((await load()).status).toBe('error');
  });
});
