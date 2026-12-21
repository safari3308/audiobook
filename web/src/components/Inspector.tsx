import type { ReactNode } from 'react';
import { useLingui } from '@lingui/react/macro';
import type { InspectorTab } from '../lib/layoutStorage';
import { Tabs } from './Tabs';

interface Props {
  tab: InspectorTab;
  onTab: (tab: InspectorTab) => void;
  metadata: ReactNode;
  narration: ReactNode;
  publish: ReactNode;
  exportPanel: ReactNode;
}

/** Right column of the Book workspace: Metadata, Narration, Publish and Export as flat tabs. */
export function Inspector({ tab, onTab, metadata, narration, publish, exportPanel }: Props) {
  const { t } = useLingui();
  const tabs: { id: InspectorTab; label: string; body: ReactNode }[] = [
    { id: 'metadata', label: t`Metadata`, body: metadata },
    { id: 'narration', label: t`Narration`, body: narration },
    { id: 'publish', label: t`Publish`, body: publish },
    { id: 'export', label: t`Export`, body: exportPanel },
  ];
  return (
    <div className="flex h-full min-h-0 flex-col">
      <Tabs
        items={tabs.map((x) => ({ key: x.id, title: x.label, label: x.label }))}
        activeKey={tab}
        onSelect={(key) => onTab(key as InspectorTab)}
        label={t`Inspector tabs`}
        idPrefix="inspector-tab"
        panelId="inspector-panel"
        line="bottom"
      />
      <div role="tabpanel" id="inspector-panel" aria-labelledby={`inspector-tab-${tab}`} className="grid min-h-0 flex-1 content-start gap-4 overflow-y-auto p-4">
        {tabs.find((x) => x.id === tab)?.body}
      </div>
    </div>
  );
}
