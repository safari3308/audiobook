# HANDOFF — Spec 040 (Admin Layout, Profile Nav & Virtualized Book Tables)

- Repo: `audiobook` on branch `feat/admin-screens` (PR 2, T4–T8).
- Reference design: Stitch project `6000201592179089029` (visual reference only; never import Stitch HTML).
- Completed:
  - PR 1 (`feat/admin-shell-profile-nav`, merged as `98fa7c4`): `lib/profile.ts`, `hooks/useHostingSignOut.ts`, `ProfileMenu`, `AuthGate`, 3-item `BottomNav`, `LanguageSwitch` moved to `ReaderSettingsPage`, `AdminShell` + `adminContext.ts`, nested `/admin/*` routes & index redirect.
  - PR 2 (`feat/admin-screens`, T4–T7 done, T8 awaiting browser smoke test & blind review):
    - T4: added `@tanstack/react-table` (`9.3.8`) and ran `make notices` (`web/public/third-party-notices.txt`).
    - T5: built `AdminBooksPage.tsx` + `AdminBooksTable.tsx` (`@tanstack/react-table` v9 + `@tanstack/react-virtual`) with search, Audio Storage filter, sort presets + clickable column headers, desktop table / mobile cards (`useMediaQuery`), sticky bulk-move bar, single-row `Move`/`Delete`, and refusal-keeps-page behavior.
    - T6: built `AdminStoragesPage.tsx` + `StorageDrawer.tsx` (2-col grid on `lg:`, 1-col mobile, right slide-over drawer / full-width mobile sheet wrapping `StorageForm` with `Escape`/backdrop close and focus restoration; kept `Add Storage` mounted so focus restores cleanly; preserved all spec 039 behaviors).
    - T7: built `AdminMovesPage.tsx` (loading/error guards first, `<= 1` Storage empty state with link to `/admin/storages`, separated **Active moves** and **Stopped & History**) and `AdminStudiosPage.tsx` (**Connect a Studio** card + **Connected Studios** desktop table / mobile cards).
    - Wired all 4 pages + `AdminIndexRedirect` directly in `App.tsx`, removed legacy `AdminSubPages.tsx`, `AdminPage.tsx`, `LibraryAdmin.tsx`, `MoveForm.tsx`, `MoveList.tsx`, added `lib/adminBooks.ts`, `hooks/useMediaQuery.ts`, `components/AdminLoadError.tsx`, `test/admin.tsx`, updated Lingui `en`/`vi` catalogs (`958/958` translated), and ported all Admin tests (`>= 86%` line coverage across every new/modified file).
- Open blockers: none.
- Next step: run browser smoke test (`1280px` + `390px`) and blind review on PR 2, merge, then start **PR 3** (`feat/studio-books-table`, T9–T10).
