import { describe, expect, it } from 'vitest';
import type { TtsVoice } from '../api/narration';
import { filterVoices, groupVoices, voiceDetails, voiceLabel, voiceUnavailable } from './voices';

const voice = (id: string, over: Partial<TtsVoice> = {}): TtsVoice => ({ id, name: id, gender: '', description: '', languages: ['vi'], ...over });
const own = voice('xiaoao', { displayName: 'Tiểu Áo', gender: 'female', region: { vi: 'south' }, speakingRate: { vi: 4.5 }, source: 'service' });
const builtIn = voice('Hải Đăng', { gender: 'male', description: 'Nam · Bắc · Phong cách tự nhiên', source: 'builtin' });

describe('voiceLabel', () => {
  it('is the display name, else the name, else the id', () => {
    expect(voiceLabel(own)).toBe('Tiểu Áo');
    expect(voiceLabel(voice('a', { name: 'A', displayName: ' ' }))).toBe('A');
    expect(voiceLabel(voice('a', { name: '' }))).toBe('a');
    expect(voiceLabel({ id: 'gone' })).toBe('gone');
  });
});

describe('voiceDetails', () => {
  it('uses the fields for the language of the Book', () => {
    expect(voiceDetails(own, 'vi')).toEqual({ gender: 'female', region: 'south', text: undefined, rate: 4.5 });
    expect(voiceDetails(own, 'en')).toEqual({ gender: 'female', region: undefined, text: undefined, rate: undefined });
  });

  it('shows a description that already tells gender and region as it is, once', () => {
    expect(voiceDetails(builtIn, 'vi')).toEqual({ gender: undefined, region: undefined, text: 'Nam · Bắc · Phong cách tự nhiên', rate: undefined });
  });

  it('keeps only the style of the description when the fields tell the rest', () => {
    expect(voiceDetails({ ...builtIn, region: { vi: 'north' } }, 'vi')).toEqual({ gender: 'male', region: 'north', text: 'Phong cách tự nhiên', rate: undefined });
  });

  it('adds the gender to a description that does not tell it, and nothing to a bare voice', () => {
    expect(voiceDetails(voice('a', { gender: 'male', description: 'Calm' }), 'en')).toMatchObject({ gender: 'male', text: 'Calm' });
    expect(Object.values(voiceDetails(voice('an-voice'), 'vi')).filter(Boolean)).toEqual([]);
  });
});

describe('filterVoices', () => {
  const ids = (query: string, gender: 'all' | 'female' | 'male' = 'all') => filterVoices([own, builtIn], query, gender).map((v) => v.id);
  it('matches label, id and description without accents or case', () => {
    expect(ids('tieu ao')).toEqual(['xiaoao']);
    expect(ids('XIAO')).toEqual(['xiaoao']);
    expect(ids('phong cach')).toEqual(['Hải Đăng']);
    expect(ids(' ')).toHaveLength(2);
    expect(ids('zzz')).toEqual([]);
  });
  it('filters by gender', () => {
    expect(ids('', 'female')).toEqual(['xiaoao']);
    expect(ids('tieu', 'male')).toEqual([]);
  });
});

describe('groupVoices', () => {
  it('puts the own voices first and leaves empty groups out', () => {
    const bundle = voice('an-voice', { source: 'bundle' });
    expect(groupVoices([builtIn, own, bundle]).map((g) => [g.kind, g.voices.map((v) => v.id)])).toEqual([['own', ['xiaoao', 'an-voice']], ['built-in', ['Hải Đăng']]]);
    expect(groupVoices([builtIn]).map((g) => g.kind)).toEqual(['built-in']);
    expect(groupVoices([])).toEqual([]);
  });
  it('is one list without a heading when the service sends no source', () => {
    expect(groupVoices([voice('a'), voice('b')])).toEqual([{ kind: null, voices: [voice('a'), voice('b')] }]);
  });
});

describe('added voices', () => {
  const v = (id: string, languages: string[]) => ({ id, name: '', gender: '', description: '', languages, source: 'added' });

  it('lists those of the language first and the others apart', () => {
    expect(groupVoices([v('a', ['en']), v('b', ['vi', 'en'])], 'vi').map((g) => [g.kind, g.voices.map((x) => x.id)])).toEqual([
      ['own', ['b']],
      ['other', ['a']],
    ]);
  });

  it('calls a voice unavailable only when that is known', () => {
    const status = (over: object) => ({ reachable: true, ffmpeg: true, voices: [v('a', ['en'])], ...over });
    expect(voiceUnavailable(null, 'x', 'en')).toBe(false);
    expect(voiceUnavailable(status({}), '', 'en')).toBe(false);
    expect(voiceUnavailable(status({}), 'a', 'en')).toBe(false);
    expect(voiceUnavailable(status({}), 'a', 'vi')).toBe(true);
    expect(voiceUnavailable(status({ voices: [] }), 'a', 'en')).toBe(false);
    expect(voiceUnavailable(status({ reachable: false }), 'x', 'en')).toBe(false);
    expect(voiceUnavailable(status({ api: 'openai', voices: [] }), 'a', 'en')).toBe(true);
    expect(voiceUnavailable(status({ api: 'openai', voices: [], voicesError: 'unread' }), 'a', 'en')).toBe(false);
    expect(voiceUnavailable(status({ api: 'openai', reachable: false }), 'x', 'en')).toBe(true);
  });
});

describe('added voices when the service or the file fails', () => {
  const status = (over: object) => ({ reachable: true, ffmpeg: true, api: 'openai' as const, voices: [], ...over });
  it('still knows that a voice is gone while the service is down or refuses the token', () => {
    expect(voiceUnavailable(status({ reachable: false, error: 'down' }), 'x', 'en')).toBe(true);
    expect(voiceUnavailable(status({ refused: true, error: 'refused' }), 'x', 'en')).toBe(true);
  });
  it('claims nothing when the added voices could not be read', () => {
    expect(voiceUnavailable(status({ voicesError: 'broken' }), 'x', 'en')).toBe(false);
  });
});
