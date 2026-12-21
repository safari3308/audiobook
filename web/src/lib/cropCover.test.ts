import { afterEach, describe, expect, it, vi } from 'vitest';
import { COVER_QUALITY, computeCrop, loadImage, outputSize, renderCover } from './cropCover';

const base = { frameW: 200, frameH: 300, zoom: 1, ox: 0, oy: 0 };

describe('computeCrop', () => {
  it('fills the frame with a wide image and crops the sides', () => {
    const c = computeCrop({ ...base, imgW: 3000, imgH: 1500, ox: -9999 });
    expect(c.scale).toBeCloseTo(0.2);
    expect(c.sh).toBeCloseTo(1500); // full height is used
    expect(c.sw).toBeCloseTo(1000);
    expect(c.sx).toBeCloseTo(2000); // clamped to the right edge
  });

  it('clamps offsets so the image always covers the frame', () => {
    const c = computeCrop({ ...base, imgW: 400, imgH: 600, ox: 50, oy: 50 });
    expect(c.ox).toBe(0);
    expect(c.oy).toBe(0);
    expect(c.sx).toBe(0);
    expect(c.sy).toBe(0);
  });

  it('zooms in and ignores zoom below 1', () => {
    const z2 = computeCrop({ ...base, imgW: 400, imgH: 600, zoom: 2 });
    expect(z2.sw).toBeCloseTo(200);
    const z0 = computeCrop({ ...base, imgW: 400, imgH: 600, zoom: 0.2 });
    expect(z0.sw).toBeCloseTo(400);
  });
});

describe('outputSize', () => {
  it('caps at 600x900 and keeps 2:3', () => {
    expect(outputSize(2000)).toEqual({ w: 600, h: 900 });
  });
  it('does not upscale small sources', () => {
    expect(outputSize(120)).toEqual({ w: 120, h: 180 });
    expect(outputSize(0)).toEqual({ w: 1, h: 2 });
  });
});

describe('renderCover', () => {
  afterEach(() => vi.restoreAllMocks());

  it('draws the source rectangle scaled to the output and encodes a JPEG', async () => {
    const ctx = { fillRect: vi.fn(), drawImage: vi.fn(), fillStyle: '', imageSmoothingQuality: '' };
    vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue(ctx as unknown as CanvasRenderingContext2D);
    const toBlob = vi.spyOn(HTMLCanvasElement.prototype, 'toBlob').mockImplementation((cb) => cb(new Blob(['j'])));
    const crop = computeCrop({ imgW: 1200, imgH: 1800, frameW: 200, frameH: 300, zoom: 1, ox: 0, oy: 0 });
    const blob = await renderCover({} as ImageBitmap, crop);
    expect(blob.size).toBe(1);
    expect(ctx.drawImage).toHaveBeenCalledWith({}, 0, 0, 1200, 1800, 0, 0, 600, 900);
    expect(toBlob.mock.calls[0][1]).toBe('image/jpeg');
    expect(toBlob.mock.calls[0][2]).toBe(COVER_QUALITY);
  });

  it('fails clearly without a canvas or an encoded blob', async () => {
    const crop = computeCrop({ imgW: 100, imgH: 150, frameW: 200, frameH: 300, zoom: 1, ox: 0, oy: 0 });
    vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue(null);
    await expect(renderCover({} as ImageBitmap, crop)).rejects.toThrow('canvas');
    const ctx = { fillRect: vi.fn(), drawImage: vi.fn() };
    vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue(ctx as unknown as CanvasRenderingContext2D);
    vi.spyOn(HTMLCanvasElement.prototype, 'toBlob').mockImplementation((cb) => cb(null));
    await expect(renderCover({} as ImageBitmap, crop)).rejects.toThrow('encode');
  });

  it('decodes with createImageBitmap', async () => {
    const bitmap = { width: 1 } as ImageBitmap;
    vi.stubGlobal('createImageBitmap', vi.fn(async () => bitmap));
    expect(await loadImage(new Blob(['x']))).toBe(bitmap);
    vi.unstubAllGlobals();
  });
});
