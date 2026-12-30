import { createContext, useContext } from 'react';
import type { Me, MeState } from '../api/auth';

export interface HostingAuthValue {
  meState: MeState | { status: 'loading' };
  me: Me | null;
  open: boolean;
}

export const HostingAuthContext = createContext<HostingAuthValue | null>(null);

/** Reads shared Hosting sign-in state owned by HostingRoot. */
export function useHostingAuth(): HostingAuthValue {
  const ctx = useContext(HostingAuthContext);
  if (!ctx) throw new Error('useHostingAuth must be used inside HostingRoot');
  return ctx;
}
