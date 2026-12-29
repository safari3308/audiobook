import { useSyncExternalStore } from 'react';

function onVisibility(changed: () => void) {
  document.addEventListener('visibilitychange', changed);
  return () => document.removeEventListener('visibilitychange', changed);
}
const isVisible = () => document.visibilityState !== 'hidden';

/** Whether the page can be seen, so that nothing is polled for a page nobody looks at. */
export const useVisible = (): boolean => useSyncExternalStore(onVisibility, isVisible);
