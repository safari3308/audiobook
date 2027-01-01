/** The bottom panel of the Book workspace: its remembered state and the pure sizing rules. */

export type PanelTab = 'narration' | 'problems' | 'spellcheck';
export const panelTabs: readonly PanelTab[] = ['narration', 'problems', 'spellcheck'];

export interface PanelLayout {
  /** Height in px the author chose, or null until they resize: then the default applies. The shown height is clamped to the window (see `clampPanelHeight`). */
  height: number | null;
  open: boolean;
  tab: PanelTab;
}

export const MIN_PANEL_HEIGHT = 120;
export const DEFAULT_PANEL_HEIGHT = 320;
/** The old default. Earlier versions wrote it on every mount, so a stored 260 was never a choice: it reads as unset. */
export const LEGACY_DEFAULT_HEIGHT = 260;
/** The panel may take at most this share of the space under the action bar. */
export const MAX_PANEL_SHARE = 0.6;
export const KEY_STEP = 16;
export const KEY_STEP_LARGE = 64;

export const defaultPanel = (): PanelLayout => ({ height: null, open: false, tab: 'narration' });

/** Largest height for a column of this height. An unmeasured column (0) has no upper bound. */
export function maxPanelHeight(columnHeight: number): number {
  if (!(columnHeight > 0)) return Number.POSITIVE_INFINITY;
  return Math.max(MIN_PANEL_HEIGHT, Math.floor(columnHeight * MAX_PANEL_SHARE));
}

export function clampPanelHeight(height: number | null, columnHeight: number): number {
  const h = height !== null && Number.isFinite(height) ? height : DEFAULT_PANEL_HEIGHT;
  return Math.round(Math.min(maxPanelHeight(columnHeight), Math.max(MIN_PANEL_HEIGHT, h)));
}

/** Reads a stored panel value; anything malformed falls back to the default for that field. */
export function parsePanel(raw: unknown): PanelLayout {
  const base = defaultPanel();
  if (typeof raw !== 'object' || raw === null) return base;
  const o = raw as Record<string, unknown>;
  return {
    height: typeof o.height === 'number' && Number.isFinite(o.height) && o.height !== LEGACY_DEFAULT_HEIGHT ? Math.max(MIN_PANEL_HEIGHT, Math.round(o.height)) : null,
    open: typeof o.open === 'boolean' ? o.open : base.open,
    tab: panelTabs.find((x) => x === o.tab) ?? base.tab,
  };
}
