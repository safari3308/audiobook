# Handoff — Spec 046 (Offline EN/VI Spell Check)

- **Repo:** `audiobook`
- **Branch / PR:** `feat/046-spellcheck-offline-ui` (PR 2 opening, pending blind review)
- **Completed:** PR 1 (`#122`, `344a470`) merged (**T1–T4**); PR 2 **T5–T7** (`web/src/api/spellcheck.ts`, `web/src/lib/spellcheck.ts`, `web/src/hooks/useSpellcheck.ts`, `web/src/extensions/spellcheck.ts`, `web/src/components/SpellIssuePopover.tsx`, `web/src/components/SpellCheckPanel.tsx`, `BottomPanel` **Spell Check** tab, `BookPage`/`ChapterPage` wiring with TipTap live debounced check + single **Accept** preserving **Formatting**/Undo + **Accept all** with **Version** snapshot + **Fast View** jump highlight, `spellcheck-applied` Console label, `en`/`vi` Lingui catalogs)
- **Gate status:** Web `lint` (0 errors), `test` (141/141 files, 1601 tests passing), `build` pass; line coverage `>= 91.8%` on all new/modified files (`api/spellcheck.ts` 100%, `lib/spellcheck.ts` 100%, `hooks/useSpellcheck.ts` 97.7%, `extensions/spellcheck.ts` 100%, `SpellIssuePopover.tsx` 100%, `SpellCheckPanel.tsx` 100%, `BottomPanel.tsx` 100%, `TextEditor.tsx` 96.7%, `FastChapterView.tsx` 100%, `BookPage.tsx` 91.8%, `ChapterPage.tsx` 93.9%); Go gates verified alongside PR 2
- **Open findings / blockers:** None
- **Next step:** Complete **T8** (blind review, fix any findings, squash-merge PR 2), then **T9** author acceptance checklist
