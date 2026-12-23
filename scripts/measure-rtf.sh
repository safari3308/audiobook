#!/usr/bin/env bash
# Measures the real-time factor (audio seconds produced per wall-clock second) of a service that speaks the
# Audiobook TTS API (docs/tts-api.md). It sends each
# sentence twice and counts the second round, after the warm-up. `audiobook tts check` checks a service;
# this script times it.
# Usage: TTS_TOKEN=... [TTS_URL=http://127.0.0.1:8000] [VOICE=<voice id>] [LANG_CODE=vi] scripts/measure-rtf.sh
set -euo pipefail
url="${TTS_URL:-http://127.0.0.1:8000}"
voice="${VOICE:-}"
lang="${LANG_CODE:-vi}"
: "${TTS_TOKEN:?set TTS_TOKEN to the service API token}"

if [ "$lang" = vi ]; then
  texts=(
    "Tôi đi học vào một buổi sáng mưa. Trời lạnh nhưng lòng tôi ấm áp."
    "Con đường làng quanh co dẫn ra bờ sông, nơi những chiếc thuyền nhỏ neo đậu từ sáng sớm. Bà tôi thường ngồi đó, nhìn dòng nước chảy và kể cho tôi nghe những câu chuyện cũ."
    "Hôm sau tôi gặp một con dế khác. Nó rất to, râu dài, và có vẻ không thích tôi chút nào. Tôi bước lùi lại một bước, rồi hai bước, tim đập thình thịch trong lồng ngực nhỏ bé của mình."
  )
else
  texts=(
    "I walked to school on a rainy morning. It was cold, but my heart was warm."
    "The village road wound down to the river, where small boats had been moored since dawn. My grandmother often sat there, watching the water and telling me old stories."
  )
fi

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
total_audio=0
total_wall=0
printf '%-6s %-8s %-9s %-7s\n' chars audio_s wall_s rtf
for round in 1 2; do          # round 1 includes warm-up; round 2 is the number to trust
  for t in "${texts[@]}"; do
    body="$(python3 -c 'import json,sys; print(json.dumps({"text":sys.argv[1],"lang":sys.argv[2],"voice":sys.argv[3]}))' "$t" "$lang" "$voice")"
    start=$(python3 -c 'import time; print(time.time())')
    hdr="$(curl -sS -m 300 -D - -o "$tmp/a.wav" -H "Authorization: Bearer $TTS_TOKEN" -H 'Content-Type: application/json' -d "$body" "$url/v1/audio/speech")"
    end=$(python3 -c 'import time; print(time.time())')
    code="$(printf '%s' "$hdr" | head -1 | awk '{print $2}')"
    [ "$code" = 200 ] || { echo "HTTP $code from service" >&2; exit 1; }
    wall=$(python3 -c "print($end-$start)")
    # Seconds of audio, from the byte rate and the size of the data: streamed WAVs do not state their length.
    audio="$(python3 -I -c 'import struct,sys; d=open(sys.argv[1],"rb").read(); r=struct.unpack_from("<I",d,d.index(b"fmt ")+16)[0]; print(round((len(d)-d.index(b"data")-8)/r,2))' "$tmp/a.wav")"
    printf '%-6s %-8s %-9.2f %-7.2f (round %s)\n' "${#t}" "$audio" "$wall" "$(python3 -c "print($audio/$wall)")" "$round"
    if [ "$round" = 2 ]; then
      total_audio=$(python3 -c "print($total_audio+$audio)")
      total_wall=$(python3 -c "print($total_wall+$wall)")
    fi
  done
done
python3 -c "print('RTF (round 2): %.2f audio-seconds per second; a 10 h book needs about %.1f h of synthesis' % ($total_audio/$total_wall, 10/($total_audio/$total_wall)))"
