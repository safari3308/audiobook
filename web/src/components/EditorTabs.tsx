import { Headphones, Pin } from 'lucide-react';
import { useLingui } from '@lingui/react/macro';
import type { ChapterStat } from '../api/books';
import { choiceOf } from '../lib/chapterChoice';
import type { EditorTab } from '../lib/tabs';
import { Tabs, type TabItem } from './Tabs';
import type { MenuAction } from './Menu';

interface Props {
  tabs: EditorTab[];
  activeKey: string | null;
  chapters: Map<string, ChapterStat>;
  onSelect: (key: string) => void;
  onClose: (key: string) => void;
  onCloseOthers: (key: string) => void;
  onCloseAll: () => void;
  onPin: (key: string, pinned: boolean) => void;
  /** Id of the element showing the active tab's page. */
  panelId: string;
}

/** The tab strip above the Chapter editor: one tab per open Chapter editor or Preview. */
export function EditorTabs({ tabs, activeKey, chapters, onSelect, onClose, onCloseOthers, onCloseAll, onPin, panelId }: Props) {
  const { t } = useLingui();
  const items: TabItem[] = tabs.map((tab) => {
    const chapter = chapters.get(tab.chapterId);
    const title = chapter?.title ?? tab.chapterId;
    const icon = tab.kind === 'preview' ? <Headphones aria-hidden="true" className="size-3.5 shrink-0 text-primary" /> : tab.pinned ? <Pin aria-hidden="true" className="size-3.5 shrink-0 text-primary" /> : null;
    const label = tab.kind === 'preview' ? <><span className="sr-only">{t`Preview:`} </span>{title}</> : title;
    return { key: tab.key, label, title: tab.kind === 'preview' ? t`${title} (preview)` : title, icon, italic: !tab.pinned, dimmed: chapter !== undefined && choiceOf(chapter) === 'leaveOut' };
  });
  const menu = (key: string): MenuAction[] => {
    const tab = tabs.find((x) => x.key === key);
    return [
      { id: 'close', label: t`Close`, onSelect: () => onClose(key) },
      { id: 'others', label: t`Close others`, onSelect: () => onCloseOthers(key), disabled: tabs.length < 2 },
      { id: 'all', label: t`Close all`, onSelect: onCloseAll },
      { id: 'pin', label: tab?.pinned ? t`Unpin` : t`Pin`, onSelect: () => onPin(key, !tab?.pinned) },
    ];
  };
  return (
    <Tabs
      items={items}
      activeKey={activeKey}
      onSelect={onSelect}
      label={t`Open chapters`}
      idPrefix="editor-tab"
      panelId={panelId}
      activation="manual"
      onClose={onClose}
      menu={menu}
      overflowList
    />
  );
}
