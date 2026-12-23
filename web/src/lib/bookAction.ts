import type { ChapterNarration, NarrationInfo } from '../api/narration';
import { remainingChapters } from '../api/narration';

/** What the Book action bar's one primary button does. */
export type BookAction = 'pause' | 'choose-voice' | 'resume' | 'narrate' | 'publish';

export interface BookStatus {
  action: BookAction;
  running: boolean;
  /** Chapters not excluded from narration. */
  included: number;
  /** Included Chapters whose audio is up to date. */
  narrated: number;
  /** Included Chapters without up-to-date audio, in Book order. */
  pending: string[];
  /** Included Chapters whose text or voice changed after their audio was made. */
  outdated: string[];
  /** Chapters a paused job still has to narrate. */
  remaining: string[];
  /** Resume is offered but other Chapters need audio too, so "Narrate remaining" is still worth offering. */
  narrateToo: boolean;
}

interface Input {
  chapters: { id: string; excluded: boolean }[];
  /** Null while it is not loaded. */
  narration: NarrationInfo | null;
  voice: string;
  /** The TTS service does not offer the voice, so another is needed before anything is narrated. */
  voiceUnavailable?: boolean;
}

/** Works out the progress numbers and the primary button of a Book. The first matching rule wins (spec 019 B). */
export function bookStatus({ chapters, narration, voice, voiceUnavailable = false }: Input): BookStatus {
  const states = new Map<string, ChapterNarration['state']>((narration?.chapters ?? []).map((c) => [c.id, c.state]));
  const included = chapters.filter((c) => !c.excluded);
  const ids = new Set(included.map((c) => c.id));
  const pending = included.filter((c) => states.get(c.id) !== 'ready').map((c) => c.id);
  const outdated = included.filter((c) => states.get(c.id) === 'stale').map((c) => c.id);
  const job = narration?.job ?? null;
  const running = job?.state === 'running';
  const remaining = remainingChapters(job).filter((id) => ids.has(id));
  const left = new Set(remaining);
  let action: BookAction = 'publish';
  if (running) action = 'pause';
  else if (!voice || (voiceUnavailable && (pending.length > 0 || remaining.length > 0))) action = 'choose-voice';
  else if (remaining.length > 0) action = 'resume';
  else if (pending.length > 0) action = 'narrate';
  return {
    action,
    running,
    included: included.length,
    narrated: included.length - pending.length,
    pending,
    outdated,
    remaining,
    narrateToo: action === 'resume' && pending.some((id) => !left.has(id)),
  };
}
