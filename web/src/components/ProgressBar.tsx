interface Props {
  value: number;
  max: number;
  label: string;
  /** Width class. */
  className?: string;
}

/** A thin bar in the accent colour (browsers draw a short native progress bar in their own green). */
export function ProgressBar({ value, max, label, className = 'w-20' }: Props) {
  return (
    <progress
      value={value}
      max={Math.max(max, 1)}
      aria-label={label}
      className={`h-1 appearance-none overflow-hidden rounded-full bg-surface-highest [&::-moz-progress-bar]:bg-accent [&::-webkit-progress-bar]:bg-surface-highest [&::-webkit-progress-value]:bg-accent ${className}`}
    />
  );
}
