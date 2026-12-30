# Spec 040: Hosting Admin Layout, Profile Navigation and Virtualized Book Tables

Issue: none. Reference design: Stitch project `6000201592179089029` (visual reference only; never ship Stitch HTML). Builds on specs 006, 007, 027, 032, 037 and 039.

## Goal

Give Hosting Admins a desktop-first workspace (`>= 1024 px`) that folds down cleanly to phones for managing published Books, Storages, Audio Moves and connected Studios; simplify Hosting's main navigation with a Profile Avatar menu and 3-item bottom bar; and back both Hosting Admin's and Studio's Book tables with `@tanstack/react-table` and `@tanstack/react-virtual`.

## Requirements

### Profile Navigation & Settings (Hosting)

- **FR-1** Replace the header `LanguageSwitch` in `HostingShell` with a circular **Profile Avatar** button displaying the signed-in Listener's initial (`name` or `email`, with a safe fallback in dev mode). Opening it reveals a popover menu with name/email, **Settings** (`/settings`), **Admin** (`/admin`, shown only when `role === 'admin'`), and **Sign out** (when signed in via OIDC). The menu closes on `Escape`, outside click, or route change.
- **FR-2** Hosting's `BottomNav` shows **3 items only**: `Library`, `Reading`, `Downloads`.
- **FR-3** Move the `Language` (`English` / `Tiếng Việt`) selector into `ReaderSettingsPage` (`/settings`).

### Admin Shell & Routing

- **FR-4** `/admin/*` uses a dedicated responsive `AdminShell` following `docs/design/DESIGN.md` (Nocturne Audio). On desktop (`>= 1024 px`), it breaks out of `HostingShell`'s `max-w-3xl` column into a wide workspace (`max-w-7xl`) with a fixed left sidebar (`Audiobook` + `Admin` badge, nav items `Books`, `Storages`, `Moves` with a live active-move count badge, `Studios`, and footer with `Back to Library` + compact Profile Avatar chip linking to `Settings`; no `BottomNav`).
- **FR-5** Below `1024 px`, `AdminShell` folds to Hosting's compact header (with Profile Avatar menu), horizontal scrollable section tabs (`Books`, `Storages`, `Moves`, `Studios`), and the 3-item `BottomNav`.
- **FR-6** `ListeningSession` and `PlayerDock` remain active across `/admin/*` without occluding page content or forms.
- **FR-7** Sub-routes: `/admin/books`, `/admin/storages`, `/admin/moves`, `/admin/studios`. Visiting `/admin` redirects to `/admin/storages` when `status.state !== 'ready'`, otherwise `/admin/books`. Non-admin Listeners still see the forbidden notice.

### Admin Sections (100% frontend over existing `/api/admin/*`)

- **FR-8 (`/admin/books`)** Virtualized, sortable, filterable table powered by `@tanstack/react-table` and `@tanstack/react-virtual`. Toolbar with search by title, filter by Audio Storage (`All Storages`, each configured Storage, `Unconfigured`), and sort (`Title`, `Audio size`, `Published`). Desktop shows a dense table (`Checkbox`, `Title`, `Audio Storage` pill, `Audio size` in tabular numerals, `Published`, `Move` / `Delete` actions); mobile folds to compact cards. Selecting `>= 1` movable Book (when `> 1` configured Storage exists) shows a sticky bulk action bar (`N selected` → destination Storage dropdown excluding `takesAudio === false` → `Move audio`).
- **FR-9 (`/admin/storages`)** Status banners (`StorageBanners`), `Add Storage` primary button, 2-column Storage card grid on desktop (1-column on mobile) with `Main Storage` badge, kind badge (`S3` / `Folder`), state pill, usage progress bar (`used / limit` or `free`), `freeing` / `retiring` bytes when non-zero, `Takes audio`, and `Edit` / `Remove` buttons. Add/Edit `StorageForm` opens in a **right slide-over drawer** on desktop (keeping Storage cards visible on the left; `Escape` / backdrop closes; focus managed) and a full-width sheet on mobile. Preserves all spec 039 behaviors (check, takeover confirmation, locked-Storage secret reset notice, `kindsError` retry, read-only env mode).
- **FR-10 (`/admin/moves`)** When `<= 1` configured Storage exists, shows an empty state explaining Audio Moves with a link to `/admin/storages`. When `> 1` exist, separates **Active moves** (bytes & files progress bar + `Cancel`) from **Stopped & History** (localized error reason + `Continue`, completed rows).
- **FR-11 (`/admin/studios`)** Top **Connect a Studio** card (`Connect a Studio` button, active 5-minute `PairingCodeCard` with countdown, `sharedToken` notice) and bottom **Connected Studios** table on desktop (cards on mobile) with `Name`, `Status` (`Active` / `Expired`), `Connected on & by`, `Last used`, `Expires`, and `Revoke` / `Remove` with `ConfirmDialog`.

### Studio Books Table

- **FR-12** Studio's `BooksPage` (`BookList`) uses `@tanstack/react-table` and `@tanstack/react-virtual` with client-side search (title/author), sorting (`Book`, `Language`, `Chapters`, `Narrated`, `Published`), and virtualized scrolling for large libraries, preserving cover thumbnails, row action menu (`Delete`), and Studio's compact desktop density (`>= 1024 px`).

### Standards

- **FR-13** All UI strings use Lingui macros with complete `en` and `vi` catalogs. Adding `@tanstack/react-table` updates `web/public/third-party-notices.txt` via `make notices`.

## Not in this spec

Hosting Admin SSE (spec 041); Studio large-chapter Fast View (spec 042); new Go backend endpoints; Listeners management screen.

## Acceptance

1. On Hosting (phone & desktop), the header shows a Profile Avatar button with the Listener's initial; opening it shows `Settings`, `Admin` (admin only), and `Sign out` (OIDC). `BottomNav` shows only `Library`, `Reading`, and `Downloads`. Switching language works from `/settings`.
2. On desktop (`>= 1024 px`), `/admin` renders the wide sidebar shell (`max-w-7xl`) with no `BottomNav`; visiting `/admin` redirects to `/admin/storages` when the Library is not ready, otherwise `/admin/books`. Below `1024 px`, it folds to horizontal tabs + 3-item `BottomNav`.
3. On `/admin/books`, search, Audio Storage filter, sorting, and virtualized scrolling work smoothly; selecting multiple Books shows the bulk action bar and starts Audio Moves.
4. On `/admin/storages`, cards render in a 2-column grid on desktop and 1-column on mobile; Add/Edit opens a right slide-over drawer on desktop (full-width sheet on mobile) with check, takeover, and `Escape` close working.
5. On `/admin/moves`, active moves and stopped/history rows are clearly separated (with empty state when `<= 1` Storage). On `/admin/studios`, creating a Pairing Code persists while switching Admin tabs and Connected Studios supports `Revoke` / `Remove`.
6. On Studio's `BooksPage`, search by title/author, column sorting, cover thumbnails, delete menu, and virtualized scrolling work cleanly at `>= 1024 px`.
