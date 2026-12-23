/** A stand-in for HTMLAudioElement that tests drive by hand. */
export class FakeAudio extends EventTarget {
  static instances: FakeAudio[] = [];
  static get last() {
    return FakeAudio.instances[FakeAudio.instances.length - 1];
  }
  src = '';
  currentTime = 0;
  playbackRate = 1;
  volume = 1;
  paused = true;
  ended = false;
  error: { code: number; message: string } | null = null;
  constructor() {
    super();
    FakeAudio.instances.push(this);
  }
  play() {
    this.paused = false;
    this.dispatchEvent(new Event('play'));
    this.dispatchEvent(new Event('playing'));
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
  tick(t: number) {
    this.currentTime = t;
    this.dispatchEvent(new Event('timeupdate'));
  }
}
