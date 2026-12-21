interface NavigatorLike {
  platform?: string;
  userAgentData?: { platform?: string };
}

/** True on macOS, where the shortcut key is Cmd rather than Ctrl. */
export function isMacPlatform(nav: NavigatorLike = typeof navigator === 'undefined' ? {} : navigator): boolean {
  return /mac|iphone|ipad/i.test(nav.userAgentData?.platform ?? nav.platform ?? '');
}

/** The name of the modifier the platform uses for app shortcuts. */
export const modifierName = (mac = isMacPlatform()) => (mac ? 'Cmd' : 'Ctrl');

/** True when the event carries this platform's shortcut modifier and no other. */
export function hasShortcutModifier(e: { metaKey: boolean; ctrlKey: boolean; altKey: boolean; shiftKey: boolean }, mac = isMacPlatform()): boolean {
  if (e.altKey || e.shiftKey) return false;
  return mac ? e.metaKey && !e.ctrlKey : e.ctrlKey && !e.metaKey;
}
