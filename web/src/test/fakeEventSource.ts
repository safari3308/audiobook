import type { ConsoleEntry } from '../api/console';

/** A stand-in for the browser's EventSource that tests drive by hand. */
export class FakeEventSource {
  static instances: FakeEventSource[] = [];
  static get last() {
    return FakeEventSource.instances[FakeEventSource.instances.length - 1];
  }
  onopen: (() => void) | null = null;
  onerror: (() => void) | null = null;
  closed = false;
  /** 2 when the browser gave the stream up. */
  readyState = 1;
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
  /** One new entry. */
  emit(e: Partial<ConsoleEntry> & { seq: number; kind: string }, raw?: string) {
    this.send('entry', raw ?? JSON.stringify(entry(e)));
  }
  /** What every connection starts with. */
  snapshot(entries: (Partial<ConsoleEntry> & { seq: number; kind: string })[], run = 'run-1') {
    this.send('snapshot', JSON.stringify({ run, entries: entries.map(entry) }));
  }
  send(type: string, data: string) {
    (this.handlers.get(type) ?? []).forEach((h) => h({ data } as MessageEvent<string>));
  }
}

/** A Console entry with what the server always sends filled in. */
export function entry(e: Partial<ConsoleEntry> & { seq: number; kind: string }): ConsoleEntry {
  return { at: '2026-12-21T00:00:00Z', level: 'info', source: 'narration', ...e };
}
