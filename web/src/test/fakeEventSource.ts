import type { NarrationEvent } from '../api/narration';

/** A stand-in for the browser's EventSource that tests drive by hand. */
export class FakeEventSource {
  static instances: FakeEventSource[] = [];
  static get last() {
    return FakeEventSource.instances[FakeEventSource.instances.length - 1];
  }
  onopen: (() => void) | null = null;
  onerror: (() => void) | null = null;
  closed = false;
  private handlers = new Map<string, ((m: MessageEvent<string>) => void)[]>();
  constructor(public url: string) {
    FakeEventSource.instances.push(this);
  }
  addEventListener(type: string, h: (m: MessageEvent<string>) => void) {
    this.handlers.set(type, [...(this.handlers.get(type) ?? []), h]);
  }
  close() {
    this.closed = true;
  }
  open() {
    this.onopen?.();
  }
  fail() {
    this.onerror?.();
  }
  emit(e: Partial<NarrationEvent> & { seq: number; kind: NarrationEvent['kind'] }, raw?: string) {
    const data = raw ?? JSON.stringify({ at: '2026-12-21T00:00:00Z', ...e });
    (this.handlers.get('narration') ?? []).forEach((h) => h({ data } as MessageEvent<string>));
  }
}
