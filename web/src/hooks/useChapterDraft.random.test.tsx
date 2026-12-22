// The saver and the page together under random use. The one rule: every typed word is in a Chapter, in a
// Version, or still on a page that says it is not saved.
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { act, cleanup, renderHook } from '@testing-library/react';
import { booksApi, type OpenChapter, type TextSave } from '../api/books';
import { draftOf, draftKey } from '../lib/editorText';
import { flushBook, isFrozen, pendingSaver, removeChapter, resetSavers } from '../lib/saver';
import { useChapterDraft } from './useChapterDraft';

beforeEach(() => vi.useFakeTimers());
afterEach(() => {
  cleanup();
  resetSavers();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

interface Stored {
  texts: string[];
  version: number;
}

function world(next: (n: number) => number) {
  const chapters = new Map<string, Stored>([
    ['c1', { texts: ['one'], version: 1 }],
    ['c2', { texts: ['two'], version: 1 }],
  ]);
  const versions: string[][] = [];
  const state = { calm: false };
  const read = (cid: string): OpenChapter => {
    const c = chapters.get(cid)!;
    return { id: cid, title: 'T', excluded: false, headingTitle: false, version: `${cid}.${c.version}`, paragraphs: c.texts.map((t) => ({ kind: 'text', sentences: [{ id: t, text: t }] })) };
  };
  const write = (cid: string, texts: string[], keep: boolean) => {
    const c = chapters.get(cid)!;
    if (keep) versions.push(c.texts);
    chapters.set(cid, { texts, version: c.version + 1 });
  };
  const answer = (status: number, body?: unknown) => new Response(body === undefined ? null : JSON.stringify(body), { status });

  function handle(method: string, path: string, body: unknown): Response {
    const [, cid, rest = ''] = /chapters\/(c\d)\/?(.*)$/.exec(path)!;
    if (!chapters.has(cid)) return answer(404, { error: 'not found' });
    if (method === 'GET') return answer(200, read(cid));
    if (rest === 'text') {
      const save = body as TextSave;
      const texts = save.paragraphs.map((p) => p.text);
      const same = draftKey({ title: save.title, readAloud: false, paragraphs: save.paragraphs as never }) === draftKey(draftOf(read(cid)));
      if (same) return answer(200, read(cid));
      if (save.base !== read(cid).version) return answer(409, { error: 'changed meanwhile', current: read(cid) });
      write(cid, texts, save.keep);
      return answer(200, read(cid));
    }
    if (rest === 'versions') {
      versions.push((body as TextSave).paragraphs.map((p) => p.text));
      return answer(204);
    }
    if (rest === 'merge-next') {
      write(cid, [...chapters.get(cid)!.texts, ...chapters.get('c2')!.texts], true);
      chapters.delete('c2');
      return answer(204);
    }
    // Restore: the present text is kept first, then an earlier one comes back.
    if ((body as { base: string }).base !== read(cid).version) return answer(409, { error: 'changed meanwhile' });
    write(cid, versions.length ? versions[next(versions.length)] : ['old'], true);
    return answer(200, read(cid));
  }

  vi.stubGlobal('fetch', async (input: RequestInfo | URL, init?: RequestInit) => {
    const method = init?.method ?? 'GET';
    const body = init?.body ? (JSON.parse(String(init.body)) as unknown) : undefined;
    const fate = state.calm ? 9 : next(10);
    if (!state.calm) await new Promise((r) => setTimeout(r, next(1500)));
    if (fate === 0) throw new TypeError('down');
    const response = handle(method, String(input), body);
    if (fate === 1) throw new TypeError('answer lost');
    return response;
  });

  return { chapters, versions, state, write, read };
}

it('never loses a typed word', async () => {
  let seed = 11;
  const next = (n: number) => {
    seed = (seed * 48271) % 0x7fffffff;
    return seed % n;
  };
  const pass = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms));
  const seen: Record<string, number> = {};
  const count = (what: string) => (seen[what] = (seen[what] ?? 0) + 1);
  for (let round = 0; round < 150; round++) {
    const srv = world(next);
    const typed: string[] = [];
    let cid = 'c1';
    let view = renderHook(() => useChapterDraft('b', cid));
    const open = async (to: string) => {
      const left = view.result.current.saver;
      view.unmount();
      void left?.flush(); // as leaving the page does
      cid = to;
      view = renderHook(() => useChapterDraft('b', to));
      await pass(next(800));
    };
    /** Actions that run while the author goes on typing. */
    const running: Promise<unknown>[] = [];
    const run = (action: () => Promise<unknown>) => running.push(action().catch(() => {}));
    let removed = false;
    await pass(1600);
    for (let step = 0; step < 40; step++) {
      if (removed) {
        // The tabs leave a Chapter that is gone, and the one it went into is loaded again.
        removed = false;
        if (cid === 'c2') await open('c1');
        else act(() => view.result.current.reload());
      }
      const { saver, show, reload } = view.result.current;
      const at = cid;
      const op = next(12);
      if (op <= 3 && saver && !isFrozen('b', at)) {
        const word = `w${round}.${step}`;
        const paragraphs = saver.draft.paragraphs.map((p) => ({ ...p }));
        const i = next(paragraphs.length + 1);
        if (i === paragraphs.length) paragraphs.push({ kind: 'text', text: word });
        else paragraphs[i].text += ` ${word}`;
        act(() => saver.edit({ ...saver.draft, paragraphs }));
        typed.push(word);
        count('typed');
      } else if (op === 4 && srv.chapters.has('c2')) {
        await open(cid === 'c1' ? 'c2' : 'c1');
      } else if (op === 5) {
        act(reload);
      } else if (op === 6 && srv.chapters.has(at)) {
        // Something else rewrites the Chapter, keeping the text it replaces; the page is told to load it.
        srv.write(at, [`rewritten ${round}.${step}`], true);
        act(reload);
        count('rewrite');
      } else if (op === 7 && srv.chapters.has(at)) {
        srv.write(at, [...srv.chapters.get(at)!.texts, 'elsewhere'], false);
      } else if (op === 8 && saver?.snapshot().state === 'conflict') {
        if (next(2)) {
          act(() => saver.keepMine());
          count('mine');
        } else {
          run(async () => {
            const other = await saver.useOther();
            if (other && cid === at) show(other, true);
          });
          count('other');
        }
      } else if (op === 9 && saver && srv.chapters.has(at)) {
        run(async () => {
          if (!(await saver.flush())) return;
          const restored = await booksApi.restoreVersion('b', at, 1, saver.chapter.version);
          count('restore');
          if (cid === at) show(restored);
        });
      } else if (op === 10 && next(4) === 0 && srv.chapters.has('c2') && !isFrozen('b', 'c2')) {
        run(async () => {
          const done = await removeChapter(
            'b',
            'c2',
            async () => (await flushBook('b')).length === 0,
            () => booksApi.mergeNext('b', 'c1')
          );
          if (!done) return;
          count('merge');
          removed = true;
        });
      }
      await pass(next(1800));
    }
    srv.state.calm = true;
    await pass(60_000);
    await act(() => Promise.all(running));
    await pass(60_000);

    const stored = [...srv.chapters.values()].flatMap((c) => c.texts).concat(srv.versions.flat()).join(' ').split(/\s+/);
    const onPage = ['c1', 'c2'].flatMap((c) => {
      const saver = pendingSaver('b', c);
      if (!saver) return [];
      expect([round, c, saver.snapshot().state]).not.toEqual([round, c, 'saved']);
      return saver.draft.paragraphs.flatMap((p) => p.text.split(/\s+/));
    });
    const have = new Set([...stored, ...onPage]);
    expect([round, typed.filter((w) => !have.has(w))]).toEqual([round, []]);
    cleanup();
    resetSavers();
  }
  // The run went through all of it.
  for (const what of ['typed', 'rewrite', 'mine', 'other', 'restore', 'merge']) expect(seen[what] ?? 0, what).toBeGreaterThan(20);
}, 120_000);
