const UNITS = ['B', 'KB', 'MB', 'GB', 'TB'];

/**
 * Formats a size as "1.7 GB": one decimal below 10, none from 10. Powers of 1024, or of `base` 1000 where the
 * numbers must match those Hosting names for its Storages.
 */
export function formatBytes(bytes: number, base: 1000 | 1024 = 1024): string {
  let n = Math.max(0, bytes);
  let u = 0;
  while (n >= base && u < UNITS.length - 1) {
    n /= base;
    u++;
  }
  const text = u === 0 || n >= 10 ? String(Math.round(n)) : n.toFixed(1);
  return `${text} ${UNITS[u]}`;
}
