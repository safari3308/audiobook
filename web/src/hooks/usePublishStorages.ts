import { useCallback, useEffect, useRef, useState } from 'react';
import { ApiError } from '../api/books';
import { publishApi, type PublishPlaces } from '../api/publish';

const NOWHERE: PublishPlaces = { storages: [], published: false, audioBytes: 0, otherBytes: 0 };

/**
 * Where the audio of a Book can go. Hosting is asked when `key` changes, which is null while it is too early, and
 * by `ask`. `ask` answers null when Hosting could not be asked; `failed` says so until an answer arrives.
 */
export function usePublishStorages(bookId: string, key: string | null) {
  const [places, setPlaces] = useState<PublishPlaces | null>(null);
  const [failed, setFailed] = useState(false);
  const [picked, pick] = useState('');
  // Only the answer to the latest question counts.
  const latest = useRef(0);

  const ask = useCallback(async (): Promise<PublishPlaces | null> => {
    const mine = ++latest.current;
    let answer: PublishPlaces | null;
    try {
      answer = await publishApi.storages(bookId);
    } catch (err) {
      answer = err instanceof ApiError && err.status === 404 ? NOWHERE : null;
    }
    if (mine === latest.current) {
      setFailed(answer === null);
      if (answer) setPlaces(answer);
    }
    return answer;
  }, [bookId]);

  const wanted = key !== null;
  useEffect(() => {
    if (wanted) void ask();
  }, [ask, wanted, key]);

  return { places, failed, picked, pick, ask };
}
