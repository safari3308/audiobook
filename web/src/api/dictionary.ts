import { SignInRequiredError } from './library';

export interface Meaning {
  partOfSpeech: string;
  definitions: string[];
  example?: string;
}

export interface Entry {
  word: string;
  lang: 'en' | 'vi';
  source: string;
  phonetic?: string;
  meanings: Meaning[];
}

export type LookupResult =
  | { kind: 'found'; entry: Entry }
  | { kind: 'none' }
  | { kind: 'busy' }
  | { kind: 'unavailable' }
  | { kind: 'offline' };

/** Looks a word up through Hosting. Never throws except for a signed-out Listener. */
export async function lookupWord(lang: 'en' | 'vi', word: string, signal?: AbortSignal): Promise<LookupResult> {
  let res: Response;
  try {
    res = await fetch(`/api/dictionary?lang=${lang}&word=${encodeURIComponent(word)}`, { signal });
  } catch (e) {
    if (e instanceof DOMException && e.name === 'AbortError') throw e;
    return { kind: 'offline' };
  }
  if (res.status === 401) throw new SignInRequiredError('Sign in to look up words.');
  if (res.status === 404) return { kind: 'none' };
  if (res.status === 429) return { kind: 'busy' };
  if (!res.ok) return { kind: res.status === 400 ? 'none' : 'unavailable' };
  try {
    const body = (await res.json()) as { entry?: Entry };
    return body.entry ? { kind: 'found', entry: body.entry } : { kind: 'unavailable' };
  } catch (e) {
    if (e instanceof DOMException && e.name === 'AbortError') throw e;
    return { kind: 'offline' };
  }
}
