let element: HTMLAudioElement | undefined;

/**
 * The one audio element the Listener listens on, from the first Chapter to the last. iOS lets an element
 * start by itself only after a tap has started it, so a new one per Chapter would stop at every Chapter.
 */
export function listeningAudio(): HTMLAudioElement {
  return (element ??= new Audio());
}

/** Forgets the element; for tests. */
export function resetListeningAudio(): void {
  element = undefined;
}
