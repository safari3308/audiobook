import { Trans } from '@lingui/react/macro';
import { CURRENT_CHAPTER_ID } from './ListenChapters';

/** Brings the Listener's Chapter into view and puts the keyboard on it. The page itself opens at its top. */
export function CurrentChapterLink() {
  const go = () => {
    const item = document.getElementById(CURRENT_CHAPTER_ID);
    const show = () => item?.scrollIntoView?.({ block: 'center' });
    show();
    item?.querySelector('a')?.focus({ preventScroll: true });
    // The heights of the Chapters above are estimates until they are drawn; the second look corrects them.
    requestAnimationFrame(show);
  };
  return (
    <a
      href={`#${CURRENT_CHAPTER_ID}`}
      onClick={(e) => {
        e.preventDefault();
        go();
      }}
      className="min-h-11 content-center justify-self-start text-sm text-primary"
    >
      <Trans>Go to current Chapter</Trans>
    </a>
  );
}
