import { useLingui } from '@lingui/react/macro';
import type { ContributorRole } from '../api/books';

/** What each Contributor role is called in the current language. */
export function useRoleNames(): Record<ContributorRole, string> {
  const { t } = useLingui();
  return {
    trl: t`Translator`,
    edt: t`Editor`,
    ill: t`Illustrator`,
    com: t`Compiler`,
    pbl: t`Publisher`,
    ctb: t`Contributor`,
  };
}
