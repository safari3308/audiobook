import { useLingui } from '@lingui/react/macro';
import type { UILocale } from '../i18n';

interface Props {
  locale: UILocale;
  onChange: (next: UILocale) => void;
}

const OPTIONS: UILocale[] = ['en', 'vi'];

export function LanguageSwitch({ locale, onChange }: Props) {
  const { t } = useLingui();
  return (
    <div role="group" aria-label={t`Language`} className="flex rounded-full bg-surface-high p-1 text-xs font-semibold">
      {OPTIONS.map((option) => (
        <button
          key={option}
          type="button"
          aria-pressed={locale === option}
          onClick={() => onChange(option)}
          className={`min-h-8 min-w-10 rounded-full px-3 ${
            locale === option ? 'bg-accent text-on-primary' : 'text-on-surface-variant'
          }`}
        >
          {option.toUpperCase()}
        </button>
      ))}
    </div>
  );
}
