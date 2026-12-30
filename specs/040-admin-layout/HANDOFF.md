# HANDOFF — Spec 040 (Admin Layout, Profile Nav & Virtualized Book Tables)

- Repo: `audiobook` on branch `feat/studio-books-table` (PR 3, T9–T10).
- Reference design: Stitch project `6000201592179089029` (visual reference only; never import Stitch HTML).
- Completed:
  - PR 1 (`feat/admin-shell-profile-nav`, merged as `98fa7c4`): `lib/profile.ts`, `hooks/useHostingSignOut.ts`, `ProfileMenu`, `AuthGate`, 3-item `BottomNav`, `LanguageSwitch` moved to `ReaderSettingsPage`, `AdminShell` + `adminContext.ts`, nested `/admin/*` routes & index redirect.
  - PR 2 (`feat/admin-screens`, merged as `7e58c1e`, #110): `@tanstack/react-table` (`9.3.8`), `make notices`, `AdminBooksPage` + `AdminBooksTable`, `AdminStoragesPage` + `StorageDrawer`, `AdminMovesPage`, `AdminStudiosPage`, Lingui `en`/`vi` updates, tests, smoke test (`1280px` + `390px`), and 2 blind reviews clean.
  - PR 3 (`feat/studio-books-table`, T9–T10):
    - T9: upgraded `web/src/components/BookList.tsx` to `@tanstack/react-table` v9 (`useTable` + explicit feature slots) + `@tanstack/react-virtual` v3 with fixed grid column tracks (`grid-cols-[minmax(16rem,1fr)_6.5rem_6.5rem_9.5rem_9rem_3rem]`), compact desktop-only density (`>= 1024 px`, no mobile breakpoints), sortable columns (`Book`, `Language`, `Chapters`, `Narrated`, `Published`), preserved cover thumbnails and `<Menu>` `Delete` action, scroll reset on search/sort change, and client-side search input (title/author) with empty-match state in `web/src/pages/BooksPage.tsx`.
    - T10: updated and compiled Lingui `en`/`vi` catalogs (`0` missing), added `web/src/components/BookList.test.tsx`, updated `web/src/pages/Studio.test.tsx` (`BookList.tsx` 92.95% lines / 87.93% branch, `BooksPage.tsx` 100% lines / 82.5% branch), and verified all frontend and Go gates.
- Open blockers: none.
- Next step: blind review & merge PR 3, then **T11** (author walks through the 6-item acceptance list in `spec.md`).
