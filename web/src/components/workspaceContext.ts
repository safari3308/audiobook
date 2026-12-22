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
  isExcluded: (chapterId: string) => boolean;
  /** The Chapter's narration status; undefined while it is not known. */
  statusOf: (chapterId: string) => ChapterNarration | undefined;
  /** The name of the Narrator Voice to say in the Introduction; empty when it is not known. */
  voiceName: string;
  /** Why narration cannot start; empty when it can. The action bar holds the same text for `aria-describedby`. */
  blocked: string;
  /** Told while a paragraph is being edited: nothing may cut the text under it, and typed text is not left without a question. */
  onEditing: (open: boolean, typed: boolean) => void;
  narrate: (chapterIds: string[]) => void;
  /** The items of the open Chapter's menu. */
  chapterMenu: (chapterId: string) => MenuAction[];
}
