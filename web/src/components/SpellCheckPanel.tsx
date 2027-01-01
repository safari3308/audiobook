import { Trans, useLingui } from '@lingui/react/macro';
import { BookPlus, Check, CheckCheck, EyeOff, Globe, LoaderCircle, SpellCheck2 } from 'lucide-react';
import type { SpellIssue } from '../api/spellcheck';
import { buildSpellReplacements, type SpellFilter, type SpellIssueGroup } from '../lib/spellcheck';

/** Caps rendered rows so large whole-Book scans keep the bottom panel responsive. */
export const MAX_SPELL_ROWS = 200;

interface Props {
  language: 'en' | 'vi';
  hasScanned: boolean;
  truncated?: boolean;
  totalCount: number;
  groups: readonly SpellIssueGroup[];
  scanning: boolean;
  applying: boolean;
  error: string;
  filter: SpellFilter;
  includeExcluded: boolean;
  allowEnglish: boolean;
  onScanBook: () => void;
  onFilterChange: (filter: SpellFilter) => void;
  onIncludeExcludedChange: (include: boolean) => void;
  onAllowEnglishChange: (allow: boolean) => void;
  onJump: (issue: SpellIssue) => void;
  onAccept: (issue: SpellIssue) => void;
  onAcceptAllChapter: (chapterId: string, issues: readonly SpellIssue[]) => void;
  onIgnore: (issue: SpellIssue) => void;
  onAddBookWord: (word: string) => void;
  onAddStudioWord: (word: string) => void;
}

/**
 * BottomPanel body for the Spell Check tab (shared between Spec 046 offline checks and Spec 047 LLM findings).
 * Presentational only: all network/state logic lives in `useSpellcheck` and `BookPage`.
 */
export function SpellCheckPanel({
  language,
  hasScanned,
  truncated = false,
  totalCount,
  groups,
  scanning,
  applying,
  error,
  filter,
  includeExcluded,
  allowEnglish,
  onScanBook,
  onFilterChange,
  onIncludeExcludedChange,
  onAllowEnglishChange,
  onJump,
  onAccept,
  onAcceptAllChapter,
  onIgnore,
  onAddBookWord,
  onAddStudioWord,
}: Props) {
  const { t } = useLingui();

  const filters: { id: SpellFilter; label: string }[] = [
    { id: 'all', label: t`All` },
    { id: 'spelling', label: t`Spelling` },
    { id: 'context', label: t`Context` },
  ];

  let rendered = 0;
  const visibleGroups: SpellIssueGroup[] = [];
  for (const group of groups) {
    if (rendered >= MAX_SPELL_ROWS) break;
    const slice = group.issues.slice(0, MAX_SPELL_ROWS - rendered);
    visibleGroups.push({ ...group, issues: slice });
    rendered += slice.length;
  }
  const hiddenCount = Math.max(0, totalCount - rendered);

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center gap-2">
        <button
          type="button"
          disabled={scanning}
          onClick={onScanBook}
          className="inline-flex h-8 shrink-0 items-center gap-1.5 rounded-lg bg-primary px-3 text-xs font-semibold text-on-primary hover:opacity-90 focus-visible:outline focus-visible:outline-primary disabled:opacity-60"
        >
          {scanning ? (
            <LoaderCircle aria-hidden="true" className="size-3.5 animate-spin" />
          ) : (
            <SpellCheck2 aria-hidden="true" className="size-3.5" />
          )}
          {scanning ? <Trans>Checking…</Trans> : <Trans>Spell Check Book</Trans>}
        </button>

        <div role="group" aria-label={t`Filter spell issues`} className="inline-flex items-center rounded-lg border border-surface-high bg-surface-low p-0.5">
          {filters.map((item) => {
            const active = filter === item.id;
            return (
              <button
                key={item.id}
                type="button"
                aria-pressed={active}
                onClick={() => onFilterChange(item.id)}
                className={`h-7 rounded-md px-2.5 text-xs font-medium focus-visible:outline focus-visible:outline-primary ${
                  active ? 'bg-surface-highest text-on-surface' : 'text-on-surface-variant hover:text-on-surface'
                }`}
              >
                {item.label}
              </button>
            );
          })}
        </div>

        <label className="ml-1 inline-flex cursor-pointer items-center gap-1.5 text-xs text-on-surface-variant">
          <input
            type="checkbox"
            checked={includeExcluded}
            onChange={(e) => onIncludeExcludedChange(e.target.checked)}
            className="size-3.5 accent-primary"
          />
          <Trans>Include Leave out chapters</Trans>
        </label>

        {language === 'vi' ? (
          <label className="ml-1 inline-flex cursor-pointer items-center gap-1.5 text-xs text-on-surface-variant">
            <input
              type="checkbox"
              checked={allowEnglish}
              onChange={(e) => onAllowEnglishChange(e.target.checked)}
              className="size-3.5 accent-primary"
            />
            <Trans>Allow English words</Trans>
          </label>
        ) : null}
      </div>

      {error ? (
        <p role="alert" className="rounded-md border border-error/40 bg-error/10 px-3 py-2 text-xs text-error">
          {error}
        </p>
      ) : null}

      {visibleGroups.length === 0 ? (
        <p role="status" className="text-sm text-outline">
          {hasScanned ? (
            <Trans>No spelling issues found.</Trans>
          ) : (
            <Trans>Run Spell Check Book to scan all chapters for typos and invalid syllables.</Trans>
          )}
        </p>
      ) : (
        <div className="grid gap-3">
          {visibleGroups.map((group) => {
            const fullGroup = groups.find((g) => g.chapterId === group.chapterId) ?? group;
            const fixableCount = buildSpellReplacements(fullGroup.issues).length;
            return (
              <section key={group.chapterId} aria-label={group.title} className="grid gap-1">
                <div className="flex items-center justify-between gap-2 border-b border-surface-high pb-1">
                  <div className="flex min-w-0 items-center gap-2">
                    <h3 className="truncate text-xs font-semibold text-on-surface">{group.title}</h3>
                    <span className="shrink-0 rounded bg-surface-high px-1.5 text-[11px] font-medium text-on-surface-variant">
                      {fullGroup.issues.length}
                    </span>
                  </div>
                  {fixableCount > 0 ? (
                    <button
                      type="button"
                      disabled={applying}
                      onClick={() => onAcceptAllChapter(group.chapterId, fullGroup.issues)}
                      className="inline-flex h-6 shrink-0 items-center gap-1 rounded bg-surface-high px-2 text-[11px] font-medium text-primary hover:bg-surface-highest focus-visible:outline focus-visible:outline-primary disabled:opacity-50"
                    >
                      <CheckCheck aria-hidden="true" className="size-3" />
                      <Trans>Accept all ({fixableCount})</Trans>
                    </button>
                  ) : null}
                </div>
                <ul className="grid gap-px">
                  {group.issues.map((issue) => {
                    const firstSuggestion = issue.suggestions[0];
                    const isContext = issue.source === 'llm';
                    return (
                      <li key={issue.id} className="flex items-center gap-2 rounded px-1.5 py-1 hover:bg-surface-low">
                        <button
                          type="button"
                          onClick={() => onJump(issue)}
                          className="flex min-w-0 flex-1 items-center gap-2 text-left text-xs focus-visible:outline focus-visible:outline-primary"
                        >
                          <span
                            aria-hidden="true"
                            className={`size-1.5 shrink-0 rounded-full ${isContext ? 'bg-sky-400' : 'bg-red-400'}`}
                          />
                          <span className="shrink-0 font-medium text-on-surface">{issue.original}</span>
                          {firstSuggestion ? (
                            <span className="shrink-0 text-primary">→ {firstSuggestion}</span>
                          ) : null}
                          {issue.reason ? (
                            <span className="min-w-0 truncate text-on-surface-variant">{issue.reason}</span>
                          ) : null}
                        </button>
                        <div className="flex shrink-0 items-center gap-1">
                          {firstSuggestion ? (
                            <button
                              type="button"
                              disabled={applying}
                              aria-label={t`Accept ${firstSuggestion} for ${issue.original}`}
                              title={t`Accept`}
                              onClick={() => onAccept(issue)}
                              className="inline-flex h-6 items-center gap-1 rounded bg-surface-high px-1.5 text-[11px] text-primary hover:bg-surface-highest focus-visible:outline focus-visible:outline-primary disabled:opacity-50"
                            >
                              <Check aria-hidden="true" className="size-3" />
                              <Trans>Accept</Trans>
                            </button>
                          ) : null}
                          <button
                            type="button"
                            aria-label={t`Ignore ${issue.original}`}
                            title={t`Ignore`}
                            onClick={() => onIgnore(issue)}
                            className="inline-flex size-6 items-center justify-center rounded text-on-surface-variant hover:bg-surface-high hover:text-on-surface focus-visible:outline focus-visible:outline-primary"
                          >
                            <EyeOff aria-hidden="true" className="size-3.5" />
                          </button>
                          <button
                            type="button"
                            aria-label={t`Add ${issue.original} to Book dictionary`}
                            title={t`Add to Book dictionary`}
                            onClick={() => onAddBookWord(issue.original)}
                            className="inline-flex size-6 items-center justify-center rounded text-on-surface-variant hover:bg-surface-high hover:text-on-surface focus-visible:outline focus-visible:outline-primary"
                          >
                            <BookPlus aria-hidden="true" className="size-3.5" />
                          </button>
                          <button
                            type="button"
                            aria-label={t`Add ${issue.original} to Studio dictionary`}
                            title={t`Add to Studio dictionary`}
                            onClick={() => onAddStudioWord(issue.original)}
                            className="inline-flex size-6 items-center justify-center rounded text-on-surface-variant hover:bg-surface-high hover:text-on-surface focus-visible:outline focus-visible:outline-primary"
                          >
                            <Globe aria-hidden="true" className="size-3.5" />
                          </button>
                        </div>
                      </li>
                    );
                  })}
                </ul>
              </section>
            );
          })}
          {hiddenCount > 0 || truncated ? (
            <p className="px-1 text-xs text-outline">
              {truncated ? (
                <Trans>Showing the first {rendered} issues. More issues exist in the book.</Trans>
              ) : (
                <Trans>Showing the first {rendered} of {totalCount} issues.</Trans>
              )}
            </p>
          ) : null}
        </div>
      )}
    </div>
  );
}
