import { Trans, useLingui } from '@lingui/react/macro';
import type { Freed } from '../api/publish';
import { formatBytes } from '../lib/formatBytes';

/**
 * What the question before an Unpublish in Studio and before a Delete on Hosting says (spec 037, FR-28). The
 * space is left out when it is not known.
 */
export function RemovalFacts({ title, frees }: { title: string; frees: Freed[] }) {
  const { t, i18n } = useLingui();
  const space = new Intl.ListFormat(i18n.locale).format(
    frees.map(({ storage, bytes }) => {
      // Hosting and its limits count 1 GB as 10^9 bytes.
      const amount = formatBytes(bytes, 1000);
      return t`${amount} in ${storage}`;
    }),
  );
  return (
    <span className="break-words">
      <Trans>
        Listeners cannot open "{title}" any more. Their Progress and Bookmarks are kept. The Book in Studio is not touched and can be published again.
      </Trans>
      {space ? (
        <>
          {' '}
          <Trans>This frees {space}.</Trans>
        </>
      ) : null}
    </span>
  );
}
