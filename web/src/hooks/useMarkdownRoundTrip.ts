import { useCallback, useEffect, useRef, useState } from 'react';
import { useLingui } from '@lingui/react/macro';
import { ApiError, booksApi, type MarkdownPreview, type OpenChapter } from '../api/books';
import { onSignedIn } from '../lib/session';

export const PREVIEW_DEBOUNCE_MS = 400;
export const COPY_NOTICE_MS = 3000;

export interface MarkdownTarget {
  chapterId: string;
  chapterTitle: string;
}

export interface MarkdownConflict {
  message: string;
  current?: OpenChapter;
}

export interface UseMarkdownRoundTripOptions {
  bookId: string;
  /** Flushes any dirty editor draft before copying or opening the dialog. Returns false when saving failed. */
  flushChapter: (chapterId: string) => Promise<boolean>;
  /** Called after Markdown is applied so the workspace and open Chapter reload. */
  onApplied: (chapter: OpenChapter) => void;
  /** Reports non-dialog errors (export or clipboard failures). */
  onError: (message: string) => void;
}

/** Manages Studio Markdown copy, dirty-draft flush, debounced/explicit preview, apply, and conflict recovery. */
export function useMarkdownRoundTrip({ bookId, flushChapter, onApplied, onError }: UseMarkdownRoundTripOptions) {
  const { t } = useLingui();
  const [copying, setCopying] = useState(false);
  const [copyNotice, setCopyNotice] = useState(false);
  const [opening, setOpening] = useState(false);
  const [dialog, setDialog] = useState<MarkdownTarget | null>(null);
  const [baseVersion, setBaseVersion] = useState('');
  const [markdown, setMarkdownState] = useState('');
  const [preview, setPreview] = useState<MarkdownPreview | null>(null);
  const [previewedMarkdown, setPreviewedMarkdown] = useState('');
  const [previewing, setPreviewing] = useState(false);
  const [showUnchanged, setShowUnchanged] = useState(false);
  const [applying, setApplying] = useState(false);
  const [error, setError] = useState('');
  const [sessionExpired, setSessionExpired] = useState(false);
  const [conflict, setConflict] = useState<MarkdownConflict | null>(null);

  const debounceRef = useRef<number | undefined>(undefined);
  const abortRef = useRef<AbortController | null>(null);
  const seqRef = useRef(0);
  const mountedRef = useRef(true);
  const dialogRef = useRef<MarkdownTarget | null>(null);
  const baseVersionRef = useRef('');
  const markdownRef = useRef('');
  const previewRef = useRef<MarkdownPreview | null>(null);
  const previewedMarkdownRef = useRef('');

  useEffect(() => {
    dialogRef.current = dialog;
  }, [dialog]);
  useEffect(() => {
    baseVersionRef.current = baseVersion;
  }, [baseVersion]);
  useEffect(() => {
    markdownRef.current = markdown;
  }, [markdown]);
  useEffect(() => {
    previewRef.current = preview;
  }, [preview]);
  useEffect(() => {
    previewedMarkdownRef.current = previewedMarkdown;
  }, [previewedMarkdown]);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
      window.clearTimeout(debounceRef.current);
      abortRef.current?.abort();
    };
  }, []);

  useEffect(() => {
    if (!copyNotice) return;
    const timer = window.setTimeout(() => setCopyNotice(false), COPY_NOTICE_MS);
    return () => window.clearTimeout(timer);
  }, [copyNotice]);

  const cancelPreview = useCallback(() => {
    window.clearTimeout(debounceRef.current);
    debounceRef.current = undefined;
    abortRef.current?.abort();
    abortRef.current = null;
    seqRef.current += 1;
    setPreviewing(false);
  }, []);

  const runPreview = useCallback(
    async (value: string, syncBase = false) => {
      const target = dialogRef.current;
      if (!target) return;
      if (value.trim() === '') {
        cancelPreview();
        setPreview(null);
        previewRef.current = null;
        setPreviewedMarkdown('');
        previewedMarkdownRef.current = '';
        setError('');
        setSessionExpired(false);
        return;
      }
      window.clearTimeout(debounceRef.current);
      debounceRef.current = undefined;
      abortRef.current?.abort();
      const controller = new AbortController();
      abortRef.current = controller;
      const seq = ++seqRef.current;
      setPreviewing(true);
      setError('');
      setSessionExpired(false);
      try {
        const res = await booksApi.previewChapterMarkdown(bookId, target.chapterId, value, controller.signal);
        if (!mountedRef.current || seq !== seqRef.current) return;
        setPreview(res);
        previewRef.current = res;
        setPreviewedMarkdown(value);
        previewedMarkdownRef.current = value;
        if (syncBase || !baseVersionRef.current) {
          setBaseVersion(res.version);
          baseVersionRef.current = res.version;
        }
      } catch (err) {
        if (controller.signal.aborted || !mountedRef.current || seq !== seqRef.current) return;
        setPreview(null);
        previewRef.current = null;
        setPreviewedMarkdown('');
        previewedMarkdownRef.current = '';
        if (err instanceof ApiError && err.status === 401) {
          setSessionExpired(true);
          setError(err.message);
        } else {
          setError(err instanceof Error ? err.message : String(err));
        }
      } finally {
        if (mountedRef.current && seq === seqRef.current) {
          setPreviewing(false);
        }
      }
    },
    [bookId, cancelPreview]
  );

  // When the session returns after a 401, clear the warning and re-run preview if it had failed.
  useEffect(() => {
    if (!sessionExpired) return;
    return onSignedIn(() => {
      if (!mountedRef.current) return;
      setSessionExpired(false);
      setError('');
      if (!previewRef.current && markdownRef.current.trim() !== '') {
        void runPreview(markdownRef.current);
      }
    });
  }, [sessionExpired, runPreview]);

  const copyMarkdown = useCallback(
    async (target: MarkdownTarget) => {
      if (copying) return;
      setCopying(true);
      setCopyNotice(false);
      onError('');
      try {
        if (!(await flushChapter(target.chapterId))) return;
        const { markdown: exported } = await booksApi.getChapterMarkdown(bookId, target.chapterId);
        await navigator.clipboard.writeText(exported);
        if (mountedRef.current) setCopyNotice(true);
      } catch (err) {
        const message = err instanceof Error ? err.message : String(err);
        if (mountedRef.current) onError(message || t`Could not copy Markdown.`);
      } finally {
        if (mountedRef.current) setCopying(false);
      }
    },
    [bookId, copying, flushChapter, onError, t]
  );

  const openReplace = useCallback(
    async (target: MarkdownTarget) => {
      if (opening) return;
      setOpening(true);
      onError('');
      try {
        if (!(await flushChapter(target.chapterId))) return;
        const { version } = await booksApi.getChapterMarkdown(bookId, target.chapterId);
        if (!mountedRef.current) return;
        cancelPreview();
        setBaseVersion(version);
        baseVersionRef.current = version;
        setMarkdownState('');
        markdownRef.current = '';
        setPreview(null);
        previewRef.current = null;
        setPreviewedMarkdown('');
        previewedMarkdownRef.current = '';
        setShowUnchanged(false);
        setError('');
        setSessionExpired(false);
        setConflict(null);
        setDialog(target);
        dialogRef.current = target;
      } catch (err) {
        if (mountedRef.current) onError(err instanceof Error ? err.message : String(err));
      } finally {
        if (mountedRef.current) setOpening(false);
      }
    },
    [bookId, cancelPreview, flushChapter, onError, opening]
  );

  const closeReplace = useCallback(() => {
    if (applying) return;
    cancelPreview();
    setDialog(null);
    dialogRef.current = null;
    setMarkdownState('');
    markdownRef.current = '';
    setPreview(null);
    previewRef.current = null;
    setPreviewedMarkdown('');
    previewedMarkdownRef.current = '';
    setError('');
    setSessionExpired(false);
    setConflict(null);
    setBaseVersion('');
    baseVersionRef.current = '';
    setShowUnchanged(false);
  }, [applying, cancelPreview]);

  const setMarkdown = useCallback(
    (value: string) => {
      setMarkdownState(value);
      markdownRef.current = value;
      setError('');
      setSessionExpired(false);
      cancelPreview();
      if (value.trim() === '') {
        setPreview(null);
        previewRef.current = null;
        setPreviewedMarkdown('');
        previewedMarkdownRef.current = '';
        return;
      }
      debounceRef.current = window.setTimeout(() => {
        void runPreview(value);
      }, PREVIEW_DEBOUNCE_MS);
    },
    [cancelPreview, runPreview]
  );

  const previewNow = useCallback(async () => {
    await runPreview(markdownRef.current);
  }, [runPreview]);

  const resolveConflict = useCallback(async () => {
    const latestVersion = conflict?.current?.version ?? '';
    setConflict(null);
    setError('');
    if (latestVersion) {
      setBaseVersion(latestVersion);
      baseVersionRef.current = latestVersion;
    }
    await runPreview(markdownRef.current, true);
  }, [conflict, runPreview]);

  const apply = useCallback(async (): Promise<boolean> => {
    const target = dialogRef.current;
    const currentPreview = previewRef.current;
    const currentMarkdown = markdownRef.current;
    if (
      !target ||
      applying ||
      !currentPreview ||
      !currentPreview.summary.changed ||
      previewedMarkdownRef.current !== currentMarkdown ||
      conflict ||
      currentMarkdown.trim() === ''
    ) {
      return false;
    }
    setApplying(true);
    setError('');
    setSessionExpired(false);
    try {
      const updated = await booksApi.applyChapterMarkdown(
        bookId,
        target.chapterId,
        baseVersionRef.current || currentPreview.version,
        currentMarkdown
      );
      if (!mountedRef.current) return true;
      cancelPreview();
      setDialog(null);
      dialogRef.current = null;
      setMarkdownState('');
      markdownRef.current = '';
      setPreview(null);
      previewRef.current = null;
      setPreviewedMarkdown('');
      previewedMarkdownRef.current = '';
      setConflict(null);
      setBaseVersion('');
      baseVersionRef.current = '';
      setShowUnchanged(false);
      onApplied(updated);
      return true;
    } catch (err) {
      if (!mountedRef.current) return false;
      if (err instanceof ApiError && err.status === 409) {
        setConflict({ message: err.message, current: err.current });
      } else if (err instanceof ApiError && err.status === 401) {
        setSessionExpired(true);
        setError(err.message);
      } else {
        setError(err instanceof Error ? err.message : String(err));
      }
      return false;
    } finally {
      if (mountedRef.current) setApplying(false);
    }
  }, [applying, bookId, cancelPreview, conflict, onApplied]);

  return {
    copying,
    copyNotice,
    opening,
    dialog,
    baseVersion,
    markdown,
    setMarkdown,
    preview,
    previewedMarkdown,
    previewing,
    previewNow,
    showUnchanged,
    setShowUnchanged,
    applying,
    error,
    sessionExpired,
    conflict,
    resolveConflict,
    copyMarkdown,
    openReplace,
    closeReplace,
    apply,
  };
}
