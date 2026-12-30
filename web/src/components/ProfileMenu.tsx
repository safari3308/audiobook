import { useRef, useState } from 'react';
import { Link, useLocation } from 'react-router-dom';
import { LogOut, Settings, Shield } from 'lucide-react';
import { Trans, useLingui } from '@lingui/react/macro';
import type { Me } from '../api/auth';
import { useHostingSignOut } from '../hooks/useHostingSignOut';
import { getProfileSummary } from '../lib/profile';
import { Popover } from './Popover';

interface Props {
  me: Me | null;
}

/** Circular avatar button in Hosting headers opening account details, Settings, Admin and Sign out. */
export function ProfileMenu({ me }: Props) {
  const { t } = useLingui();
  const location = useLocation();
  const [open, setOpen] = useState(false);
  const [lastKey, setLastKey] = useState(location.key);
  if (lastKey !== location.key) {
    setLastKey(location.key);
    setOpen(false);
  }
  const trigger = useRef<HTMLButtonElement>(null);
  const { signOut, failed } = useHostingSignOut();
  const profile = getProfileSummary(me);
  const label = profile.displayName ?? t`Listener`;

  return (
    <div className="relative">
      <button
        ref={trigger}
        type="button"
        aria-label={t`Account menu`}
        aria-haspopup="dialog"
        aria-expanded={open}
        onClick={() => setOpen((v) => !v)}
        className={`flex size-11 items-center justify-center rounded-full border text-sm font-semibold transition-colors ${
          open
            ? 'border-accent bg-accent text-on-primary'
            : 'border-surface-highest bg-surface-high text-primary hover:border-outline'
        }`}
      >
        <span aria-hidden="true">{profile.initial}</span>
      </button>
      {open ? (
        <Popover
          label={t`Account menu`}
          onClose={() => setOpen(false)}
          trigger={trigger}
          padding="p-2"
          className="grid w-64 gap-1"
        >
          <div className="flex items-center gap-3 px-3 py-2">
            <span
              aria-hidden="true"
              className="flex size-9 shrink-0 items-center justify-center rounded-full bg-surface-high text-sm font-semibold text-primary"
            >
              {profile.initial}
            </span>
            <div className="min-w-0 flex-1 text-sm">
              <p className="truncate font-medium text-on-surface">{label}</p>
              {profile.email ? (
                <p className="truncate text-xs text-on-surface-variant">{profile.email}</p>
              ) : null}
            </div>
          </div>
          <div className="my-1 border-t border-surface-highest" />
          <Link
            to="/settings"
            onClick={() => setOpen(false)}
            className="flex min-h-11 items-center gap-3 rounded-lg px-3 text-sm text-on-surface hover:bg-surface-high"
          >
            <Settings size={18} aria-hidden="true" className="shrink-0 text-on-surface-variant" />
            <span>
              <Trans>Settings</Trans>
            </span>
          </Link>
          {profile.isAdmin ? (
            <Link
              to="/admin"
              onClick={() => setOpen(false)}
              className="flex min-h-11 items-center gap-3 rounded-lg px-3 text-sm text-on-surface hover:bg-surface-high"
            >
              <Shield size={18} aria-hidden="true" className="shrink-0 text-on-surface-variant" />
              <span>
                <Trans>Admin</Trans>
              </span>
            </Link>
          ) : null}
          {profile.canSignOut ? (
            <>
              <div className="my-1 border-t border-surface-highest" />
              <button
                type="button"
                onClick={signOut}
                className="flex min-h-11 w-full items-center gap-3 rounded-lg px-3 text-left text-sm text-error hover:bg-surface-high"
              >
                <LogOut size={18} aria-hidden="true" className="shrink-0" />
                <span>
                  <Trans>Sign out</Trans>
                </span>
              </button>
              {failed ? (
                <p role="alert" className="px-3 pb-2 text-xs text-error">
                  <Trans>Could not sign out. Check the connection.</Trans>
                </p>
              ) : null}
            </>
          ) : null}
        </Popover>
      ) : null}
    </div>
  );
}
