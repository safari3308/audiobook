import { describe, expect, it } from 'vitest';
import { filterCommands, type CommandItem } from './slashCommands';

const all: CommandItem[] = [{ id: 'split-chapter', label: 'S' }, { id: 'merge-next', label: 'M' }, { id: 'heading', label: 'H' }, { id: 'text', label: 'T' }];
const ids = (q: string) => filterCommands(all, q).map((c) => c.id);

describe('filterCommands', () => {
  it('matches English and Vietnamese names, with or without accents', () => {
    expect(ids('')).toHaveLength(4);
    expect(ids('split')).toEqual(['split-chapter']);
    expect(ids('split-ch')).toEqual(['split-chapter']);
    expect(ids('chap')).toEqual(['split-chapter']);
    expect(ids('tách')).toEqual(['split-chapter']);
    expect(ids('tachchuong')).toEqual(['split-chapter']);
    expect(ids('gộp')).toEqual(['merge-next']);
    expect(ids('tieu')).toEqual(['heading']);
    expect(ids('van')).toEqual(['text']);
    expect(ids('doan')).toEqual(['text']);
    expect(ids('7')).toEqual([]);
  });
});
