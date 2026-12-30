import { createContext, useContext } from 'react';
import type { Me } from '../api/auth';
import type { AdminLibrary } from '../hooks/useAdminLibrary';
import type { AudioMoves } from '../hooks/useAudioMoves';
import type { StorageSettingsController } from '../hooks/useStorageSettings';
import type { useStudios } from '../hooks/useStudios';

export type StudiosController = ReturnType<typeof useStudios>;

export interface AdminContextValue {
  me: Me | null;
  studios: StudiosController;
  library: AdminLibrary;
  settings: StorageSettingsController;
  moves: AudioMoves;
}

export const AdminContext = createContext<AdminContextValue | null>(null);

/** Reads the lifted Hosting Admin controllers provided by AdminShell. */
export function useAdminContext(): AdminContextValue {
  const ctx = useContext(AdminContext);
  if (!ctx) throw new Error('useAdminContext must be used inside AdminShell');
  return ctx;
}
