import type { Dot } from '../lib/chapterRow';

const BASE = 'block size-2.5 rounded-full';

/** A Chapter's narration state as a small mark; the row says it in words. Each state has its own shape or fill, so colour is never the only cue. */
export function StateDot({ dot }: { dot: Dot }) {
  return (
    <span aria-hidden="true" data-dot={dot} className="flex size-5 items-center justify-center">
      {dot === 'running' ? (
        <span className={`${BASE} size-3 animate-pulse border-2 border-accent motion-reduce:animate-none`} />
      ) : dot === 'outdated' ? (
        <span className={`${BASE} border border-primary bg-linear-to-r from-primary from-50% to-transparent to-50%`} />
      ) : dot === 'failed' ? (
        <span className="block size-2.5 rotate-45 bg-error" />
      ) : dot === 'ready' ? (
        <span className={`${BASE} bg-sky-300`} />
      ) : (
        <span className={`${BASE} border border-outline`} />
      )}
    </span>
  );
}
