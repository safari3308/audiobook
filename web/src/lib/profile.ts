import type { Me } from '../api/auth';

export interface ProfileSummary {
  initial: string;
  /** Listener name or email, or null when the server did not provide either. */
  displayName: string | null;
  /** Secondary email line when distinct from displayName. */
  email: string | null;
  isAdmin: boolean;
  canSignOut: boolean;
}

/** Computes a safe avatar initial and display labels for the signed-in Listener (including dev mode). */
export function getProfileSummary(me: Me | null): ProfileSummary {
  const rawName = me?.name?.trim() ?? '';
  const rawEmail = me?.email?.trim() ?? '';
  const displayName = rawName || rawEmail || null;
  const firstChar = displayName ? Array.from(displayName)[0] : undefined;
  return {
    initial: firstChar ? firstChar.toLocaleUpperCase() : '?',
    displayName,
    email: rawEmail && rawEmail !== displayName ? rawEmail : null,
    isAdmin: me?.role === 'admin',
    canSignOut: Boolean(me && me.sub !== 'dev'),
  };
}
