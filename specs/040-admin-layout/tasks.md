# Tasks 040

Gates for each PR: `AGENTS.md`, "Verification" (frontend `lint`/`test`/`build` + `.gitkeep` restore, Go `vet`/`build`). Update `HANDOFF.md` with each tick. Reference design: Stitch project `6000201592179089029`.

## PR 1: Profile nav, 3-item BottomNav & Admin Shell (`feat/admin-shell-profile-nav`)

- [x] T1 `ProfileMenu` + `lib/profile.ts`: circular avatar button with initial, popover (`Settings`, `Admin` for admins, `Sign out` for OIDC), close on `Escape`/outside click/route change; trim `BottomNav` to 3 items (`Library`, `Reading`, `Downloads`); move `Language` selector into `ReaderSettingsPage` (FR-1, FR-2, FR-3)
- [x] T2 `AdminShell` + `adminContext.ts`: lift Admin hooks (`useStudios`, `useAdminLibrary`, `useStorageSettings`, `useAudioMoves`), desktop `max-w-7xl` sidebar (`Books`, `Storages`, `Moves` badge, `Studios`, `Back to Library`, Profile chip), mobile fold-down (header + horizontal tabs + 3-item `BottomNav`), nested `/admin/*` routes and index redirect; keep `ListeningSession`/`PlayerDock` active (FR-4, FR-5, FR-6, FR-7) (after T1)
- [x] T3 Lingui `en`/`vi` updates, unit/page tests (`>= 80%`), gates, PR, blind review, fixes, merge

## PR 2: Admin screens (`feat/admin-screens`, after PR 1)

- [x] T4 Add `@tanstack/react-table` and run `make notices` (`web/public/third-party-notices.txt`) (FR-13)
- [x] T5 `AdminBooksPage` + `AdminBooksTable`: virtualized sortable/filterable table (search, Audio Storage filter, sort, bulk-move sticky bar, mobile cards) (FR-8) (after T4)
- [x] T6 `AdminStoragesPage` + `StorageDrawer`: 2-column Storage card grid (1-col mobile), right slide-over drawer on desktop / full-width sheet on mobile wrapping `StorageForm` with all spec 039 behaviors preserved (FR-9) (after T4)
- [x] T7 `AdminMovesPage` (empty state when `<= 1` Storage, Active vs Stopped & History) and `AdminStudiosPage` (Connect card + Connected Studios table/cards) (FR-10, FR-11) (after T4)
- [x] T8 Lingui `en`/`vi` updates, tests (`>= 80%`), browser smoke test (`1280px` + `390px`), gates, PR, blind review, fixes, merge

## PR 3: Studio Books table (`feat/studio-books-table`, after PR 2)

- [x] T9 Upgrade Studio `BookList` to `@tanstack/react-table` + `@tanstack/react-virtual` and add search input in `BooksPage` (title/author, sorting, cover thumbnails, delete menu) (FR-12)
- [x] T10 Lingui `en`/`vi` updates, tests (`>= 80%`), gates, PR, blind review, fixes, merge

## Acceptance

- [ ] T11 **The author** walks through the 6-item acceptance list in `spec.md`
