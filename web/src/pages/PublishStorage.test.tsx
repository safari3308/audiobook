import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { activateLocale } from '../i18n';
import type { PublishPlaces, StorageState } from '../api/publish';
import { routeFetch } from '../test/helpers';
import { choose, renderStudio } from '../test/studio';

beforeEach(() => activateLocale('en'));
afterEach(() => vi.unstubAllGlobals());

const detail = {
  id: 'b1', title: 'Dế Mèn', author: 'Tô Hoài', language: 'vi', voice: '', speed: 1, sourceFormat: 'txt', sourceFileName: 'a.txt',
  hasCover: false, chapterCount: 1, createdAt: '', updatedAt: '1',
  chapters: [{ id: 'c1', title: 'Chương 1', excluded: false, paragraphCount: 3, characterCount: 120 }],
};

const storage = (over: Partial<StorageState>): StorageState => ({ name: 'main', label: 'Cloud', main: true, usedBytes: 5e9, limitBytes: 20e9, reachable: true, ...over });
const nas = (over: Partial<StorageState> = {}) => storage({ name: 'nas', label: 'Home', main: false, usedBytes: 1.5e9, limitBytes: 0, ...over });
const places = (over: Partial<PublishPlaces> = {}): PublishPlaces => ({ storages: [storage({}), nas()], published: false, audioBytes: 4e8, otherBytes: 5e6, ...over });

async function app(answer: () => PublishPlaces | Response | Promise<PublishPlaces>, more: Record<string, unknown> = {}) {
  const bodies: string[] = [];
  routeFetch({
    '/api/studio/books/b1': detail,
    '/api/studio/books/b1/narration': { job: null, chapters: [] },
    '/api/studio/tts?lang=vi': { reachable: true, ffmpeg: true, voices: [] },
    '/api/studio/publish': { configured: true, target: 'books.example.com' },
    '/api/studio/books/b1/publish': { state: 'none', target: 'books.example.com', job: null },
    '/api/studio/books/b1/publish/storages': answer,
    'POST /api/studio/books/b1/publish': (init?: RequestInit) => {
      bodies.push(String(init?.body));
      return { started: true, job: 1 };
    },
    ...more,
  });
  renderStudio('/books/b1');
  await choose('Book actions', 'Publish');
  return bodies;
}

const publish = () => screen.getByRole('button', { name: 'Publish' }) as HTMLButtonElement;
const radio = (name: string) => screen.getByRole('radio', { name }) as HTMLInputElement;

describe('choosing the Audio Storage', () => {
  it('lists the Storages with their space, selects the Main Storage and sends the pick', async () => {
    const bodies = await app(() => places());
    expect(await screen.findByRole('group', { name: 'Audio storage' })).toBeTruthy();
    expect(radio('Cloud').checked).toBe(true);
    expect(screen.getByText('5.0 GB used, 15 GB free of 20 GB.')).toBeTruthy();
    expect(screen.getByText('1.5 GB used. No limit.')).toBeTruthy();
    await userEvent.click(radio('Home'));
    await userEvent.click(publish());
    await waitFor(() => expect(bodies).toEqual(['{"overwrite":false,"audioStorage":"nas"}']));
  });

  it('sends the Main Storage when the author leaves it', async () => {
    const bodies = await app(() => places());
    await screen.findByRole('radio', { name: 'Cloud' });
    await userEvent.click(publish());
    await waitFor(() => expect(bodies).toEqual(['{"overwrite":false,"audioStorage":"main"}']));
  });

  it('says why a Storage cannot be chosen', async () => {
    await app(() => places({ storages: [storage({}), nas({ reachable: false, usedBytes: 0 }), nas({ name: 'small', label: 'Small', usedBytes: 0, limitBytes: 3e8 })] }));
    await screen.findByRole('radio', { name: 'Home' });
    expect(radio('Home').disabled).toBe(true);
    expect(screen.getByText('It cannot be reached or used right now.')).toBeTruthy();
    expect(radio('Small').disabled).toBe(true);
    expect(screen.getByText('Too small: the audio of this Book is 400 MB.')).toBeTruthy();
    expect(screen.queryByText(/There may not be enough/)).toBeNull();
    expect(publish().disabled).toBe(false);
  });

  const WARNING = 'There may not be enough free space: this Book needs 405 MB. Hosting checks before anything is uploaded.';
  const warnings = () => screen.queryAllByText(/There may not be enough free space/);

  it('holds Publish back while the whole Main Storage is smaller than the audio, until another is picked', async () => {
    const bodies = await app(() => places({ storages: [storage({ usedBytes: 0, limitBytes: 3e8 }), nas()] }));
    await screen.findByRole('radio', { name: 'Home' });
    expect(publish().disabled).toBe(true);
    await userEvent.click(radio('Home'));
    await userEvent.click(publish());
    await waitFor(() => expect(bodies).toEqual(['{"overwrite":false,"audioStorage":"nas"}']));
  });

  it('warns about the preselected Main Storage with too little free space, and still publishes', async () => {
    const bodies = await app(() => places({ storages: [storage({ usedBytes: 19.9e9 }), nas()] }));
    expect(await screen.findByText(WARNING)).toBeTruthy();
    expect(radio('Cloud').checked).toBe(true);
    expect(radio('Cloud').disabled).toBe(false);
    expect(warnings()).toHaveLength(1);
    await userEvent.click(publish());
    await waitFor(() => expect(bodies).toEqual(['{"overwrite":false,"audioStorage":"main"}']));
  });

  it('lets a retry after a cancelled upload choose a Storage that counts the Book as used already', async () => {
    // Hosting counts what arrived, and what the old plan reserved, as used.
    const bodies = await app(() => places({ storages: [storage({}), nas({ usedBytes: 4e8, limitBytes: 5e8 })] }));
    await userEvent.click(await screen.findByRole('radio', { name: 'Home' }));
    expect(screen.getByText('There may not be enough free space: this Book needs 400 MB. Hosting checks before anything is uploaded.')).toBeTruthy();
    await userEvent.click(publish());
    await waitFor(() => expect(bodies).toEqual(['{"overwrite":false,"audioStorage":"nas"}']));
  });

  it('does not refuse a Storage whose used space is not known', async () => {
    await app(() => places({ storages: [storage({ usedBytes: null }), nas({ usedBytes: null, limitBytes: 1e9 })] }));
    expect(await screen.findByText('Used space is not known yet. Limit: 20 GB.')).toBeTruthy();
    expect(screen.getByText('Used space is not known yet. Limit: 1.0 GB.')).toBeTruthy();
    expect(warnings()).toHaveLength(0);
    expect(radio('Home').disabled).toBe(false);
    expect(publish().disabled).toBe(false);
  });

  it('names the Storage without a limit and without a known use', async () => {
    await app(() => places({ storages: [storage({}), nas({ usedBytes: null })] }));
    expect(await screen.findByText('Used space is not known yet. No limit.')).toBeTruthy();
  });

  it('publishes nothing when the picked Storage went away, and says so', async () => {
    let reachable = true;
    const bodies = await app(() => places({ storages: [storage({}), nas({ reachable })] }));
    await userEvent.click(await screen.findByRole('radio', { name: 'Home' }));
    reachable = false;
    await userEvent.click(publish());
    expect(await screen.findByText('It cannot be reached or used right now.')).toBeTruthy();
    expect(bodies).toEqual([]);
    expect(radio('Home').checked).toBe(true);
    expect(publish().disabled).toBe(true);
  });

  it('shows a choice that has just appeared before it publishes anything', async () => {
    let answer = places({ storages: [] });
    const bodies = await app(() => answer);
    await waitFor(() => expect(publish().disabled).toBe(false));
    expect(screen.queryByRole('group', { name: 'Audio storage' })).toBeNull();
    answer = places();
    await userEvent.click(publish());
    expect(await screen.findByRole('radio', { name: 'Cloud' })).toBeTruthy();
    expect(bodies).toEqual([]);
  });

  it('offers the choice again when the Book was unpublished on Hosting while the panel was open', async () => {
    let deleted = false;
    const bodies = await app(() => places({ published: !deleted, audioStorage: deleted ? undefined : 'main' }), {
      '/api/studio/books/b1/publish': () =>
        deleted ? { state: 'none', target: 'books.example.com', job: null } : { state: 'published', target: 'books.example.com', publishedAt: '2026-12-20T00:00:00Z', job: null },
    });
    await screen.findByText('Published and up to date.');
    deleted = true;
    await userEvent.click(screen.getByRole('button', { name: 'Publish again' }));
    expect(await screen.findByText('Not published yet.')).toBeTruthy();
    expect(await screen.findByRole('radio', { name: 'Home' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Unpublish' })).toBeNull();
    expect(bodies).toEqual([]);
  });

  it('shows where a published Book keeps its audio and offers no choice', async () => {
    const bodies = await app(() => places({ published: true, audioStorage: 'nas', storages: [storage({}), nas({ reachable: false })] }));
    expect(await screen.findByText('Audio storage: Home')).toBeTruthy();
    expect(screen.getByText('It cannot be reached or used right now.')).toBeTruthy();
    expect(screen.queryByRole('radio')).toBeNull();
    await userEvent.click(publish());
    await waitFor(() => expect(bodies).toEqual(['{"overwrite":false}']));
  });

  it('names a Storage that Hosting no longer lists', async () => {
    await app(() => places({ published: true, audioStorage: 'gone' }));
    expect(await screen.findByText('Audio storage: gone')).toBeTruthy();
  });

  it('shows nothing new with an older Hosting or one Storage', async () => {
    const bodies = await app(() => places({ storages: [] }));
    await waitFor(() => expect(publish().disabled).toBe(false));
    await userEvent.click(publish());
    await waitFor(() => expect(bodies).toEqual(['{"overwrite":false}']));
    expect(screen.queryByText(/Audio storage/)).toBeNull();
  });

  it('publishes nothing while Hosting cannot be asked, and can ask again', async () => {
    let down = true;
    const bodies = await app(() => (down ? new Response('{}', { status: 502 }) : places()));
    expect(await screen.findByText('Could not ask Hosting where the audio can go.')).toBeTruthy();
    await userEvent.click(publish());
    expect(bodies).toEqual([]);
    down = false;
    await userEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(await screen.findByRole('radio', { name: 'Cloud' })).toBeTruthy();
    expect(screen.queryByText('Could not ask Hosting where the audio can go.')).toBeNull();
  });

  it('takes no other pick while a click waits for Hosting, and says that it is being asked', async () => {
    let release: (v: PublishPlaces) => void = () => {};
    let asks = 0;
    const bodies = await app(() => (asks++ === 0 ? places() : new Promise<PublishPlaces>((done) => (release = done))));
    await screen.findByRole('radio', { name: 'Home' });
    await userEvent.click(publish());
    await waitFor(() => expect(asks).toBe(2));
    expect(screen.getByText('Asking Hosting before publishing…').getAttribute('role')).toBe('status');
    expect(publish().disabled).toBe(true);
    expect(radio('Home').disabled).toBe(true);
    await userEvent.click(radio('Home'));
    expect(radio('Cloud').checked).toBe(true);
    release(places());
    await waitFor(() => expect(bodies).toEqual(['{"overwrite":false,"audioStorage":"main"}']));
    await waitFor(() => expect(screen.queryByText('Asking Hosting before publishing…')).toBeNull());
    expect(radio('Home').disabled).toBe(false);
  });

  it.each([
    ['at the click', false],
    ['when the panel opens', true],
  ])('leads to Connect again when Hosting refuses the Studio Token %s', async (_, atOnce) => {
    let revoked = atOnce;
    await app(
      () => (revoked ? new Response(JSON.stringify({ error: 'x', code: 'connection-refused' }), { status: 409 }) : places({ storages: [] })),
      { '/api/studio/pairing': () => ({ state: revoked ? 'refused' : 'connected', host: 'h', address: 'https://h', fixedAddress: false, name: 'mac' }) }
    );
    if (!atOnce) {
      await waitFor(() => expect(publish().disabled).toBe(false));
      revoked = true;
      await userEvent.click(publish());
    }
    expect(await screen.findByText(/Hosting no longer accepts this Studio/)).toBeTruthy();
    expect(screen.getByLabelText('Code')).toBeTruthy();
  });

  it('asks again about a Storage that could not be reached', async () => {
    let up = false;
    await app(() => places({ storages: [storage({ reachable: up }), nas({ reachable: up })] }));
    const again = await screen.findByRole('button', { name: 'Check again' });
    expect(publish().disabled).toBe(true);
    up = true;
    await userEvent.click(again);
    await waitFor(() => expect(publish().disabled).toBe(false));
    expect(radio('Home').disabled).toBe(false);
    expect(screen.queryByRole('button', { name: 'Check again' })).toBeNull();
  });

  it('can check again where a published Book keeps its audio', async () => {
    let up = false;
    await app(() => places({ published: true, audioStorage: 'nas', storages: [storage({}), nas({ reachable: up })] }));
    const again = await screen.findByRole('button', { name: 'Check again' });
    up = true;
    await userEvent.click(again);
    await waitFor(() => expect(screen.queryByText('It cannot be reached or used right now.')).toBeNull());
  });

  it('announces why a click sent nothing', async () => {
    const HELD = 'Choose where the audio goes, then publish.';
    let reachable = true;
    const bodies = await app(() => places({ storages: [storage({}), nas({ reachable })] }));
    await userEvent.click(await screen.findByRole('radio', { name: 'Home' }));
    reachable = false;
    await userEvent.click(publish());
    expect((await screen.findByText(HELD)).getAttribute('role')).toBe('alert');
    await userEvent.click(radio('Cloud'));
    expect(screen.queryByText(HELD)).toBeNull();
    await userEvent.click(publish());
    await waitFor(() => expect(bodies).toHaveLength(1));
  });

  it('says in its own words that the chosen Storage is no longer offered', async () => {
    await app(() => places({ storages: [] }), {
      '/api/studio/books/b1/publish': { state: 'none', target: 'books.example.com', job: { id: 1, bookId: 'b1', state: 'failed', code: 'storage-gone', error: 'raw words', filesDone: 0, filesTotal: 0, bytesDone: 0, bytesTotal: 0 } },
    });
    expect(await screen.findByText('Hosting no longer offers the chosen storage. Choose again, then publish.')).toBeTruthy();
    expect(screen.queryByText(/raw words/)).toBeNull();
  });
});
