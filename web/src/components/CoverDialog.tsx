import { useEffect, useMemo, useRef, useState } from 'react';
import { Trans, useLingui } from '@lingui/react/macro';
import { computeCrop, loadImage, renderCover } from '../lib/cropCover';

const FRAME_W = 240;
const FRAME_H = 360;

interface Props {
  /** Receives the cropped JPEG; rejects with the message to show. */
  onSave: (jpeg: Blob) => Promise<void>;
  onCancel: () => void;
}

/** Pick an image, drag and zoom it inside a 2:3 frame, and save it as a small JPEG cover. */
export function CoverDialog({ onSave, onCancel }: Props) {
  const { t } = useLingui();
  const [img, setImg] = useState<ImageBitmap | null>(null);
  const [url, setUrl] = useState('');
  const [zoom, setZoom] = useState(1);
  const [pos, setPos] = useState({ x: 0, y: 0 });
  const [error, setError] = useState('');
  const [saving, setSaving] = useState(false);
  const drag = useRef<{ px: number; py: number; x: number; y: number } | null>(null);

  useEffect(() => () => (url ? URL.revokeObjectURL(url) : undefined), [url]);
  useEffect(() => () => img?.close?.(), [img]);

  const crop = useMemo(
    () => (img ? computeCrop({ imgW: img.width, imgH: img.height, frameW: FRAME_W, frameH: FRAME_H, zoom, ox: pos.x, oy: pos.y }) : null),
    [img, zoom, pos],
  );

  async function pick(file: File | undefined) {
    if (!file) return;
    setError('');
    try {
      const bitmap = await loadImage(file);
      setImg(bitmap);
      setUrl(URL.createObjectURL(file));
      setZoom(1);
      // Centered to start.
      const scale = Math.max(FRAME_W / bitmap.width, FRAME_H / bitmap.height);
      setPos({ x: (FRAME_W - bitmap.width * scale) / 2, y: (FRAME_H - bitmap.height * scale) / 2 });
    } catch {
      setError(t`This file is not an image the browser can read.`);
    }
  }

  async function save() {
    if (!img || !crop) return;
    setSaving(true);
    setError('');
    try {
      await onSave(await renderCover(img, crop));
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
      setSaving(false);
    }
  }

  return (
    <div className="fixed inset-0 z-10 flex items-center justify-center bg-black/60 p-4">
      <div role="dialog" aria-modal="true" aria-labelledby="cover-title" className="grid w-full max-w-md gap-4 rounded-2xl bg-surface-high p-6">
        <h2 id="cover-title" className="text-lg font-semibold">
          <Trans>Change cover</Trans>
        </h2>
        <label
          className="flex min-h-11 cursor-pointer items-center justify-center rounded-xl border border-dashed border-outline p-3 text-sm"
          onDragOver={(e) => e.preventDefault()}
          onDrop={(e) => {
            e.preventDefault();
            void pick(e.dataTransfer.files[0]);
          }}
        >
          <Trans>Choose an image or drop it here</Trans>
          <input
            data-testid="cover-input"
            type="file"
            accept="image/*"
            className="sr-only"
            onChange={(e) => {
              void pick(e.target.files?.[0]);
              e.target.value = '';
            }}
          />
        </label>
        {img && crop ? (
          <div className="grid justify-items-center gap-3">
            <div
              data-testid="cover-frame"
              className="relative touch-none overflow-hidden rounded-lg bg-surface-low"
              style={{ width: FRAME_W, height: FRAME_H, cursor: 'grab' }}
              onPointerDown={(e) => {
                e.currentTarget.setPointerCapture?.(e.pointerId);
                drag.current = { px: e.clientX, py: e.clientY, x: crop.ox, y: crop.oy };
              }}
              onPointerMove={(e) => {
                const d = drag.current;
                if (d) setPos({ x: d.x + e.clientX - d.px, y: d.y + e.clientY - d.py });
              }}
              onPointerUp={() => (drag.current = null)}
              onPointerCancel={() => (drag.current = null)}
            >
              <img
                src={url}
                alt=""
                draggable={false}
                className="pointer-events-none absolute max-w-none select-none"
                style={{ left: crop.ox, top: crop.oy, width: img.width * crop.scale, height: img.height * crop.scale }}
              />
            </div>
            <label className="flex w-full items-center gap-3 text-sm">
              <Trans>Zoom</Trans>
              <input
                type="range"
                min={1}
                max={3}
                step={0.01}
                value={zoom}
                aria-label={t`Zoom`}
                onChange={(e) => setZoom(Number(e.target.value))}
                className="flex-1"
              />
            </label>
            <p className="text-xs text-on-surface-variant">
              <Trans>Drag to position. The cover is saved as a small 2:3 JPEG.</Trans>
            </p>
          </div>
        ) : null}
        {error ? (
          <p role="alert" className="text-sm text-error">
            {error}
          </p>
        ) : null}
        <div className="flex justify-end gap-3">
          <button type="button" onClick={onCancel} className="min-h-11 rounded-full px-4 text-sm">
            <Trans>Cancel</Trans>
          </button>
          <button
            type="button"
            disabled={!img || saving}
            onClick={save}
            className="min-h-11 rounded-full bg-accent px-4 text-sm font-semibold text-on-primary disabled:opacity-50"
          >
            <Trans>Save cover</Trans>
          </button>
        </div>
      </div>
    </div>
  );
}
