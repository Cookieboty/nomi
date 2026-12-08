#!/usr/bin/env bash
# Write the scene's .riv without `rive login`: run the live-link server headless and keep the build it pushes.
# The scene has no scripts, so the unsigned build is what the runtime loads. usage: export-riv.sh <out.riv>
#
# Rive CLI 1.10 and newer omit LinearAnimation names from the .riv (full.squat and the
# other authored clips). 1.9.2 still writes them, and packages/avatar-runtime/tests/rive.test.ts
# requires those literal names. Export with that CLI.
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
proj="$(cd "$here/../.." && pwd)"
out="$(cd "$(dirname "$1")" && pwd)/$(basename "$1")"
pin="${HOME}/.rive/versions/1.9.2/rive"
if [[ ! -x "$pin" ]]; then
  prev="$(rive --version | awk '{print $NF}')"
  rive switch 1.9.2
  if [[ "$prev" != "1.9.2" ]]; then
    rive switch "$prev" || true
  fi
fi
if [[ ! -x "$pin" ]]; then
  echo "export-riv.sh needs Rive CLI 1.9.2 at $pin" >&2
  exit 1
fi
(cd "$proj" && exec "$pin" . --headless-serve >/dev/null 2>&1) &
pid=$!
trap 'kill $pid 2>/dev/null || true' EXIT
uv run -q --with websockets python "$here/livelink_riv.py" "$out"
python3 - "$out" <<'PY'
import sys
riv = open(sys.argv[1], 'rb').read()
need = ('full.squat', 'full.step', 'full.walk', 'full.run')
missing = [n for n in need if n.encode() not in riv]
if missing:
    sys.exit('exported riv is missing animation names: ' + ', '.join(missing))
print('animation names present: ' + ' '.join(need))
PY
