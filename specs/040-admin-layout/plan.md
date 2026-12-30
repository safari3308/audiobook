# Plan 040: Hosting Admin Layout, Profile Navigation and Virtualized Book Tables

All work is frontend-only under `web/` (plus `web/public/third-party-notices.txt` via `make notices`). No Go handler changes are required; existing `/api/admin/*` and Studio endpoints already supply all data.

## Key Design Decisions

1. **Lift Admin state into `AdminShell` (`AdminContext`):**
   - `useStudios`, `useAdminLibrary`, `useStorageSettings` and `useAudioMoves` run once inside `AdminShell` instead of per sub-page.
   - Switching between `/admin/books`, `/admin/storages`, `/admin/moves`, and `/admin/studios` preserves the active 5-minute Pairing Code countdown, avoids refetching on every tab change, and keeps the live active-move count badge in the sidebar accurate.
2. **Presentational components + pure helpers:**
   - All table sorting/filtering state lives in hooks/table models; components stay presentational (Constitution VI).
   - Pure helper `web/src/lib/profile.ts` computes avatar initials and display label safely (including dev mode).
3. **Reuse existing `@tanstack/react-virtual` setup:**
   - `@tanstack/react-virtual` (`^3.15.4`) is already installed and `web/src/test/setup.ts` already stubs `ResizeObserver` and layout dimensions for jsdom.
   - Install `@tanstack/react-table` and run `make notices` to update `web/public/third-party-notices.txt`.
4. **Separate shell for `/admin/*`:**
   - Keep `HostingShell` (`max-w-3xl`) for Listener pages and mount `AdminShell` as a sibling route branch in `App.tsx` (sharing `useMe`, `useBookmarkFlush`, `ListeningSession`, and `PlayerDock`).

## Component Map

### PR 1 — Profile Navigation, 3-item BottomNav & Admin Shell
- `web/src/lib/profile.ts` — pure helper for avatar initial & display name.
- `web/src/components/ProfileMenu.tsx` — circular avatar button + accessible popover (`Settings`, `Admin` for admins, `Sign out` for OIDC; closes on `Escape`, outside click, route change).
- `web/src/components/BottomNav.tsx` — trim to 3 items (`Library`, `Reading`, `Downloads`).
- `web/src/pages/ReaderSettingsPage.tsx` — add `Language` selector (`English` / `Tiếng Việt`); remove `LanguageSwitch` from `HostingShell` header.
- `web/src/components/AdminShell.tsx` & `web/src/components/adminContext.ts` — wide `max-w-7xl` desktop sidebar (`>= 1024 px`) + mobile fold-down (compact header with `ProfileMenu`, horizontal scrollable tabs, 3-item `BottomNav`), `ListeningSession` + `PlayerDock`, lifted Admin hooks.
- `web/src/App.tsx` — wire `/admin` nested routes (`books`, `storages`, `moves`, `studios`) and index redirect (`/admin/storages` when `status.state !== 'ready'`, else `/admin/books`).

### PR 2 — Admin Screens (Books, Storages Drawer, Moves, Studios)
- `web/package.json` + `pnpm-lock.yaml` + `web/public/third-party-notices.txt` — add `@tanstack/react-table` and run `make notices`.
- `web/src/pages/AdminBooksPage.tsx` & `web/src/components/AdminBooksTable.tsx` — `@tanstack/react-table` + `@tanstack/react-virtual` desktop table with search, Audio Storage filter, sort, sticky bulk-move bar, and mobile card fold-down.
- `web/src/pages/AdminStoragesPage.tsx` & `web/src/components/StorageDrawer.tsx` — 2-column Storage card grid (1-col mobile), right slide-over drawer on `lg:` (full-width sheet on `< lg`) wrapping `StorageForm` with `Escape`/backdrop close and focus restoration.
- `web/src/pages/AdminMovesPage.tsx` — empty state when `<= 1` configured Storage; separate **Active moves** and **Stopped & History** sections.
- `web/src/pages/AdminStudiosPage.tsx` — **Connect a Studio** card + **Connected Studios** table on desktop (cards on mobile).
- Update Lingui catalogs (`web/src/locales/en/messages.po`, `web/src/locales/vi/messages.po`) and keep/adapt existing Admin tests.

### PR 3 — Studio Books Table
- `web/src/components/BookList.tsx` — upgrade to `@tanstack/react-table` + `@tanstack/react-virtual` (sortable columns, cover thumbnails, delete menu, compact desktop density).
- `web/src/pages/BooksPage.tsx` — add search input (title/author) wired to `BookList`.
- Tests covering search, sort, virtualization, and empty match state.

## Verification Gates

- Frontend: `(cd web && pnpm run lint && pnpm test && pnpm run build) && git checkout -- web/dist/.gitkeep` (`>= 80%` coverage on new/modified code).
- Backend compatibility: `gofmt -l . && go vet ./... && CGO_ENABLED=0 go build ./...`.
- Browser smoke test on PR 2: desktop `1280px` and mobile `390px` verifying Profile Menu, 3-item `BottomNav`, sidebar nav, Books table, Storages drawer, Moves, Studios, zero horizontal overflow, and zero console errors.
