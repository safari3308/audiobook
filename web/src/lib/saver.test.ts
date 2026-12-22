import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiError, type OpenChapter, type TextSave } from '../api/books';
import { clean, draftKey, draftOf, filled, type Draft } from './editorText';
import { DEBOUNCE, MAX_WAIT, RETRY, Saver, dropSaver, flushBook, onBookSaved, openSaver, pendingSaver, resetSavers, unsaved } from './saver';

beforeEach(() => vi.useFakeTimers());
afterEach(() => {
  resetSavers();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

/** A server that applies saves like the real one: refuses an old base unless the text is already there. */
function server(title = 'T', ...texts: string[]) {
  let version = 1;
  const state = { title, readAloud: false, paragraphs: texts.map((text) => ({ kind: 'text' as const, text })) };
  const chapter = (): OpenChapter => ({
    id: 'c', title: state.title, excluded: false, version: String(version), headingTitle: state.readAloud,
    paragraphs: [
      ...(state.readAloud ? [{ kind: 'heading' as const, sentences: [{ id: 'h', text: state.title }] }] : []),
      ...state.paragraphs.map((p) => ({ kind: p.kind, sentences: [{ id: 's', text: clean(p.text) }] })),
    ],
  });
  const kept: TextSave[] = [];
  const same = (p: TextSave) => draftKey({ title: p.title, readAloud: p.readAloud, paragraphs: p.paragraphs }) === draftKey(draftOf(chapter()));
  const api = {
    save: vi.fn(async (p: TextSave): Promise<OpenChapter> => {
      if (p.base !== String(version) && !same(p)) throw new ApiError(409, 'changed meanwhile', chapter());
      if (!same(p)) {
        state.title = p.title;
        state.readAloud = p.readAloud;
        state.paragraphs = p.paragraphs.map((x) => ({ kind: x.kind as 'text', text: clean(x.text) }));
        version++;
      }
      return chapter();
    }),
    keep: vi.fn(async (p: TextSave) => void kept.push(p)),
    load: vi.fn(async () => chapter()),
  };
  return {
    api,
    chapter,
    kept,
    texts: () => state.paragraphs.map((p) => p.text),
    /** A change made in another tab. */
    other: (text: string) => {
      state.paragraphs = [{ kind: 'text', text }];
      version++;
    },
  };
}

const typed = (s: Saver, ...texts: string[]): Draft => ({ ...s.draft, paragraphs: texts.map((text) => ({ kind: 'text', text })) });
const type = (s: Saver, ...texts: string[]) => s.edit(typed(s, ...texts));
const pass = (ms: number) => vi.advanceTimersByTimeAsync(ms);

describe('Saver', () => {
  it('saves a second after the last key, and every ten seconds while typing', async () => {
    const srv = server('T', 'a');
    const saver = new Saver(srv.api, srv.chapter());
    type(saver, 'ab');
    await pass(DEBOUNCE - 1);
    type(saver, 'abc');
    await pass(DEBOUNCE - 1);
    expect(srv.api.save).not.toHaveBeenCalled();
    expect(saver.snapshot().state).toBe('saving');
    await pass(1);
    expect(srv.texts()).toEqual(['abc']);
    expect(saver.snapshot().state).toBe('saved');
    expect(saver.dirty()).toBe(false);
    for (let i = 0; i < MAX_WAIT / 500; i++) {
      type(saver, `x${i}`);
      await pass(500);
    }
    expect(srv.api.save).toHaveBeenCalledTimes(2);
  });

  it('sends nothing for an edit that was taken back, or for none', async () => {
    const srv = server('T', 'a b');
    const saver = new Saver(srv.api, srv.chapter());
    type(saver, 'a b', ' ');
    type(saver, 'a  b');
    type(saver, 'x');
    type(saver, 'a b');
    await pass(MAX_WAIT);
    expect(await saver.flush()).toBe(true);
    expect(srv.api.save).not.toHaveBeenCalled();
    expect(saver.snapshot()).toMatchObject({ state: 'saved', touched: true });
  });

  it('waits while an input method composes, but not for a flush', async () => {
    const srv = server('T', 'a');
    const saver = new Saver(srv.api, srv.chapter());
    let composing = true;
    saver.composing = () => composing;
    type(saver, 'tiêng');
    await pass(MAX_WAIT * 2);
    expect(srv.api.save).not.toHaveBeenCalled();
    composing = false;
    await pass(DEBOUNCE);
    expect(srv.texts()).toEqual(['tiêng']);
    composing = true;
    type(saver, 'tiếng');
    expect(await saver.flush()).toBe(true);
    expect(srv.texts()).toEqual(['tiếng']);
  });

  it('sends one save at a time and then the newest text', async () => {
    const srv = server('T', 'a');
    const answers: (() => void)[] = [];
    const real = srv.api.save.getMockImplementation()!;
    srv.api.save.mockImplementation((p) => new Promise((resolve, reject) => answers.push(() => void real(p).then(resolve, reject))));
    const saver = new Saver(srv.api, srv.chapter());
    type(saver, 'b');
    await pass(DEBOUNCE);
    type(saver, 'c');
    await pass(MAX_WAIT);
    expect(srv.api.save).toHaveBeenCalledTimes(1);
    expect(saver.dirty()).toBe(true);
    answers.shift()!();
    await pass(DEBOUNCE);
    expect(srv.api.save).toHaveBeenCalledTimes(2);
    answers.shift()!();
    await pass(0);
    expect(srv.texts()).toEqual(['c']);
    expect(saver.snapshot().state).toBe('saved');
  });

  it('keeps trying while saving fails, without another key', async () => {
    const srv = server('T', 'a');
    const real = srv.api.save.getMockImplementation()!;
    srv.api.save.mockRejectedValue(new TypeError('Failed to fetch'));
    const saver = new Saver(srv.api, srv.chapter());
    type(saver, 'b');
    await pass(DEBOUNCE);
    expect(saver.snapshot()).toMatchObject({ state: 'retrying', message: 'Failed to fetch' });
    expect(await saver.flush()).toBe(false);
    expect(saver.dirty()).toBe(true);
    type(saver, 'bc');
    await pass(RETRY * 3);
    expect(saver.snapshot().state).toBe('retrying');
    srv.api.save.mockImplementation(real);
    await pass(RETRY);
    expect(srv.texts()).toEqual(['bc']);
    expect(saver.snapshot().state).toBe('saved');
  });

  it('does not take its own save with a lost answer for another text', async () => {
    const srv = server('T', 'a');
    const real = srv.api.save.getMockImplementation()!;
    srv.api.save.mockImplementationOnce(async (p) => {
      await real(p);
      throw new TypeError('connection lost');
    });
    const saver = new Saver(srv.api, srv.chapter());
    type(saver, 'b[1]');
    await pass(DEBOUNCE);
    type(saver, 'b c');
    await pass(RETRY + DEBOUNCE);
    expect(saver.snapshot().state).toBe('saved');
    expect(srv.texts()).toEqual(['b c']);
  });

  it('offers both texts when the chapter changed elsewhere, and loses neither', async () => {
    for (const mine of [true, false]) {
      const srv = server('T', 'a');
      const saver = new Saver(srv.api, srv.chapter());
      srv.other('theirs');
      type(saver, 'mine');
      await pass(DEBOUNCE);
      expect(saver.snapshot()).toMatchObject({ state: 'conflict' });
      type(saver, 'mine more');
      await pass(MAX_WAIT);
      expect(await saver.flush()).toBe(false);
      expect(srv.api.save).toHaveBeenCalledTimes(1);
      expect(srv.texts()).toEqual(['theirs']);
      if (mine) {
        saver.keepMine();
        await pass(0);
        expect(srv.api.save.mock.calls[1][0]).toMatchObject({ keep: true });
        expect(srv.texts()).toEqual(['mine more']);
      } else {
        expect((await saver.useOther())?.paragraphs[0].sentences[0].text).toBe('theirs');
        expect(srv.kept[0].paragraphs).toEqual([{ kind: 'text', text: 'mine more' }]);
        // The caller shows the other text with a new saver; this one stays as it is.
        expect(saver.draft.paragraphs).toEqual([{ kind: 'text', text: 'mine more' }]);
        continue;
      }
      expect(saver.snapshot()).toMatchObject({ state: 'saved', other: undefined });
    }
  });

  it('does not use the other text when its own cannot be kept', async () => {
    const srv = server('T', 'a');
    const saver = new Saver(srv.api, srv.chapter());
    srv.other('theirs');
    type(saver, 'mine');
    await pass(DEBOUNCE);
    srv.api.keep.mockRejectedValueOnce(new Error('disk full'));
    await expect(saver.useOther()).rejects.toThrow('disk full');
    expect(saver.draft.paragraphs[0].text).toBe('mine');
    expect(saver.snapshot().state).toBe('conflict');
  });

  it('does not save a chapter with no text, nor an empty title', async () => {
    const srv = server('T', 'a');
    const saver = new Saver(srv.api, srv.chapter());
    type(saver, '  ');
    await pass(DEBOUNCE);
    expect(saver.snapshot().state).toBe('empty');
    expect(await saver.flush()).toBe(false);
    expect(srv.api.save).not.toHaveBeenCalled();
    type(saver, 'b');
    saver.edit({ ...saver.draft, title: '' });
    await pass(DEBOUNCE + MAX_WAIT);
    expect(srv.chapter().title).toBe('T');
    expect(srv.texts()).toEqual(['b']);
    expect(saver.snapshot().state).toBe('saved');
    expect(await saver.flush()).toBe(true);
    expect(saver.lastTitle()).toBe('T');
    expect(srv.api.save).toHaveBeenCalledTimes(1);
  });

  it('counts an emptied title as the title that stays, everywhere', async () => {
    const srv = server('T', 'a');
    const saver = new Saver(srv.api, srv.chapter());
    saver.edit({ ...saver.draft, title: '' });
    expect(saver.dirty()).toBe(false);
    expect(saver.snapshot()).toMatchObject({ state: 'saved', touched: false });
    type(saver, 'b');
    saver.edit({ ...saver.draft, title: '' });
    await pass(DEBOUNCE);
    expect(saver.snapshot().state).toBe('saved');
    expect(saver.dirty()).toBe(false);
    await pass(MAX_WAIT);
    expect(srv.api.save).toHaveBeenCalledTimes(1);
  });

  it('stops for a chapter that is gone and for a refused text', async () => {
    for (const [status, state] of [[404, 'gone'], [400, 'refused']] as const) {
      const srv = server('T', 'a');
      srv.api.save.mockRejectedValue(new ApiError(status, 'no'));
      const saver = new Saver(srv.api, srv.chapter());
      type(saver, 'b');
      await pass(DEBOUNCE + MAX_WAIT);
      expect(saver.snapshot().state).toBe(state);
      expect(saver.dirty()).toBe(true);
      expect(await saver.flush()).toBe(false);
    }
  });

  // Random typing while requests fail, answers get lost and the server is slow: what was typed last arrives.
  it('always gets the last text to the server', async () => {
    let seed = 7;
    const next = (n: number) => {
      seed = (seed * 48271) % 0x7fffffff;
      return seed % n;
    };
    for (let round = 0; round < 60; round++) {
      const srv = server('T', 'a');
      const real = srv.api.save.getMockImplementation()!;
      srv.api.save.mockImplementation(async (p) => {
        await new Promise((r) => setTimeout(r, next(1500)));
        const fate = next(5);
        if (fate === 0) throw new TypeError('down');
        const result = await real(p);
        if (fate === 1) throw new TypeError('answer lost');
        return result;
      });
      const saver = new Saver(srv.api, srv.chapter());
      let last = ['a'];
      for (let step = 0; step < 15; step++) {
        last = Array.from({ length: 1 + next(3) }, () => ['x', 'y [3]', 'z ', ''][next(4)] + next(3));
        type(saver, ...last);
        await pass(next(2500));
      }
      srv.api.save.mockImplementation(real);
      await pass(60_000);
      expect([round, saver.snapshot().state]).toEqual([round, 'saved']);
      expect([round, srv.texts()]).toEqual([round, filled(typed(saver, ...last).paragraphs).map((b) => clean(b.text))]);
    }
  });
});

describe('a disposed saver', () => {
  it('sends nothing again, also when its last save fails afterwards', async () => {
    const srv = server('T', 'a');
    let fail: (e: Error) => void = () => {};
    srv.api.save.mockImplementationOnce(() => new Promise((_, reject) => (fail = reject)));
    const saver = new Saver(srv.api, srv.chapter());
    type(saver, 'b');
    await pass(DEBOUNCE);
    saver.dispose();
    fail(new TypeError('down'));
    await pass(MAX_WAIT);
    await saver.flush();
    expect(srv.api.save).toHaveBeenCalledTimes(1);
  });
});

describe('the savers of the Studio', () => {
  const open = () => {
    const srv = server('T', 'a');
    vi.stubGlobal('fetch', vi.fn(async (_url: string, init: RequestInit) => new Response(JSON.stringify(await srv.api.save(JSON.parse(String(init.body)))), { status: 200 })));
    return srv;
  };

  it('keeps unsaved text for the chapter and asks before the tab is left', async () => {
    const srv = open();
    const saved = vi.fn();
    const off = onBookSaved('b', saved);
    const saver = openSaver('b', srv.chapter());
    const leave = () => {
      const e = new Event('beforeunload', { cancelable: true });
      window.dispatchEvent(e);
      return e.defaultPrevented;
    };
    expect(leave()).toBe(false);
    type(saver, 'b');
    expect(leave()).toBe(true);
    expect(unsaved()).toBe(true);
    expect(pendingSaver('b', 'c')).toBe(saver);
    expect(openSaver('b', srv.chapter())).toBe(saver);
    expect(await flushBook('b')).toEqual([]);
    expect(saved).toHaveBeenCalledTimes(1);
    expect(leave()).toBe(false);
    expect(pendingSaver('b', 'c')).toBeNull();
    expect(openSaver('b', srv.chapter())).not.toBe(saver);
    dropSaver('b', 'c');
    off();
  });

  it.each([
    ['the answer is lost', () => new TypeError('lost')],
    ['the server fails after writing', () => new ApiError(500, 'broke after writing')],
  ])('does not call a change taken back saved when %s, and puts the text back', async (_, failure) => {
    const srv = server('T', 'a');
    const save = srv.api.save.getMockImplementation()!;
    srv.api.save.mockImplementationOnce(async (p) => {
      await save(p);
      throw failure();
    });
    const saver = new Saver(srv.api, srv.chapter());
    type(saver, 'WRONG a');
    await pass(DEBOUNCE);
    expect(srv.texts()).toEqual(['WRONG a']);
    type(saver, 'a');
    expect(saver.snapshot().state).not.toBe('saved');
    expect(saver.dirty()).toBe(true);
    expect(await saver.flush()).toBe(true);
    expect(srv.texts()).toEqual(['a']);
    expect(saver.snapshot().state).toBe('saved');
  });

});
