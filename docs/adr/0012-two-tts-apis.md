# ADR-0012: Studio Speaks Its Own TTS API First and the OpenAI One as Well

- **Status:** Accepted
- **Date:** 2026-12-23

## Context

The **Studio** was written for one private **TTS Service**. The repository will be public without that service, so other people need another way to narrate. Many self-hosted TTS projects offer the speech route of the OpenAI API. That API has no field for the language and no list of voices, and servers fill these gaps in different ways.

## Decision

The Studio supports two APIs and uses one at a time, chosen in the settings. Its own, the **Audiobook TTS API**, stays the default. It is documented so that anyone can implement it. The OpenAI-compatible API is an addition: the author adds the voices by hand, and only what the servers have in common is used.

Alternatives rejected:

- **Only the OpenAI API, with optional extras:** one code path, but the language and the details of a voice would become extensions that hardly any server has, and the author's service would have to change.
- **Only documenting our own API:** simple, but nobody could narrate without first writing a service.
- **Reading voice lists from OpenAI-compatible servers:** it saves typing, but the path and the form differ between servers, and most lists do not say which language a voice speaks.
- **Detecting the API:** both use the same path, so a wrong guess can go unnoticed.

## Consequences

- The Audiobook TTS API is a public contract. Changes must be additions that old services may ignore.
- Two clients need tests, and a new narration feature has to say what it does with the OpenAI-compatible API.
- Voices without a language list are the author's responsibility: a wrong language gives bad audio, not an error.
- Cached passages of the second API depend on the server, the model and the voice. Those of the first keep their old key, so existing Books need no new narration.
