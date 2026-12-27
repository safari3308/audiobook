import { useEffect, useRef } from 'react';

/** Runs `reload` when `revision` changes: something behind the page changed what it shows. */
export function useOnRevision(revision: number | string, reload: () => void) {
  const seen = useRef(revision);
  useEffect(() => {
    if (seen.current === revision) return;
    seen.current = revision;
    reload();
  }, [revision, reload]);
}
