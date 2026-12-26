---
name: Nocturne Audio
colors:
  surface: '#121316'
  surface-dim: '#121316'
  surface-bright: '#38393c'
  surface-container-lowest: '#0d0e11'
  surface-container-low: '#1b1b1f'
  surface-container: '#1f1f23'
  surface-container-high: '#292a2d'
  surface-container-highest: '#343538'
  on-surface: '#e3e2e6'
  on-surface-variant: '#d8c3ad'
  inverse-surface: '#e3e2e6'
  inverse-on-surface: '#2f3034'
  outline: '#a08e7a'
  outline-variant: '#534434'
  surface-tint: '#ffb95f'
  primary: '#ffc174'
  on-primary: '#472a00'
  primary-container: '#f59e0b'
  on-primary-container: '#613b00'
  inverse-primary: '#855300'
  secondary: '#f0bd82'
  on-secondary: '#472a00'
  secondary-container: '#62400f'
  on-secondary-container: '#ddac72'
  tertiary: '#8fd5ff'
  on-tertiary: '#00344a'
  tertiary-container: '#1abdff'
  on-tertiary-container: '#004966'
  error: '#ffb4ab'
  on-error: '#690005'
  error-container: '#93000a'
  on-error-container: '#ffdad6'
  primary-fixed: '#ffddb8'
  primary-fixed-dim: '#ffb95f'
  on-primary-fixed: '#2a1700'
  on-primary-fixed-variant: '#653e00'
  secondary-fixed: '#ffddb8'
  secondary-fixed-dim: '#f0bd82'
  on-secondary-fixed: '#2a1700'
  on-secondary-fixed-variant: '#62400f'
  tertiary-fixed: '#c5e7ff'
  tertiary-fixed-dim: '#7fd0ff'
  on-tertiary-fixed: '#001e2d'
  on-tertiary-fixed-variant: '#004c6a'
  background: '#121316'
  on-background: '#e3e2e6'
  surface-variant: '#343538'
typography:
  headline-lg:
    fontFamily: Be Vietnam Pro
    fontSize: 32px
    fontWeight: '700'
    lineHeight: 40px
    letterSpacing: -0.02em
  headline-lg-mobile:
    fontFamily: Be Vietnam Pro
    fontSize: 26px
    fontWeight: '700'
    lineHeight: 34px
    letterSpacing: -0.015em
  headline-md:
    fontFamily: Be Vietnam Pro
    fontSize: 22px
    fontWeight: '600'
    lineHeight: 30px
    letterSpacing: -0.01em
  headline-sm:
    fontFamily: Be Vietnam Pro
    fontSize: 18px
    fontWeight: '600'
    lineHeight: 26px
  title-lg:
    fontFamily: Be Vietnam Pro
    fontSize: 16px
    fontWeight: '600'
    lineHeight: 24px
  body-lg:
    fontFamily: Be Vietnam Pro
    fontSize: 16px
    fontWeight: '400'
    lineHeight: 26px
  body-md:
    fontFamily: Be Vietnam Pro
    fontSize: 14px
    fontWeight: '400'
    lineHeight: 22px
  body-sm:
    fontFamily: Be Vietnam Pro
    fontSize: 13px
    fontWeight: '400'
    lineHeight: 20px
  label-lg:
    fontFamily: Be Vietnam Pro
    fontSize: 14px
    fontWeight: '600'
    lineHeight: 20px
    letterSpacing: 0.01em
  label-md:
    fontFamily: Be Vietnam Pro
    fontSize: 12px
    fontWeight: '500'
    lineHeight: 16px
    letterSpacing: 0.02em
  label-sm:
    fontFamily: Be Vietnam Pro
    fontSize: 11px
    fontWeight: '500'
    lineHeight: 14px
    letterSpacing: 0.03em
rounded:
  sm: 0.25rem
  DEFAULT: 0.5rem
  md: 0.75rem
  lg: 1rem
  xl: 1.5rem
  full: 9999px
spacing:
  gutter: 1rem
  margin: 1.25rem
  space-xs: 0.25rem
  space-sm: 0.5rem
  space-md: 1rem
  space-lg: 1.5rem
  space-xl: 2rem
---

## Brand & Style

This design system is crafted for a mobile-first audiobook PWA, designed to feel like a quiet, low-glare listening room. The target audience consists of commuters, night-time listeners, and avid readers who consume long-form audio on mobile devices, often in dim or dark environments.

The emotional response is calm, focused, and restorative. Rather than competing for attention with bright, high-energy visuals, the interface recedes into the background so the listener can immerse themselves in the story.

The design style blends **Minimalism** with **Tonal Layering**:
- **Minimalism:** Generous breathing room, uncluttered player views, and a restrained single-accent palette.
- **Tonal Layering:** Subtle shifts between deep charcoal and slate surfaces establish hierarchy without harsh dividers or heavy shadows.
- **Ergonomic Mobile-First:** Large, thumb-friendly touch targets (48px minimum) and comfortable spacing ensure effortless one-handed control.

## Colors

The palette is built for low-glare legibility in dark environments, pairing deep charcoal-slate neutrals with a single warm amber accent.

- **Background (`#121316`):** The primary canvas, chosen to minimize eye strain and battery consumption on OLED screens without the harsh contrast of pure black.
- **Elevated Surface (`#1B1D22`):** Used for audiobook cards, mini-players, bottom sheets, and navigation bars to create gentle separation from the background.
- **Subtle Surface / Borders (`#252830`):** Applied to inactive chips, secondary buttons, progress track backgrounds, and hairline dividers.
- **Primary Accent (`#F59E0B` / `#FBBF24`):** Warm amber reserved strictly for high-priority interactive states—primary play/pause controls, active progress scrubbers, selected chapter indicators, and active navigation states.
- **Primary Text (`#F3F4F6`):** Soft off-white for book titles, chapter headings, and primary metadata, avoiding the halation effect of pure `#FFFFFF`.
- **Secondary Text (`#9CA3AF`):** Muted slate for author names, durations, timestamps, and supporting labels.

## Typography

**Be Vietnam Pro** is used across all typographic roles to ensure crisp rendering of Vietnamese diacritics alongside clean, contemporary geometric proportions. Its open counters and balanced x-height maintain high legibility on small mobile screens, even in low-light conditions.

- **Headlines (`headline-lg` to `headline-sm`):** Used for screen titles, featured audiobook titles, and full-screen player headings. On mobile viewports, `headline-lg-mobile` (26px) replaces `headline-lg` (32px) to prevent awkward wrapping of long book titles.
- **Body (`body-lg` to `body-sm`):** Generous line heights (1.5x to 1.6x) support comfortable scanning of book synopses, chapter descriptions, and narrator notes.
- **Labels (`label-lg` to `label-sm`):** Used for playback speeds (`1.25x`), chapter timestamps, durations, and navigation tabs. Tabular numerals should be enabled (`font-variant-numeric: tabular-nums`) on all timecodes and progress indicators to prevent layout jitter during playback.

## Layout & Spacing

This design system uses a **fluid grid** tailored for mobile-first ergonomics, with generous breathing room around cover art, player controls, and scrollable lists.

- **Mobile (< 640px):** 4-column fluid grid with `1rem` (16px) gutters and `1.25rem` (20px) outer margins. Single-column vertical lists for chapters and library items; 2-column grids for audiobook cover shelves.
- **Tablet (640px – 1024px):** 8-column fluid grid with `1.25rem` gutters and `2rem` outer margins. Cover shelves expand to 3–4 columns, and the player view can adopt a split layout (cover art left, controls and chapter list right).
- **Desktop (> 1024px):** 12-column fluid grid constrained to a comfortable max-width container (`1200px`) centered in the viewport, with `1.5rem` gutters.

All interactive controls must respect a minimum **48px × 48px** touch target area, even when the visible icon is smaller (e.g., 24px), by using internal padding (`space-sm` to `space-md`).

## Elevation & Depth

Visual hierarchy is conveyed through **tonal layers** and **low-contrast outlines** rather than heavy drop shadows, which are ineffective on dark charcoal backgrounds.

- **Surface Hierarchy:**
  - **Level 0 (Base Canvas):** `#121316` for the main scrollable background.
  - **Level 1 (Elevated Cards & Lists):** `#1B1D22` for audiobook cards, chapter list containers, and the persistent mini-player.
  - **Level 2 (Interactive & Overlay Surfaces):** `#252830` for active chips, bottom sheets, playback speed modals, and sleep timer menus.
- **Subtle Outlines:** Where additional separation is needed—such as between the persistent mini-player and the scrolling content beneath it—use a 1px hairline border in `#252830`.
- **Ambient Glow (Accent Only):** The primary Play/Pause button may use a subtle, low-opacity warm amber glow (`0 8px 24px rgba(245, 158, 11, 0.2)`) to anchor the user's thumb in the full-screen player.

## Shapes

The shape language is **Rounded**, creating a soft, approachable, and tactile feel that complements long-form listening.

- **Cards & Containers:** Use `1rem` (16px) to `1.5rem` (24px) border radius (`rounded-lg` to `rounded-xl`) for audiobook cards, modal sheets, and featured banners.
- **Book Cover Art:** Use `0.75rem` (12px) to `1rem` (16px) radius so covers feel like physical, pocket-sized editions.
- **Buttons & Chips:** Primary action buttons, playback speed pills, and filter chips use pill-shaped radii (`9999px`) or `0.5rem` (8px) for secondary rectangular actions.

## Components

All components are designed for effortless one-handed mobile use with a minimum **48px** touch target height.

- **Buttons:**
  - *Primary Play/Pause:* Circular, minimum `64px × 64px` in the full-screen player (`48px × 48px` in the mini-player), filled with `#F59E0B` and dark `#121316` icon for crisp contrast.
  - *Secondary Controls (Skip ±15s, Next/Prev):* Ghost buttons with `48px × 48px` hit areas, `#F3F4F6` icons, and subtle `#252830` circular tap states.
- **Chips:**
  - Used for genre filters, playback speed (`1.0x`, `1.25x`, `1.5x`), and sleep timer presets. Inactive chips use `#252830` fill with `#9CA3AF` text; active chips use `#F59E0B` fill with `#121316` bold text.
- **Cards:**
  - Audiobook cards use `#1B1D22` surface, `16px`–`24px` border radius, and `16px` internal padding. Cover art sits cleanly at the top or left, paired with a maximum of two lines for the title (`#F3F4F6`) and one line for the author (`#9CA3AF`).
- **Lists (Chapters & Queue):**
  - Minimum `56px` row height with `16px` horizontal padding. The currently playing chapter highlights its title in `#FBBF24` and displays a subtle animated equalizer or amber dot indicator.
- **Input Fields:**
  - Search bars and note inputs use `#1B1D22` fill, `1px solid #252830` border, `12px` radius, and `48px` height. Focus states transition the border to `#F59E0B`.
- **Checkboxes & Radio Buttons:**
  - `24px × 24px` visual control centered inside a `48px × 48px` touch target. Unselected states use a `2px` `#9CA3AF` border; selected states fill with `#F59E0B` and a `#121316` checkmark.
- **Progress Scrubber & Mini-Player:**
  - The audio scrubber features a `4px` track (`#252830` inactive, `#F59E0B` elapsed) with a `16px` circular thumb (`#FBBF24`) that expands to `20px` on drag, wrapped in a `48px`-tall invisible touch area.
  - The player bar (spec 032) docks above the bottom navigation bar on the elevated surface with a `1px` top border and a thin position line, with `48px` buttons and no cover picture. On the Chapter being listened to it shows the time left, back 15 s, play/pause and forward 30 s, and a tap on the free area opens a bottom sheet with the full player. Elsewhere it shows the Chapter and Book titles, play/pause and ✕. It never hides on scroll; the navigation below it does.