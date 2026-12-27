import type { ReactNode } from 'react';
import { useLingui } from '@lingui/react/macro';
import { Sheet } from './Sheet';

/** The full player over the page. Mounted only while open. */
export function PlayerSheet({ children, onClose }: { children: ReactNode; onClose: () => void }) {
  const { t } = useLingui();
  return (
    <Sheet label={t`Playback`} closeLabel={t`Close the player`} onClose={onClose}>
      {children}
    </Sheet>
  );
}
