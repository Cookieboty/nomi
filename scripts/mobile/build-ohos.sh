#!/usr/bin/env bash
# Build HarmonyOS NEXT (.hap) using OpenHarmony Flutter SDK (openharmony-tpc/flutter_flutter).
# Automatically restores upstream Flutter 3.50 imports on exit.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
cd "$ROOT"

node scripts/mobile/sync-version.mjs
node scripts/mobile/prepare-ohos.mjs --apply
trap 'node "$ROOT/scripts/mobile/prepare-ohos.mjs" --restore' EXIT

if ! command -v flutter >/dev/null 2>&1; then
  echo "error: flutter (openharmony-tpc/flutter_flutter) not found in PATH" >&2
  exit 1
fi

cd apps/mobile
flutter pub get
flutter build hap --release "$@"
echo "OHOS HAP artifacts:"
find build/ohos ohos/entry/build/default/outputs/default -name '*.hap' -type f 2>/dev/null || true
