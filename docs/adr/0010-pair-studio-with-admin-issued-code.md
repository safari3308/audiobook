# ADR-0010: A Studio Gets Its Token with a Code Issued by an Admin

- **Status:** Accepted
- **Date:** 2026-12-23

## Context

**Publish** is protected by one shared secret that is copied by hand into both sides, never expires and cannot be revoked for one **Studio**. **Hosting** already knows who an **Admin** is. The Studio has no sign-in and often runs without a public address, so an identity provider cannot send a browser back to it easily.

## Decision

An Admin creates a short code on Hosting and enters it in the Studio. The Studio exchanges it for its own token, which lasts 90 days from its last use and can be revoked alone. The code is short enough to type, so it lives 5 minutes, works once and is cancelled after five wrong tries. Hosting keeps a digest of the token, not the token.

Alternatives rejected:

- **The Studio asks and an Admin approves:** the request comes from someone who is not signed in, so anyone could fill the list or get an Admin to approve the wrong machine. It also adds a step.
- **Sign-in with the identity provider from the Studio (device flow):** no code to copy, but it ties Studio to the provider's settings and needs another registered client.
- **Only the shared secret:** nothing to build, but none of the problems above go away.

## Consequences

- Constitution V says no API returns a token. The answer to a valid code is the one exception, and the token is sent only once.
- Hosting has a public route that hands out tokens. Its limits are security rules and need tests.
- Losing Hosting's database disconnects every Studio; they are paired again.
- Removing the Admin role from a person does not revoke the Studios they connected. An Admin does that in the list.
- The shared secret stays valid while it is set, so existing installations keep working.
