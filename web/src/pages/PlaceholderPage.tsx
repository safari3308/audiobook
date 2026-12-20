import type { ReactNode } from 'react';

interface Props {
  title: ReactNode;
  children?: ReactNode;
}

export function PlaceholderPage({ title, children }: Props) {
  return (
    <section className="rounded-2xl bg-surface-low p-6">
      <h2 className="text-lg font-semibold">{title}</h2>
      {children ? <p className="mt-2 text-sm text-on-surface-variant">{children}</p> : null}
    </section>
  );
}
