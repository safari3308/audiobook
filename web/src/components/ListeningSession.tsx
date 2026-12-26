import { useListening } from '../hooks/useListeningSession';
import { useSessionRunner } from '../hooks/useSessionRunner';
import type { Session } from '../lib/listeningSession';

/** Runs the Listening Session above the pages. It draws nothing; the pages read the session. */
export function ListeningSession() {
  const session = useListening((s) => s.session);
  // One instance per session, so nothing of the previous Chapter (audio, text, timings) can leak in.
  return session ? <Runner key={session.serial} session={session} /> : null;
}

function Runner({ session }: { session: Session }) {
  useSessionRunner(session);
  return null;
}
