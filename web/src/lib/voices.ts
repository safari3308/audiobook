import type { TtsStatus, TtsVoice } from '../api/narration';
import { fold } from './chapterFilter';

/** The name shown for a voice everywhere. The id is what is saved and sent, not what people read. */
export function voiceLabel(voice: Pick<TtsVoice, 'id'> & Partial<TtsVoice>): string {
  return voice.displayName?.trim() || voice.name?.trim() || voice.id;
}

/** The name of a voice to save with it and to say in the Introduction; empty when it has only an id. */
export function spokenName(voices: readonly TtsVoice[], id: string): string {
  const voice = voices.find((v) => v.id === id);
  return voice?.displayName?.trim() || voice?.name?.trim() || '';
}

/** What to say about a voice under its label. Absent parts are unknown and are not shown. */
export interface VoiceDetails {
  gender?: 'female' | 'male';
  region?: string;
  /** The service's own words: the style, or the whole description when there is no region field. */
  text?: string;
  /** Syllables (vi) or words (en) per second. */
  rate?: number;
}

const GENDER_WORDS = new Set(['nam', 'nu', 'male', 'female']);
const REGION_WORDS = new Set(['bac', 'trung', 'nam', 'mien bac', 'mien trung', 'mien nam', 'north', 'central', 'south', 'us', 'uk', 'au']);

/**
 * Built-in voices tell their gender and region in the description ("Nam · Bắc · Phong cách tự nhiên"), the
 * author's own voices in fields. Fields win and the words that repeat them are dropped; without a region field
 * the description is shown as it is.
 */
export function voiceDetails(voice: TtsVoice, language: string): VoiceDetails {
  const gender = voice.gender === 'female' || voice.gender === 'male' ? voice.gender : undefined;
  const region = voice.region?.[language] || undefined;
  const words = voice.description
    .split('·')
    .map((w) => w.trim())
    .filter(Boolean);
  const says = (set: Set<string>) => words.some((w) => set.has(fold(w)));
  const style = region ? words.filter((w) => !GENDER_WORDS.has(fold(w)) && !REGION_WORDS.has(fold(w))) : words;
  return {
    gender: !region && says(GENDER_WORDS) ? undefined : gender,
    region,
    text: style.join(' · ') || undefined,
    rate: voice.speakingRate?.[language] || undefined,
  };
}

export type GenderFilter = 'all' | 'female' | 'male';

/** Voices whose label, id or description contains the query (accents do not matter), of the chosen gender. */
export function filterVoices(voices: TtsVoice[], query: string, gender: GenderFilter): TtsVoice[] {
  const q = fold(query.trim());
  return voices.filter((v) => (gender === 'all' || v.gender === gender) && (!q || [voiceLabel(v), v.id, v.description].some((text) => fold(text).includes(q))));
}

const isOwn = (v: TtsVoice) => v.source === 'service' || v.source === 'bundle';

/** Whether the voice speaks the language; one without a list is taken to speak every language. */
export function speaks(voice: TtsVoice, language: string): boolean {
  return !voice.languages?.length || voice.languages.includes(language);
}

/**
 * The saved voice is not one the service offers for the language, so it cannot narrate. Nothing is claimed while
 * the voices are unknown: an empty list from a service that lists its own voices, or a failed read.
 */
export function voiceUnavailable(status: TtsStatus | null, voice: string, language: string): boolean {
  if (!status || !voice) return false;
  // Added voices are Studio's own and known whatever the service does; a service's own are known only from it.
  if (status.api === 'openai' ? Boolean(status.voicesError) : !status.reachable || status.voices.length === 0) return false;
  return !status.voices.some((v) => v.id === voice && speaks(v, language));
}

export interface VoiceGroup {
  /** Null when the service does not tell where its voices come from: one list without headings. */
  kind: 'own' | 'built-in' | 'other' | null;
  voices: TtsVoice[];
}

/** The author's own voices first, then the built-in ones; empty groups are left out. */
export function groupVoices(voices: TtsVoice[], language = ''): VoiceGroup[] {
  if (voices.length === 0) return [];
  if (voices.some((v) => v.source === 'added')) {
    // Added voices of every language are listed, so that each can be edited and removed.
    const added: VoiceGroup[] = [
      { kind: 'own', voices: voices.filter((v) => speaks(v, language)) },
      { kind: 'other', voices: voices.filter((v) => !speaks(v, language)) },
    ];
    return added.filter((g) => g.voices.length > 0);
  }
  if (!voices.some((v) => v.source)) return [{ kind: null, voices }];
  const groups: VoiceGroup[] = [
    { kind: 'own', voices: voices.filter(isOwn) },
    { kind: 'built-in', voices: voices.filter((v) => !isOwn(v)) },
  ];
  return groups.filter((g) => g.voices.length > 0);
}
