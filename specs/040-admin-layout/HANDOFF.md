# HANDOFF — Spec 040 (Admin Layout, Profile Nav & Virtualized Book Tables)

- Repo: `audiobook` on branch `feat/admin-shell-profile-nav` (PR 1, T1–T3).
- Reference design: Stitch project `6000201592179089029` (visual reference only; never import Stitch HTML).
- Completed:
  - Spec Kit (`spec.md`, `plan.md`, `tasks.md`), `docs/roadmap.md` updated (039/040/041/042).
  - PR 1 (`feat/admin-shell-profile-nav`): `lib/profile.ts`, `hooks/useHostingSignOut.ts`, `ProfileMenu`, `AuthGate`, 3-item `BottomNav`, `LanguageSwitch` moved to `ReaderSettingsPage`, `AdminShell` + `adminContext.ts`, nested `/admin/*` routes & index redirect, `AdminSubPages` reusing existing Admin sections, Lingui `en`/`vi` catalogs updated, unit/page tests (`95%` coverage on changed/new files).
- Open blockers: none.
- Next step: blind review & merge PR 1, then start **PR 2** (`feat/admin-screens`, T4–T8: `@tanstack/react-table` + `make notices`, virtualized Admin Books table, 2-col Storages grid + slide-over drawer, Moves & Studios layout upgrades).
