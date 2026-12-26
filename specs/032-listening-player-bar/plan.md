# Plan 032: Player Bar While Listening

Only Hosting's web app changes. No route, stored data or Go code changes.

## Shape

- **Session store** (`web/src/lib/listeningSession.ts`, `web/src/hooks/useListeningSession.ts`): holds the current session and its state, read with `useSyncExternalStore` and selectors, so a position update redraws only what shows it.
- **Session runner** (`web/src/components/ListeningSession.tsx`), mounted once in `HostingShell` above the pages for a signed-in Listener, keyed by Book and Chapter. It runs what `Listening` in `ListenPage` runs today: `usePlayer`, `useProgress`, `usePlaybackTimers`, Media Session, the Sentences for Progress, and moving on at the end of a Chapter. It publishes state and actions to the store and draws nothing.
- **`ListenPage`** keeps the text, following, word lookup and the resume banner. It asks for a session when the Listener navigates to a Chapter.
- **`PlayerBar`** and **`PlayerSheet`** (presentational), placed by `HostingShell`. The sheet's open state lives in the shell, so a change of Chapter does not close it. The sheet contains today's `PlayerControls` and `TimerControls`.
- **`useHideOnScroll`** (hook) with a pure function in `web/src/lib/hideOnScroll.ts`: position, page height, direction and "is following" in, hidden or shown out.
- **Bottom stack:** one fixed container holds banner or question, "Jump to current", bar and navigation. It replaces the fixed distances `bottom-16` and `bottom-24`.

## Two pull requests

1. **Move the session to the shell; the Listener sees no change.** The player stays at the top of the page and the session still ends when the page is left. The place is now saved on leaving, which fixes the loss of up to 15 seconds.
2. **Bar, sheet, listening across pages, hiding navigation.** Going along and the ✕ button arrive together, so there is never audio without a way to stop it.

## Decisions

- **A runner keyed by Chapter, not one long-lived player.** The player, Progress and their tests assume one Chapter per instance; nothing of the old Chapter can leak. Rejected: making `usePlayer` switch Chapters inside.
- **A store instead of React context for the state.** Context would redraw every page four times a second.
- **The session changes on navigation, not on a difference between address and session.** At the end of a Chapter both differ for a moment, and comparing them would reopen the old Chapter.
- **Ending a session saves explicitly before the runner goes away.** Today's save on pause is an effect and does not run in a component that is being removed.
- **Following decides what a scroll means.** While the page follows, scrolling may only hide the navigation. Scrolling by hand already turns following off, so no guessing about gestures or momentum is needed.
- **The navigation is moved with a transform and stays in the page for keyboard and screen readers.** Focus brings it back.

## Risks

- **iOS:** audio that starts without a tap. The shared element stays; checked on a real iPhone when a Chapter ends while the Library is open and while the screen is locked.
- **Two saves at once** when a session is replaced: saves of one Book already run one after the other (`lib/progress.ts`).
- **Sign-out:** the place must be saved before the sign-out request, or it is refused.
- **Browser tabs on phones** hide their own toolbar as well. Both react to the same direction; checked in Safari and Chrome besides the installed app.
