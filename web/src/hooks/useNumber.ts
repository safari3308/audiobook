import { useLingui } from '@lingui/react';

/** Formats a count the way the UI language writes it: "2,009" in English, "2.009" in Vietnamese. */
export function useNumber(): (value: number) => string {
  const { i18n } = useLingui();
  return (value) => i18n.number(value);
}
