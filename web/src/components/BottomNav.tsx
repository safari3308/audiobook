import { NavLink } from 'react-router-dom';
import { Trans, useLingui } from '@lingui/react/macro';
import { Download, Headphones, Library, Settings } from 'lucide-react';

const linkClass = ({ isActive }: { isActive: boolean }) =>
  `flex min-h-14 flex-1 flex-col items-center justify-center gap-1 rounded-xl text-xs font-medium ${
    isActive ? 'bg-accent text-on-primary' : 'text-on-surface-variant'
  }`;

export function BottomNav() {
  const { t } = useLingui();
  return (
    <nav
      aria-label={t`Primary`}
      className="fixed inset-x-0 bottom-0 flex gap-1 border-t border-surface-high bg-surface-low p-2 pb-[max(0.5rem,env(safe-area-inset-bottom))]"
    >
      <NavLink to="/" end className={linkClass}>
        <Library size={22} aria-hidden />
        <span>
          <Trans>Library</Trans>
        </span>
      </NavLink>
      <NavLink to="/reading" className={linkClass}>
        <Headphones size={22} aria-hidden />
        <span>
          <Trans>Reading</Trans>
        </span>
      </NavLink>
      <NavLink to="/downloads" className={linkClass}>
        <Download size={22} aria-hidden />
        <span>
          <Trans>Downloads</Trans>
        </span>
      </NavLink>
      <NavLink to="/settings" className={linkClass}>
        <Settings size={22} aria-hidden />
        <span>
          <Trans>Settings</Trans>
        </span>
      </NavLink>
    </nav>
  );
}
