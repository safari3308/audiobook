# Opening Studio from another computer

Studio runs on one Mac, which keeps the Books. Your other computers open it in a browser at a public address such as `https://bookstudio.example.com`. A Cloudflare tunnel carries the requests to the Mac, and Studio asks everyone to sign in ([ADR-0011](../docs/adr/0011-remote-studio-behind-sign-in.md)).

```text
browser  ──https──▶  Cloudflare  ──tunnel──▶  cloudflared  ──▶  Studio (127.0.0.1:9393)  ──▶  TTS Service
                                              └──────────────── the same Mac ─────────┘       (this Mac or
                                                                                               your network)
```

Replace `bookstudio.example.com`, `id.example.com`, `you` (your macOS user name) and the other example values with your own.

**What was tried.** Signing in, editing, narrating and publishing were tried with a stand-in identity provider and a stand-in proxy on one machine. The commands in this guide for Zitadel, `cloudflared`, `launchctl`, `pmset` and a second computer were **not** run; they follow the vendors' documentation, linked at each step.

**Before you start:** Studio works on this Mac (`audiobook`, see the [README](../README.md#build-and-first-run)), your domain is on Cloudflare, and you have a Zitadel instance.

Do the steps in this order. Sign-in is turned on before the public name exists, so Studio is never reachable without it.

## 1. The application at Zitadel

Studio needs its own application. Do not reuse the one of Hosting: a session of one does not work on the other.

1. In a project with the role `admin`, turn on **Assert roles on authentication**. The project of Hosting will do.
2. Create an application of type **Web** with **Code** flow (PKCE) and authentication method **Basic** (client secret).
3. Redirect URI: `https://bookstudio.example.com/auth/callback`.
4. In the token settings turn on **User roles inside ID token**. Without it nobody gets in, you included. If you will give an organization id in step 2, turn on **User Info inside ID Token** too.
5. Give your own user an authorization on the project with the role `admin`. Only an Admin gets into Studio.
6. Keep the client id and the client secret for the next step. Do not put the secret in a chat or in git.

Zitadel's documentation: [applications](https://zitadel.com/docs/guides/manage/console/applications-overview), [projects and roles](https://zitadel.com/docs/guides/manage/console/projects-overview).

## 2. Turn sign-in on in Studio

```bash
audiobook setup
```

Answer the first questions as before (Enter keeps a value), then `y` to **Open Studio from other computers?** and give:

| Question | Value |
| :-- | :-- |
| Public address of this Studio | `https://bookstudio.example.com` |
| OIDC issuer | `https://id.example.com` |
| Client id | from step 1 |
| Client secret | from step 1; what you type is not shown |
| Organization id | optional; your Zitadel organization id refuses accounts of other organizations |

Setup makes the session key itself and saves everything in `~/.audiobook/config.json`, which only you can read. Restart Studio. It prints:

```text
audiobook dev (studio) listening on 127.0.0.1:9393
sign-in is on: open Studio at https://bookstudio.example.com
```

From now on there is **one address**, the public one. `http://127.0.0.1:9393` on the Mac itself leads there too. Until step 3 is done, Studio cannot be opened.

If your provider cannot put roles in the token, start setup once with `AUDIOBOOK_ADMIN_EMAILS=you@example.com audiobook setup` and accept when it offers to save the value. It only counts for a token that has no role claim.

The settings can also come from the environment, which wins over the saved file: `AUDIOBOOK_PUBLIC_URL`, `AUDIOBOOK_OIDC_ISSUER`, `AUDIOBOOK_OIDC_CLIENT_ID`, `AUDIOBOOK_OIDC_CLIENT_SECRET`, `AUDIOBOOK_OIDC_ORG_ID`, `AUDIOBOOK_SESSION_KEY`, `AUDIOBOOK_ADMIN_EMAILS`. If some of them are set and others are missing, Studio does not start and names what is missing. It never starts open because sign-in is half set up. If you use these variables for Hosting in the same shell, start Studio from another one.

## 3. The tunnel

On the Mac that runs Studio ([Cloudflare: create a locally-managed tunnel](https://developers.cloudflare.com/cloudflare-one/networks/connectors/cloudflare-tunnel/do-more-with-tunnels/local-management/create-local-tunnel/), [configuration file](https://developers.cloudflare.com/cloudflare-one/networks/connectors/cloudflare-tunnel/do-more-with-tunnels/local-management/configuration-file/)):

```bash
brew install cloudflared
cloudflared tunnel login                  # opens a browser; choose your domain
cloudflared tunnel create bookstudio      # prints the tunnel id and the credentials file
cloudflared tunnel route dns bookstudio bookstudio.example.com
```

Write `~/.cloudflared/config.yml`:

```yaml
tunnel: <tunnel id>
credentials-file: /Users/you/.cloudflared/<tunnel id>.json
ingress:
  - hostname: bookstudio.example.com
    service: http://127.0.0.1:9393
  - service: http_status:404
```

Do **not** set `httpHostHeader` (in the dashboard: **HTTP Host Header**). Studio only answers requests that arrive with its public name.

If you prefer the Cloudflare dashboard, add a public hostname `bookstudio.example.com` with the service `http://127.0.0.1:9393` to a tunnel that runs **on this Mac**. A tunnel on your server cannot reach it.

Try it:

```bash
cloudflared tunnel run bookstudio
```

Open `https://bookstudio.example.com` on another computer and sign in. You may put Cloudflare Access in front as a second lock; Studio does not need it.

**Limit:** Cloudflare's free plan accepts 100 MB per request, a little less than Studio's import limit. Studio then says "This file is too large to send through this address". Import such a file from a smaller export, or turn sign-in off for that moment (below).

## 4. Start at login

Three programs have to run: the TTS Service (unless it runs on another computer, step 6), Studio and the tunnel. They start when you **log in**, not when the Mac boots. After a restart nothing answers until someone has logged in, and with FileVault only the person at the Mac can do that.

The commands below are from `man launchctl` and `man launchd.plist` and were not run for this guide.

Make the folder for the logs, which holds no secrets:

```bash
mkdir -p ~/Library/LaunchAgents ~/Library/Logs/audiobook
```

### Studio

`~/Library/LaunchAgents/com.example.audiobook.plist`:

```xml
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>com.example.audiobook</string>
  <key>ProgramArguments</key>
  <array>
    <string>/Users/you/.local/bin/audiobook</string>
  </array>
  <key>WorkingDirectory</key><string>/Users/you</string>
  <key>EnvironmentVariables</key>
  <dict>
    <key>PATH</key><string>/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin</string>
  </dict>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
  <key>StandardOutPath</key><string>/Users/you/Library/Logs/audiobook/studio.log</string>
  <key>StandardErrorPath</key><string>/Users/you/Library/Logs/audiobook/studio.log</string>
</dict>
</plist>
```

`PATH` matters: a program started this way does not see the folders your terminal sees, and Studio needs `ffmpeg`. `which ffmpeg` shows where yours is.

### TTS Service on the same Mac

The same file with its own `Label` (`com.example.tts`), log file, and the command that starts your service. For [VieNeu-TTS](../README.md#vietnamese-and-english-vieneu-tts):

```xml
  <key>ProgramArguments</key>
  <array>
    <string>/opt/homebrew/bin/uv</string>
    <string>run</string>
    <string>python</string>
    <string>-m</string>
    <string>apps.openai_speech</string>
  </array>
  <key>WorkingDirectory</key><string>/Users/you/VieNeu-TTS</string>
```

`which uv` shows where `uv` is. Ollama's app has its own **Launch at login** setting and needs no file.

### Load them

```bash
launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/com.example.audiobook.plist
launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/com.example.tts.plist
```

To restart Studio, for example after `audiobook setup` or `make install`:

```bash
launchctl kickstart -k gui/$(id -u)/com.example.audiobook
```

To stop it and not start it again until the next login:

```bash
launchctl bootout gui/$(id -u)/com.example.audiobook
```

Delete the file to keep it from starting at login.

### The tunnel

`cloudflared` installs its own login item ([Cloudflare: run as a service on macOS](https://developers.cloudflare.com/cloudflare-one/networks/connectors/cloudflare-tunnel/do-more-with-tunnels/local-management/as-a-service/macos/)). Run it **without** `sudo`, so that it uses `~/.cloudflared/config.yml`:

```bash
cloudflared service install
```

## 5. Keep the Mac awake while it is on power

A sleeping Mac answers nobody, and narration stops. In **System Settings**, on a laptop, open **Battery**, then **Options**, and turn on **Prevent automatic sleeping on power adapter when the display is off**; on a desktop Mac the switch is under **Energy** ([Apple: set sleep and wake settings](https://support.apple.com/guide/mac-help/set-sleep-and-wake-settings-mchle41a6ccd/mac)).

In a terminal, `-c` means "on power only" (`man pmset`; not run for this guide):

```bash
pmset -g custom          # note the current values first
sudo pmset -c sleep 0    # never sleep while on power; the display may still turn off
```

Put your old value back with `sudo pmset -c sleep <minutes>`. A MacBook with its lid closed sleeps anyway, unless it is used with an external display.

## 6. The TTS Service on a second computer with a GPU

Studio can use a TTS Service on another computer of your home network. The TTS Service is **never** opened to the internet: do not add it to the tunnel and do not forward a port on your router.

On the second computer, install the service as in the [README](../README.md#get-a-tts-service), and let it listen on the network with a token. For VieNeu-TTS, which reads `HOST`, `PORT` and `VIENEU_API_KEY` ([source](https://github.com/pnnbao97/VieNeu-TTS/blob/main/apps/openai_speech.py)):

```bash
HOST=0.0.0.0 VIENEU_API_KEY='a long random value' uv run python -m apps.openai_speech
```

Allow port 8000 in that computer's firewall for your home network only, and give it a fixed address in the router. Then, on the Mac:

```bash
audiobook setup          # TTS service address: http://192.168.1.20:8000 ; token: the value above
audiobook tts check      # with the openai API, add: --voice "<code>" --lang vi
```

Restart Studio. Two things to know:

- The connection is plain `http`, so **the token and the text of your Books cross your home network unencrypted**. Do this only on a network you trust.
- A **custom voice** must be installed on **both** computers under the same code if you want to switch between them.

Studio uses one TTS Service at a time. To go back to the Mac's own, run `audiobook setup` again.

## Signing in and out

- A session lasts 7 days, is renewed while you use Studio, and ends 30 days after signing in at the latest.
- If it ends while you are typing, the text stays on the page. Choose **Sign in again**; it opens a new tab, and saving goes on by itself. Narration and Publish never needed the session.
- **Sign out** ends the Studio session of that browser. It does not sign you out of Zitadel, so on a shared computer sign out there too.
- **Sign everyone out** (lost laptop, or a role you took away): run `audiobook setup`, answer `y` at **Sign everyone out?**, restart Studio. Taking a role away at Zitadel alone works until the session ends.

## Turning it off

When Zitadel or your internet connection is down, Studio cannot be opened, not even on the Mac. Run `audiobook setup`, answer `n` to **Open Studio from other computers?** and restart. Studio is then at `http://127.0.0.1:9393` again, for this Mac only, and refuses everything the tunnel sends. To stop publishing the address altogether, also stop the tunnel: `launchctl bootout gui/$(id -u)/com.cloudflare.cloudflared`.

## If something does not work

| What you see | Look at |
| :-- | :-- |
| "Studio only answers at its public address." | The tunnel sends another host name; remove `httpHostHeader`. Or the address in setup differs from the one in the browser |
| "Studio does not answer requests that come through a proxy or a tunnel." or "Studio only answers to a loopback address…" | Sign-in is off: run `audiobook setup`, or remove the public hostname |
| "This account has no access to Studio." | The `admin` role, **User roles inside ID token** and **Assert roles on authentication** (step 1) |
| Zitadel complains about the redirect URI | It must be exactly the public address plus `/auth/callback` |
| Studio does not start and lists missing settings | Run `audiobook setup`, or unset left-over `AUDIOBOOK_OIDC_*` variables |
| Cloudflare error 502 | Studio is not running: `~/Library/Logs/audiobook/studio.log` |
| Narration fails right after a login | `ffmpeg` is not on the `PATH` in the plist, or the TTS Service is not running |
