import { i18n } from '@lingui/core';
import { cleanup } from '@testing-library/react';
import { afterEach, beforeAll } from 'vitest';

// Components use Lingui macros; activate the source locale once so they render plain English.
beforeAll(() => {
  i18n.loadAndActivate({ locale: 'en', messages: {} });
});

// Testing Library only auto-cleans when vitest globals are on, so do it explicitly.
afterEach(() => {
  cleanup();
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
