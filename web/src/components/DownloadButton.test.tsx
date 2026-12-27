import { beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type { PublishedManifest } from '../api/library';
import { downloadChapter, removeChapter } from '../lib/offline';
import { renderWithProviders } from '../test/helpers';
import { DownloadButton } from './DownloadButton';

vi.mock('../lib/offline', () => ({ downloadChapter: vi.fn(async () => {}), removeChapter: vi.fn(async () => {}) }));
const manifest = { id: 'b1', chapters: [] } as unknown as PublishedManifest;

beforeEach(() => vi.clearAllMocks());

describe('a text download whose audio has arrived', () => {
  it('offers the audio, downloads it on a tap and is then an ordinary download', async () => {
    renderWithProviders(<DownloadButton manifest={manifest} chapterId="c1" initiallyDownloaded audioAvailable />);
    expect(downloadChapter).not.toHaveBeenCalled();
    expect(screen.getByText('Audio available')).toBeTruthy();
    await userEvent.click(screen.getByRole('button', { name: 'Audio available: download it' }));
    await waitFor(() => expect(screen.getByRole('button', { name: 'Remove download' })).toBeTruthy());
    expect(downloadChapter).toHaveBeenCalledOnce();
    expect(removeChapter).not.toHaveBeenCalled();
    expect(screen.queryByText('Audio available')).toBeNull();
  });
});
