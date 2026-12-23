# Spec 029: Studio from Another Computer

Studio only. Follows ADR-0011. Needs specs 026 (settings file), 027 (Pairing) and 028 (request check).

## Why

The author wants to open Studio from another computer through a public name, such as `https://bookstudio.example.com`, with a Cloudflare tunnel in front. Studio has no sign-in, so today this is refused (spec 028).

## Behaviour

### A. Turning it on

- `audiobook setup` asks one more question: "Open Studio from other computers? (no)". On yes it asks for the public address (`https`), the OIDC issuer, client id and client secret, and optionally the organization id. The secret is not shown while typing.
- The session key is made by the app. Setup can make a new one ("Sign everyone out").
- The settings are saved in `config.json`. The environment comes first, with the names Hosting uses (`AUDIOBOOK_PUBLIC_URL`, `AUDIOBOOK_OIDC_*`, `AUDIOBOOK_SESSION_KEY`).
- Any of these settings without the others stops the start with the name of what is missing. Studio never starts open because sign-in is incomplete.
- Studio still listens on loopback only. Together with a non-loopback address or `AUDIOBOOK_ALLOW_INSECURE_LAN=true` it refuses to start.

### B. Who gets in

- Only an **Admin**, from the same role claim or email list as on Hosting (spec 007). Anyone else who signs in is told that they have no access.
- Studio is its own application at the identity provider and has its own session key. Being signed in to Hosting does not sign in to Studio.

### C. What changes when it is on

- There is one address, the public one. `http://127.0.0.1:9393` also asks for sign-in: it leads to the public address, and its API answers 403. Requests from the tunnel and from the machine itself look alike, so there is no exception.
- Everything needs a session except `/healthz`, the sign-in routes and the files of the web app. The rule is "refuse unless listed", so a new route is protected without anyone thinking of it.
- Spec 028's rules hold with the public name in place of loopback. Proxy headers are accepted then, but nothing is decided by them.
- The live event stream ends when its session ends; the page then asks to sign in.

### D. The session

- As on Hosting: 7 days, renewed while used, at most 30 days after sign-in. **Sign out** is in the Studio header.
- A role taken away at the identity provider works until the session ends, at most 30 days. "Sign everyone out" in setup ends it at once after a restart.
- When a session ends while the author is typing, the text stays on the page. A notice offers **Sign in again**, which opens a new tab, and saving goes on by itself afterwards. Nothing typed is lost.
- Narration and Publish go on without a session.

### E. Pairing

Spec 027's connect and disconnect routes work through the public address for a signed-in Admin. Its rule "host names that are not loopback" becomes the rule of C.

### F. Limits of the way in

- Cloudflare's free plan accepts 100 MB per request, slightly less than Studio's import limit. A refused upload is shown as "This file is too large to send through this address", not as a failed import.
- Studio stays a desktop app, 1024 px and wider.
- The TTS service is never opened to the internet. Studio reaches it on the same machine or the home network.

### G. Guide

`deploy/STUDIO-REMOTE.md` covers: the application at Zitadel, the public name in the tunnel, starting Studio, the TTS service and the tunnel at login on macOS, keeping the Mac awake while it is on power, and running the TTS service on a second computer with a GPU, with its address set through `audiobook setup`. It says that the token crosses the home network unencrypted, and that a custom voice must be installed on both computers.

## Out of scope

More than one author, rights below Admin, a phone layout, signing in for the TTS service, a switch between two TTS services in Studio, sync between computers (spec 030 moves Books by file).

## Acceptance

- A test walks every registered route without a session and gets 401 or 403 for all but the listed ones. It fails for a route added later without protection.
- Each setting missing on its own stops the start, from the file and from the environment.
- A Basic Listener, an outside account, a session of Hosting, an expired session and one from before "Sign everyone out" are each refused.
- An expired session while typing: the text is saved after signing in again, and no other text is lost.
- Through a real tunnel: sign in, import, edit, narrate with live events for more than 10 minutes, listen with seeking, publish, sign out.
- No secret in output, API answers or the Console.
- With sign-in off, Studio behaves as after spec 028.
