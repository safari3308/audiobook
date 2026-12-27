/**
 * A stand-in for HTMLAudioElement that tests drive by hand. It gets a source's data by itself, one microtask
 * after `src` is set, as a desktop browser does.
 */
export class FakeAudio extends EventTarget {
  static instances: FakeAudio[] = [];
  static get last() {
    return FakeAudio.instances[FakeAudio.instances.length - 1];
  }
  /**
   * Opt in to iOS Safari: an element that was never started holds a source at its metadata until play() and
   * `receive()`, and a seek made there never ends. Reset it after the test.
   */
  static ios = false;
  private source = '';
  private at = 0;
  /** play() has been called; data has come at least once; a seek is stuck. */
  private played = false;
  private started = false;
  private stuck = false;
  readyState = 0;
  seeking = false;
  muted = false;
  playbackRate = 1;
  volume = 1;
  paused = true;
  ended = false;
  error: { code: number; message: string } | null = null;
  constructor() {
    super();
    FakeAudio.instances.push(this);
  }
  get src() {
    return this.source;
  }
  set src(value: string) {
    this.source = value;
    this.at = 0;
    this.readyState = value ? 1 : 0;
    this.seeking = false;
    this.stuck = false;
    if (value && (!FakeAudio.ios || this.started)) {
      queueMicrotask(() => {
        if (this.source === value) this.receive();
      });
    }
  }
  get currentTime() {
    return this.at;
  }
  set currentTime(value: number) {
    this.at = value;
    if (!this.source) return;
    this.seeking = true;
    if (FakeAudio.ios && !this.started && this.readyState === 1) this.stuck = true;
    if (this.stuck) return;
    queueMicrotask(() => {
      this.seeking = false;
      this.dispatchEvent(new Event('seeked'));
    });
  }
  /** The source's data arrives. In iOS mode, the test calls this after the first play(). */
  receive() {
    if (!this.source || this.readyState === 4 || (FakeAudio.ios && !this.played)) return;
    this.readyState = 4;
    this.started = true;
    this.dispatchEvent(new Event('loadeddata'));
    if (FakeAudio.ios && !this.paused && !this.stuck) this.dispatchEvent(new Event('playing'));
  }
  play() {
    this.paused = false;
    this.played = true;
    this.dispatchEvent(new Event('play'));
    if (!FakeAudio.ios || (this.readyState === 4 && !this.stuck)) this.dispatchEvent(new Event('playing'));
    return Promise.resolve();
  }
  pause() {
    this.paused = true;
    this.dispatchEvent(new Event('pause'));
  }
  removeAttribute() {
    this.src = '';
  }
  load() {}
  end() {
    this.dispatchEvent(new Event('ended'));
  }
  /** Playback reaching `t` by itself, which is no seek. */
  tick(t: number) {
    this.at = t;
    this.dispatchEvent(new Event('timeupdate'));
  }
}
