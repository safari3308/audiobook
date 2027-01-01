import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type RefObject } from 'react';
import { Link, useLocation, useNavigate, useOutletContext, useParams } from 'react-router-dom';
import { useOnRevision } from '../hooks/useOnRevision';
import { Plural, Trans, useLingui } from '@lingui/react/macro';
import { ApiError, booksApi, type OpenChapter } from '../api/books';
import { spellcheckApi, type ApplySpellAllResult, type SpellIssue } from '../api/spellcheck';
import { ChapterPlayer } from '../components/ChapterPlayer';
import { ChapterToolbar } from '../components/ChapterToolbar';
import { ConfirmDialog } from '../components/ConfirmDialog';
import { FastChapterView, type FastSpellJump } from '../components/editor/FastChapterView';
import { TextEditor, type Cursor, type EditorHandle } from '../components/editor/TextEditor';
import { TitleLine, type TitleHandle } from '../components/editor/TitleLine';
import { VersionsView } from '../components/editor/VersionsView';
import { FindRow } from '../components/FindRow';
import type { MenuAction } from '../components/Menu';
import { SpellIssuePopover } from '../components/SpellIssuePopover';
import type { WorkspaceContext } from '../components/workspaceContext';
import { useChapterDraft, useFrozen, useSaverState } from '../hooks/useChapterDraft';
import { useChapterFind } from '../hooks/useChapterFind';
import { SPELLCHECK_DEBOUNCE_MS } from '../hooks/useSpellcheck';
import { findMatches, paragraphText } from '../lib/chapterSearch';
import { blockOf, clean, draftKey, draftOf, savedIndex, type Block, type Draft } from '../lib/editorText';
import { FAST_VIEW_MIN_CHARS, FAST_VIEW_MIN_PARAGRAPHS, chapterMetrics, isLargeChapter } from '../lib/fastView';
import { hasAudio } from '../lib/narrationState';
import { modifierName } from '../lib/platform';
import { isFrozen, markOf, removeChapter, type Saver } from '../lib/saver';
import { filterCommands, type CommandId, type CommandItem } from '../lib/slashCommands';
import { filterSpellIssues, withoutDictWord } from '../lib/spellcheck';

/** What the page was opened for. */
interface Arrival {
  notice?: string;
  arrived?: boolean;
  /** Opened by a split at the cursor. */
  split?: boolean;
  versions?: boolean;
}

/** Keyed by chapter so navigating between chapters never shows or edits the previous one's state. */
export function ChapterPage() {
  const { id = '', cid = '' } = useParams();
  return <Chapter key={`${id}/${cid}`} id={id} cid={cid} />;
}

function Chapter({ id, cid }: { id: string; cid: string }) {
  const { saver, generation, error, reload, show } = useChapterDraft(id, cid);
  const { revision } = useOutletContext<WorkspaceContext>();
  /** Whether the keyboard was in the page when its text was replaced. */
  const hadFocus = useRef(false);
  /** Why an action was refused, for the page that shows the text loaded after that. */
  const refused = useRef('');
  /** A Version was put back: the list of Versions is on its way out. */
  const [restoring, setRestoring] = useState(false);
  // A merge, a split or an undo from the list changed Chapter texts: show the new one.
  useOnRevision(revision, reload);

  const failed = error ? (
    <div role="alert" className="flex shrink-0 flex-wrap items-center gap-3 px-6 py-3 text-error">
      <p>{error === 'not found' ? <Trans>This chapter no longer exists.</Trans> : <Trans>The chapter could not be loaded: {error}</Trans>}</p>
      {error === 'not found' ? null : (
        <button type="button" onClick={reload} className="min-h-8 rounded-lg bg-surface-high px-3 text-sm text-primary hover:bg-surface-highest">
          <Trans>Try again</Trans>
        </button>
      )}
    </div>
  ) : null;
  if (!saver) {
    return (
      failed ?? (
        <p role="status" className="p-6 text-on-surface-variant">
          <Trans>Loading…</Trans>
        </p>
      )
    );
  }
  // A later load that fails leaves the text on the page, with the reason above it.
  return (
    <div className="flex h-full min-h-0 flex-col">
      {failed}
      <div className="min-h-0 flex-1">
        <ChapterView
          key={generation}
          id={id}
          cid={cid}
          saver={saver}
          reload={reload}
          show={show}
          hadFocus={hadFocus}
          refused={refused}
          restoring={restoring}
          setRestoring={setRestoring}
        />
      </div>
    </div>
  );
}

interface ViewProps {
  id: string;
  cid: string;
  saver: Saver;
  reload: () => void;
  show: (chapter: OpenChapter, givenUp?: boolean, mark?: number) => void;
  hadFocus: RefObject<boolean>;
  refused: RefObject<string>;
  restoring: boolean;
  setRestoring: (on: boolean) => void;
}

function ChapterView({ id, cid, saver, reload, show, hadFocus, refused, restoring, setRestoring }: ViewProps) {
  const { t } = useLingui();
  const workspace = useOutletContext<WorkspaceContext>();
  const navigate = useNavigate();
  const location = useLocation();
  const arrival = (location.state as Arrival | null) ?? {};
  const snapshot = useSaverState(saver);
  const data = saver.chapter;
  const [draft, setDraft] = useState<Draft>(() => saver.draft);
  // Said again by the page made for the text that was loaded after a refusal.
  const [carried] = useState(() => refused.current);
  const [error, setError] = useState(() => (arrival.versions ? '' : carried));
  useEffect(() => {
    refused.current = '';
  }, [refused]);
  const [busy, setBusy] = useState(false);
  const [confirm, setConfirm] = useState<'split-all' | 'details' | 'merge' | null>(null);
  const [choosing, setChoosing] = useState(false);
  const [preferFast, setPreferFast] = useState(() => isLargeChapter(saver.draft.paragraphs));
  const [switchingBack, setSwitchingBack] = useState(false);
  const frozen = useFrozen(id, cid);
  /** False once the page shows something else: a finished action then moves nothing. */
  const alive = useRef(true);
  useEffect(() => {
    alive.current = true;
    return () => {
      alive.current = false;
    };
  }, []);
  const editor = useRef<EditorHandle>(null);
  const title = useRef<TitleHandle>(null);
  const column = useRef<HTMLDivElement>(null);
  const root = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const view = root.current;
    if (hadFocus.current) column.current?.focus({ preventScroll: true });
    hadFocus.current = false;
    return () => {
      hadFocus.current ||= view?.contains(document.activeElement) ?? false;
    };
  }, [hadFocus]);
  /** Opened by a split whose first paragraph was too long for a title: a title typed now is read aloud. */
  const readAloudOnType = useRef(Boolean(arrival.split) && !data.headingTitle);

  const change = useCallback(
    (patch: Partial<Draft>) => {
      // A Chapter being removed takes no change, however it is made.
      if (isFrozen(id, cid)) return;
      const next = { ...saver.draft, ...patch };
      saver.edit(next);
      setDraft(next);
    },
    [saver, id, cid]
  );

  useEffect(() => {
    saver.composing = () => editor.current?.composing() ?? false;
    return () => {
      saver.composing = () => false;
      // Opening something else saves at once.
      void saver.flush();
    };
  }, [saver]);

  const { pinChapter } = workspace;
  const touched = snapshot.touched;
  useEffect(() => {
    if (touched) pinChapter(cid);
  }, [touched, pinChapter, cid]);

  // Leaving the Versions gives the keyboard back to the page.
  const versions = Boolean(arrival.versions);
  useEffect(() => {
    if (!versions && restoring) setRestoring(false);
  }, [versions, restoring, setRestoring]);
  const showedVersions = useRef(versions);
  useEffect(() => {
    if (showedVersions.current && !versions) column.current?.focus({ preventScroll: true });
    showedVersions.current = versions;
  }, [versions]);

  // Arriving from a split or from the list of Versions, the keyboard is in the page.
  const arrived = arrival.arrived;
  const startsAtTitle = readAloudOnType;
  useEffect(() => {
    if (!arrived) return;
    if (startsAtTitle.current) title.current?.focus(true);
    else if (editor.current) editor.current.focus('start');
    else column.current?.focus({ preventScroll: true });
  }, [arrived, startsAtTitle]);

  // What the split said about this arrival holds once: after a reload of the browser it must not count again.
  const { pathname } = location;
  useEffect(() => {
    if (!arrival.split && !arrival.arrived) return;
    void navigate(pathname, { replace: true, state: { notice: arrival.notice, versions: arrival.versions } satisfies Arrival });
  }, [arrival.split, arrival.arrived, arrival.notice, arrival.versions, navigate, pathname]);

  const metrics = useMemo(() => chapterMetrics(draft.paragraphs), [draft.paragraphs]);
  const large = metrics.paragraphs >= FAST_VIEW_MIN_PARAGRAPHS || metrics.characters >= FAST_VIEW_MIN_CHARS;
  const fastView = large && preferFast;

  // The find row searches the text as it would be saved: a read-aloud title is its first paragraph.
  const lead = draft.readAloud ? 1 : 0;
  const all: Block[] = useMemo(() => (draft.readAloud ? [{ kind: 'heading', text: draft.title }, ...draft.paragraphs] : draft.paragraphs), [draft]);
  const texts = useMemo(() => all.map((b) => b.text), [all]);
  const find = useChapterFind(id, texts, !arrival.versions, fastView ? 150 : 0);

  // Live debounced Spell Check (TipTap only; Fast View skips mounting TipTap and live background checks).
  const spell = workspace.spellcheck;
  const proofread = workspace.proofread;
  const proofreadIssues = proofread?.issues;
  const proofreadRefresh = proofread?.refresh;
  const proofreadApplyAccepted = proofread?.applyAcceptedIssue;
  const proofreadRemoveDictWord = proofread?.removeDictWord;
  const spellDictVersion = spell?.dictVersion ?? 0;
  const spellJumpTarget = spell?.jumpTarget;
  const spellSetChapterIssues = spell?.setChapterIssues;
  const spellClearJump = spell?.clearJumpTarget;
  const spellRegisterActions = spell?.registerEditorActions;
  const spellApplyChapterAll = spell?.applyChapterAll;
  const [liveSpellIssues, setLiveSpellIssues] = useState<SpellIssue[]>([]);
  const [spellPopover, setSpellPopover] = useState<{ issue: SpellIssue; rect: { left: number; top: number; bottom: number } } | null>(null);
  const [fastSpellJump, setFastSpellJump] = useState<FastSpellJump | null>(null);
  const [activeSpellId, setActiveSpellId] = useState<string | null>(null);
  const spellTimer = useRef<number | undefined>(undefined);
  const spellAbort = useRef<AbortController | null>(null);
  const textsRef = useRef(texts);
  useEffect(() => {
    textsRef.current = texts;
  }, [texts]);
  // Track content signature so metadata/object identity changes alone don't re-trigger network calls.
  const textSig = useMemo(() => texts.join('\u0000'), [texts]);

  useEffect(() => {
    setSpellPopover(null);
  }, [textSig]);

  // Refresh proofread cache whenever auto-save advances the Chapter version so stale paragraph hashes drop.
  const savedVersion = saver.chapter.version;
  const prevSavedVersion = useRef(savedVersion);
  useEffect(() => {
    if (savedVersion === prevSavedVersion.current) return;
    prevSavedVersion.current = savedVersion;
    if (proofreadRefresh) void proofreadRefresh();
  }, [savedVersion, proofreadRefresh]);

  useEffect(() => {
    if (!spellSetChapterIssues || fastView || arrival.versions) return;
    window.clearTimeout(spellTimer.current);
    spellAbort.current?.abort();
    const ctrl = new AbortController();
    spellAbort.current = ctrl;
    spellTimer.current = window.setTimeout(() => {
      void spellcheckApi
        .checkChapter(id, cid, textsRef.current, ctrl.signal)
        .then((res) => {
          if (!alive.current || ctrl.signal.aborted) return;
          setLiveSpellIssues(res.issues);
          spellSetChapterIssues(cid, res.issues);
        })
        .catch(() => {
          // Live spell check fails silently (e.g. offline, transient error, or unmocked test route).
        });
    }, SPELLCHECK_DEBOUNCE_MS);
    return () => {
      window.clearTimeout(spellTimer.current);
      ctrl.abort();
    };
  }, [id, cid, textSig, spellDictVersion, fastView, arrival.versions, spellSetChapterIssues]);

  const visibleSpellIssues = useMemo(() => {
    const ignored = spell?.ignored;
    // Guard against stale LLM offsets while typing before auto-save refreshes paragraph hashes.
    const validProofread = proofreadIssues
      ? proofreadIssues.filter((issue) => {
          const text = texts[issue.paragraphIndex];
          return text !== undefined && text.slice(issue.start, issue.end) === issue.original;
        })
      : [];
    const merged = validProofread.length > 0 ? [...liveSpellIssues, ...validProofread] : liveSpellIssues;
    return ignored ? merged.filter((i) => !ignored.has(i.id)) : merged;
  }, [liveSpellIssues, proofreadIssues, texts, spell?.ignored]);

  // Apply jump requests from the Spell Check bottom panel (works in both TipTap and Fast View).
  const handledJumpNonce = useRef(0);
  useEffect(() => {
    if (!spellJumpTarget || spellJumpTarget.chapterId !== cid || handledJumpNonce.current === spellJumpTarget.nonce) return;
    handledJumpNonce.current = spellJumpTarget.nonce;
    setActiveSpellId(spellJumpTarget.issueId);
    if (draft.readAloud && spellJumpTarget.paragraphIndex === 0) {
      title.current?.focus();
    } else if (fastView) {
      setFastSpellJump({
        blockIndex: spellJumpTarget.paragraphIndex - lead,
        start: spellJumpTarget.start,
        end: spellJumpTarget.end,
        nonce: spellJumpTarget.nonce,
      });
    } else {
      editor.current?.scrollToBlock(spellJumpTarget.paragraphIndex, lead);
    }
    spellClearJump?.();
  }, [spellJumpTarget, cid, draft.readAloud, fastView, lead, spellClearJump]);

  const spellIgnored = spell?.ignored;
  const spellFilter = spell?.filter ?? 'all';
  const spellRemoveIssueById = spell?.removeIssueById;

  const acceptSpellInPlace = useCallback(
    (issue: SpellIssue, suggestion: string) => {
      if (fastView || !editor.current || isFrozen(id, cid)) return false;
      const ok = editor.current.replaceSpellSpan(issue.paragraphIndex, issue.start, issue.end, issue.original, suggestion, lead);
      if (ok) {
        if (issue.source === 'llm') proofreadApplyAccepted?.(issue, suggestion);
        else {
          setLiveSpellIssues((prev) => prev.filter((i) => i.id !== issue.id));
          spellRemoveIssueById?.(issue.id);
        }
      }
      setSpellPopover((p) => (p?.issue.id === issue.id ? null : p));
      setActiveSpellId((cur) => (cur === issue.id ? null : cur));
      return ok;
    },
    [fastView, id, cid, lead, spellRemoveIssueById, proofreadApplyAccepted]
  );

  const acceptSpellIssueFromPanel = useCallback(
    async (issue: SpellIssue, suggestion: string): Promise<void> => {
      if (isFrozen(id, cid)) return;
      const isReadAloudTitle = draft.readAloud && issue.paragraphIndex === 0;
      if (!fastView && !isReadAloudTitle) {
        if (acceptSpellInPlace(issue, suggestion)) return;
        // A stale span after an in-place edit must NOT fall through to an unflushed backend write.
        // Re-check the live draft instead so offsets stay aligned with what the author sees.
        try {
          const [fresh] = await Promise.all([
            spellcheckApi.checkChapter(id, cid, textsRef.current),
            issue.source === 'llm' && proofreadRefresh ? proofreadRefresh() : Promise.resolve([] as SpellIssue[]),
          ]);
          if (!alive.current) return;
          setLiveSpellIssues(fresh.issues);
          spellSetChapterIssues?.(cid, fresh.issues);
        } catch {
          // Leave draft untouched on transient check failure.
        }
        return;
      }
      if (!spellApplyChapterAll) return;
      if (!(await saver.flush())) {
        setError(t`Not saved yet, so nothing was done. Try again once the text is saved.`);
        return;
      }
      const mark = markOf(id, cid);
      const result = await spellApplyChapterAll(cid, saver.chapter.version, [issue], { partial: true });
      if (result && alive.current) {
        setSpellPopover(null);
        setActiveSpellId(null);
        if (issue.source === 'llm') void proofreadRefresh?.();
        show(result.chapter, false, mark);
      }
    },
    [id, cid, draft.readAloud, fastView, acceptSpellInPlace, spellSetChapterIssues, spellApplyChapterAll, proofreadRefresh, saver, show, t]
  );

  const applyAllSpellInOpenChapter = useCallback(
    async (issuesToApply: readonly SpellIssue[]): Promise<ApplySpellAllResult | null> => {
      if (!spellApplyChapterAll || isFrozen(id, cid)) return null;
      const versionBefore = saver.chapter.version;
      if (!(await saver.flush())) {
        setError(t`Not saved yet, so nothing was done. Try again once the text is saved.`);
        return null;
      }
      // Re-check the saved Chapter when flush saved edits OR when the live draft differs from the saved
      // paragraphs (e.g. empty paragraphs or uncleaned spaces dropped by draftKey/filled without bumping version).
      const savedTexts = saver.chapter.paragraphs.map(paragraphText);
      const draftTexts = textsRef.current;
      const draftDiffers =
        draftTexts.length !== savedTexts.length || draftTexts.some((txt, idx) => txt !== savedTexts[idx]);
      let targetIssues: readonly SpellIssue[] = issuesToApply;
      if (saver.chapter.version !== versionBefore || draftDiffers) {
        try {
          const [fresh, freshLlm] = await Promise.all([
            spellcheckApi.checkChapter(id, cid),
            proofreadRefresh ? proofreadRefresh() : Promise.resolve([] as SpellIssue[]),
          ]);
          if (!alive.current) return null;
          const ignored = spellIgnored ?? new Set<string>();
          targetIssues = filterSpellIssues([...fresh.issues, ...freshLlm], spellFilter, ignored);
          if (targetIssues.length === 0) {
            setLiveSpellIssues(fresh.issues);
            spellSetChapterIssues?.(cid, fresh.issues);
            return null;
          }
        } catch (err) {
          if (alive.current) setError(err instanceof Error ? err.message : String(err));
          return null;
        }
      }
      const mark = markOf(id, cid);
      const result = await spellApplyChapterAll(cid, saver.chapter.version, targetIssues);
      if (result && alive.current) {
        setLiveSpellIssues([]);
        setSpellPopover(null);
        setActiveSpellId(null);
        void proofreadRefresh?.();
        show(result.chapter, false, mark);
      }
      return result;
    },
    [spellApplyChapterAll, id, cid, saver, show, t, spellIgnored, spellFilter, spellSetChapterIssues, proofreadRefresh]
  );

  useEffect(() => {
    if (!spellRegisterActions) return;
    spellRegisterActions(cid, {
      acceptIssue: acceptSpellIssueFromPanel,
      applyAll: applyAllSpellInOpenChapter,
    });
    return () => spellRegisterActions(cid, null);
  }, [spellRegisterActions, cid, acceptSpellIssueFromPanel, applyAllSpellInOpenChapter]);

  const handleSpellIssueClick = useCallback((issue: SpellIssue, rect: DOMRect) => {
    setActiveSpellId(issue.id);
    setSpellPopover({ issue, rect: { left: rect.left, top: rect.top, bottom: rect.bottom } });
  }, []);
  const introduction = data.kind === 'introduction';
  // A match can start a new Chapter when some text is before it. Looked for once: this runs on every key.
  const first = find.matches.length > 0 ? all.findIndex((b) => clean(b.text) !== '') : -1;
  const splittable = introduction || first < 0 ? 0 : find.matches.filter((i) => i > first).length;
  const firstParagraph = useMemo(() => draft.paragraphs.findIndex((b) => clean(b.text) !== ''), [draft.paragraphs]);
  const canSplitAt = useCallback(
    (index: number) => {
      if (introduction || busy || frozen) return false;
      const block = draft.paragraphs[index];
      if (!block || block.kind === 'break' || clean(block.text) === '') return false;
      if (draft.readAloud) return clean(draft.title) !== '';
      return firstParagraph >= 0 && index > firstParagraph;
    },
    [introduction, busy, frozen, draft.paragraphs, draft.readAloud, draft.title, firstParagraph]
  );

  // Versions are compared with the text as saved, which they are opened after.
  const present = useMemo(() => data.paragraphs.map(blockOf), [data]);

  const status = workspace.statusOf(cid);
  const audio = hasAudio(status);
  const choice = workspace.choiceOf(cid);

  /** Saves what was typed before something that needs it; false when it could not be saved. */
  async function saved() {
    if (await saver.flush()) return true;
    setError(t`Not saved yet, so nothing was done. Try again once the text is saved.`);
    return false;
  }

  /** Runs a change of the structure on the saved text. */
  async function run(action: () => Promise<void>) {
    if (busy || isFrozen(id, cid)) return;
    setBusy(true);
    setError('');
    try {
      if (await saved()) await action();
    } catch (err) {
      failed(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  }

  /**
   * An action the server did not take, or did not answer: its text may not be the one on the page, so it is
   * loaded, unless the page has text of its own.
   */
  function failed(message: string) {
    setError(message);
    if (saver.dirty()) return;
    refused.current = message;
    reload();
  }

  const splitHere = (at: Cursor) => {
    // The place and its text are of this moment; typing may go on while the text is saved.
    const blocks = editor.current ? editor.current.blocks() : saver.draft.paragraphs;
    const before = draftKey(saver.draft);
    return run(async () => {
      if (draftKey(saver.draft) !== before) {
        setError(t`The text changed while it was saved, so nothing was split. Try again.`);
        return;
      }
      // On an empty line the new Chapter starts with the next paragraph.
      let index = at.index;
      while (index < blocks.length - 1 && clean(blocks[index].text) === '') index++;
      const made = await booksApi.splitAt(id, cid, {
        base: saver.chapter.version,
        paragraph: savedIndex(blocks, index, saver.draft.readAloud),
        text: blocks[index].text,
        before: index === at.index ? at.before : '',
      });
      workspace.structureChanged();
      // Text typed meanwhile stays in view, where the author is asked which text to keep.
      if (alive.current && !saver.dirty()) navigate(`/books/${id}/chapters/${made.id}`, { state: { arrived: true, split: true } satisfies Arrival });
    });
  };

  const splitAtBlock = (index: number) => {
    const block = saver.draft.paragraphs[index];
    if (!block) return;
    void splitHere({
      index,
      text: block.text,
      before: '',
      atStart: !saver.draft.readAloud && index <= firstParagraph,
      atEnd: false,
    });
  };

  async function switchBackToFastView() {
    if (switchingBack) return;
    setSwitchingBack(true);
    setError('');
    try {
      if ((await saved()) && alive.current) setPreferFast(true);
    } finally {
      if (alive.current) setSwitchingBack(false);
    }
  }

  const splitAll = () =>
    run(async () => {
      if (find.pending) return;
      const paragraphs = saver.chapter.paragraphs.map(paragraphText);
      // The first paragraph with words is where the chapter already starts; a scene break before it has none.
      const first = paragraphs.findIndex((text) => text !== '');
      const cuts = findMatches(paragraphs, find.re).filter((i) => i > first);
      if (cuts.length === 0) return;
      const { created, skipped } = await booksApi.splitMany(id, cid, cuts);
      if (created.length === 0) return;
      workspace.structureChanged();
      const notice = skipped > 0 ? t`Created ${created.length} chapters, skipped ${skipped}.` : t`Created ${created.length} chapters.`;
      if (alive.current && !saver.dirty()) navigate(`/books/${id}/chapters/${created[0].id}`, { state: { notice, arrived: true } satisfies Arrival });
    });

  const mergeNext = () =>
    run(async () => {
      await workspace.mergeNext(cid);
    });

  const undoSplit = () =>
    run(async () => {
      // The list of Chapters may not have this one yet, so the Chapter itself says where its text came from.
      const head = data.splitFrom || workspace.previousOf(cid);
      // This Chapter goes, and its text returns to the one before.
      if (!(await removeChapter(id, cid, saved, () => booksApi.undoSplitAt(id, cid)))) return;
      workspace.structureChanged();
      if (alive.current) navigate(head ? `/books/${id}/chapters/${head}` : `/books/${id}`, { state: { arrived: true } satisfies Arrival });
    });

  /** Makes the Introduction follow the Book details again, which replaces its title and text. */
  async function writeFromDetails() {
    setConfirm(null);
    // The button that asked goes away with the hand-written text.
    column.current?.focus({ preventScroll: true });
    await run(async () => {
      await booksApi.addIntroduction(id, workspace.voiceName);
      workspace.reload();
      reload();
    });
  }

  async function restore(n: number): Promise<string> {
    if (isFrozen(id, cid)) return '';
    if (!(await saver.flush())) return t`Not saved yet, so nothing was done. Try again once the text is saved.`;
    let restored: OpenChapter;
    const mark = markOf(id, cid);
    try {
      restored = await booksApi.restoreVersion(id, cid, n, saver.chapter.version);
    } catch (err) {
      const message = err instanceof Error ? err.message : String(err);
      if (saver.dirty() || !alive.current) return message;
      // The text may not be the one on the page, so it is loaded: the list of Versions then says why it is new.
      if (err instanceof ApiError && err.status === 409) refused.current = message;
      reload();
      return message;
    }
    // The Versions, which have the keyboard, go away with the old text.
    hadFocus.current = true;
    workspace.reload();
    if (alive.current) {
      setRestoring(true);
      show(restored, false, mark);
      closeVersions();
    }
    return '';
  }

  /** The list of Versions has its own entry in the browser's history, so Back closes it. */
  function closeVersions() {
    // Opened directly there is no entry to go back to, and Back would leave the Studio.
    if ((window.history.state as { idx?: number } | null)?.idx === 0) void navigate(pathname, { replace: true, state: null });
    else void navigate(-1);
  }

  /** In a conflict: the other text replaces the one on the page, once that one is kept as a Version. */
  async function takeOther() {
    if (choosing) return;
    setChoosing(true);
    setError('');
    try {
      const other = await saver.useOther();
      if (other && alive.current) {
        show(other, true);
        workspace.reload();
      } else if (!other) setError(t`More was typed meanwhile, so choose again.`);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
    if (alive.current) setChoosing(false);
  }

  const itemsAt = (at: Cursor, kind: Block['kind'] | undefined): CommandItem[] => {
    // A title that is read aloud is text before the first paragraph.
    const ends = at.atStart && !saver.draft.readAloud ? t`Not at the very start of the chapter` : at.atEnd ? t`Not at the very end of the chapter` : undefined;
    const next = workspace.nextOf(cid);
    const items: CommandItem[] = [
      { id: 'split-chapter', label: t`Split chapter`, reason: ends },
      { id: 'merge-next', label: t`Merge with next chapter`, reason: next ? undefined : t`This is the last chapter` },
      { id: 'heading', label: t`Heading` },
      { id: 'text', label: t`Text` },
      { id: 'quote', label: t`Quote` },
      { id: 'scene-break', label: t`Scene break` },
      // The Chapter's own command, offered when typing "/", not for one paragraph.
      ...(kind ? [] : [{ id: 'reflow' as const, label: t`Reflow long paragraphs…`, reason: chapterAction('reflow')?.reason }]),
    ];
    // The Introduction is never split or merged; a paragraph is offered only the other kinds, a scene break none.
    const hidden = new Set<CommandId>(introduction ? ['split-chapter', 'merge-next', 'reflow'] : []);
    if (kind === 'break') return [];
    if (kind) hidden.add(kind);
    return items.filter((item) => !hidden.has(item.id));
  };
  const kindAt = (index: number) => editor.current?.blocks()[index]?.kind;

  function command(commandId: CommandId, at: Cursor) {
    if (isFrozen(id, cid)) return;
    if (commandId === 'heading' || commandId === 'text' || commandId === 'quote') editor.current?.setKind(at.index, commandId);
    else if (commandId === 'scene-break') editor.current?.sceneBreak(at.index);
    else if (commandId === 'merge-next') setConfirm('merge');
    else if (commandId === 'reflow') chapterAction('reflow')?.onSelect();
    else void splitHere(at);
  }

  const paragraphActions = (at: Cursor): MenuAction[] => [
    ...itemsAt(at, kindAt(at.index)).map((item) => ({ id: item.id, label: item.label, reason: item.reason, onSelect: () => command(item.id, at) })),
    { id: 'delete-paragraph', label: t`Delete paragraph`, separated: true, danger: true, onSelect: () => editor.current?.deleteBlock(at.index) },
  ];

  const chapterAction = (actionId: string) => workspace.chapterMenu(cid).find((a) => a.id === actionId);
  const saving = {
    saved: t`Saved`,
    saving: t`Saving…`,
    retrying: t`Not saved. Trying again.`,
    empty: t`Not saved`,
    conflict: t`Not saved`,
    refused: t`Not saved`,
    gone: t`Not saved`,
  }[snapshot.state];
  const note = 'mx-10 flex flex-wrap items-center gap-3 rounded-lg bg-surface-low px-3 py-2 text-sm';
  const noteButton = 'min-h-8 shrink-0 rounded-lg bg-surface-high px-3 text-primary hover:bg-surface-highest aria-disabled:opacity-50';

  return (
    <div ref={root} className="contents">
      {arrival.versions && !restoring ? (
        <div className="flex h-full min-h-0 flex-col">
          <VersionsView bookId={id} chapterId={cid} present={present} refused={carried} onRestore={restore} onClose={closeVersions} />
        </div>
      ) : null}
      {/* Stays in place behind the Versions, so the undo history is still there. */}
      <div className={arrival.versions && !restoring ? 'hidden' : 'flex h-full min-h-0 flex-col'}>
        <ChapterToolbar
          choice={choice}
          again={audio}
          blocked={workspace.blocked}
          onNarrate={() => workspace.narrate([cid])}
          findOpen={find.open}
          onFind={find.open ? find.close : find.show}
          findButton={find.button}
          menu={() => workspace.chapterMenu(cid)}
          shortcut={`${modifierName()}+F`}
          saving={saving}
          proofread={
            proofread
              ? {
                  running: proofread.running,
                  batch: proofread.batch,
                  onStart: () => void proofread.start(),
                  onCancel: () => void proofread.cancel(),
                }
              : undefined
          }
        />
        {proofread?.unconfiguredHint ? (
          <div role="status" className="flex shrink-0 items-center justify-between gap-3 border-b border-surface-high bg-surface-low px-4 py-2 text-xs text-on-surface-variant">
            <p>
              <Trans>
                Context Proofread needs an OpenAI-compatible LLM endpoint. Configure it in{' '}
                <Link to="/?settings=llm" className="font-medium text-primary underline hover:opacity-90">
                  Studio Settings
                </Link>
                .
              </Trans>
            </p>
            <button
              type="button"
              onClick={proofread.clearHint}
              className="shrink-0 rounded px-2 py-0.5 text-on-surface-variant hover:bg-surface-high hover:text-on-surface"
            >
              <Trans>Dismiss</Trans>
            </button>
          </div>
        ) : null}
        {find.open ? (
          <FindRow
            pattern={find.pattern}
            onPattern={find.setPattern}
            patternError={find.error}
            matchCount={find.matches.length}
            current={find.current}
            onStep={find.step}
            splittable={splittable}
            pending={find.pending}
            busy={busy || frozen || find.pending}
            onSplitAll={() => setConfirm('split-all')}
            onClose={find.close}
            input={find.input}
          />
        ) : null}
        {/* Focusable, so a click beside the text puts the focus in the column and Cmd/Ctrl+F finds in the Chapter. */}
        <div ref={column} tabIndex={-1} data-testid="chapter-text" className="min-h-0 flex-1 overflow-y-auto py-6 outline-none">
          <div className="mx-auto grid max-w-[800px] grid-cols-[minmax(0,1fr)] gap-3">
            {arrival.notice ? (
              <p role="status" className="px-10 text-sm text-on-surface-variant">
                {arrival.notice}
              </p>
            ) : null}
            {data.undoSplit && !snapshot.touched ? (
              <div role="status" className={note}>
                <Trans>New chapter created.</Trans>
                <button type="button" aria-disabled={busy} onClick={() => void undoSplit()} className={noteButton}>
                  <Trans>Undo</Trans>
                </button>
              </div>
            ) : null}
            {error ? (
              <p role="alert" className="px-10 text-error">
                {error}
              </p>
            ) : null}
            {snapshot.state === 'conflict' ? (
              <div role="alert" className={note}>
                <p className="min-w-0 flex-1">
                  <Trans>This chapter was changed somewhere else, so your text is not saved. The text you do not choose is kept as a version.</Trans>
                </p>
                <button type="button" aria-disabled={choosing} className={noteButton} onClick={() => void takeOther()}>
                  <Trans>Use the other text</Trans>
                </button>
                <button
                  type="button"
                  aria-disabled={choosing}
                  className={noteButton}
                  onClick={() => {
                    if (choosing) return;
                    column.current?.focus({ preventScroll: true });
                    saver.keepMine();
                  }}
                >
                  <Trans>Keep mine</Trans>
                </button>
              </div>
            ) : null}
            {snapshot.state === 'refused' || snapshot.state === 'gone' ? (
              <p role="alert" className={note}>
                {snapshot.state === 'gone' ? <Trans>This chapter no longer exists, so your text cannot be saved. Copy it before you leave.</Trans> : <Trans>Not saved: {snapshot.message}</Trans>}
              </p>
            ) : null}
            {snapshot.state === 'empty' ? (
              <div role="alert" className={note}>
                <p className="min-w-0 flex-1">
                  <Trans>A chapter with no text is not saved.</Trans>
                </p>
                {choice === 'leaveOut' ? null : (
                  <button
                    type="button"
                    className={noteButton}
                    onClick={() => {
                      column.current?.focus({ preventScroll: true });
                      chapterAction('choice-leaveOut')?.onSelect();
                    }}
                  >
                    <Trans>Leave out</Trans>
                  </button>
                )}
                <button type="button" aria-disabled={Boolean(chapterAction('delete')?.reason)} className={noteButton} onClick={() => !chapterAction('delete')?.reason && chapterAction('delete')?.onSelect()}>
                  <Trans>Delete Chapter</Trans>
                </button>
              </div>
            ) : null}
            {introduction ? (
              <div className="flex flex-wrap items-center gap-3 px-10 text-sm text-on-surface-variant">
                <p>
                  {data.edited ? (
                    <Trans>You edited this Introduction, so it no longer follows the Book details.</Trans>
                  ) : (
                    <Trans>Studio writes this Introduction from the Book details. Editing it stops that.</Trans>
                  )}
                </p>
                {data.edited ? (
                  <button type="button" aria-disabled={busy} onClick={() => !busy && setConfirm('details')} className={noteButton}>
                    <Trans>Use Book details</Trans>
                  </button>
                ) : null}
              </div>
            ) : null}
            {fastView ? (
              <div role="status" data-testid="fast-view-banner" className={`${note} items-start justify-between`}>
                <div className="min-w-0 flex-1 space-y-1">
                  <p className="font-medium text-on-surface">
                    <Trans>
                      Fast View is active for this large chapter (
                      <Plural value={metrics.paragraphs} one="# paragraph" other="# paragraphs" />,{' '}
                      <Plural value={metrics.characters} one="# character" other="# characters" />
                      ).
                    </Trans>
                  </p>
                  <p className="text-on-surface-variant">
                    <Trans>The full rich-text editor is skipped so the browser stays responsive. Editing a very large chapter in the full editor may be slow.</Trans>
                  </p>
                </div>
                <div className="flex shrink-0 flex-wrap items-center gap-2">
                  <button
                    type="button"
                    onClick={find.show}
                    className="min-h-8 rounded-lg bg-accent px-3 text-sm font-semibold text-on-primary hover:opacity-90"
                  >
                    <Trans>Search &amp; split</Trans>
                  </button>
                  <button type="button" onClick={() => setPreferFast(false)} className={noteButton}>
                    <Trans>Open full editor</Trans>
                  </button>
                </div>
              </div>
            ) : large ? (
              <div role="status" data-testid="full-editor-banner" className={note}>
                <p className="min-w-0 flex-1 text-on-surface-variant">
                  <Trans>
                    Full editor active on a large chapter (
                    <Plural value={metrics.paragraphs} one="# paragraph" other="# paragraphs" />,{' '}
                    <Plural value={metrics.characters} one="# character" other="# characters" />
                    ). Editing may be slow.
                  </Trans>
                </p>
                <button type="button" disabled={switchingBack} onClick={() => void switchBackToFastView()} className={noteButton}>
                  <Trans>Switch back to Fast View</Trans>
                </button>
              </div>
            ) : null}
            <TitleLine
              ref={title}
              value={draft.title}
              readAloud={draft.readAloud}
              current={find.active === 0 && lead === 1}
              reveal={find.reveal}
              readOnly={frozen}
              onChange={(value) => {
                // An emptied line is not saved, so it turns nothing on either.
                if (readAloudOnType.current && value.trim() !== '') {
                  readAloudOnType.current = false;
                  change({ title: value, readAloud: true });
                } else change({ title: value });
              }}
              onReadAloud={(on) => {
                readAloudOnType.current = false;
                if (on) {
                  // The line as it was left: the whole heading comes back, not the shortened title.
                  const heading = saver.heading;
                  change({ readAloud: true, title: heading && heading.line === draft.title ? heading.text : draft.title });
                  return;
                }
                // Turning it off keeps the title, which may be shorter than the heading it came from.
                const asSaved = saver.chapter.headingTitle && draft.title === draftOf(saver.chapter).title;
                const line = asSaved ? saver.chapter.title : draft.title;
                saver.heading = { text: draft.title, line };
                change({ readAloud: false, title: line });
              }}
              onLeave={() => {
                readAloudOnType.current = false;
                if (saver.draft.title.trim() === '') change({ title: saver.lastTitle() });
              }}
              onDown={() => editor.current?.focus('start')}
            />
            {fastView ? (
              <FastChapterView
                blocks={draft.paragraphs}
                scrollElement={column}
                find={{ re: find.re, active: find.active !== null && find.active >= lead ? find.active - lead : null }}
                reveal={find.reveal}
                canSplitAt={canSplitAt}
                onSplitAt={splitAtBlock}
                busy={busy}
                frozen={frozen}
                spellJump={fastSpellJump}
              />
            ) : (
              <TextEditor
                ref={editor}
                initial={draft.paragraphs}
                onChange={(paragraphs) => change({ paragraphs })}
                find={{ re: find.re, active: find.active !== null && find.active >= lead ? find.active - lead : null }}
                reveal={find.reveal}
                readOnly={frozen}
                commands={(query, at) => filterCommands(itemsAt(at, undefined), query)}
                onCommand={command}
                paragraphActions={paragraphActions}
                onUp={() => {
                  title.current?.focus();
                  return true;
                }}
                spellIssues={visibleSpellIssues}
                spellLead={lead}
                activeSpellId={activeSpellId}
                onSpellIssueClick={handleSpellIssueClick}
              />
            )}
          </div>
        </div>
        {status && audio ? <ChapterPlayer bookId={id} chapterId={cid} status={status} /> : null}
      </div>
      {spellPopover && spell && !fastView ? (
        <SpellIssuePopover
          issue={spellPopover.issue}
          anchorRect={spellPopover.rect}
          onAccept={(issue, suggestion) => {
            acceptSpellInPlace(issue, suggestion);
          }}
          onIgnore={(issue) => {
            spell.ignoreIssue(issue);
            setSpellPopover(null);
            setActiveSpellId((cur) => (cur === issue.id ? null : cur));
          }}
          onDismiss={
            proofread
              ? (issue) => {
                  void proofread.dismiss(issue);
                  setSpellPopover(null);
                  setActiveSpellId((cur) => (cur === issue.id ? null : cur));
                }
              : undefined
          }
          onAddBookWord={(word) => {
            void spell.addBookWord(word);
            setLiveSpellIssues((prev) => withoutDictWord(prev, word));
            proofreadRemoveDictWord?.(word);
            setSpellPopover(null);
            setActiveSpellId(null);
          }}
          onAddStudioWord={(word) => {
            void spell.addStudioWord(word);
            setLiveSpellIssues((prev) => withoutDictWord(prev, word));
            proofreadRemoveDictWord?.(word);
            setSpellPopover(null);
            setActiveSpellId(null);
          }}
          onClose={() => {
            setSpellPopover(null);
            setActiveSpellId(null);
          }}
        />
      ) : null}
      {confirm === 'details' ? (
        <ConfirmDialog title={t`Use the Book details?`} confirmLabel={t`Replace`} onCancel={() => setConfirm(null)} onConfirm={() => void writeFromDetails()}>
          <Trans>The title and the text of the Introduction are written again from the Book details. Your own text is kept as a version.</Trans>
        </ConfirmDialog>
      ) : null}
      {confirm === 'merge' ? (
        <ConfirmDialog
          title={t`Add the next chapter to this one?`}
          confirmLabel={t`Merge`}
          onCancel={() => setConfirm(null)}
          onConfirm={() => {
            setConfirm(null);
            void mergeNext();
          }}
        >
          <Trans>Its text moves to the end of this chapter. This cannot be undone.</Trans>
        </ConfirmDialog>
      ) : null}
      {confirm === 'split-all' ? (
        <ConfirmDialog
          title={t`Split this chapter?`}
          confirmLabel={t`Split`}
          onCancel={() => setConfirm(null)}
          onConfirm={() => {
            setConfirm(null);
            void splitAll();
          }}
        >
          <Trans>This creates up to {splittable} new chapters, each starting at a matching paragraph. Matching text becomes the chapter title.</Trans>
        </ConfirmDialog>
      ) : null}
    </div>
  );
}
