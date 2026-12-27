import { ListFilter } from 'lucide-react';
import { useLingui } from '@lingui/react/macro';
import { STATE_FILTERS, type StateFilter } from '../lib/chapterFilter';
import { Menu } from './Menu';

/** The names of the state filters, for the menu, the button and the list's footer. */
export function useFilterNames(): Record<StateFilter, string> {
  const { t } = useLingui();
  return {
    all: t`All`,
    'not-narrated': t`Not narrated`,
    outdated: t`Outdated`,
    failed: t`Failed`,
    'text-only': t`Text only`,
    'leave-out': t`Leave out`,
    gaps: t`Number gaps`,
  };
}

/** The filter button next to the search field. An active filter shows its name on the button. */
export function ChapterFilterMenu({ filter, onFilter }: { filter: StateFilter; onFilter: (next: StateFilter) => void }) {
  const { t } = useLingui();
  const names = useFilterNames();
  const active = filter !== 'all';
  return (
    <Menu
      label={active ? t`Filter chapters: ${names[filter]}` : t`Filter chapters`}
      actions={() => STATE_FILTERS.map((id) => ({ id, label: names[id], checked: id === filter, onSelect: () => onFilter(id) }))}
      className={`flex h-9 shrink-0 items-center gap-1.5 rounded-lg border px-2 text-xs ${active ? 'border-primary text-primary' : 'border-surface-highest text-on-surface-variant'} hover:bg-surface-high`}
    >
      <ListFilter aria-hidden="true" className="size-4" />
      {active ? <span className="max-w-28 truncate">{names[filter]}</span> : null}
    </Menu>
  );
}
