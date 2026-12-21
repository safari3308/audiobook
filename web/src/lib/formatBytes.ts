const UNITS = ['B', 'KB', 'MB', 'GB', 'TB'];

/** Formats a size as "1.7 GB": one decimal below 10, none from 10, powers of 1024. */
export function formatBytes(bytes: number): string {
  let n = Math.max(0, bytes);
  let u = 0;
  while (n >= 1024 && u < UNITS.length - 1) {
    n /= 1024;
    u++;
  }
  const text = u === 0 || n >= 10 ? String(Math.round(n)) : n.toFixed(1);
  return `${text} ${UNITS[u]}`;
}
