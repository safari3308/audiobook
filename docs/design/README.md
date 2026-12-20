# Design reference (Google Stitch)

Mobile mockups for the Hosting PWA, generated in Google Stitch (project "Audiobook") with the **Nocturne Audio** design system: dark charcoal surfaces, one warm amber accent, Be Vietnam Pro, 48 px touch targets.

- [DESIGN.md](DESIGN.md): design tokens and rules (colors, typography, spacing, shapes, components). The source of truth for the UI theme.
- `screens/<name>/screen.png` and `code.html`: the four mockups. The HTML is a throwaway reference using the Tailwind CDN; do not ship it. Rebuild each screen as React components with the repo's Tailwind setup.

| Screen | Slice |
| :-- | :-- |
| `player` | 5 |
| `reader` | 5 |
| `library` | 5 |
| `resume-and-stale-device` | 6 (ADR-0004, Sleep Timer and resume banner) |

## Differences to fix when building

These are mockup mistakes, not requirements:

1. **Player:** there are no skip back/forward 15 s buttons; the left and right icons are a transcript and a grid. Use skip -15 s / +15 s next to play, put chapter list in the bottom handle, and keep the Sleep Timer chip.
2. **Library bottom navigation:** "Discover" has no feature in v1. Use Library, Reading, Downloads, Settings, as in the original brief.
3. **Library data:** the titles, author names, greeting and covers are placeholders, and real book covers appear only because the mockup generator invented them. No third-party cover art belongs in the repo's real UI.
4. **Reader:** the settings sheet and mini-player are both shown at once for illustration; in the app the sheet opens on "Aa" and covers the mini-player. The highlighted sentence and the dimmed already-read text are right.
5. **Resume banner:** the mockup blurs the banner behind the stale-device sheet. Build them as two separate states. The banner needs the **Last Interaction Place** as the primary action and the **Stopped Place** as the secondary one, per ADR-0004.
6. Missing from the mockups: sleep timer sheet with the fade and **Unattended Cap** notice, chapter sheet, offline download states, dictionary popup, empty and error states.
