#!/usr/bin/env bash
# macOS 透明实测：起应用 → 只截桌面角色窗口（带 alpha）+ 全屏截图 → 检查窗口四角 alpha=0。
# 用法：mac-transparency.sh <app 可执行文件> <输出目录>
set -u
BIN=$1; OUT=$2; mkdir -p "$OUT"
CTL=127.0.0.1:47812
HERE="$(cd "$(dirname "$0")" && pwd)"
REPO_ROOT="$(cd "$HERE/../../.." && pwd)"
# 新安装默认零内置角色且不显示桌面角色：放入仓库测试夹具 characters/test-dummy 并打开 showMascot，让透明角色窗口照常出现
UD="$HOME/Library/Application Support/Nomi"; mkdir -p "$UD"
if [ -d "$REPO_ROOT/characters/test-dummy" ]; then
  rm -rf "$UD/character-pack"
  cp -R "$REPO_ROOT/characters/test-dummy" "$UD/character-pack"
fi
printf '%s\n' '{"defaultView":"mascot","closeMain":"hide","showMascot":true}' > "$UD/startup.json"
NOMI_POC_CTL=$CTL "$BIN" > "$OUT/transparency-app.log" 2>&1 &
PID=$!
trap 'kill "$PID" 2>/dev/null || true' EXIT

ctl_ready=0
for _ in $(seq 1 60); do
  if ! kill -0 "$PID" 2>/dev/null; then
    echo "app exited before control port was ready"
    break
  fi
  if curl -fsS --max-time 2 "http://$CTL/ctl" >/dev/null 2>&1; then
    ctl_ready=1
    break
  fi
  sleep 1
done

wait_window() {
  local size=$1 max=$2 wid="" last_err="" err_file
  err_file=$(mktemp)
  for _ in $(seq 1 "$max"); do
    if ! kill -0 "$PID" 2>/dev/null; then
      break
    fi
    if wid=$(swift ci/mac-window.swift id "$PID" "$size" 2>"$err_file"); then
      rm -f "$err_file"
      printf '%s\n' "$wid"
      return 0
    fi
    last_err=$(cat "$err_file")
    sleep 1
  done
  [ -n "$last_err" ] && printf '%s\n' "$last_err" >> "$OUT/windows.txt"
  rm -f "$err_file"
  return 1
}

ok=1
if [ "$ctl_ready" != 1 ]; then
  echo "control port $CTL not ready within 60s"
  ok=0
fi

# 岛窗口尺寸见 internal/core/companion/island/geometry.go（胶囊宽 440 + 左右投影留白 14×2，高 = 上下 5 + 一行 54 + 底部留白 18）：无刘海 runner 上为 468x82
mascot_wid=""
island_wid=""
if [ "$ok" = 1 ]; then
  if mascot_wid=$(wait_window "330x355" 30); then
    :
  else
    echo "window 'mascot:330x355' not found"
    ok=0
  fi

  island_shown=0
  for _ in 1 2 3; do
    if curl -fsS --max-time 5 "http://$CTL/ctl?op=show-island" >/dev/null 2>&1; then
      island_shown=1
      break
    fi
    sleep 1
  done
  if [ "$island_shown" != 1 ]; then
    echo "failed to trigger show-island via $CTL"
    ok=0
  elif island_wid=$(wait_window "468x82" 20); then
    sleep 1
  else
    echo "window 'island:468x82' not found"
    ok=0
  fi
fi

screencapture -x "$OUT/mac-fullscreen.png" || echo "fullscreen capture failed"
for t in mascot:330x355 island:468x82; do
  n=${t%%:*}
  WID=""
  [ "$n" = "mascot" ] && WID=$mascot_wid
  [ "$n" = "island" ] && WID=$island_wid
  [ -n "$WID" ] || continue
  f="$OUT/mac-window-$n.png"
  screencapture -x -o -l"$WID" "$f" || { echo "capture $t failed"; ok=0; continue; }
  echo "== $t (window $WID)"; swift ci/mac-window.swift alpha "$f" | tee "$f.txt"; cat "$OUT/windows.txt" 2>/dev/null | sort -u | head -20
  # 四角（前 4 行）必须全透明
  if head -4 "$f.txt" | grep -qv 'alpha=0 '; then echo "NOT transparent: $t"; ok=0; fi
done
if [ $ok = 1 ]; then
  echo "mac transparency: PASS"
else
  echo "== transparency-app.log (tail) =="
  tail -n 60 "$OUT/transparency-app.log" 2>/dev/null || true
  echo "== windows.txt =="
  sort -u "$OUT/windows.txt" 2>/dev/null || true
  echo "mac transparency: FAIL"
  exit 1
fi
