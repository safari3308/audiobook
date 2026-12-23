import { useEffect, useRef } from 'react';

/** Runs `reload` when a command on the Book changed Chapter texts behind the page. */
export function useOnRevision(revision: number, reload: () => void) {
  const seen = useRef(revision);
  useEffect(() => {
    if (seen.current === revision) return;
    seen.current = revision;
    reload();
  }, [revision, reload]);
}
