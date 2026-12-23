# ADR-0011: Studio May Be Reached from Outside, Behind Its Own Sign-In

- **Status:** Accepted
- **Date:** 2026-12-23

## Context

**Studio** was built for one person on one machine, bound to loopback, without sign-in. The author now wants to use it from another computer, and owns a second one with a GPU. Copying **Books** between two Studios makes them drift apart. A tunnel on the same machine connects from loopback, so the loopback rule alone no longer says who is asking.

## Decision

The Books stay in one place, and the author's other computers open that Studio in a browser. Studio can be given a public address behind a proxy that ends TLS. It then requires sign-in through the same identity provider as **Hosting**, for an **Admin** only, on every route and also from the machine itself. A half-finished setup stops the start. Without a public address Studio refuses everything that does not come from its own page on loopback.

A second computer can run the TTS service alone. Books can be moved by file (spec 030), not synchronized.

Alternatives rejected:

- **Cloudflare Access in front, no sign-in in Studio:** almost no work, but one wrong setting outside the app opens everything. It can still be used in addition.
- **No sign-in for requests from the same machine:** the tunnel's requests come from the same machine.
- **Two Studios with sync:** two edited versions of one Book cannot be merged without losing work, and the sync would be larger than the feature it serves.
- **A shared password:** a second kind of account beside the identity provider, with its own reset and guessing problems.

## Consequences

- `internal/auth` serves both modes; Studio has its own client and session key.
- When sign-in is on and the identity provider or the internet is away, Studio cannot be opened, not even locally. Turning it off in `audiobook setup` is the way out.
- A role taken away ends with the session, at most 30 days later.
- The computer that holds the Books must be awake to be reached.
