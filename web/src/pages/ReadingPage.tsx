import { Link } from 'react-router-dom';
import { Trans } from '@lingui/react/macro';

interface Last {
  bookId: string;
  chapterId: string;
  title: string;
}

function readLast(): Last | null {
  try {
    const v = JSON.parse(localStorage.getItem('audiobook.last') ?? 'null') as Last | null;
    return v && v.bookId && v.chapterId ? v : null;
  } catch {
    return null;
  }
}

/** Where this device left off (until sign-in brings Progress across devices). */
export function ReadingPage() {
  const last = readLast();
  if (!last) {
    return (
      <p className="text-on-surface-variant">
        <Trans>You have not started a book on this device.</Trans>
      </p>
    );
  }
  return (
    <Link
      to={`/books/${last.bookId}/chapters/${last.chapterId}`}
      className="grid gap-1 rounded-2xl bg-surface-low p-4"
    >
      <span className="text-xs text-on-surface-variant">
        <Trans>Continue</Trans>
      </span>
      <span className="font-semibold">{last.title}</span>
    </Link>
  );
}
