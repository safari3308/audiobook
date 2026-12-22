import { describe, expect, it } from 'vitest';
import { hasShortcutModifier, isMacPlatform, modifierName } from './platform';

const ev = (o: Partial<Record<'metaKey' | 'ctrlKey' | 'altKey' | 'shiftKey', boolean>>) => ({ metaKey: false, ctrlKey: false, altKey: false, shiftKey: false, ...o });

describe('platform', () => {
  it('detects macOS from userAgentData or platform', () => {
    expect(isMacPlatform({ platform: 'MacIntel' })).toBe(true);
    expect(isMacPlatform({ userAgentData: { platform: 'macOS' }, platform: 'x' })).toBe(true);
    expect(isMacPlatform({ userAgentData: { platform: '' }, platform: 'MacIntel' })).toBe(true);
    expect(isMacPlatform({ platform: 'Win32' })).toBe(false);
    expect(isMacPlatform({})).toBe(false);
  });
  it('names the modifier', () => {
    expect(modifierName(true)).toBe('Cmd');
    expect(modifierName(false)).toBe('Ctrl');
  });
  it('accepts only the platform modifier and nothing else', () => {
    expect(hasShortcutModifier(ev({ metaKey: true }), true)).toBe(true);
    expect(hasShortcutModifier(ev({ ctrlKey: true }), true)).toBe(false);
    expect(hasShortcutModifier(ev({ ctrlKey: true }), false)).toBe(true);
    expect(hasShortcutModifier(ev({ metaKey: true }), false)).toBe(false);
    expect(hasShortcutModifier(ev({ ctrlKey: true, shiftKey: true }), false)).toBe(false);
    expect(hasShortcutModifier(ev({ ctrlKey: true, altKey: true }), false)).toBe(false);
    expect(hasShortcutModifier(ev({}), false)).toBe(false);
  });
});
