import { useEffect, useRef, type ReactNode } from 'react';
import { X } from 'lucide-react';
import { useLingui } from '@lingui/react/macro';
import type { DrawerTab } from '../hooks/useBookDrawer';
import { iconButton } from './Menu';
import { Tabs } from './Tabs';

interface Props {
  tab: DrawerTab;
  /** Changes on every request to open a tab: focus then goes to that tab. */
  opened: number;
  /** Changes when saved details were loaded again. */
  saved: string;
  onTab: (tab: DrawerTab) => void;
  onClose: () => void;
  /** Stays mounted while the drawer is open, so looking at another tab does not lose unsaved details. */
  details: ReactNode;
  publish: ReactNode;
  exportPanel: ReactNode;
}

/**
 * The drawer over the right side of the workspace. It is not modal: the Chapter list stays usable, and so does the Chapter
 * on a wide window, where BookPage makes room for its 440 px.
 */
export function BookDrawer({ tab, opened, saved, onTab, onClose, details, publish, exportPanel }: Props) {
  const { t } = useLingui();
  const root = useRef<HTMLElement>(null);
  useEffect(() => {
    root.current?.querySelector<HTMLElement>('[role="tab"][aria-selected="true"]')?.focus();
  }, [opened]);
  // Saving disables and then replaces the form; the focus that was in it stays in the drawer.
  useEffect(() => {
    if (saved && (!document.activeElement || document.activeElement === document.body)) root.current?.querySelector<HTMLElement>('[role="tab"][aria-selected="true"]')?.focus();
  }, [saved]);
  const tabs: { key: DrawerTab; title: string }[] = [
    { key: 'details', title: t`Book details` },
    { key: 'publish', title: t`Publish` },
    { key: 'export', title: t`Export` },
  ];
  return (
    <aside ref={root} data-drawer="" role="dialog" aria-label={tabs.find((x) => x.key === tab)?.title} className="absolute inset-y-0 right-0 z-20 flex w-[440px] flex-col border-l border-surface-highest bg-background shadow-2xl">
      <div className="flex shrink-0 bg-surface-low">
        <div className="min-w-0 flex-1">
          <Tabs items={tabs.map((x) => ({ ...x, label: x.title }))} activeKey={tab} onSelect={(key) => onTab(key as DrawerTab)} label={t`Book panels`} idPrefix="drawer-tab" panelId="drawer-panel" line="bottom" />
        </div>
        <div className="flex items-center border-b border-surface-high px-1">
          <button type="button" aria-label={t`Close panel`} title={t`Close panel`} onClick={onClose} className={iconButton}>
            <X aria-hidden="true" className="size-4" />
          </button>
        </div>
      </div>
      <div role="tabpanel" id="drawer-panel" aria-labelledby={`drawer-tab-${tab}`} className="min-h-0 flex-1 overflow-y-auto p-4">
        <div className={tab === 'details' ? 'grid gap-4' : 'hidden'}>{details}</div>
        {tab === 'publish' ? publish : null}
        {tab === 'export' ? exportPanel : null}
      </div>
    </aside>
  );
}
