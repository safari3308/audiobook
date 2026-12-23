#!/usr/bin/env bash
# Measures the real-time factor (audio seconds produced per wall-clock second) of a service that speaks the
# Audiobook TTS API (docs/tts-api.md). It sends each sentence twice and counts the second round, after the
# warm-up. `audiobook tts check` checks a service; this script times it.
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
    "Hôm sau có một người khách khác đến tiệm. Ông mặc áo dạ xám, nói rất nhanh và có vẻ không muốn chờ lâu. Ông nhìn đồng hồ treo tường một lần, rồi hai lần, ngón tay gõ đều đều lên mặt quầy kính."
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
    body="$(python3 -c 'import json,sys; b={"text":sys.argv[1],"lang":sys.argv[2],"speed":1}; b.update({"voice":sys.argv[3]} if sys.argv[3] else {}); print(json.dumps(b))' "$t" "$lang" "$voice")"
    start=$(python3 -c 'import time; print(time.time())')
    hdr="$(curl -sS -m 300 -D - -o "$tmp/a.wav" -H "Authorization: Bearer $TTS_TOKEN" -H 'Content-Type: application/json' -d "$body" "$url/v1/audio/speech")"
    end=$(python3 -c 'import time; print(time.time())')
    code="$(printf '%s' "$hdr" | head -1 | awk '{print $2}')"
    [ "$code" = 200 ] || { echo "HTTP $code from service" >&2; exit 1; }
    wall=$(python3 -c "print($end-$start)")
    # Seconds of audio, from the chunks of the WAV: a streamed one writes a placeholder as its data length.
    audio="$(python3 -I -c '
import struct, sys
d = open(sys.argv[1], "rb").read()
pos, rate = 12, 0
while pos + 8 <= len(d):
    name, size = d[pos:pos + 4], struct.unpack_from("<I", d, pos + 4)[0]
    if name == b"fmt ":
        rate = struct.unpack_from("<I", d, pos + 16)[0]
    if name == b"data" and rate:
        left = len(d) - pos - 8
        print(round((size if 0 < size <= left else left) / rate, 2))
        sys.exit()
    pos += 8 + size + size % 2
sys.exit("the answer is not a WAV with audio")
' "$tmp/a.wav")"
    printf '%-6s %-8s %-9.2f %-7.2f (round %s)\n' "${#t}" "$audio" "$wall" "$(python3 -c "print($audio/$wall)")" "$round"
    if [ "$round" = 2 ]; then
      total_audio=$(python3 -c "print($total_audio+$audio)")
      total_wall=$(python3 -c "print($total_wall+$wall)")
    fi
  done
done
python3 -c "print('RTF (round 2): %.2f audio-seconds per second; a 10 h book needs about %.1f h of synthesis' % ($total_audio/$total_wall, 10/($total_audio/$total_wall)))"
