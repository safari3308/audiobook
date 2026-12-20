import { useLingui } from '@lingui/react/macro';
import type { UILocale } from '../i18n';

interface Props {
  locale: UILocale;
  onChange: (next: UILocale) => void;
}

const OPTIONS: { code: UILocale; label: string }[] = [
  { code: 'en', label: 'English' },
  { code: 'vi', label: 'Tiếng Việt' },
];

export function LanguageSwitch({ locale, onChange }: Props) {
  const { t } = useLingui();
  return (
    <div role="group" aria-label={t`Language`} className="flex rounded-full bg-surface-high p-1 text-xs font-semibold">
      {OPTIONS.map(({ code, label }) => (
        <button
          key={code}
          type="button"
          lang={code}
          aria-label={label}
          aria-pressed={locale === code}
          onClick={() => onChange(code)}
          className={`min-h-11 min-w-11 rounded-full px-3 ${
            locale === code ? 'bg-accent text-on-primary' : 'text-on-surface-variant'
          }`}
        >
          {code.toUpperCase()}
        </button>
      ))}
    </div>
  );
}
