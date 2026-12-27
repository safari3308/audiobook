import { useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { fileUrl, type ChapterRef } from '../api/library';
import type { Place } from '../api/progress';
import { listeningAudio } from '../lib/listeningAudio';
import { endListening, moveListening, onLeaveListening, publishListening, setFollowing, type Session, type SessionActions } from '../lib/listeningSession';
import { bindMediaSession, setPlaybackState, updatePosition } from '../lib/mediaSession';
import { sentenceFinder, sentenceIds } from '../lib/bookmarkPlace';
import { afterChapter, hasAudio, nextAudio, previousAudio } from '../lib/audioChapters';
import { activeSentence } from '../lib/playback';
import { ENDED_SECONDS } from '../lib/place';
import { resolvePlace } from '../lib/progress';
import { FADE_MS } from '../lib/timers';
import { useChapterContent } from './useChapterContent';
import { useOnSessionPage } from './useListeningSession';
import { resetPlaybackTimers, usePlaybackTimers } from './usePlaybackTimers';
import { usePlayer } from './usePlayer';
import { useProgress } from './useProgress';

const LAST_KEY = 'audiobook.last';

/** Runs one Chapter's Listening Session: audio, Progress, timers, lock screen and the end of the Chapter. */
export function useSessionRunner({ manifest, chapter, arrived, serial }: Session) {
  const navigate = useNavigate();
  const onPage = useOnSessionPage();
  const content = useChapterContent(manifest.id, chapter);
  const data = content.status === 'ready' ? content.data : null;

  const previous = previousAudio(manifest.chapters, chapter.id);
  const next = nextAudio(manifest.chapters, chapter.id);
  // The audio stopped before a Chapter whose audio comes later, and nothing has been done since.
  const [endsHere, setEndsHere] = useState(false);

  const chapterEnd = useRef<() => void>(() => {});
  const player = usePlayer({
    bookId: manifest.id,
    chapter,
    autoplay: Boolean(arrived?.play && !arrived.place),
    onChapterEnd: () => chapterEnd.current(),
    element: listeningAudio,
    // Load the Part of a chosen place at once; the Sentences refine the spot when the text is there.
    startAt: arrived?.place?.chapterId === chapter.id ? resolvePlace(arrived.place, chapter, []) : undefined,
  });

  if (endsHere && player.playing) setEndsHere(false);

  const sentences = useMemo(() => data?.sentences ?? [], [data]);
  const activeIdx = activeSentence(sentences, player.time);
  const activeId = activeIdx >= 0 ? sentences[activeIdx].id : null;

  const progress = useProgress({ manifest, chapter, sentences, time: player.time, playing: player.playing, pause: player.pause, offerResume: arrived === null || arrived.show !== undefined, shown: arrived?.shown });
  const timers = usePlaybackTimers({
    playing: player.playing,
    stop: () => player.fadeOutAndPause(FADE_MS),
  });

  const pageOf = (chapterId: string) => `/books/${manifest.id}/chapters/${chapterId}`;

  // The listening page follows only when it shows this Chapter; any other page stays where it is.
  // `auto` is the audio going on by itself: it keeps playing, and the Listener has not touched the app.
  const go = (c: ChapterRef, auto = false) => {
    moveListening(serial, c, { play: auto || player.playing, auto });
    if (onPage) navigate(pageOf(c.id), { replace: true });
  };

  // Something the Listener does: remember it as the place they last touched.
  const seekTo = (chapterTime: number, startPlaying = false) => {
    setFollowing(true);
    setEndsHere(false);
    // Nothing starts to sound while another device's place is asked about.
    player.seek(chapterTime, startPlaying && !progress.asking());
    progress.interact(chapterTime);
  };

  /** The Chapter to play instead of a place at the end of one: playing there would start it again. */
  const beyond = (of: ChapterRef, chapterTime: number) =>
    of.durationSeconds - chapterTime < ENDED_SECONDS ? nextAudio(manifest.chapters, of.id) : undefined;

  // A chosen place (resume, or "jump there") opens the listening page when it is not the one shown.
  const goToPlace = (place: Place, startPlaying: boolean) => {
    const of = manifest.chapters.find((c) => c.id === place.chapterId);
    const after = startPlaying && of && hasAudio(of) ? beyond(of, resolvePlace(place, of, of.id === chapter.id ? sentences : [])) : undefined;
    if (after) {
      player.unlock();
      moveListening(serial, after, { play: true });
      if (!onPage || after.id !== chapter.id) navigate(pageOf(after.id), { replace: onPage });
      return;
    }
    if (place.chapterId === chapter.id) {
      seekTo(resolvePlace(place, chapter, sentences), startPlaying);
      if (!onPage) navigate(pageOf(chapter.id));
      return;
    }
    if (startPlaying) player.unlock();
    const to = manifest.chapters.find((c) => c.id === place.chapterId);
    // Its audio is gone: the text opens at the Sentence, and the session stays where it is.
    if (to && !hasAudio(to)) {
      navigate(pageOf(to.id), { replace: onPage, state: { show: { sentenceId: place.sentenceId ?? '', sentenceIndex: place.sentenceIndex } } });
      return;
    }
    if (to) moveListening(serial, to, { place, play: startPlaying });
    navigate(pageOf(place.chapterId), { replace: onPage, state: to ? null : { place, play: startPlaying } });
  };

  /** The arrival's place that has been applied, or is not to be. */
  const applied = useRef<Place | null>(null);

  // What the actions below do with the state of the latest render.
  const handlers: SessionActions & { play: () => void; pause: () => void; go: typeof go; leave: () => void } = {
    play: () => {
      if (progress.asking()) return;
      player.play();
      progress.interact();
    },
    pause: () => {
      player.pause();
      progress.interact();
    },
    toggle: () => (player.playing ? handlers.pause() : handlers.play()),
    seekTo: (t) => seekTo(t),
    skip: (delta) => {
      setEndsHere(false);
      player.skip(delta);
      progress.interact(Math.max(0, player.time + delta));
    },
    setSpeed: player.setSpeed,
    previous: () => previous && go(previous),
    next: () => next && go(next),
    go,
    seekToSentence: (sentenceId) => {
      const s = sentences.find((x) => x.id === sentenceId);
      if (s) seekTo(s.start, true);
    },
    resume: (place) => {
      progress.dismissOffer();
      goToPlace(place, true);
    },
    dismissOffer: progress.dismissOffer,
    unlock: player.unlock,
    jumpThere: (chosen) => {
      // What was chosen here takes the place of what the Chapter was opened with, also before that is applied.
      applied.current = arrived?.place ?? null;
      const place = progress.acceptOther(chosen);
      if (place) goToPlace(place, false);
    },
    keepMine: progress.keepMine,
    startSleep: timers.startSleep,
    close: () => {
      player.pause();
      progress.close(player.position());
      resetPlaybackTimers();
      endListening();
    },
    leave: () => progress.leave(player.position()),
  };
  const latest = useRef(handlers);
  useLayoutEffect(() => {
    latest.current = handlers;
  });
  const [actions] = useState(() => ({
    play: () => latest.current.play(),
    pause: () => latest.current.pause(),
    toggle: () => latest.current.toggle(),
    seekTo: (t: number) => latest.current.seekTo(t),
    skip: (delta: number) => latest.current.skip(delta),
    setSpeed: (speed: number) => latest.current.setSpeed(speed),
    previous: () => latest.current.previous(),
    next: () => latest.current.next(),
    go: (c: ChapterRef) => latest.current.go(c),
    seekToSentence: (id: string) => latest.current.seekToSentence(id),
    resume: (place: Place) => latest.current.resume(place),
    dismissOffer: () => latest.current.dismissOffer(),
    unlock: () => latest.current.unlock(),
    jumpThere: (place: Place) => latest.current.jumpThere(place),
    keepMine: () => latest.current.keepMine(),
    startSleep: (choice: number | 'chapter' | null) => latest.current.startSleep(choice),
    close: () => latest.current.close(),
    leave: () => latest.current.leave(),
  }));

  useLayoutEffect(() => onLeaveListening(serial, actions.leave), [serial, actions]);

  useEffect(() => {
    chapterEnd.current = () => {
      // A timer that is fading audio out, or set for the end of the Chapter, keeps the Listener here.
      if (timers.isStopping() || timers.chapterEnded()) return;
      const after = afterChapter(manifest.chapters, chapter.id);
      if (after.kind === 'play') go(after.chapter, true);
      else setEndsHere(after.kind === 'later');
    };
  });

  // Arriving from the previous or next Chapter is something the Listener did: remember the start of this one.
  // When the audio went on by itself, only the Stopped Place moves. A chosen place is saved when it is
  // applied below.
  useEffect(() => {
    if (arrived && !arrived.place && !arrived.show) (arrived.auto ? progress.movedOn : progress.interact)(0);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // A place chosen on another Chapter (resume, or "jump there"): apply it once this Chapter is ready.
  useEffect(() => {
    const place = arrived?.place;
    if (!place || place.chapterId !== chapter.id || content.status !== 'ready' || player.loading || applied.current === place) return;
    applied.current = place;
    const found = arrived.bookmark && data ? sentenceFinder(sentenceIds(data.text))({ ...place, sentenceId: place.sentenceId ?? '' }) : null;
    // While another device's place is asked about, the Chapter is put where it was wanted and stays silent.
    const to = resolvePlace(found ? { ...place, sentenceId: found } : place, chapter, sentences);
    const play = Boolean(arrived.play) && !progress.asking();
    const after = play && !arrived.bookmark ? beyond(chapter, to) : undefined;
    if (after) go(after, true);
    else seekTo(to, play);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [arrived?.place, chapter.id, content.status, player.loading]);

  // Where the Listener was last, for when the server cannot say.
  useEffect(() => {
    localStorage.setItem(LAST_KEY, JSON.stringify({ bookId: manifest.id, chapterId: chapter.id, title: manifest.title }));
  }, [manifest.id, manifest.title, chapter.id]);

  useEffect(
    () =>
      bindMediaSession(
        {
          title: chapter.title,
          artist: manifest.author,
          album: manifest.title,
          artwork: manifest.cover ? fileUrl(manifest.id, manifest.cover) : undefined,
        },
        {
          play: actions.play,
          pause: actions.pause,
          seekBackward: () => actions.skip(-15),
          seekForward: () => actions.skip(30),
          previous: previous ? () => actions.go(previous) : undefined,
          next: next ? () => actions.go(next) : undefined,
          seekTo: actions.seekTo,
        }
      ),
    [actions, chapter.title, manifest.author, manifest.title, manifest.cover, manifest.id, previous, next]
  );
  useEffect(() => setPlaybackState(player.playing), [player.playing]);
  useEffect(() => updatePosition(player.duration, player.time, player.speed), [player.duration, player.time, player.speed]);

  useLayoutEffect(() => {
    publishListening(serial, {
      bookId: manifest.id,
      chapterId: chapter.id,
      playing: player.playing,
      loading: player.loading,
      time: player.time,
      duration: player.duration,
      speed: player.speed,
      error: player.error,
      failure: player.failure,
      textStatus: content.status,
      content: data,
      textError: content.status === 'error' ? content.message : '',
      activeId,
      endsHere: endsHere && !player.playing,
      offer: progress.offer,
      conflict: progress.conflict,
      sleep: timers.sleep,
      secondsLeft: timers.secondsLeft,
      stoppedBy: timers.stoppedBy,
      actions,
    });
  });
}
