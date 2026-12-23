# Spec 028: Studio Checks Who Is Asking

Studio only. Built before specs 026, 027 and 029, which rely on it.

## Why

Studio has no sign-in and trusts that only the author can reach `127.0.0.1`. Two things break that:

- A web page open in the author's browser can send requests to the running Studio, or reach it through DNS rebinding.
- A tunnel or proxy on the same machine connects from `127.0.0.1` too. Someone who points a public name at Studio opens it to everyone.

## Behaviour

Studio refuses a request with 403 and changes nothing when one of these is true:

1. **Host:** the name in the address is not a loopback name or address.
2. **Another site:** the browser says the request comes from another site or port (`Sec-Fetch-Site` is neither `same-origin` nor `none`). Without that header, or with `none`, `Origin` decides when it is present: it must be the requested host, or loopback when the requested host is loopback too.
3. **Forwarded:** the request carries a header that a proxy adds (`Forwarded`, `X-Forwarded-For`, `Cf-Connecting-Ip`).

- Rules 1 and 3 hold for everything except `/healthz`. Rule 2 holds for `/api/`, for reading as well as changing, so a link to Studio on another page still opens it.
- No page may show Studio in a frame: every Studio response forbids it. A click in a framed Studio would be a request of Studio's own page.
- A program without a browser, such as `curl` on the same machine, keeps working.
- The answer says why in one sentence and names spec 029's setting once that exists. A refusal is printed at most once a minute per reason, and never with the address's query.
- With `AUDIOBOOK_ALLOW_INSECURE_LAN=true`, rule 1 also accepts an IP address, a name without a dot, and a name ending in `.local`. A public name is still refused. Rules 2 and 3 stay.
- The development server (`pnpm dev`) keeps working.
- Hosting is unchanged.

The check wraps the whole Studio handler, so a new route cannot miss it.

## Out of scope

Sign-in (spec 029), limiting the number of requests.

## Acceptance

- A test runs every registered Studio route against each rule, and fails when a route is added outside the check.
- Loopback names and addresses with and without a port, IPv6, upper case and a trailing dot are each tested.
- In a real browser: Studio works, import, live events, audio and the EPUB download included; a page on another port cannot read or change anything.
- In a real browser: a page on another port cannot show Studio in a frame, and a plain link to Studio still opens it.
- With a real tunnel and a public name, everything but `/healthz` answers 403, also when the tunnel rewrites the host name to `localhost`.
