import { useCallback, useState } from 'react';
import { browserStorage, loadLayout, saveLayout, type InspectorTab } from '../lib/layoutStorage';

/** The Inspector's open tab, remembered per Book. */
export function useInspectorTab(bookId: string): [InspectorTab, (tab: InspectorTab) => void] {
  const [tab, setTab] = useState<InspectorTab>(() => loadLayout(browserStorage(), bookId).inspector);
  const choose = useCallback(
    (next: InspectorTab) => {
      setTab(next);
      saveLayout(browserStorage(), bookId, { inspector: next });
    },
    [bookId]
  );
  return [tab, choose];
}
