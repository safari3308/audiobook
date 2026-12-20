import { beforeEach, describe, expect, it } from 'vitest';
import { DEFAULT_CAP_MINUTES, dueStop, loadCapMinutes, saveCapMinutes, secondsLeft } from './timers';

beforeEach(() => localStorage.clear());

describe('dueStop', () => {
  const t0 = 1_000_000;
  it('stops at the sleep deadline', () => {
    expect(dueStop(t0 + 1000, { kind: 'minutes', deadline: t0 + 2000 }, t0, 60)).toBeNull();
    expect(dueStop(t0 + 2000, { kind: 'minutes', deadline: t0 + 2000 }, t0, 60)).toBe('sleep');
  });
  it('stops after the cap without interaction', () => {
    expect(dueStop(t0 + 59 * 60_000, null, t0, 60)).toBeNull();
    expect(dueStop(t0 + 60 * 60_000, null, t0, 60)).toBe('cap');
    expect(dueStop(t0 + 60 * 60_000, null, t0 + 30 * 60_000, 60)).toBeNull();
  });
  it('sleep wins when both are due; a chapter timer is not time based', () => {
    expect(dueStop(t0 + 70 * 60_000, { kind: 'minutes', deadline: t0 }, t0, 60)).toBe('sleep');
    expect(dueStop(t0 + 1000, { kind: 'chapter' }, t0, 60)).toBeNull();
  });
});

describe('secondsLeft', () => {
  it('counts down and clamps', () => {
    expect(secondsLeft({ kind: 'minutes', deadline: 10_500 }, 10_000)).toBe(1);
    expect(secondsLeft({ kind: 'minutes', deadline: 10_000 }, 20_000)).toBe(0);
    expect(secondsLeft({ kind: 'chapter' }, 0)).toBe(0);
    expect(secondsLeft(null, 0)).toBe(0);
  });
});

describe('cap setting', () => {
  it('defaults to 60 and only keeps offered values', () => {
    expect(loadCapMinutes()).toBe(DEFAULT_CAP_MINUTES);
    saveCapMinutes(90);
    expect(loadCapMinutes()).toBe(90);
    saveCapMinutes(7);
    expect(loadCapMinutes()).toBe(90);
    localStorage.setItem('audiobook.cap', 'x');
    expect(loadCapMinutes()).toBe(60);
  });
});
