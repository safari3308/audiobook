# Plan 035: Select Text for a Menu, and Bookmarks

A trial, then two pull requests. Hosting gets one table and two routes. Studio changes only in its Preview.

## Trial first (nothing is merged)

A static page outside the repository, opened on an iPhone and an Android phone over the local network. It shows a long Vietnamese text twice, with Sentences as `role="button"` as today and as plain text, a fixed menu at the bottom, and an audio element. It answers:

1. Does a long press select a word, and can the handles go across Sentences and paragraphs, in both variants?
2. Does a tap on the menu still have the selection? Phones may collapse it before the click arrives.
3. Does "Listen from here" start audio with one tap on iOS?
4. Do the phone's own menu and ours stand apart?
5. Can VoiceOver and TalkBack open the menu for a Sentence?

### Results so far (2026-12-27)

From the events the page recorded, on an iPhone (Safari 27) and an Android 16 phone (Firefox 162):

| Question | iPhone | Android |
| :-- | :-- | :-- |
| A long press selects a word | yes, both variants | yes, both variants |
| Handles go across Sentences | yes, both variants | yes, both variants |
| Handles go across paragraphs | yes, both variants | not tried |
| A handle dragged down to the menu | **selects the menu itself,** both variants | not tried |
| The selection is still there at the click on the menu | **no:** there when the finger comes down, gone at the click | yes |
| Audio starts with one tap | `play()` accepted, both variants | `play()` accepted, both variants |
| The selection survives the highlight moving on | yes, both variants | yes, both variants |
| The phone's own menu and ours stand apart | not reported | not reported |
| VoiceOver, TalkBack | not tried | not tried |

So the menu must act on the selection it kept, and must not disappear between the finger coming down and the click. Chrome on Android was not tried.

Only the Chapter text may be selectable, and what the menu uses ends where the text ends. A second round tries this, with a menu that stands still and one that is hidden while a handle is dragged.

**Second round (same phones, both menu styles):** the menu is no longer selected and the selection stays in the text. Two problems are left:

- With a short selection the buttons work. With one that fills the screen they do not. On the iPhone the finger reached the button (`pointerdown`, twice) and no `click` followed; on Android the page recorded no touch on the menu at all. The reason on the iPhone, reproduced in the iOS 27.3 simulator: the selected lines also lie under the menu, and iOS takes the tap as one on the selection, which only opens or closes its own menu. The reason on Android is not known.
- A handle dragged onto the menu makes the selection jump to the end of the Chapter, because the menu comes after the text in the page.

**Third and fourth round (iOS simulator only, no real phone yet):**

- Buttons that act on `touchend`, and cancel the phone's own handling at `touchstart`, work although selected lines lie under them. The selection stays, and `play()` is accepted.
- A handle hidden under the menu still swallows taps near it: `touchstart` comes, `touchend` does not. Scrolling the text until the handle stands about 84 px above the menu cures this, and leaves room for the phone's own menu.
- A menu that is hidden and lets touches through while a handle moves stops the jump to the end of the Chapter.
- Text in a scrolling box that ends above the menu is rejected: the jump to the end stays.

Seen later in the simulator, while building PR 2: with a long selection under the bars and the page at rest, every tap on "Bookmark" and "Play" was lost (3 of 3). Each gave a `touchstart` that could not be cancelled, then a `touchend` that could, and no click. The state comes and goes, and why is not known. So a `touchstart` that cannot be cancelled does not leave the click to the browser: the `touchend` is cancelled and clicked, and only when neither can be is nothing done.

With all three measures, "Look up", "Listen from here" and "Bookmark" worked with 452 characters selected, and the two menus did not overlap.

**Fourth round on the phones:** the menu works on both, also with selected lines under the buttons. On the iPhone the page's own "Stop" button, which stands beside the menu and still waited for a `click`, did not. So the rule is for every button that stands over the text, not only for the menu. With one listener on the whole bar, "Stop" works in the iOS simulator (fifth round, not yet on a phone).

**Decided:** the author chose selecting text, with Sentences as plain text, the menu fixed at the bottom and hidden while the selection changes. The fallback (long press on a Sentence) is not built. Chrome on Android and screen readers are still untried.

## Shape

### PR 1: the menu (`feat/selection-menu`)

- **`web/src/lib/textSelection.ts`** (pure): from a DOM range to `{ sentenceId, sentenceIndex, start, text }`, with the rules for white space and 200 code points. Null when nothing but space is selected. `lib/selection.ts` already exists for the Chapter list and is something else.
- **`web/src/lib/lookupWord.ts`** (pure): whether the dictionary takes the words, the same rule as spec 009, FR-2.
- **`web/src/hooks/useTextSelection.ts`**: listens to `selectionchange` inside one container and keeps the last selection for a tap on the menu. State is set only when the selection differs.
- **`web/src/hooks/useTouchClicks.ts`**: the touch rule below, as a ref.
- **`web/src/components/SelectionMenu.tsx`**: a labelled toolbar; entries come as props, so Preview passes one and Hosting three. On Hosting it stands above the player bar by `--bottom-visible`, in Preview above its player. It does not take the selection away when pressed. Buttons act on `touchend`, with `touchstart` cancelled where it can be and else `touchend`, and on `click` for mouse, keyboard and screen readers, never twice. While the selection changes the menu is hidden and lets touches through; once it rests, the text scrolls if a handle is under the menu or just above it.
- **One rule for all that stands over the text:** a listener on the bottom stack turns a touch on a button or link into its click on `touchend`, only while text is selected. It covers the menu, the player bar, "Jump to current" and the resume banner; Preview's player gets it too. Sliders and select boxes are left alone, and whether they work over a selection is checked in T11. Opening the player sheet or the dictionary drops the selection, and a new selection closes the dictionary.
- **`web/src/components/Reader.tsx`**: Sentences lose the click, the word buttons and `tokens`. One Sentence is a Tab stop; Left and Right move between Sentences, Enter opens the menu for the whole Sentence, Escape closes it. Up and Down keep scrolling. Screen readers activate with a click, so a button seen only with the focus on it, "Sentences as buttons", makes every Sentence one until it is pressed again.
- **Following:** the scroll effects of `ListenPage` and `PreviewPage` wait while there is a selection. `following` itself is not changed by selecting, so it is as before afterwards. A finger that drags a handle must not count as scrolling away.

### PR 2: Bookmarks (`feat/bookmarks`, after PR 1)

- **`internal/bookmark`**: a store on the shared `app.db` handle (`progress.Store.DB()`), as pairing does. Primary key: listener, book, chapter, sentence id, start, words.
- **`internal/server/hosting_bookmarks.go`**, scoped to the signed-in Listener with the guards of Progress (JSON content type, unknown fields refused, `no-store`):

  | Route | What it does |
  | :-- | :-- |
  | `GET /api/bookmarks/{book}` | the Bookmarks of one Book |
  | `POST /api/bookmarks/{book}` | `{ "add": [...], "remove": [...] }`, at most 50 changes and 64 KiB, in one transaction; answers with the whole list, and with `refused` for additions over 500 |

  Adding what exists changes nothing and keeps the earlier time. Removing what is gone is no error. A change naming the same Bookmark in both lists is `400`. A `createdAt` in the future becomes now.
- **`web/src/lib/bookmarks.ts`**: per Book, the last known list and the queue of changes in `localStorage`. The queue holds one change per Bookmark, the newest. Shown is the list with the queue applied. Both prefixes join `LOCAL_PREFIXES`, and the `cleared` check of `lib/progress.ts` applies: an answer that arrives after sign-out leaves nothing.
- **`web/src/hooks/useBookmarks.ts`**: loads, sends the queue on opening the Book, when the device is online again, when the app is seen again (a suspended phone may get no `online` event) and after a change; one request per Book at a time. The Hosting shell also sends what waits of every Book, on start and at the same two moments (`useBookmarkFlush`).
- **`web/src/components/BookmarkList.tsx`** on the Book page and the listening page: Chapter, words, date, "Listen from here", remove with Undo.
- **`Arrival.show`** (`lib/listeningSession.ts`): opens a Chapter at a Sentence. Unlike `Arrival.place` it does not seek and saves nothing; the resume banner still appears. The page starts with following off, or it would scroll to the start of the audio.

### Settled while building PR 2

- **"Remove bookmark"** is also offered when the selection has the words and start of a Bookmark whose Sentence has moved here, so a republish does not lead to a second one on top.
- **`Arrival.bookmark`** marks a `place` that is a Bookmark's: "Listen from here" from the list finds its Sentence by the words, as opening it does, then plays and saves as `Arrival.place` always did.
- **A request the server answers with `400`** is sent again one change at a time, and only the change it refuses is dropped, so that it cannot hold back the queue for ever. Every other failure keeps the queue.
- **The sign is drawn by the styles**, as a background and padding of the Sentence, with its name as generated text out of the flow. An image element in the text made iOS select a word together with the one before it.
- **"Listen from here" in a Chapter whose text is not there** starts its session over, which loads the text again.
- **Order after a republish:** within a Chapter the list goes by the position stored with each Bookmark, so one made before text was added can stand above a newer one that is earlier in the text. Putting them right would need the text of every marked Chapter on the Book page.
- **The list is one sheet** on both pages, opened by a "Bookmarks" button.
- **A sign-out in another tab** is seen through a counter in the storage, so a late answer leaves nothing there either.

## Decisions

- **No ids for Bookmarks.** The content is the identity, so sending again, adding on two devices and offline need no rule of their own. Rejected: ids made on the device, which would need a rule for joining two that are the same.
- **One route for changes,** so a device that comes online sends its queue at once, and gets the list with it.
- **The last change to reach Hosting counts.** A removal on one device and the same addition on another are not asked about. A revision as in ADR-0004 would ask about something the Listener repairs with one tap.
- **"Listen from here" from the list** uses `Arrival.place` and does save Progress: the Listener plays.
- **No ADR:** the table is new and can be changed without touching published Books.

## Risks

- **Phones** may collapse the selection, or select badly across elements: the trial.
- **Screen readers:** without `role="button"` a Sentence may not be reachable by touch with VoiceOver. The trial says what is needed; it is not left to the review.
- **Speed:** a Chapter can have thousands of Sentences. Neither a selection nor an audio position may redraw more than the Sentences concerned, tested by counting renders.
- **Formatted text:** bold and line breaks split a Sentence into several text nodes; positions count code points in the plain text, not in the DOM.
- **An older app that is still open** keeps the tap until it is reloaded. Harmless.
