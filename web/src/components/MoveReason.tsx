import { Trans } from '@lingui/react/macro';
import type { Refusal } from '../api/admin';

/** A reason from Hosting about a move, in the Admin's language where Hosting named it. */
export function MoveReason({ error, code, storage = '' }: Refusal) {
  switch (code) {
    case 'storage_full':
      // Hosting's own words say how much is needed and free.
      return (
        <>
          <Trans>Not enough free space in {storage}.</Trans> {error}
        </>
      );
    case 'storage_foreign':
      // Hosting's own words say which name it has to be configured under.
      return (
        <>
          <Trans>{storage} holds another library, or is configured under another name.</Trans> {error}
        </>
      );
    case 'storage_unavailable':
      return <Trans>{storage} cannot be used right now.</Trans>;
    case 'storage_unconfigured':
      return <Trans>{storage} is not configured.</Trans>;
    case 'storage_deleting':
      return <Trans>{storage} is still deleting files. This takes about 10 minutes.</Trans>;
    case 'being_published':
      return <Trans>This book is being published. Try again when that is done.</Trans>;
    case 'already_there':
      return <Trans>The audio is in that storage already.</Trans>;
    case 'audio_moving':
      return <Trans>Its audio is being moved.</Trans>;
    case 'not_published':
      return <Trans>This book is not published any more.</Trans>;
    default:
      return error ? <>{error}</> : <Trans>That did not work. Try again.</Trans>;
  }
}
