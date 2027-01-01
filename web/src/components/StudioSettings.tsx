import { useEffect, useRef, useState } from 'react';
import { Settings } from 'lucide-react';
import { Trans, useLingui } from '@lingui/react/macro';
import type { UILocale } from '../i18n';
import type { TtsReach } from '../lib/ttsProblem';
import { LanguageSwitch } from './LanguageSwitch';
import { LlmSettingsSection } from './LlmSettingsSection';
import { iconButton } from './Menu';
import { Popover } from './Popover';
import { TtsState } from './TtsState';

interface Props {
  locale: UILocale;
  onLocaleChange: (next: UILocale) => void;
  tts: TtsReach;
  defaultOpen?: boolean;
  onCloseSettings?: () => void;
}

/** The gear on the Books page: the interface language, TTS status, and optional LLM settings. */
export function StudioSettings({ locale, onLocaleChange, tts, defaultOpen = false, onCloseSettings }: Props) {
  const { t } = useLingui();
  const [open, setOpen] = useState(defaultOpen);
  const button = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    if (defaultOpen) setOpen(true);
  }, [defaultOpen]);
  const close = () => {
    setOpen(false);
    onCloseSettings?.();
  };
  return (
    <div className="relative">
      <button ref={button} type="button" aria-label={t`Settings`} title={t`Settings`} aria-haspopup="dialog" aria-expanded={open} onClick={() => (open ? close() : setOpen(true))} className={iconButton}>
        <Settings aria-hidden="true" className="size-5" />
      </button>
      {open ? (
        <Popover label={t`Settings`} onClose={close} trigger={button} className="grid max-h-[80vh] w-96 max-w-[calc(100vw-2rem)] gap-4 overflow-y-auto">
          <div className="flex items-center justify-between gap-3 text-sm">
            <Trans>Language</Trans>
            <LanguageSwitch locale={locale} onChange={onLocaleChange} />
          </div>
          <div className="border-t border-surface-highest pt-3 text-sm text-on-surface-variant">
            <TtsState reach={tts} />
          </div>
          <LlmSettingsSection />
        </Popover>
      ) : null}
    </div>
  );
}
