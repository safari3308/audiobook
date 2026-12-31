import { i18n } from '@lingui/core';
import { cleanup } from '@testing-library/react';
import { afterEach, beforeAll } from 'vitest';
import { resetAdminEvents } from '../lib/adminEvents';
import { resetFetchedAudio } from '../lib/audioFallback';
import { resetListeningAudio } from '../lib/listeningAudio';
import { resetListening } from '../lib/listeningSession';
import { resetSaves } from '../lib/progress';
import { resetSavers } from '../lib/saver';
import { resetSession } from '../lib/session';

// Components use Lingui macros; activate the source locale once so they render plain English.
beforeAll(() => {
  i18n.loadAndActivate({ locale: 'en', messages: {} });
});

// Testing Library only auto-cleans when vitest globals are on, so do it explicitly.
afterEach(() => {
  cleanup();
  resetSavers(); // unsaved text outlives the page; tests must not inherit it
  resetSession(); // the watch around fetch too
  resetListeningAudio(); // each test stubs its own Audio
  resetListening(); // the Listening Session outlives pages
  resetSaves(); // a save left hanging must not block the next test's
  resetFetchedAudio();
  resetAdminEvents(); // shared SSE stream outlives individual components
  window.localStorage.clear(); // the workspace remembers its tabs per Book; tests must not inherit them
});

// jsdom has no layout, so the virtual Chapter list would render no rows. Give elements a fixed size.
for (const [name, value] of [['offsetHeight', 800], ['offsetWidth', 400], ['clientHeight', 800], ['clientWidth', 400]] as const) {
  Object.defineProperty(HTMLElement.prototype, name, { configurable: true, value });
}
Element.prototype.getBoundingClientRect = function () {
  return { x: 0, y: 0, top: 0, left: 0, bottom: 800, right: 400, width: 400, height: 800, toJSON: () => ({}) };
};

// The virtualizer measures its scroller through ResizeObserver; report a fixed box as soon as it observes.
class FixedResizeObserver {
  constructor(private readonly callback: ResizeObserverCallback) {}
  observe(target: Element) {
    const box = [{ inlineSize: 400, blockSize: 800 }];
    this.callback([{ target, contentRect: target.getBoundingClientRect(), borderBoxSize: box, contentBoxSize: box } as unknown as ResizeObserverEntry], this as unknown as ResizeObserver);
  }
  unobserve() {}
  disconnect() {}
}
globalThis.ResizeObserver = FixedResizeObserver as unknown as typeof ResizeObserver;

// ProseMirror asks where the text is on screen, which jsdom cannot say.
const box = () => ({ x: 0, y: 0, top: 0, left: 0, bottom: 0, right: 0, width: 0, height: 0, toJSON: () => ({}) });
for (const proto of [Range.prototype, Text.prototype]) {
  Object.defineProperty(proto, 'getClientRects', { configurable: true, value: () => [] });
  Object.defineProperty(proto, 'getBoundingClientRect', { configurable: true, value: box });
}
document.elementFromPoint = () => null;
