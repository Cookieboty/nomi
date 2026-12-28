#!/usr/bin/env bash
# Linux 安装包验证（在 xvfb 会话里跑）：deb 安装/卸载、AppImage 启动、桌面角色窗口出现。
# 用法：verify-linux.sh <deb> <AppImage> <输出目录>
set -u
DEB=$(readlink -f "$1"); AI=$(readlink -f "$2"); OUT=$3; mkdir -p "$OUT"; OUT=$(readlink -f "$OUT"); R="$OUT/report.md"; ok=1
HERE="$(cd "$(dirname "$0")" && pwd)"
REPO_ROOT="$(cd "$HERE/../../.." && pwd)"
sz() { stat -c%s "$1"; }
echo "### linux: $(basename "$DEB") ($(sz "$DEB") bytes), $(basename "$AI") ($(sz "$AI") bytes)" >> "$R"
mascot() { # $1=label $2=pid —— xvfb 里只有本应用：轮询找 ~330x355 的可见顶层窗口并截图
  local label=$1 pid=$2 max_wait=${WAIT:-60} elapsed=0 found="" snap=""
  while [ "$elapsed" -le "$max_wait" ]; do
    snap=""
    for w in $(xdotool search --onlyvisible --name ".*" 2>/dev/null); do
      eval "$(xdotool getwindowgeometry --shell "$w")"
      snap="${snap}${label} win ${w} ${WIDTH}x${HEIGHT}+${X}+${Y}"$'\n'
      if [ "$WIDTH" -ge 320 ] && [ "$WIDTH" -le 340 ] && [ "$HEIGHT" -ge 345 ] && [ "$HEIGHT" -le 365 ]; then found=$w; fi
    done
    if [ -n "$found" ]; then
      sleep 2
      break
    fi
    if ! kill -0 "$pid" 2>/dev/null; then
      break
    fi
    sleep 2
    elapsed=$((elapsed + 2))
  done
  import -window root "$OUT/linux-$label-fullscreen.png" 2>/dev/null
  if [ -n "$found" ]; then
    [ -n "$snap" ] && printf '%s' "$snap" >> "$OUT/windows.txt"
    import -window "$found" "$OUT/linux-$label-mascot.png" 2>/dev/null
    echo "- $label：桌面角色窗口 $found 已显示（linux-$label-mascot.png）" >> "$R"
  else
    [ -n "$snap" ] && printf '%s' "$snap" >> "$OUT/windows.txt"
    echo "- $label：未找到桌面角色窗口（见 windows.txt）" >> "$R"; ok=0
  fi
}
# CI 里启动应用前关掉自动检查更新：否则每次验收都会读 Release 的 latest-go.json，算进下载量（deb 与 AppImage 共用 ~/.config/Nomi）
mkdir -p "$HOME/.config/Nomi" && echo '{"version":1,"autoCheck":false}' > "$HOME/.config/Nomi/update-settings.json"
# 新装默认零内置角色且不显示桌面角色：放入仓库测试夹具 characters/test-dummy 并打开 showMascot，验收角色窗口（透明窗口）能正常出来
if [ -d "$REPO_ROOT/characters/test-dummy" ]; then
  rm -rf "$HOME/.config/Nomi/character-pack"
  cp -R "$REPO_ROOT/characters/test-dummy" "$HOME/.config/Nomi/character-pack"
fi
# 新装默认不显示桌面角色：这里打开它，验收的是角色窗口能正常出来
printf '%s\n' '{"defaultView":"mascot","closeMain":"hide","showMascot":true}' > "$HOME/.config/Nomi/startup.json"
# deb
{ echo '```'; dpkg-deb -I "$DEB" | grep -E 'Package|Version|Depends|Installed-Size'; echo '```'; } >> "$R"
sudo apt-get install -y "$(readlink -f "$DEB")" > "$OUT/apt-install.log" 2>&1 || { echo "- deb 安装失败" >> "$R"; ok=0; }
{ echo '```'; dpkg -L nomi | grep -v '/resources/' ; echo "xdg-mime x-scheme-handler/nomi → $(xdg-mime query default x-scheme-handler/nomi)"; du -sh /opt/Nomi; echo '```'; } >> "$R" 2>&1
if grep -q 'x-scheme-handler/nomi' /usr/share/applications/mimeinfo.cache 2>/dev/null; then
  echo "- nomi:// 已注册（mimeinfo.cache）" >> "$R"
else echo "- FAIL nomi:// 未进 mimeinfo.cache" >> "$R"; ok=0; fi
nomi > "$OUT/deb-app.log" 2>&1 & P=$!; mascot deb $P; kill $P 2>/dev/null || true; sleep 2
# 卸载：命令、程序文件移除、用户数据保留逐项判定（任何一项失败都记 FAIL）；数据保留用卸载前放的标记文件验证
mkdir -p "$HOME/.config/Nomi" && echo keep > "$HOME/.config/Nomi/.verify-keep"
if sudo apt-get remove -y nomi > "$OUT/apt-remove.log" 2>&1; then echo "- deb 卸载命令成功" >> "$R"
else echo "- FAIL deb 卸载命令失败（apt-remove.log）" >> "$R"; ok=0; fi
if [ ! -e /opt/Nomi/nomi ]; then echo "- deb 卸载：/opt/Nomi/nomi 已删" >> "$R"
else echo "- FAIL deb 卸载后 /opt/Nomi/nomi 仍在" >> "$R"; ok=0; fi
if [ -f "$HOME/.config/Nomi/.verify-keep" ]; then echo "- deb 卸载：用户数据 ~/.config/Nomi 保留" >> "$R"
else echo "- FAIL deb 卸载删掉了用户数据 ~/.config/Nomi" >> "$R"; ok=0; fi
rm -f "$HOME/.config/Nomi/.verify-keep"
# AppImage
chmod +x "$AI"
APPIMAGE_EXTRACT_AND_RUN=1 "$AI" > "$OUT/appimage-app.log" 2>&1 & P=$!; mascot appimage $P; kill $P 2>/dev/null || true; sleep 2
[ $ok = 1 ] && echo "**linux verify: PASS**" >> "$R" || echo "**linux verify: FAIL**" >> "$R"
cat "$R"; [ $ok = 1 ]
