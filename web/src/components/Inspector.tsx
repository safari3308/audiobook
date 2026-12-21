import { useState, type ReactNode } from 'react';
import { Trans } from '@lingui/react/macro';

type Tab = 'metadata' | 'narration' | 'publish';

interface Props {
  metadata: ReactNode;
  narration: ReactNode;
  publish: ReactNode;
}

/** Right column of the Book workspace: Metadata, Narration and Publish as tabs. */
export function Inspector({ metadata, narration, publish }: Props) {
  const [tab, setTab] = useState<Tab>('metadata');
  const tabs: { id: Tab; label: ReactNode; body: ReactNode }[] = [
    { id: 'metadata', label: <Trans>Metadata</Trans>, body: metadata },
    { id: 'narration', label: <Trans>Narration</Trans>, body: narration },
    { id: 'publish', label: <Trans>Publish</Trans>, body: publish },
  ];
  return (
    <div className="flex h-full min-h-0 flex-col">
      <div role="tablist" className="flex gap-1 border-b border-surface-high p-2">
        {tabs.map((t) => (
          <button
            key={t.id}
            type="button"
            role="tab"
            id={`inspector-tab-${t.id}`}
            aria-selected={tab === t.id}
            aria-controls="inspector-panel"
            onClick={() => setTab(t.id)}
            className={`min-h-9 flex-1 rounded-lg px-3 text-sm ${tab === t.id ? 'bg-surface-high font-semibold text-primary' : 'text-on-surface-variant'}`}
          >
            {t.label}
          </button>
        ))}
      </div>
      <div role="tabpanel" id="inspector-panel" aria-labelledby={`inspector-tab-${tab}`} className="grid min-h-0 flex-1 content-start gap-4 overflow-y-auto p-4">
        {tabs.find((t) => t.id === tab)?.body}
      </div>
    </div>
  );
}
