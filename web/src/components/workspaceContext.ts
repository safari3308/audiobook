import type { ChapterStat } from '../api/books';
import type { ApplySpellAllResult, SpellIssue } from '../api/spellcheck';
import type { ProofreadBatchProgress } from '../hooks/useProofread';
import type { ChapterChoice } from '../lib/chapterChoice';
import type { SpellFilter, SpellJumpTarget } from '../lib/spellcheck';
import type { ChapterNarration } from '../api/narration';
import type { MenuAction } from './Menu';

export interface SpellEditorActions {
  /** Handles single-issue Accept for the open Chapter (in-place in TipTap, or flushed backend apply for Fast View/title). */
  acceptIssue: (issue: SpellIssue, suggestion: string) => Promise<void>;
  /** Runs backend apply-all for the open Chapter (flushing unsaved draft and re-checking saved offsets first). */
  applyAll: (issues: readonly SpellIssue[]) => Promise<ApplySpellAllResult | null>;
}

export interface SpellcheckWorkspaceBridge {
  bookIssues: readonly SpellIssue[];
  ignored: ReadonlySet<string>;
  filter: SpellFilter;
  dictVersion: number;
  jumpTarget: SpellJumpTarget | null;
  clearJumpTarget: () => void;
  setChapterIssues: (chapterId: string, issues: SpellIssue[]) => void;
  ignoreIssue: (issue: SpellIssue) => void;
  removeIssueById: (id: string) => void;
  addBookWord: (word: string) => Promise<void>;
  addStudioWord: (word: string) => Promise<void>;
  applyChapterAll: (chapterId: string, base: string, issues: readonly SpellIssue[], opts?: { partial?: boolean }) => Promise<ApplySpellAllResult | null>;
  registerEditorActions: (chapterId: string, actions: SpellEditorActions | null) => void;
}

export interface ProofreadWorkspaceBridge {
  issues: readonly SpellIssue[];
  running: boolean;
  batch: ProofreadBatchProgress | null;
  unconfiguredHint: boolean;
  error: string;
  start: (opts?: { force?: boolean }) => Promise<boolean>;
  cancel: () => Promise<void>;
  dismiss: (issue: SpellIssue) => Promise<boolean>;
  refresh: (signal?: AbortSignal) => Promise<SpellIssue[]>;
  applyAcceptedIssue: (issue: SpellIssue, replacement: string) => void;
  removeIssueById: (id: string) => void;
  removeDictWord: (word: string) => void;
  clearHint: () => void;
}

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
  /** Spell Check coordination across BookPage, BottomPanel, and ChapterPage. */
  spellcheck?: SpellcheckWorkspaceBridge;
  /** Context Proofread (Spec 047) coordination for the open Chapter. */
  proofread?: ProofreadWorkspaceBridge;
}
