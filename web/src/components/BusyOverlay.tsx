import { useLayoutEffect, useRef, type ReactNode } from 'react';

/** Closes the page to pointer and keyboard while something runs that typing must not overtake. */
export function BusyOverlay({ children }: { children: ReactNode }) {
  const box = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => box.current?.focus(), []);
  return (
    <div
      ref={box}
      role="status"
      tabIndex={-1}
      onKeyDown={(e) => {
        e.preventDefault();
        e.stopPropagation();
      }}
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 text-sm"
    >
      {children}
    </div>
  );
}
