let element: HTMLAudioElement | undefined;

/**
 * The one audio element the Listener listens on, from the first Chapter to the last. iOS lets an element
 * start by itself only after a tap has started it, so a new one per Chapter would stop at every Chapter.
 */
export function listeningAudio(): HTMLAudioElement {
  return (element ??= new Audio());
}

/**
 * Call inside a tap whose audio starts only on the next page. iOS then counts the element as started by the
 * Listener. An element that is playing already is, and is left alone.
 */
export function readyListeningAudio(): void {
  const audio = listeningAudio();
  if (!audio.paused && !audio.error) return;
  audio.removeAttribute('src');
  audio.load();
}

/** Forgets the element; for tests. */
export function resetListeningAudio(): void {
  element = undefined;
}
