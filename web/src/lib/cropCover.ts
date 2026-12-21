/** A book cover is 2:3 portrait, at most 600x900 pixels, stored as a small JPEG. */
export const COVER_RATIO = 2 / 3;
export const COVER_MAX_WIDTH = 600;
export const COVER_QUALITY = 0.82;

export interface CropInput {
  imgW: number;
  imgH: number;
  /** Size of the visible crop frame in screen pixels. */
  frameW: number;
  frameH: number;
  /** 1 fills the frame; larger zooms in. */
  zoom: number;
  /** Position of the image's top-left corner relative to the frame's, in screen pixels. */
  ox: number;
  oy: number;
}

export interface Crop {
  /** Screen scale of the image. */
  scale: number;
  /** Offsets clamped so the image always covers the frame. */
  ox: number;
  oy: number;
  /** Source rectangle in image pixels. */
  sx: number;
  sy: number;
  sw: number;
  sh: number;
}

const clamp = (v: number, lo: number, hi: number) => Math.min(hi, Math.max(lo, v));

export function computeCrop(c: CropInput): Crop {
  const scale = Math.max(c.frameW / c.imgW, c.frameH / c.imgH) * Math.max(1, c.zoom);
  const ox = clamp(c.ox, c.frameW - c.imgW * scale, 0);
  const oy = clamp(c.oy, c.frameH - c.imgH * scale, 0);
  return { scale, ox, oy, sx: Math.abs(ox) / scale, sy: Math.abs(oy) / scale, sw: c.frameW / scale, sh: c.frameH / scale };
}

/** Output size: never upscaled, so a small source stays small. */
export function outputSize(sw: number): { w: number; h: number } {
  const w = Math.max(1, Math.min(COVER_MAX_WIDTH, Math.round(sw)));
  return { w, h: Math.round(w / COVER_RATIO) };
}

export async function loadImage(file: Blob): Promise<ImageBitmap> {
  return createImageBitmap(file);
}

/** Draws the cropped area and encodes it as JPEG. */
export async function renderCover(img: ImageBitmap, crop: Crop): Promise<Blob> {
  const { w, h } = outputSize(crop.sw);
  const canvas = document.createElement('canvas');
  canvas.width = w;
  canvas.height = h;
  const ctx = canvas.getContext('2d');
  if (!ctx) throw new Error('canvas is not available');
  ctx.fillStyle = '#fff'; // JPEG has no alpha; transparent PNG areas become white
  ctx.fillRect(0, 0, w, h);
  ctx.imageSmoothingQuality = 'high';
  ctx.drawImage(img, crop.sx, crop.sy, crop.sw, crop.sh, 0, 0, w, h);
  return new Promise((resolve, reject) =>
    canvas.toBlob((b) => (b ? resolve(b) : reject(new Error('could not encode the cover'))), 'image/jpeg', COVER_QUALITY),
  );
}
