export interface SessionInfo {
  title: string;
  artist: string;
  album: string;
  artwork?: string;
}

export interface SessionHandlers {
  play: () => void;
  pause: () => void;
  seekBackward: () => void;
  seekForward: () => void;
  previous?: () => void;
  next?: () => void;
  seekTo: (seconds: number) => void;
}

/** Shows the Book on the lock screen and wires headset and lock-screen buttons. Returns a cleanup. */
export function bindMediaSession(info: SessionInfo, handlers: SessionHandlers): () => void {
  if (typeof navigator === 'undefined' || !('mediaSession' in navigator)) return () => {};
  const session = navigator.mediaSession;
  session.metadata = new MediaMetadata({
    title: info.title,
    artist: info.artist,
    album: info.album,
    artwork: info.artwork ? [{ src: info.artwork }] : [],
  });
  const actions: [MediaSessionAction, MediaSessionActionHandler | null][] = [
    ['play', () => handlers.play()],
    ['pause', () => handlers.pause()],
    ['seekbackward', () => handlers.seekBackward()],
    ['seekforward', () => handlers.seekForward()],
    ['previoustrack', handlers.previous ? () => handlers.previous?.() : null],
    ['nexttrack', handlers.next ? () => handlers.next?.() : null],
    ['seekto', (d) => {
      if (typeof d.seekTime === 'number') handlers.seekTo(d.seekTime);
    }],
  ];
  const applied: MediaSessionAction[] = [];
  for (const [action, handler] of actions) {
    try {
      session.setActionHandler(action, handler);
      applied.push(action);
    } catch {
      // action not supported by this browser
    }
  }
  return () => {
    for (const action of applied) {
      try {
        session.setActionHandler(action, null);
      } catch {
        // ignore
      }
    }
    session.metadata = null;
  };
}

/** Keeps the lock-screen progress bar in step. */
export function updatePosition(duration: number, position: number, rate: number) {
  if (typeof navigator === 'undefined' || !('mediaSession' in navigator) || !navigator.mediaSession.setPositionState) return;
  if (!Number.isFinite(duration) || duration <= 0) return;
  try {
    navigator.mediaSession.setPositionState({
      duration,
      position: Math.min(Math.max(0, position), duration),
      playbackRate: rate,
    });
  } catch {
    // ignore invalid state
  }
}

export function setPlaybackState(playing: boolean) {
  if (typeof navigator !== 'undefined' && 'mediaSession' in navigator) {
    navigator.mediaSession.playbackState = playing ? 'playing' : 'paused';
  }
}
