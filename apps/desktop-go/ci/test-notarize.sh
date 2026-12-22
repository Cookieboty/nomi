#!/usr/bin/env bash
# 模拟 Apple 返回值，验证拒绝、超时、贴票或 Gatekeeper 失败都会阻止发布。
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
script="$here/../packaging/mac/notarize.sh"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export PATH="$work:$PATH" MAC_NOTARY_PROFILE=test MAC_KEYCHAIN="$work/test.keychain-db"
export TRACE="$work/events"
mkdir "$work/Nomi.app"
touch "$work/Nomi Installer.dmg"

cat > "$work/xcrun" <<'SH'
#!/usr/bin/env bash
set -eu
echo "$1 $2 $3" >> "$TRACE"
case "$1 $2" in
  'notarytool submit') test -f "$3"; echo '{"id":"test-id"}' ;;
  'notarytool wait')
    test "$3" = test-id
    test "$SCENARIO" != timeout
    printf '{"status":"%s"}\n' "$SCENARIO" ;;
  'notarytool log') test "$3" = test-id ;;
  'stapler staple'|'stapler validate') test "$2" != "${FAIL_AT:-}" ;;
  *) exit 2 ;;
esac
SH
cat > "$work/spctl" <<'SH'
#!/usr/bin/env bash
echo "spctl $*" >> "$TRACE"
echo "origin=Developer ID Application: Private Name (5MGG282G34)" >&2
echo "source=Notarized Developer ID" >&2
test "${FAIL_AT:-}" != gatekeeper
SH
cat > "$work/codesign" <<'SH'
#!/usr/bin/env bash
echo "codesign $*" >> "$TRACE"
exit 0
SH
chmod +x "$work/xcrun" "$work/spctl" "$work/codesign"

export SCENARIO=Accepted
app_out=$(bash "$script" "$work/Nomi.app" 2>&1)
printf '%s\n' "$app_out"
! printf '%s\n' "$app_out" | grep -q 'Private Name'
printf '%s\n' "$app_out" | grep -Fq 'origin=Developer ID Application: <redacted> (5MGG282G34)'
grep -q 'notarytool submit .*\.zip$' "$TRACE"
grep -Fxq "stapler staple $work/Nomi.app" "$TRACE"
grep -Fxq "codesign --verify --deep --strict --verbose=2 $work/Nomi.app" "$TRACE"
grep -q 'spctl .*--type execute ' "$TRACE"
dmg="$work/Nomi Installer.dmg"
: > "$TRACE"
dmg_out=$(bash "$script" "$dmg" 2>&1)
printf '%s\n' "$dmg_out"
! printf '%s\n' "$dmg_out" | grep -q 'Private Name'
printf '%s\n' "$dmg_out" | grep -Fq 'origin=Developer ID Application: <redacted> (5MGG282G34)'
grep -Fxq "notarytool submit $dmg" "$TRACE"
grep -Fxq "stapler validate $dmg" "$TRACE"
grep -Fxq "codesign --verify --strict --verbose=2 $dmg" "$TRACE"
if grep -q 'codesign .*--deep' "$TRACE"; then exit 1; fi
grep -q 'spctl .*--type open ' "$TRACE"

for status in Invalid 'In Progress' timeout; do
  : > "$TRACE"
  if SCENARIO="$status" bash "$script" "$dmg" > "$work/output" 2>&1; then exit 1; fi
  grep -Fxq 'notarytool log test-id' "$TRACE"
  if grep -q '^stapler' "$TRACE"; then exit 1; fi
done
for step in staple validate gatekeeper; do
  if FAIL_AT="$step" bash "$script" "$dmg" > "$work/output" 2>&1; then exit 1; fi
done
echo "Notarization checks passed"
