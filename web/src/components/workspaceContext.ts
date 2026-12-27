import type { ChapterStat } from '../api/books';
import type { ChapterChoice } from '../lib/chapterChoice';
import type { ChapterNarration } from '../api/narration';
import type { MenuAction } from './Menu';

/** What the Book workspace gives the page in its Chapter column. */
export interface WorkspaceContext {
  /** Reloads the Book (its Chapter list) and the narration state after the page changed something. */
  reload: () => void;
  /** Makes the Chapter's editor tab permanent; called after the first edit. */
  pinChapter: (chapterId: string) => void;
  /** Changes when something outside the page changed Chapter texts (a merge, a split, an undo): load them again. */
  revision: number;
  /** Told after the page changed the structure: Chapters were split, merged or removed. */
  structureChanged: () => void;
  /** The Chapter before this one, or ''. */
  previousOf: (chapterId: string) => string;
  /** The Chapter after this one, or ''. */
  nextOf: (chapterId: string) => string;
  /** Adds the next Chapter to this one, both saved first. Throws when the server refuses. */
  mergeNext: (chapterId: string) => Promise<boolean>;
  choiceOf: (chapterId: string) => ChapterChoice;
  /** The Chapters as the sidebar has them, choices included. */
  chapters: ChapterStat[];
  /** The Chapter's narration status; undefined while it is not known. */
  statusOf: (chapterId: string) => ChapterNarration | undefined;
  /** The name of the Narrator Voice to say in the Introduction; empty when it is not known. */
  voiceName: string;
  /** Why narration cannot start; empty when it can. The action bar holds the same text for `aria-describedby`. */
  blocked: string;
  narrate: (chapterIds: string[]) => void;
  /** The items of the open Chapter's menu. */
  chapterMenu: (chapterId: string) => MenuAction[];
}
