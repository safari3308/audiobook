import { useRef, useState } from 'react';
import { Settings } from 'lucide-react';
import { Trans, useLingui } from '@lingui/react/macro';
import type { UILocale } from '../i18n';
import type { TtsReach } from '../lib/ttsProblem';
import { LanguageSwitch } from './LanguageSwitch';
import { iconButton } from './Menu';
import { Popover } from './Popover';
import { TtsState } from './TtsState';

interface Props {
  locale: UILocale;
  onLocaleChange: (next: UILocale) => void;
  tts: TtsReach;
}

/** The gear on the Books page: the interface language and whether the TTS service answers. */
export function StudioSettings({ locale, onLocaleChange, tts }: Props) {
  const { t } = useLingui();
  const [open, setOpen] = useState(false);
  const button = useRef<HTMLButtonElement>(null);
  return (
    <div className="relative">
      <button ref={button} type="button" aria-label={t`Settings`} title={t`Settings`} aria-haspopup="dialog" aria-expanded={open} onClick={() => setOpen((v) => !v)} className={iconButton}>
        <Settings aria-hidden="true" className="size-5" />
      </button>
      {open ? (
        <Popover label={t`Settings`} onClose={() => setOpen(false)} trigger={button} className="grid w-64 gap-4">
          <div className="flex items-center justify-between gap-3 text-sm">
            <Trans>Language</Trans>
            <LanguageSwitch locale={locale} onChange={onLocaleChange} />
          </div>
          <div className="border-t border-surface-highest pt-3 text-sm text-on-surface-variant">
            <TtsState reach={tts} />
          </div>
        </Popover>
      ) : null}
    </div>
  );
}
