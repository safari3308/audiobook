import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { Route, Routes } from 'react-router-dom';
import { act, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { BottomStack } from '../components/BottomStack';
import { ListeningSession } from '../components/ListeningSession';
import { PlayerDock } from '../components/PlayerDock';
import { activateLocale } from '../i18n';
import { listeningState } from '../lib/listeningSession';
import { FakeAudio } from '../test/fakeAudio';
import { renderWithProviders, routeFetch } from '../test/helpers';
import { clearSelection, selectText } from '../test/selectText';
import { ListenPage } from './ListenPage';

// Each Sentence has formatting, so each one that is drawn asks for its text once.
const drawn = vi.hoisted(() => ({ n: 0 }));
vi.mock('../components/MarkedText', async (original) => {
  const real = await original<typeof import('../components/MarkedText')>();
  return {
    ...real,
    between: (...args: Parameters<typeof real.between>) => {
      drawn.n++;
      return real.between(...args);
    },
  };
});

const marks = [{ t: 'b', s: 0, e: 1 }];
const book = {
  id: 'b1', title: 'Book', author: 'A', language: 'en', voice: 'v', publishedAt: '', durationSeconds: 40,
  chapters: [{ id: 'c1', title: 'One', durationSeconds: 40, parts: [{ index: 1, audio: 'audio/c1.m4a', timing: 'timing/c1.json', durationSeconds: 40, size: 1, firstSentence: '', lastSentence: '' }] }],
};
const file = (p: string) => `/api/library/books/b1/files/${p}`;
const routes = {
  '/api/library/books/b1': book,
  [file('chapters/c1.json')]: { id: 'c1', paragraphs: [{ kind: 'text', sentences: [{ id: 's1', text: 'First one.', marks }, { id: 's2', text: 'Second one.', marks }, { id: 's3', text: 'Third one.', marks }] }] },
  [file('timing/c1.json')]: { part: 1, durationSeconds: 40, sentences: [{ id: 's1', start: 0, end: 10 }, { id: 's2', start: 10, end: 20 }, { id: 's3', start: 20, end: 40 }] },
};

beforeEach(() => {
  activateLocale('en');
  FakeAudio.instances = [];
  vi.stubGlobal('Audio', FakeAudio);
  vi.stubGlobal('caches', undefined);
  Element.prototype.scrollIntoView = vi.fn();
});
afterEach(() => {
  clearSelection();
  vi.unstubAllGlobals();
});

const sentence = (id: string) => document.getElementById(`s-${id}`)!;
const scrolls = () => vi.mocked(Element.prototype.scrollIntoView).mock.calls.length;
const tick = (t: number) => act(() => FakeAudio.last.tick(t));
const wheel = () => act(() => void screen.getByLabelText('Chapter text').dispatchEvent(new WheelEvent('wheel', { bubbles: true })));
const jump = () => screen.queryByRole('button', { name: 'Jump to current' });

async function open() {
  routeFetch(routes);
  renderWithProviders(
    <Routes>
      <Route
        path="books/:id/chapters/:cid"
        element={
          <>
            <ListenPage />
            <ListeningSession />
            <BottomStack navigation={null}>
              <PlayerDock />
            </BottomStack>
          </>
        }
      />
    </Routes>,
    '/books/b1/chapters/c1'
  );
  await screen.findByText((_, el) => el?.id === 's-s1');
  await userEvent.click(screen.getByRole('button', { name: 'Play' }));
  tick(1);
  await waitFor(() => expect(sentence('s1').dataset.active).toBe('true'));
}

describe('selecting on the listening page', () => {
  it('redraws no Sentence for a selection, and only two for an audio position', async () => {
    await open();
    drawn.n = 0;
    selectText(sentence('s2'));
    await screen.findByRole('toolbar', { name: 'Selected text' });
    expect(drawn.n).toBe(0);
    tick(12);
    await waitFor(() => expect(sentence('s2').dataset.active).toBe('true'));
    expect(drawn.n).toBe(2);
    // The highlight moving on leaves the selection where it was.
    expect(window.getSelection()!.toString()).toBe('Second one.');
  });

  it('waits to follow while text is selected, then goes on as before', async () => {
    await open();
    selectText(sentence('s2'));
    const before = scrolls();
    tick(12);
    await waitFor(() => expect(sentence('s2').dataset.active).toBe('true'));
    expect(scrolls()).toBe(before);
    wheel(); // scrolling with a selection is not scrolling away
    expect(listeningState().following).toBe(true);
    expect(jump()).toBeNull();
    clearSelection();
    await waitFor(() => expect(scrolls()).toBeGreaterThan(before));
    expect(listeningState().following).toBe(true);
  });

  it('does not start following again if it was off', async () => {
    await open();
    wheel();
    selectText(sentence('s2'));
    clearSelection();
    await waitFor(() => expect(screen.queryByRole('toolbar')).toBeNull());
    expect(listeningState().following).toBe(false);
    const before = scrolls();
    tick(12);
    await waitFor(() => expect(sentence('s2').dataset.active).toBe('true'));
    expect(scrolls()).toBe(before);
    expect(jump()).not.toBeNull();
  });

  it('plays from the Sentence where the selection begins, within the tap', async () => {
    await open();
    await userEvent.click(screen.getByRole('button', { name: 'Pause' }));
    selectText(sentence('s3'), 2, sentence('s3'), 5);
    const play = vi.spyOn(FakeAudio.last, 'play');
    const button = await screen.findByRole('button', { name: 'Listen from here' });
    act(() => button.click());
    // No waiting: iOS refuses a start that is not part of the tap.
    expect(play).toHaveBeenCalledTimes(1);
    expect(FakeAudio.last.currentTime).toBe(20);
  });

  it('works from the keyboard', async () => {
    await open();
    sentence('s2').focus();
    await userEvent.keyboard('{Enter}');
    expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Listen from here' }));
    await userEvent.keyboard('{Escape}');
    expect(screen.queryByRole('toolbar')).toBeNull();
    expect(document.activeElement).toBe(sentence('s2'));
    await userEvent.keyboard('{Enter}{Enter}');
    expect(FakeAudio.last.currentTime).toBe(10);
  });

  it('closes the dictionary when a new selection starts', async () => {
    await open();
    selectText(sentence('s1'), 0, sentence('s1'), 5);
    await userEvent.click(await screen.findByRole('button', { name: 'Look up' }));
    expect(await screen.findByRole('dialog', { name: 'Dictionary' })).toBeTruthy();
    selectText(sentence('s2'));
    expect(screen.queryByRole('dialog', { name: 'Dictionary' })).toBeNull();
    expect(screen.getByRole('toolbar', { name: 'Selected text' })).toBeTruthy();
  });

  it('takes the focus to the menu for every choice by keyboard', async () => {
    await open();
    sentence('s1').focus();
    await userEvent.keyboard('{Enter}');
    const listen = screen.getByRole('button', { name: 'Listen from here' });
    expect(document.activeElement).toBe(listen);
    act(() => sentence('s1').focus()); // back to the text, and on to the next
    await userEvent.keyboard('{ArrowRight}{Enter}');
    expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Listen from here' }));
    await userEvent.keyboard('{Enter}');
    expect(FakeAudio.last.currentTime).toBe(10);
  });

  it('opens the menu for a screen reader click once Sentences are buttons', async () => {
    await open();
    await userEvent.click(screen.getByRole('button', { name: 'Sentences as buttons' }));
    await userEvent.click(sentence('s3'));
    expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Listen from here' }));
    await userEvent.click(screen.getByRole('button', { name: 'Listen from here' }));
    expect(FakeAudio.last.currentTime).toBe(20);
  });

  it('drops the selection when the player sheet opens', async () => {
    await open();
    selectText(sentence('s2'));
    await screen.findByRole('toolbar');
    await userEvent.click(screen.getByRole('button', { name: /open the player/ }));
    expect(screen.queryByRole('toolbar', { name: 'Selected text' })).toBeNull();
    expect(window.getSelection()!.rangeCount).toBe(0);
  });

  it('keeps a touch on the menu through a redraw of the page', async () => {
    await open();
    selectText(sentence('s3'));
    const button = await screen.findByRole('button', { name: 'Listen from here' });
    document.elementFromPoint = () => button;
    act(() => void button.dispatchEvent(new TouchEvent('touchstart', { bubbles: true, cancelable: true })));
    tick(12); // the audio moves on under the finger
    await waitFor(() => expect(sentence('s2').dataset.active).toBe('true'));
    act(() => void button.dispatchEvent(new TouchEvent('touchend', { bubbles: true, cancelable: true, changedTouches: [{ clientX: 1, clientY: 1 } as Touch] })));
    document.elementFromPoint = () => null;
    expect(FakeAudio.last.currentTime).toBe(20);
  });

  it('presses the player bar on touch while text is selected', async () => {
    await open();
    selectText(sentence('s2'));
    const pause = screen.getByRole('button', { name: 'Pause' });
    document.elementFromPoint = () => pause;
    act(() => {
      pause.dispatchEvent(new TouchEvent('touchstart', { bubbles: true, cancelable: true }));
      pause.dispatchEvent(new TouchEvent('touchend', { bubbles: true, cancelable: true, changedTouches: [{ clientX: 1, clientY: 1 } as Touch] }));
    });
    document.elementFromPoint = () => null;
    expect(FakeAudio.last.paused).toBe(true);
  });
});
