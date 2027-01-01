import { useEffect, useRef, type ReactNode } from 'react';
import { ChevronDown, ChevronUp, X } from 'lucide-react';
import { useLingui } from '@lingui/react/macro';
import { usePanelResize } from '../hooks/usePanelResize';
import type { PanelState } from '../hooks/usePanelLayout';
import { MIN_PANEL_HEIGHT, type PanelTab } from '../lib/panelLayout';
import { Tabs, type TabItem } from './Tabs';

interface Props {
  panel: PanelState;
  /** A narration job is running: the Console tab shows a dot. */
  running: boolean;
  problemCount: number;
  spellCount?: number;
  /** Kept mounted while the panel is closed or on another tab, so its scroll position survives. */
  narration: ReactNode;
  problems: ReactNode;
  spellcheck?: ReactNode;
  /** What the tab strip shows on its right: the TTS state, which the closed panel's line shows too. */
  aside?: ReactNode;
  /** Where focus goes when the panel closes while it holds focus (the toggle in the closed panel's line). */
  returnFocusTo?: { current: HTMLElement | null };
}

/** The docked panel under the workspace: a resize handle, a tab strip with maximize and close, and the tab's body. */
export function BottomPanel({ panel, running, problemCount, spellCount = 0, narration, problems, spellcheck, aside, returnFocusTo }: Props) {
  const { t } = useLingui();
  const root = useRef<HTMLDivElement>(null);
  const resize = usePanelResize({ height: panel.height, maxHeight: panel.maxHeight, onCommit: panel.setHeight });
  const wasOpen = useRef(panel.open);

  // Opening moves focus to the active tab; closing a panel that held focus hands it to the toggle in the line that replaces it.
  const hadFocus = useRef(false);
  // Focus that dropped to a blank part of the page is not the panel's any more: a later close must not pull it back.
  useEffect(() => {
    const away = (e: PointerEvent) => {
      if (!root.current?.contains(e.target as Node)) hadFocus.current = false;
    };
    document.addEventListener('pointerdown', away, true);
    return () => document.removeEventListener('pointerdown', away, true);
  }, []);
  useEffect(() => {
    if (panel.open && !wasOpen.current) root.current?.querySelector<HTMLElement>('[role="tab"][aria-selected="true"]')?.focus();
    // The focused control is now inside a hidden panel: browsers drop focus to the page, some environments keep it.
    const active = document.activeElement;
    const lost = !active || active === document.body || !!root.current?.contains(active);
    if (!panel.open && wasOpen.current && hadFocus.current && lost) returnFocusTo?.current?.focus();
    if (!panel.open) hadFocus.current = false;
    wasOpen.current = panel.open;
  }, [panel.open, returnFocusTo]);

  const items: TabItem[] = [
    {
      key: 'narration',
      title: running ? t`Console (narration running)` : t`Console`,
      label: (
        <>
          {t`Console`}
          {running ? (
            <>
              <span aria-hidden="true" className="ml-2 inline-block size-1.5 rounded-full bg-primary align-middle" />
              <span className="sr-only">{t`, running`}</span>
            </>
          ) : null}
        </>
      ),
    },
    {
      key: 'problems',
      title: problemCount > 0 ? t`Problems (${problemCount})` : t`Problems`,
      label: (
        <>
          {t`Problems`}
          {problemCount > 0 ? (
            <>
              {' '}
              <span className="ml-1 rounded bg-error px-1.5 text-xs font-semibold text-background">{problemCount}</span>
            </>
          ) : null}
        </>
      ),
    },
    ...(spellcheck !== undefined
      ? [
          {
            key: 'spellcheck',
            title: spellCount > 0 ? t`Spell Check (${spellCount})` : t`Spell Check`,
            label: (
              <>
                {t`Spell Check`}
                {spellCount > 0 ? (
                  <>
                    {' '}
                    <span className="ml-1 rounded bg-accent px-1.5 text-xs font-semibold text-on-primary">{spellCount}</span>
                  </>
                ) : null}
              </>
            ),
          },
        ]
      : []),
  ];
  const iconButton = 'flex size-6 items-center justify-center rounded text-on-surface-variant hover:bg-surface-high focus-visible:outline focus-visible:outline-primary';
  const style = panel.maximized ? undefined : { height: resize.height };

  return (
    <div
      ref={root}
      hidden={!panel.open}
      onFocusCapture={() => {
        hadFocus.current = true;
      }}
      onBlurCapture={(e) => {
        // Focus that merely drops to the page (relatedTarget null) is what closing the panel causes: keep the flag.
        if (e.relatedTarget && !e.currentTarget.contains(e.relatedTarget as Node)) hadFocus.current = false;
      }}
      style={style}
      aria-label={t`Panel`}
      role="region"
      className={`relative flex min-h-0 flex-col border-t border-surface-high bg-background ${panel.maximized ? 'flex-1' : 'shrink-0'}`}
    >
      {panel.maximized ? null : (
        <div
          role="separator"
          aria-orientation="horizontal"
          aria-label={t`Resize panel`}
          aria-valuenow={resize.height}
          aria-valuemin={MIN_PANEL_HEIGHT}
          aria-valuemax={Number.isFinite(panel.maxHeight) ? panel.maxHeight : undefined}
          tabIndex={0}
          {...resize.handleProps}
          className={`absolute inset-x-0 -top-1 z-10 h-2 cursor-row-resize touch-none hover:bg-accent/40 focus-visible:bg-accent/60 focus-visible:outline-none ${resize.dragging ? 'bg-accent/60' : ''}`}
        />
      )}
      <div className="flex shrink-0 bg-surface-low">
        <div className="min-w-0 flex-1">
          <Tabs
            items={items}
            activeKey={panel.tab}
            onSelect={(key) => panel.setTab(key as PanelTab)}
            label={t`Panel tabs`}
            idPrefix="panel-tab"
            panelId={`panel-body-${panel.tab}`}
            line="bottom"
          />
        </div>
        <div className="flex items-center gap-1 border-b border-surface-high px-2 text-xs text-on-surface-variant">
          {aside}
          <button type="button" aria-pressed={panel.maximized} aria-label={panel.maximized ? t`Restore panel size` : t`Maximize panel`} title={panel.maximized ? t`Restore panel size` : t`Maximize panel`} onClick={panel.toggleMaximized} className={iconButton}>
            {panel.maximized ? <ChevronDown aria-hidden="true" className="size-4" /> : <ChevronUp aria-hidden="true" className="size-4" />}
          </button>
          <button type="button" aria-label={t`Close panel`} title={t`Close panel`} onClick={() => panel.setOpen(false)} className={iconButton}>
            <X aria-hidden="true" className="size-4" />
          </button>
        </div>
      </div>
      <div className="min-h-0 flex-1 overflow-y-auto overflow-x-hidden px-4 py-3">
        <div id="panel-body-narration" role="tabpanel" tabIndex={0} aria-labelledby="panel-tab-narration" hidden={panel.tab !== 'narration'} className="h-full focus-visible:outline focus-visible:outline-primary">
          {narration}
        </div>
        {panel.tab === 'problems' ? (
          <div id="panel-body-problems" role="tabpanel" tabIndex={0} aria-labelledby="panel-tab-problems" className="focus-visible:outline focus-visible:outline-primary">
            {problems}
          </div>
        ) : null}
        {spellcheck !== undefined && panel.tab === 'spellcheck' ? (
          <div id="panel-body-spellcheck" role="tabpanel" tabIndex={0} aria-labelledby="panel-tab-spellcheck" className="focus-visible:outline focus-visible:outline-primary">
            {spellcheck}
          </div>
        ) : null}
      </div>
    </div>
  );
}
