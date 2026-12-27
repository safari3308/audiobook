import { Plural, Trans } from '@lingui/react/macro';
import type { PublishReadiness } from '../api/publish';
import { useNumber } from '../hooks/useNumber';
import { LostChapters } from './LostChapters';

const WARNING = 'rounded-lg bg-surface-high p-3 text-sm text-error';

/** What a publish would send now, and what stands in its way. */
export function PublishSummary({ bookId, ready, noAudio }: { bookId: string; ready: PublishReadiness; noAudio: boolean }) {
  const number = useNumber();
  const done = number(ready.ready);
  const total = number(ready.included);
  const files = number(ready.files);
  const later = number(ready.filesWithAllAudio);
  const max = number(ready.maxFiles);
  const lose = ready.lose;
  return (
    <>
      {ready.narratedText > 0 && ready.ready === ready.included ? (
        <p role="status" className="text-sm">
          <Plural value={ready.included} one="The # chapter set to Narrate is narrated and ready." other="All # chapters set to Narrate are narrated and ready." />
        </p>
      ) : null}
      {ready.readyText > 0 && ready.ready < ready.included ? (
        <p role="status" className="text-sm">
          <Trans>Audio for {done} of {total} chapters. The others are published as text; publish again when more are narrated.</Trans>
        </p>
      ) : null}
      {ready.narratedText > 0 && ready.textOnly > 0 ? (
        <p role="status" className="text-sm">
          <Plural value={ready.textOnly} one="# chapter is published as text only." other="# chapters are published as text only." />
        </p>
      ) : null}
      {ready.earlierVoice > 0 ? (
        <p role="status" className="text-sm">
          <Plural
            value={ready.earlierVoice}
            one="# chapter has audio made with an earlier voice or speed. It is published with that audio."
            other="# chapters have audio made with an earlier voice or speed. They are published with that audio."
          />
        </p>
      ) : null}
      {ready.narratedText === 0 ? (
        <p role="alert" className={WARNING}>
          <Trans>No chapter of the text is set to Narrate. Publishing needs at least one with audio.</Trans>
        </p>
      ) : noAudio ? (
        <p role="alert" className={WARNING}>
          <Trans>No chapter of the text has audio yet. Narrate one before publishing.</Trans>
        </p>
      ) : null}
      {ready.overLimit === 'files' ? (
        <p role="alert" className={WARNING}>
          <Trans>This book needs {files} files and Hosting accepts at most {max}. Set chapters to Text only or Leave out, or split it into two books.</Trans>
        </p>
      ) : null}
      {ready.overLimit === 'size' ? (
        <p role="alert" className={WARNING}>
          <Trans>The chapter titles and file list of this book are over Hosting's size limit. Shorten long titles, set chapters to Leave out or split it into two books.</Trans>
        </p>
      ) : null}
      {!ready.overLimit && ready.overLimitLater === 'files' ? (
        <p role="status" className="text-sm text-on-surface-variant">
          <Trans>With audio for every chapter this book needs at least {later} files and Hosting accepts at most {max}. You can publish now, but not all of it.</Trans>
        </p>
      ) : null}
      {!ready.overLimit && ready.overLimitLater === 'size' ? (
        <p role="status" className="text-sm text-on-surface-variant">
          <Trans>With audio for every chapter this book is over Hosting's size limit. You can publish now, but not all of it.</Trans>
        </p>
      ) : null}
      {lose.count > 0 ? (
        <div className="grid gap-2 rounded-lg bg-surface-high p-3 text-sm">
          <p role="alert" className="text-error">
            <Plural
              value={lose.count}
              one="Listeners would lose the audio of # chapter. Narrate it first, or confirm when publishing that it goes out as text for now."
              other="Listeners would lose the audio of # chapters. Narrate them first, or confirm when publishing that they go out as text for now."
            />
          </p>
          <LostChapters lose={lose} bookId={bookId} />
        </div>
      ) : null}
    </>
  );
}
