# Spec 027: Pair a Studio with Hosting

Studio and Hosting. Follows ADR-0010. Needs spec 026 for the settings file. Hosting must be updated before Studio.

## Why

Publishing needs one long secret copied by hand into the settings of both sides. It never expires, all Studios share it, and changing it means editing the server's `.env` and restarting. An Admin already signs in to Hosting, so Hosting can hand out a token itself.

## Behaviour

### A. The steps

1. An Admin opens **Admin** on Hosting and presses **Connect a Studio**. Hosting shows a **Pairing Code** such as `ABCD-EFGH` with the time left and a Copy button.
2. In Studio, the Publish drawer has a **Connect to Hosting** form: Hosting address, code, and the name of this computer (its host name, editable).
3. Studio sends the code to Hosting and gets its own **Studio Token**, saves it with the address in `config.json`, and shows the Hosting it is connected to. Publish works at once, without a restart.

### B. The code

- 8 characters from an alphabet without look-alikes (no `0 O 1 I L`), from a secure random source. Case, spaces and the dash do not matter when it is entered.
- It works for 5 minutes and once. Only one code exists at a time; a new one replaces the old one. The fifth wrong try cancels it.
- It is kept in Hosting's memory only, so a restart cancels it.
- A wrong, used, expired or missing code gives the same answer: "This code is not valid. Create a new one on Hosting." The answer does not say which.
- Anyone who can reach Hosting can cancel a code by trying five wrong ones. The Admin then sees "Cancelled after wrong tries" and creates another; nothing else is lost.

### C. The Studio Token

- At least 256 random bits. Hosting sends it once, in the answer to the code, and keeps only its SHA-256 digest in `app.db`.
- It lasts 90 days from its last use. Each accepted publish request extends it; the time is written at most once an hour. A running Publish therefore never expires halfway.
- It allows what the shared token allows today: publish, replace, list and unpublish every Book. It opens no Listener or Admin route.
- A revoked token is refused from the next request, also during a Publish. The Publish then fails with the reason, and the Book on Hosting stays as it was.

### D. The Admin page on Hosting

- Only an Admin sees the link, and the server refuses everyone else. It works on a phone.
- It holds **Connect a Studio** and the list of connected Studios: name, connected on and by whom, last used, expires on, and **Revoke** with a confirmation. An expired one is marked and can be removed.
- When `AUDIOBOOK_PUBLISH_TOKEN` is set, a line says that a shared token is also accepted and how to switch it off. Its value is never shown.
- An empty list explains the steps in A.

### E. The Publish drawer in Studio

| State | Shown |
| :-- | :-- |
| Not connected | the form |
| Connected | the Hosting's host name, Publish, and **Disconnect** in the menu |
| Expired or revoked | "Connect again" with the form, address filled in |
| Settings from the environment | as today, with a line that the environment is used; no form |
| Hosting without pairing | "This Hosting is too old to connect. Update it first." |

- **Disconnect** revokes the token on Hosting and removes it from `config.json`. When Hosting does not answer, it is still removed here, and Studio says to revoke it on the Admin page.
- Connecting again replaces the saved token, and revokes the old one when it belongs to the same Hosting and still works.
- Connecting and disconnecting are refused while a Publish runs.
- A Hosting that is unreachable is reported as that, never as "Connect again".

### F. The shared token

- `AUDIOBOOK_PUBLISH_TOKEN` keeps working on both sides, so an update interrupts nothing. After pairing, the author removes it from Hosting's `.env` and restarts, which switches it off.
- In Studio the environment comes before the saved settings (spec 026 E). A saved Studio Token is sent only to the address it was paired with.

## Server

- **Hosting:** Admin routes to create and see the state of a code, list Studios and revoke one, behind the existing Admin check with its same-origin rule. One public route exchanges a code for a token: small body limit, constant-time comparison, `no-store`. One publish route lets a Studio revoke its own token.
- The publish routes exist whenever Hosting has a Library, and accept the shared token or a Studio Token. Without either they answer 401.
- With sign-in not set up, no code can be created. The development flag on loopback counts as Admin, as today.
- **Studio:** routes to connect and disconnect. They refuse cross-site requests and host names that are not loopback, because a web page must not be able to connect Studio to another Hosting. The address follows the present rule: `https`, or `http` for loopback only. Redirects are not followed.
- Studio never returns the token or the code. The Console (spec 022) reports connected, disconnected and "connection refused", and its secret filter knows a new token at once.

## Out of scope

Rights per Book or per Studio, approval of a request sent by Studio, the TTS service's token, the list of Listeners and other Admin work, a second Hosting, sending email.

## Acceptance

- The whole path works from the Admin page to a published Book, with a real Hosting and Studio on one machine, on filesystem and on S3 storage.
- Code tests with a set clock: 4:59 and 5:01, used twice, two tries at the same moment (one wins), replaced, five wrong tries, restart. All failures give the same answer.
- Token tests: day 89 extends, day 91 is refused, revoked during a Publish, and a Publish that crosses the 90 days finishes. The database holds no token.
- A Basic Listener, a signed-out visitor, a cross-site request and a Studio Token are each refused on every Admin route.
- Secret test: the token and the code are not in logs, the Console, Studio's API answers, addresses or error texts.
- Old Studio with new Hosting, and new Studio with old Hosting, both publish with the shared token.
- The Admin page and the form work by keyboard and at 360 px (Hosting); English and Vietnamese strings with none missing.
