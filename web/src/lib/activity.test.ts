import { describe, expect, it } from 'vitest';
import type { ConsoleEntry } from '../api/console';
import { entry } from '../test/fakeEventSource';
import { appendEntry, OTHER_LIMIT, PASSAGE_LIMIT } from './activity';

const add = (list: ConsoleEntry[], n: number, extra: Partial<ConsoleEntry> = {}) => {
  let seq = list.at(-1)?.seq ?? 0;
  for (let i = 0; i < n; i++) list = appendEntry(list, entry({ seq: ++seq, kind: 'x', ...extra }));
  return list;
};
const count = (list: ConsoleEntry[], quota?: string) => list.filter((e) => e.quota === quota).length;

describe('appendEntry', () => {
  it('keeps a failed Publish through a long narration', () => {
    let list = add([], 1, { kind: 'publish-failed' });
    for (let i = 0; i < 1200; i++) {
      list = add(list, 2, { quota: 'passage' });
      list = add(list, 1, { quota: 'chapter' });
    }
    expect(list[0].kind).toBe('publish-failed');
    expect(count(list, 'passage')).toBe(PASSAGE_LIMIT);
    expect(list.length - PASSAGE_LIMIT).toBe(OTHER_LIMIT);
  });

  it('drops the oldest of the others when few are Chapter results', () => {
    const list = add(add(add([], 1, { kind: 'first' }), 100, { quota: 'chapter' }), OTHER_LIMIT);
    expect(list).toHaveLength(OTHER_LIMIT);
    expect(list.some((e) => e.kind === 'first')).toBe(false);
  });

  it('keeps only the newest job snapshot', () => {
    const job = { bookId: 'b', state: 'running' as const, chunksDone: 0, chunksTotal: 1 };
    const list = add(add(add([], 2, { job }), 1), 1, { job });
    expect(list.map((e) => !!e.job)).toEqual([false, false, false, true]);
  });
});
