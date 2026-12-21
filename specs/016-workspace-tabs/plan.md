# Plan 016

1. `lib/tabs.ts` (pure): tab model `{key, kind: 'chapter'|'preview', chapterId, pinned}`, reducers `open(preview|pin)`, `close`, `closeOthers`, `closeAll`, `pin`, `prune(existingIds)`, the 12-tab rule. Table tests.
2. `lib/layoutStorage.ts` (pure over a Storage): load, save, validate; per Book key; corrupt data returns defaults.
3. `hooks/useEditorTabs.ts`: state from the reducers, synced with the route (active tab = URL), persisted via layoutStorage, pruned when the Book's Chapter list changes.
4. `components/Tabs.tsx` (presentational): flat strip, overflow chevron and list, close button, context menu, ARIA and keyboard. Used by `EditorTabs.tsx` and `Inspector.tsx`.
5. `BookPage`: tab strip above the outlet; Chapter list single click opens a preview tab, double click pins; `ChapterPage` pins on first edit; Preview link opens a preview tab.
6. i18n, vi strings, roadmap row 15 done, tasks.

## Risks

- `ChapterPage` and `PreviewPage` stay route-rendered, so switching tabs remounts them. Scroll position per tab is not kept in this slice.
- The windowed Chapter list's click handlers must not re-render the whole list; pass stable callbacks.
