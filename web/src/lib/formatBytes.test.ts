import { describe, expect, it } from 'vitest';
import { formatBytes } from './formatBytes';

describe('formatBytes', () => {
  it('scales and rounds', () => {
    expect(formatBytes(0)).toBe('0 B');
    expect(formatBytes(-5)).toBe('0 B');
    expect(formatBytes(1023)).toBe('1023 B');
    expect(formatBytes(1536)).toBe('1.5 KB');
    expect(formatBytes(230 * 1024 * 1024)).toBe('230 MB');
    expect(formatBytes(1.7 * 1024 ** 3)).toBe('1.7 GB');
    expect(formatBytes(5 * 1024 ** 5)).toBe('5120 TB');
  });
});
