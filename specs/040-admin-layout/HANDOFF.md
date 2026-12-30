# HANDOFF — Spec 040 (Admin Layout, Profile Nav & Virtualized Book Tables)

- Repo: `audiobook` on branch `feat/admin-screens` (PR 2, T4–T8).
- Reference design: Stitch project `6000201592179089029` (visual reference only; never import Stitch HTML).
- Completed:
  - PR 1 (`feat/admin-shell-profile-nav`, merged as `98fa7c4`): `lib/profile.ts`, `hooks/useHostingSignOut.ts`, `ProfileMenu`, `AuthGate`, 3-item `BottomNav`, `LanguageSwitch` moved to `ReaderSettingsPage`, `AdminShell` + `adminContext.ts`, nested `/admin/*` routes & index redirect.
  - PR 2 (`feat/admin-screens`, T4–T8 done; smoke test passed + 2 blind reviews clean):
    - T4: added `@tanstack/react-table` (`9.3.8`) and ran `make notices` (`web/public/third-party-notices.txt` includes `@tanstack/react-table`, `@tanstack/table-core`, `@tanstack/react-store`, `@tanstack/store`).
    - T5: built `AdminBooksPage.tsx` + `AdminBooksTable.tsx` (`@tanstack/react-table` v9 + `@tanstack/react-virtual`) with search, Audio Storage filter, sort presets + clickable column headers, desktop table / mobile cards (`useMediaQuery`), sticky bulk-move bar, single-row `Move`/`Delete`, scroll reset on filter/sort change, and refusal-keeps-page behavior.
    - T6: built `AdminStoragesPage.tsx` + `StorageDrawer.tsx` (2-col grid on `lg:`, 1-col mobile, right slide-over drawer / full-width mobile sheet wrapping `StorageForm` with `Tab`/`Shift+Tab` focus trap, `Escape` respecting IME composition, backdrop close, and focus restoration; kept `Add Storage` mounted so focus restores cleanly; preserved all spec 039 behaviors; `Folder` badge localized).
    - T7: built `AdminMovesPage.tsx` (loading/error guards first gating `moves.unanswered` on `moves.enabled`, `<= 1` Storage empty state with link to `/admin/storages`, separated **Active moves** and **Stopped & History**) and `AdminStudiosPage.tsx` (**Connect a Studio** card + **Connected Studios** desktop table / mobile cards).
    - T8: wired all 4 pages + `AdminIndexRedirect` directly in `App.tsx`, removed legacy `AdminSubPages.tsx`, `AdminPage.tsx`, `LibraryAdmin.tsx`, `MoveForm.tsx`, `MoveList.tsx`, updated Lingui `en`/`vi` catalogs (`0` missing), ported all Admin tests (`>= 86%` line coverage across new/modified files), passed browser smoke test (`1280px` + `390px`), and completed 2 blind reviews (round 1: 7/7 fixed; round 2: 0 blockers, 0 majors, 4/4 minors fixed).
- Open blockers: none.
- Next step: merge PR #110, then start **PR 3** (`feat/studio-books-table`, T9–T10).
