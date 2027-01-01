import type { I18n, MessageDescriptor } from '@lingui/core';
import { msg, plural } from '@lingui/core/macro';
import type { ConsoleEntry, Level, Source } from '../api/console';
import { formatBytes } from './formatBytes';

/** The most characters of a message. */
export const MAX_MESSAGE = 500;

export const levelNames: Record<Level, MessageDescriptor> = { info: msg`Info`, warning: msg`Warning`, error: msg`Error` };

export const sourceNames: Record<Source, MessageDescriptor> = {
  import: msg({ message: 'Import', context: 'Console source' }),
  narration: msg({ message: 'Narration', context: 'Console source' }),
  tts: msg({ message: 'TTS service', context: 'Console source' }),
  text: msg({ message: 'Text', context: 'Console source' }),
  audio: msg({ message: 'Audio', context: 'Console source' }),
  publish: msg({ message: 'Publish', context: 'Console source' }),
  export: msg({ message: 'Export', context: 'Console source' }),
  studio: msg({ message: 'Studio', context: 'Console source' }),
};

/** Counts characters as the author sees them, so none is cut in half. */
export function clip(text: string, max: number): string {
  const chars = Array.from(text);
  return chars.length <= max ? text : `${chars.slice(0, max - 1).join('')}…`;
}

/** What failed, for a change of the text that did not happen. */
const textFailures: Record<string, MessageDescriptor> = {
  split: msg`Split failed`,
  'split-undone': msg`Undoing the split failed`,
  merge: msg`Merge failed`,
  'bulk-split': msg`Splitting at headings failed`,
  'bulk-split-undone': msg`Undoing the split at headings failed`,
  reflow: msg`Reflow failed`,
  'reflow-undone': msg`Undoing the Reflow failed`,
  'chapter-deleted': msg`Deleting the chapter failed`,
  'version-restored': msg`Restoring the Version failed`,
  'markdown-applied': msg`Applying Markdown failed`,
  'spellcheck-applied': msg`Applying spell check fixes failed`,
  'proofread-failed': msg`Context proofread failed`,
  'introduction-rewritten': msg`Rewriting the Introduction failed`,
  'split-book': msg`Splitting the book failed`,
};

function sentence(i18n: I18n, e: ConsoleEntry): string {
  const error = e.error ?? '';
  const name = e.name ?? '';
  const text = e.text ?? '';
  const count = e.count ?? 0;
  const skipped = i18n.number(e.skipped ?? 0);
  const total = i18n.number(e.total ?? 0);
  const attempt = e.attempt ?? 0;
  const chunk = e.chunk ?? 0;
  const chunks = e.chunks ?? 0;
  const size = formatBytes(e.bytes ?? 0);
  const number = i18n.number(count);
  const because = (what: MessageDescriptor) => (error ? `${i18n._(what)}: ${error}` : i18n._(what));
  if (e.source === 'text' && e.state === 'failed') return because(textFailures[e.kind] ?? msg`The change failed`);

  switch (e.kind) {
    case 'job-started':
      return i18n._(msg`Narration started.`);
    case 'chunk-started':
      return i18n._(msg`Narrating passage ${chunk} of ${chunks}: ${text}`);
    case 'chunk-done':
      return e.cached ? i18n._(msg`Passage ${chunk} of ${chunks} taken from cache: ${text}`) : i18n._(msg`Narrated passage ${chunk} of ${chunks}: ${text}`);
    case 'chapter-done':
      return i18n._(msg`Chapter narrated.`);
    case 'chapter-failed':
      return because(msg`Chapter failed`);
    case 'job-ended': {
      const state = e.state ?? e.job?.state;
      if (state === 'done') return i18n._(msg`Narration finished.`);
      if (state === 'cancelled') return i18n._(msg`Narration paused.`);
      return i18n._(msg`${plural(count, { one: 'Narration ended, # chapter failed.', other: 'Narration ended, # chapters failed.' })}`);
    }
    case 'tts-unreachable':
      return count ? i18n._(msg`The TTS service is not available (status ${count}).`) : because(msg`The TTS service is not reachable`);
    case 'tts-reachable':
      return i18n._(msg`The TTS service is reachable again.`);
    case 'tts-refused':
      return i18n._(msg`The TTS service refused the access token (status ${count}).`);
    case 'tts-retry':
      return `${i18n._(msg`Trying passage ${chunk} again (attempt ${attempt})`)}${error ? `: ${error}` : ''}`;
    case 'audio-cleared':
      return e.chapterId ? i18n._(msg`Audio of the chapter cleared.`) : i18n._(msg`${plural(count, { one: 'Audio of # chapter cleared.', other: 'Audio of # chapters cleared.' })}`);
    case 'audio-clear-failed':
      return because(msg`Audio could not be cleared`);
    case 'cache-cleared':
      return i18n._(msg`Chunk cache cleared (${size}).`);
    case 'cache-clear-failed':
      return because(msg`The chunk cache could not be cleared`);
    case 'import-started':
      return i18n._(msg`Import of ${name} started.`);
    case 'import-done':
      return i18n._(msg`${plural(count, { one: 'Imported, # chapter found.', other: 'Imported, # chapters found.' })}`) + (name ? ` (${name})` : '');
    case 'import-failed':
      return `${name ? i18n._(msg`Import of ${name} failed`) : i18n._(msg`Import failed`)}: ${error}`;
    case 'import-cancelled':
      return name ? i18n._(msg`Import of ${name} was cancelled.`) : i18n._(msg`Import cancelled.`);
    case 'split':
      return i18n._(msg`${plural(count, { one: 'Chapter split, # new chapter.', other: 'Chapter split, # new chapters.' })}`);
    case 'split-undone':
      return i18n._(msg`Split undone.`);
    case 'split-book':
      return i18n._(msg`${plural(count, { one: 'Book split into # new book.', other: 'Book split into # new books.' })}`);
    case 'merge':
      return i18n._(msg`Merged with the next chapter.`);
    case 'bulk-split':
      return i18n._(msg`${plural(count, { one: 'Split at headings, # new chapter.', other: 'Split at headings, # new chapters.' })}`);
    case 'bulk-split-undone':
      return i18n._(msg`Split at headings undone: ${number} restored, ${skipped} skipped.`);
    case 'reflow':
      return i18n._(msg`${plural(count, { one: 'Reflowed # chapter.', other: 'Reflowed # chapters.' })}`);
    case 'reflow-undone':
      return i18n._(msg`Reflow undone: ${number} restored, ${skipped} skipped.`);
    case 'chapter-deleted':
      return i18n._(msg`Chapter deleted.`);
    case 'version-restored':
      return i18n._(msg`Version ${count} restored.`);
    case 'markdown-applied':
      return i18n._(msg`Markdown applied.`);
    case 'spellcheck-applied':
      return i18n._(msg`${plural(count, { one: 'Spell check applied # fix.', other: 'Spell check applied # fixes.' })}`);
    case 'proofread-started':
      return name ? i18n._(msg`Context proofread started (${name}).`) : i18n._(msg`Context proofread started.`);
    case 'proofread-batch':
      return i18n._(msg`Context proofread batch ${chunk} of ${chunks} (${count} new, ${skipped} cached).`);
    case 'proofread-done':
      return i18n._(msg`${plural(total, { one: 'Context proofread finished: # issue.', other: 'Context proofread finished: # issues.' })}`);
    case 'proofread-cancelled':
      return i18n._(msg`Context proofread cancelled.`);
    case 'proofread-failed':
      return because(msg`Context proofread failed`);
    case 'introduction-rewritten':
      return i18n._(msg`Introduction rewritten.`);
    case 'publish-started':
      return i18n._(msg`Publish started.`);
    case 'publish-checked':
      return i18n._(msg`${plural(count, { one: 'Book checked: # file', other: 'Book checked: # files' })}`) + `, ${size}.`;
    case 'publish-files':
      return i18n._(msg`Files to send: ${number}, already on Hosting: ${skipped} (${size}).`);
    case 'publish-retry':
      return `${i18n._(msg`Publishing, attempt ${attempt}`)}${error ? `: ${error}` : ''}`;
    case 'publish-done':
      return i18n._(msg`Published: ${number} of ${total} files sent, ${size}.`);
    case 'publish-failed':
      return because(msg`Publish failed`);
    case 'publish-cancelled':
      return i18n._(msg`Publish cancelled.`);
    case 'publish-conflict':
      return i18n._(msg`The book is already on Hosting. Nothing was sent.`);
    case 'publish-unpublished':
      return i18n._(msg`Book removed from Hosting.`);
    case 'publish-unpublish-failed':
      return because(msg`Unpublish failed`);
    case 'connection-connected':
      return i18n._(msg`Connected to ${name}.`);
    case 'connection-disconnected':
      return i18n._(msg`Disconnected from ${name}.`);
    case 'connection-refused':
      return i18n._(msg`${name} no longer accepts this Studio. Connect again.`);
    case 'export-done':
      return i18n._(msg`${plural(count, { one: 'EPUB exported: # chapter', other: 'EPUB exported: # chapters' })}`) + `, ${size}.`;
    case 'export-failed':
      return because(msg`Export failed`);
    case 'export-cancelled':
      return i18n._(msg`Export cancelled.`);
    case 'studio-started':
      return i18n._(msg`Studio started, version ${name}.`);
    case 'request-failed':
      return `${i18n._(msg`A request failed inside Studio`)} (${name})${error ? `: ${error}` : ''}`;
    default:
      return error ? `${e.kind}: ${error}` : e.kind;
  }
}

/** The sentence of an entry in the author's language. */
export function consoleMessage(i18n: I18n, e: ConsoleEntry): string {
  return clip(sentence(i18n, e), MAX_MESSAGE);
}
