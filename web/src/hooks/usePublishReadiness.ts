import { useEffect, useState } from 'react';
import { publishApi, type PublishReadiness } from '../api/publish';

/**
 * Readiness of a Book for Publish. The answer is returned only while it belongs to the current `key`, so
 * after a change the caller sees null (checking) instead of the previous answer. A failed check is null too.
 */
export function usePublishReadiness(bookId: string, key: string): PublishReadiness | null {
  const want = `${bookId}:${key}`;
  const [got, setGot] = useState<{ key: string; data: PublishReadiness | null } | null>(null);

  useEffect(() => {
    let cancelled = false;
    publishApi.readiness(bookId).then(
      (data) => !cancelled && setGot({ key: want, data }),
      () => !cancelled && setGot({ key: want, data: null })
    );
    return () => {
      cancelled = true;
    };
  }, [bookId, want]);

  return got?.key === want ? got.data : null;
}
