// The saver and the page together under random use. Three rules: every typed word is in a Chapter, in a Version,
// or still on a page that says it is not saved; so is every format given to a word; and a page that says "Saved"
// shows what the server holds, formatting included, unless somebody else changed it since.
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { act, cleanup, renderHook } from '@testing-library/react';
import { booksApi, type OpenChapter, type TextSave } from '../api/books';
import { draftOf, draftKey, type Block } from '../lib/editorText';
import { cleanMarked, pieces } from '../lib/marks';
import { flushBook, isFrozen, markOf, pendingSaver, removeChapter, resetSavers } from '../lib/saver';
import { useChapterDraft } from './useChapterDraft';

beforeEach(() => vi.useFakeTimers());
afterEach(() => {
  cleanup();
  resetSavers();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

interface Stored {
  blocks: Block[];
  version: number;
}

const plain = (text: string): Block => ({ kind: 'text', text });
/** The words of a block that have a format, as "word/format". */
const formatsOf = (b: Block) => pieces(b.text, b.marks).flatMap((p) => p.text.split(/\s+/).filter(Boolean).flatMap((w) => [...(p.bold ? [`${w}/b`] : []), ...(p.italic ? [`${w}/i`] : [])]));

function world(next: (n: number) => number) {
  const chapters = new Map<string, Stored>([
    ['c1', { blocks: [plain('one')], version: 1 }],
    ['c2', { blocks: [plain('two')], version: 1 }],
  ]);
  const versions: Block[][] = [];
  const state = { calm: false };
  /** Who wrote a Chapter last: a save of this page, another action of it, or a second client. */
  const writer: Record<string, 'save' | 'action' | 'other'> = {};
  const read = (cid: string): OpenChapter => {
    const c = chapters.get(cid)!;
    return { id: cid, title: 'T', excluded: false, headingTitle: false, version: `${cid}.${c.version}`, paragraphs: c.blocks.map((b) => ({ kind: b.kind, sentences: b.kind === 'break' ? [] : [{ id: b.text, text: b.text, marks: b.marks }] })) };
  };
  const write = (cid: string, blocks: Block[], keep: boolean, by: 'save' | 'action' | 'other' = 'other') => {
    writer[cid] = by;
    const c = chapters.get(cid)!;
    if (keep) versions.push(c.blocks);
    chapters.set(cid, { blocks, version: c.version + 1 });
  };
  const answer = (status: number, body?: unknown) => new Response(body === undefined ? null : JSON.stringify(body), { status });

  function handle(method: string, path: string, body: unknown): Response {
    const [, cid, rest = ''] = /chapters\/(c\d)\/?(.*)$/.exec(path)!;
    if (!chapters.has(cid)) return answer(404, { error: 'not found' });
    if (method === 'GET') return answer(200, read(cid));
    if (rest === 'text') {
      const save = body as TextSave;
      expect(save.formatted).toBe(true);
      // As the server cleans them.
      const blocks = save.paragraphs.map((p): Block => {
        const made = cleanMarked(p.text, p.marks ?? []);
        return made.marks.length > 0 ? { kind: p.kind, text: made.text, marks: made.marks } : { kind: p.kind, text: made.text };
      });
      const same = draftKey({ title: save.title, readAloud: false, paragraphs: save.paragraphs as never }) === draftKey(draftOf(read(cid)));
      if (same) return answer(200, read(cid));
      if (save.base !== read(cid).version) return answer(409, { error: 'changed meanwhile', current: read(cid) });
      write(cid, blocks, save.keep, 'save');
      return answer(200, read(cid));
    }
    if (rest === 'versions') {
      versions.push((body as TextSave).paragraphs);
      return answer(204);
    }
    if (rest === 'merge-next') {
      write(cid, [...chapters.get(cid)!.blocks, ...chapters.get('c2')!.blocks], true, 'action');
      chapters.delete('c2');
      return answer(204);
    }
    // Restore: the present text is kept first, then an earlier one comes back.
    if ((body as { base: string }).base !== read(cid).version) return answer(409, { error: 'changed meanwhile' });
    write(cid, versions.length ? versions[next(versions.length)] : [plain('old')], true, 'action');
    return answer(200, read(cid));
  }

  vi.stubGlobal('fetch', async (input: RequestInfo | URL, init?: RequestInit) => {
    const method = init?.method ?? 'GET';
    const body = init?.body ? (JSON.parse(String(init.body)) as unknown) : undefined;
    const fate = state.calm ? 9 : next(12);
    const wait = (ms: number) => (state.calm ? Promise.resolve() : new Promise((r) => setTimeout(r, next(ms))));
    await wait(700);
    if (fate === 0) throw new TypeError('down');
    const response = handle(method, String(input), body);
    // An answer is of the moment it was made, however long it then takes.
    await wait(next(3) === 0 ? 5000 : 800);
    if (fate === 1) throw new TypeError('answer lost');
    // Written, and then a failure.
    if (fate === 2 && method !== 'GET' && response.ok) return answer(500, { error: 'broke after writing' });
    return response;
  });

  return { chapters, versions, state, writer, write, read };
}

it('never loses a typed word, and says "Saved" only of what the server holds', async () => {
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
    const formatted: string[] = [];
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
    /** What the page does after an action failed: the text is loaded, unless the page has its own. */
    const after = (at: string) => {
      const shown = view.result.current;
      if (cid === at && shown.saver && !shown.saver.dirty()) act(shown.reload);
    };
    const honest = (step: number) => {
      const shown = view.result.current.saver;
      if (!shown || shown.snapshot().state !== 'saved' || shown.dirty() || srv.writer[cid] !== 'save' || !srv.chapters.has(cid) || shown.chapter.id !== cid) return;
      expect([round, step, draftKey(shown.draft)]).toEqual([round, step, draftKey(draftOf(srv.read(cid)))]);
      count('checked');
    };
    for (let step = 0; step < 40; step++) {
      if (removed) {
        // The tabs leave a Chapter that is gone, and the one it went into is loaded again.
        removed = false;
        if (cid === 'c2') await open('c1');
        else act(() => view.result.current.reload());
      }
      const { saver, show, reload } = view.result.current;
      const at = cid;
      const op = next(17);
      if (op <= 3 && saver && !isFrozen('b', at)) {
        const word = `w${round}.${step}`;
        const paragraphs = saver.draft.paragraphs.map((p) => ({ ...p }));
        const i = next(paragraphs.length + 1);
        if (i === paragraphs.length || paragraphs[i].kind === 'break') paragraphs.splice(i, 0, plain(word));
        else paragraphs[i].text += ` ${word}`;
        act(() => saver.edit({ ...saver.draft, paragraphs }));
        typed.push(word);
        count('typed');
      } else if (op >= 14 && saver && !isFrozen('b', at)) {
        // A change of formatting alone: a word gets a format, a paragraph becomes a quote or a scene break follows it.
        const paragraphs = [...saver.draft.paragraphs];
        const i = next(Math.max(1, paragraphs.length));
        const b = paragraphs[i];
        if (b && b.kind !== 'break') {
          if (op === 14) {
            const words = [...b.text.matchAll(/\S+/g)];
            if (words.length === 0) continue;
            const word = words[next(words.length)];
            const from = Array.from(b.text.slice(0, word.index)).length;
            const t = next(2) ? 'b' : 'i';
            paragraphs[i] = { ...b, marks: [...(b.marks ?? []), { t, s: from, e: from + Array.from(word[0]).length }] };
            formatted.push(`${word[0]}/${t}`);
            count('formatted');
          } else if (op === 15) {
            paragraphs[i] = { ...b, kind: b.kind === 'quote' ? 'text' : 'quote' };
            count('quoted');
          } else {
            paragraphs.splice(i + 1, 0, { kind: 'break', text: '' });
            count('broken');
          }
          const clean = !saver.dirty() && saver.snapshot().state === 'saved';
          const before = draftKey(saver.draft);
          act(() => saver.edit({ ...saver.draft, paragraphs }));
          // A format alone is unsaved text like any other.
          if (clean && draftKey(saver.draft) !== before) expect([round, step, saver.dirty(), saver.snapshot().state]).toEqual([round, step, true, 'saving']);
        }
      } else if (op === 4 && srv.chapters.has('c2')) {
        await open(cid === 'c1' ? 'c2' : 'c1');
      } else if (op === 5) {
        act(reload);
      } else if (op === 6 && srv.chapters.has(at)) {
        // Something else rewrites the Chapter, keeping the text it replaces; the page is told to load it.
        srv.write(at, [plain(`rewritten ${round}.${step}`)], true);
        act(reload);
        count('rewrite');
      } else if (op === 7 && srv.chapters.has(at)) {
        srv.write(at, [...srv.chapters.get(at)!.blocks, plain('elsewhere')], false);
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
          const mark = markOf('b', at);
          const restored = await booksApi.restoreVersion('b', at, 1, saver.chapter.version).catch(() => null);
          if (!restored) return after(at);
          count('restore');
          if (cid === at) show(restored, false, mark);
        });
      } else if ((op === 12 || op === 13) && saver && !isFrozen('b', at)) {
        // Typed and taken back, at once or after it may have been sent.
        const before = saver.draft;
        act(() => saver.edit({ ...before, paragraphs: [...before.paragraphs, { kind: 'text', text: `back${round}.${step}` }] }));
        await pass(next(2500));
        const now = view.result.current.saver;
        if (now === saver && !isFrozen('b', at)) {
          act(() => saver.edit(before));
          count('takenBack');
        }
      } else if (op === 10 && next(2) === 0 && srv.chapters.has('c2') && !isFrozen('b', 'c2')) {
        run(async () => {
          const done = await removeChapter(
            'b',
            'c2',
            async () => (await flushBook('b')).length === 0,
            () => booksApi.mergeNext('b', 'c1')
          ).catch(() => {
            after('c1');
            return false;
          });
          if (!done) return;
          count('merge');
          removed = true;
        });
      }
      await pass(next(1800));
      honest(step);
    }
    srv.state.calm = true;
    await pass(60_000);
    await act(() => Promise.all(running));
    await pass(60_000);
    honest(40);

    const stored = [...srv.chapters.values()].flatMap((c) => c.blocks).concat(srv.versions.flat());
    const onPage = ['c1', 'c2'].flatMap((c) => {
      const saver = pendingSaver('b', c);
      if (!saver) return [];
      expect([round, c, saver.snapshot().state]).not.toEqual([round, c, 'saved']);
      return saver.draft.paragraphs;
    });
    const all = [...stored, ...onPage];
    const words = new Set(all.flatMap((p) => p.text.split(/\s+/)));
    expect([round, typed.filter((w) => !words.has(w))]).toEqual([round, []]);
    const formats = new Set(all.flatMap(formatsOf));
    expect([round, formatted.filter((f) => !formats.has(f))]).toEqual([round, []]);
    cleanup();
    resetSavers();
  }
  // The run went through all of it.
  for (const what of ['typed', 'takenBack', 'rewrite', 'mine', 'other', 'restore', 'merge', 'checked', 'formatted', 'quoted', 'broken']) expect(seen[what] ?? 0, what).toBeGreaterThan(20);
}, 120_000);
