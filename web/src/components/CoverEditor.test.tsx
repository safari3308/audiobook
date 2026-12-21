import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { activateLocale } from '../i18n';
import { renderWithProviders, routeFetch } from '../test/helpers';
import * as crop from '../lib/cropCover';
import { CoverEditor } from './CoverEditor';

vi.mock('../lib/cropCover', async (orig) => ({
  ...(await orig<typeof import('../lib/cropCover')>()),
  loadImage: vi.fn(),
  renderCover: vi.fn(),
}));

const book = {
  id: 'b1', title: 'Dế Mèn', author: '', language: 'vi' as const, voice: '', speed: 1, sourceFormat: 'txt', sourceFileName: 'a.txt',
  hasCover: true, chapterCount: 1, createdAt: '', updatedAt: 'v7',
};

beforeEach(() => {
  activateLocale('en');
  URL.createObjectURL = vi.fn(() => 'blob:x');
  URL.revokeObjectURL = vi.fn();
  vi.mocked(crop.loadImage).mockResolvedValue({ width: 800, height: 600 } as ImageBitmap);
  vi.mocked(crop.renderCover).mockResolvedValue(new Blob(['jpeg'], { type: 'image/jpeg' }));
});
afterEach(() => vi.unstubAllGlobals());

const setup = (b = book) => {
  const onChanged = vi.fn();
  const onError = vi.fn();
  const { unmount } = renderWithProviders(<CoverEditor book={b} onChanged={onChanged} onError={onError} />);
  return { onChanged, onError, unmount };
};

describe('CoverEditor', () => {
  it('shows the cover with a cache-busting url, and no remove button without one', () => {
    const { unmount } = setup();
    expect(document.querySelector('img')?.getAttribute('src')).toBe('/api/studio/books/b1/cover?v=v7');
    unmount();
    setup({ ...book, hasCover: false });
    expect(screen.queryByRole('button', { name: 'Remove cover' })).toBeNull();
    expect(screen.getByRole('button', { name: 'Change cover' })).toBeTruthy();
  });

  it('crops, uploads the JPEG and reports the change', async () => {
    const f = routeFetch({ 'PUT /api/studio/books/b1/cover': 204 });
    const { onChanged } = setup();
    await userEvent.click(screen.getByRole('button', { name: 'Change cover' }));
    const save = screen.getByRole('button', { name: 'Save cover' }) as HTMLButtonElement;
    expect(save.disabled).toBe(true);
    await userEvent.upload(screen.getByTestId('cover-input'), new File(['x'], 'c.png', { type: 'image/png' }));
    const frame = await screen.findByTestId('cover-frame');
    const photo = frame.querySelector('img') as HTMLImageElement;
    const left = photo.style.left;
    fireEvent.pointerDown(frame, { clientX: 100, clientY: 100, pointerId: 1 });
    fireEvent.pointerMove(frame, { clientX: 60, clientY: 100, pointerId: 1 });
    fireEvent.pointerUp(frame, { pointerId: 1 });
    expect(photo.style.left).not.toBe(left);
    fireEvent.change(screen.getByLabelText('Zoom'), { target: { value: '2' } });
    await userEvent.click(save);
    await waitFor(() => expect(onChanged).toHaveBeenCalled());
    const put = f.mock.calls.find(([, init]) => init?.method === 'PUT');
    expect((put?.[1]?.headers as Record<string, string>)['Content-Type']).toBe('image/jpeg');
    expect(crop.renderCover).toHaveBeenCalled();
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  it('reports unreadable images and server errors, and can be cancelled', async () => {
    vi.mocked(crop.loadImage).mockRejectedValueOnce(new Error('bad'));
    routeFetch({ 'PUT /api/studio/books/b1/cover': () => new Response(JSON.stringify({ error: 'cover must be a valid JPEG' }), { status: 400 }) });
    const { onChanged } = setup();
    await userEvent.click(screen.getByRole('button', { name: 'Change cover' }));
    await userEvent.upload(screen.getByTestId('cover-input'), new File(['x'], 'c.heic', { type: 'image/heic' }));
    expect((await screen.findByRole('alert')).textContent).toContain('not an image');
    await userEvent.upload(screen.getByTestId('cover-input'), new File(['x'], 'c.png', { type: 'image/png' }));
    await userEvent.click(await screen.findByRole('button', { name: 'Save cover' }));
    await waitFor(() => expect(screen.getByRole('alert').textContent).toBe('cover must be a valid JPEG'));
    expect(onChanged).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  it('accepts a dropped file', async () => {
    setup();
    await userEvent.click(screen.getByRole('button', { name: 'Change cover' }));
    const zone = screen.getByText('Choose an image or drop it here');
    fireEvent.dragOver(zone);
    fireEvent.drop(zone, { dataTransfer: { files: [new File(['x'], 'c.png', { type: 'image/png' })] } });
    expect(await screen.findByTestId('cover-frame')).toBeTruthy();
  });

  it('removes the cover after confirming', async () => {
    const f = routeFetch({ 'DELETE /api/studio/books/b1/cover': 204 });
    const { onChanged } = setup();
    await userEvent.click(screen.getByRole('button', { name: 'Remove cover' }));
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Remove' }));
    await waitFor(() => expect(onChanged).toHaveBeenCalled());
    expect(f.mock.calls[0][1]?.method).toBe('DELETE');
  });

  it('shows a remove error', async () => {
    routeFetch({});
    const { onError } = setup();
    await userEvent.click(screen.getByRole('button', { name: 'Remove cover' }));
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Remove' }));
    await waitFor(() => expect(onError).toHaveBeenCalledWith('not found'));
  });
});
