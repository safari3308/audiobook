# Plan 017

1. `lib/problems.ts` (pure): build Problems from Chapter stats, narration states, failures and the gap review; tests.
2. `hooks/usePanelLayout.ts`: height, open, active tab, persisted via spec 016's `layoutStorage`; clamps on window resize.
3. `components/BottomPanel.tsx`: header, resize handle (pointer and keyboard), tab strip (`Tabs`), content slot; `NarrationControls.tsx` (the controls moved out of `NarrationPanel`), `ProblemsList.tsx`; `StatusBar.tsx`.
4. `BookPage`: panel under the outlet; Inspector without the Narration tab; Cmd/Ctrl+J handler with a cleanup.
5. i18n, vi strings, roadmap row 16 done, tasks.

## Risks

- The Narration tab's content is today `NarrationPanel` plus `NarrationFeed`; move, do not rewrite, so spec 010 and 012 behaviour and tests carry over.
- Pointer-driven resizing must not run layout on every move beyond one state update per frame.
