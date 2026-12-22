import type { ReactNode } from 'react';
import type { Piece } from '../lib/marks';

/** A stretch of text in its format. The elements come from the marks alone; the text is only ever text. */
export function marked(piece: Piece, text: string, key: number): ReactNode {
  if (piece.lineBreak) return <br key={key} />;
  let out: ReactNode = text;
  if (piece.italic) out = <em>{out}</em>;
  if (piece.bold) out = <strong>{out}</strong>;
  return piece.bold || piece.italic ? <span key={key}>{out}</span> : out;
}

/**
 * The part of the pieces from one position of the text up to another, in its formats. Positions are those of the
 * JavaScript string; a format may start or end inside what is asked for.
 */
export function between(pieces: readonly Piece[], from: number, to: number): ReactNode[] {
  const out: ReactNode[] = [];
  let at = 0;
  for (let i = 0; i < pieces.length && at < to; i++) {
    const piece = pieces[i];
    const end = at + piece.text.length;
    if (piece.lineBreak) {
      // It stands for the space at this place. A break after the text is the caller's, who writes that space.
      if (piece.text !== '' && at >= from && at < to) out.push(marked(piece, '', i));
    } else if (end > from && at < to) {
      out.push(marked(piece, piece.text.slice(Math.max(0, from - at), to - at), i));
    }
    at = end;
  }
  return out;
}

export function SceneBreak() {
  return (
    <div role="separator" className="text-center text-on-surface-variant">
      <span aria-hidden="true">⁂</span>
    </div>
  );
}
