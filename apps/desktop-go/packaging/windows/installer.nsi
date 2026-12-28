; Nomi Windows 安装器（Go + Wails 版）。语义对齐 electron-builder 的 oneClick NSIS（electron-builder.yml：nsis 默认值）：
; - 按用户安装（无 UAC），目录 %LOCALAPPDATA%\Programs\@nomi-aielectron（同 2.0.4），单页现代品牌卡片，装完自动启动；
; - 卸载项 HKCU\...\Uninstall\APP_GUID（不带花括号，同 2.0.4；GUID = uuidv5(appId, electron-builder 命名空间)，与 2.0.4 同一项 → 覆盖升级）；
; - 桌面 + 开始菜单快捷方式 Nomi.lnk；nomi:// 协议（2.0.4 安装器实际未注册，Go 版补上，见 D-B11-4）；卸载不删用户数据；
; - 发现旧安装（含 Electron 2.0.4）先静默跑旧卸载器（与 electron-builder 升级时一致，/KEEP_APP_DATA --updated）。
; - 界面采用现代暖白卡片（Win11 DWM 圆角 + 暖白融合标题栏 + 960x256 品牌头图 + 14px 高对比度陶土橙实时进度条 + 实时消息泵）；
;   命令行 /S 仍保留全静默模式（跳过所有 UI 构建与完成停留，供企业批量部署与 CI verify-win.ps1 使用）。
; 由 package.sh 调用：makensis -INPUTCHARSET UTF8 -DVERSION=… -DSTAGE=… -DOUTFILE=… installer.nsi
Unicode true
ManifestDPIAware true
XPStyle on
RequestExecutionLevel user
SetCompressor /SOLID lzma

!define APP_ID "com.cookieboty.nomi"
!define APP_GUID "b397f92d-158f-5b6d-b066-7aee5a5f3bb7"
!define PRODUCT "Nomi"
!define EXE "Nomi.exe"
!define UNINST "Uninstall Nomi.exe"
!define PUBLISHER "Nomi Agents"
!define UNKEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\${APP_GUID}"

Name "${PRODUCT}"
OutFile "${OUTFILE}"
; electron-builder 用 package.json name（@nomi-ai/electron → "@nomi-aielectron"）作目录名，CI 实装 2.0.4 核对过
InstallDir "$LOCALAPPDATA\Programs\@nomi-aielectron"
Icon "${STAGE}\icon.ico"
UninstallIcon "${STAGE}\icon.ico"
ShowInstDetails nevershow
ShowUninstDetails nevershow
AutoCloseWindow true
BrandingText "${PRODUCT} ${VERSION}"
VIProductVersion "${VERSION}.0"
VIAddVersionKey "ProductName" "${PRODUCT}"
VIAddVersionKey "CompanyName" "${PUBLISHER}"
VIAddVersionKey "FileDescription" "${PRODUCT} ${VERSION} Setup"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "ProductVersion" "${VERSION}"
VIAddVersionKey "LegalCopyright" "Copyright © 2026 ${PUBLISHER}"

!include "LogicLib.nsh"
!include "FileFunc.nsh"
!include "WinMessages.nsh"

Page instfiles "" InstShow
UninstPage instfiles "" un.InstShow

; 界面语言跟随系统（第一个是缺省）：内置的「正在安装」「完成」等也随之切换
LoadLanguageFile "${NSISDIR}\Contrib\Language files\English.nlf"
LoadLanguageFile "${NSISDIR}\Contrib\Language files\SimpChinese.nlf"
LangString StTitleInstall ${LANG_ENGLISH} "Installing ${PRODUCT} ${VERSION}"
LangString StTitleInstall ${LANG_SIMPCHINESE} "正在安装 ${PRODUCT} ${VERSION}"
LangString StTitleUpdate ${LANG_ENGLISH} "Updating ${PRODUCT} ${VERSION}"
LangString StTitleUpdate ${LANG_SIMPCHINESE} "正在更新 ${PRODUCT} ${VERSION}"
LangString StTitleUninstall ${LANG_ENGLISH} "Removing ${PRODUCT}"
LangString StTitleUninstall ${LANG_SIMPCHINESE} "正在卸载 ${PRODUCT}"
LangString StPreparing ${LANG_ENGLISH} "Preparing installation environment..."
LangString StPreparing ${LANG_SIMPCHINESE} "正在准备安装环境…"
LangString StClosing ${LANG_ENGLISH} "Closing the running ${PRODUCT}..."
LangString StClosing ${LANG_SIMPCHINESE} "正在关闭运行中的 ${PRODUCT}…"
LangString StRemoveOld ${LANG_ENGLISH} "Cleaning up previous version files..."
LangString StRemoveOld ${LANG_SIMPCHINESE} "正在清理旧版本文件…"
LangString StExtractApp ${LANG_ENGLISH} "Installing ${PRODUCT} core executable..."
LangString StExtractApp ${LANG_SIMPCHINESE} "正在写入 ${PRODUCT} 主程序…"
LangString StExtractAssets ${LANG_ENGLISH} "Extracting interface and icon assets..."
LangString StExtractAssets ${LANG_SIMPCHINESE} "正在解压界面与图标资源…"
LangString StExtractChars ${LANG_ENGLISH} "Extracting desktop companion assets..."
LangString StExtractChars ${LANG_SIMPCHINESE} "正在解压角色与本地资源…"
LangString StWebView2 ${LANG_ENGLISH} "Installing the WebView2 runtime (downloads from Microsoft, this may take a few minutes)..."
LangString StWebView2 ${LANG_SIMPCHINESE} "正在安装 WebView2 运行时（需从微软下载，可能需要几分钟）…"
LangString StShortcuts ${LANG_ENGLISH} "Creating shortcuts and registering protocol..."
LangString StShortcuts ${LANG_SIMPCHINESE} "正在创建快捷方式与协议关联…"
LangString StDoneLaunch ${LANG_ENGLISH} "Installation complete. Launching ${PRODUCT}..."
LangString StDoneLaunch ${LANG_SIMPCHINESE} "安装完成，正在启动 ${PRODUCT}…"
LangString StDoneReady ${LANG_ENGLISH} "${PRODUCT} ${VERSION} is ready."
LangString StDoneReady ${LANG_SIMPCHINESE} "${PRODUCT} ${VERSION} 安装完成。"
LangString StUninstalling ${LANG_ENGLISH} "Removing ${PRODUCT} files..."
LangString StUninstalling ${LANG_SIMPCHINESE} "正在移除 ${PRODUCT} 程序文件…"
LangString StUninstallDone ${LANG_ENGLISH} "${PRODUCT} has been removed."
LangString StUninstallDone ${LANG_SIMPCHINESE} "${PRODUCT} 已卸载完成。"
LangString StFontName ${LANG_ENGLISH} "Segoe UI"
LangString StFontName ${LANG_SIMPCHINESE} "Microsoft YaHei UI"

; 现代卡片 UI 运行时句柄与布局参数
Var HwndCard
Var HwndBanner
Var HwndTitle
Var HwndPct
Var HwndTrack
Var HwndFill
Var HwndStep
Var HwndPath
Var BarTrackW
Var BarTrackH
Var BarTrackX
Var BarTrackY
Var UiReady
Var IsUpdateMode
Var UiDpi
Var FontTitle
Var FontStep
Var FontPath
Var HBannerBmp

!macro ScalePx VAR LOGICAL
  IntOp ${VAR} ${LOGICAL} * $UiDpi
  IntOp ${VAR} ${VAR} / 96
!macroend

; 排空窗口待处理消息，确保自绘进度条与文字在磁盘 IO 前立刻渲染上屏
!macro PumpMessages
  ${IfNot} ${Silent}
    System::Call "*(i 0, p 0, i 0, p 0, p 0, i 0, i 0, i 0) p .R4"
    ${Do}
      System::Call "user32::PeekMessage(p R4, p 0, i 0, i 0, i 1) i .R5"
      ${If} $R5 == 0
        ${ExitDo}
      ${EndIf}
      System::Call "user32::TranslateMessage(p R4)"
      System::Call "user32::DispatchMessage(p R4)"
    ${Loop}
    System::Free $R4
  ${EndIf}
!macroend

; 统一初始化现代卡片 UI（安装与卸载共用；/S 静默模式下完全跳过）
!macro InitModernCard TITLE_TEXT PATH_TEXT
  ${IfNot} ${Silent}
    StrCpy $UiReady 0
    ; 取当前窗口 DPI（Win10 1607+ GetDpiForWindow，旧版回退 96）
    System::Call "user32::GetDpiForWindow(p $HWNDPARENT) i .R0"
    ${If} $R0 <= 0
      StrCpy $R0 96
    ${EndIf}
    StrCpy $UiDpi $R0

    ; Win11 DWM 原生圆角 + 暖白融合标题栏（Win10 上 DwmSetWindowAttribute 安全忽略）
    System::Call "dwmapi::DwmSetWindowAttribute(p $HWNDPARENT, i 33, *i 2, i 4)"
    System::Call "dwmapi::DwmSetWindowAttribute(p $HWNDPARENT, i 35, *i 0x00F6F9FA, i 4)"
    System::Call "dwmapi::DwmSetWindowAttribute(p $HWNDPARENT, i 36, *i 0x00191D21, i 4)"

    ; 去掉外部向导框多余按钮（确定/取消/上一步/分隔线/Branding）
    GetDlgItem $R0 $HWNDPARENT 1
    ShowWindow $R0 0
    GetDlgItem $R0 $HWNDPARENT 2
    ShowWindow $R0 0
    GetDlgItem $R0 $HWNDPARENT 3
    ShowWindow $R0 0
    GetDlgItem $R0 $HWNDPARENT 1028
    ShowWindow $R0 0
    GetDlgItem $R0 $HWNDPARENT 1256
    ShowWindow $R0 0
    GetDlgItem $R0 $HWNDPARENT 1035
    ShowWindow $R0 0
    GetDlgItem $R0 $HWNDPARENT 1045
    ShowWindow $R0 0

    ; 按 DPI 调整 $HWNDPARENT 客户区为 480x280 逻辑像素并屏幕居中
    !insertmacro ScalePx $R1 480
    !insertmacro ScalePx $R2 280
    System::Call "*(i 0, i 0, i R1, i R2) p .R3"
    System::Call "user32::GetWindowLong(p $HWNDPARENT, i -16) i .R4"
    System::Call "user32::AdjustWindowRectEx(p R3, i R4, i 0, i 0)"
    System::Call "*$R3(i .R5, i .R6, i .R7, i .R8)"
    System::Free $R3
    IntOp $R7 $R7 - $R5
    IntOp $R8 $R8 - $R6
    System::Call "user32::GetSystemMetrics(i 0) i .R5"
    System::Call "user32::GetSystemMetrics(i 1) i .R6"
    IntOp $R5 $R5 - $R7
    IntOp $R5 $R5 / 2
    IntOp $R6 $R6 - $R8
    IntOp $R6 $R6 / 2
    System::Call "user32::SetWindowPos(p $HWNDPARENT, p 0, i R5, i R6, i R7, i R8, i 0x0004)"

    ; 让内嵌页面铺满客户区并隐藏旧版经典控件
    FindWindow $HwndCard "#32770" "" $HWNDPARENT
    System::Call "user32::SetWindowPos(p $HwndCard, p 0, i 0, i 0, i R1, i R2, i 0x0004)"
    GetDlgItem $R0 $HwndCard 1004
    ShowWindow $R0 0
    GetDlgItem $R0 $HwndCard 1006
    ShowWindow $R0 0
    GetDlgItem $R0 $HwndCard 1016
    ShowWindow $R0 0
    GetDlgItem $R0 $HwndCard 1027
    ShowWindow $R0 0

    ; 暖雪花白画布底色 (#FAF9F6 -> COLORREF 0xF6F9FA)
    SetCtlColors $HWNDPARENT 0x211D19 0xFAF9F6
    SetCtlColors $HwndCard 0x211D19 0xFAF9F6

    ; 创建字体（注意 CreateFont 高为负值表示 pt 对应的像素高度）
    !insertmacro ScalePx $R3 20
    IntOp $R3 0 - $R3
    System::Call "gdi32::CreateFont(i R3, i 0, i 0, i 0, i 700, i 0, i 0, i 0, i 1, i 0, i 0, i 5, i 0, t '$(StFontName)') p .s"
    Pop $FontTitle

    !insertmacro ScalePx $R3 13
    IntOp $R3 0 - $R3
    System::Call "gdi32::CreateFont(i R3, i 0, i 0, i 0, i 400, i 0, i 0, i 0, i 1, i 0, i 0, i 5, i 0, t '$(StFontName)') p .s"
    Pop $FontStep

    !insertmacro ScalePx $R3 11
    IntOp $R3 0 - $R3
    System::Call "gdi32::CreateFont(i R3, i 0, i 0, i 0, i 400, i 0, i 0, i 0, i 1, i 0, i 0, i 5, i 0, t '$(StFontName)') p .s"
    Pop $FontPath

    ; 1. 顶部品牌头图 (0, 0, 480, 128)
    !insertmacro ScalePx $R3 480
    !insertmacro ScalePx $R4 128
    System::Call "user32::CreateWindowEx(i 0, t 'STATIC', t '', i 0x5000000E, i 0, i 0, i R3, i R4, p $HwndCard, p 0, p 0, p 0) p .s"
    Pop $HwndBanner
    System::Call "user32::LoadImage(p 0, t '$PLUGINSDIR\banner.bmp', i 0, i R3, i R4, i 0x0010) p .s"
    Pop $HBannerBmp
    ${If} $HBannerBmp != 0
      SendMessage $HwndBanner 0x0172 0 $HBannerBmp ; STM_SETIMAGE (IMAGE_BITMAP)
    ${EndIf}

    ; 2. 左侧主标题 + 右侧粗体百分比 (y=146)
    !insertmacro ScalePx $R3 32
    !insertmacro ScalePx $R4 146
    !insertmacro ScalePx $R5 336
    !insertmacro ScalePx $R6 28
    System::Call "user32::CreateWindowEx(i 0, t 'STATIC', t '${TITLE_TEXT}', i 0x50000080, i R3, i R4, i R5, i R6, p $HwndCard, p 0, p 0, p 0) p .s"
    Pop $HwndTitle
    SendMessage $HwndTitle ${WM_SETFONT} $FontTitle 1
    SetCtlColors $HwndTitle 0x211D19 0xFAF9F6

    !insertmacro ScalePx $R3 372
    !insertmacro ScalePx $R5 76
    System::Call "user32::CreateWindowEx(i 0, t 'STATIC', t '0%', i 0x50000002, i R3, i R4, i R5, i R6, p $HwndCard, p 0, p 0, p 0) p .s"
    Pop $HwndPct
    SendMessage $HwndPct ${WM_SETFONT} $FontTitle 1
    SetCtlColors $HwndPct 0x9D3F29 0xFAF9F6

    ; 3. 14px 高对比度双层进度条 (32, 186, 416, 14)
    !insertmacro ScalePx $BarTrackX 32
    !insertmacro ScalePx $BarTrackY 186
    !insertmacro ScalePx $BarTrackW 416
    !insertmacro ScalePx $BarTrackH 14
    System::Call "user32::CreateWindowEx(i 0, t 'STATIC', t '', i 0x54000000, i $BarTrackX, i $BarTrackY, i $BarTrackW, i $BarTrackH, p $HwndCard, p 0, p 0, p 0) p .s"
    Pop $HwndTrack
    SetCtlColors $HwndTrack 0xDDD5C8 0xDDD5C8

    System::Call "user32::CreateWindowEx(i 0, t 'STATIC', t '', i 0x54000000, i $BarTrackX, i $BarTrackY, i 0, i $BarTrackH, p $HwndCard, p 0, p 0, p 0) p .s"
    Pop $HwndFill
    SetCtlColors $HwndFill 0xD95F38 0xD95F38
    System::Call "user32::SetWindowPos(p $HwndFill, p 0, i 0, i 0, i 0, i 0, i 0x0003)"

    ; 4. 当前阶段说明 + 安装目录提示
    !insertmacro ScalePx $R3 32
    !insertmacro ScalePx $R4 212
    !insertmacro ScalePx $R5 416
    !insertmacro ScalePx $R6 22
    System::Call "user32::CreateWindowEx(i 0, t 'STATIC', t '$(StPreparing)', i 0x50000080, i R3, i R4, i R5, i R6, p $HwndCard, p 0, p 0, p 0) p .s"
    Pop $HwndStep
    SendMessage $HwndStep ${WM_SETFONT} $FontStep 1
    SetCtlColors $HwndStep 0x625951 0xFAF9F6

    !insertmacro ScalePx $R4 240
    !insertmacro ScalePx $R6 18
    System::Call "user32::CreateWindowEx(i 0, t 'STATIC', t '${PATH_TEXT}', i 0x50004080, i R3, i R4, i R5, i R6, p $HwndCard, p 0, p 0, p 0) p .s"
    Pop $HwndPath
    SendMessage $HwndPath ${WM_SETFONT} $FontPath 1
    SetCtlColors $HwndPath 0x93867A 0xFAF9F6

    StrCpy $UiReady 1
    System::Call "user32::RedrawWindow(p $HwndCard, p 0, p 0, i 0x0105)"
    !insertmacro PumpMessages
  ${EndIf}
!macroend

; 即时刷新百分比、步骤文案和陶土橙进度条宽度（无 ComCtl32 500ms 延迟）
!macro SetProgress PCT TEXT
  DetailPrint "${TEXT}"
  ${IfNot} ${Silent}
    ${If} $UiReady == 1
      IntOp $R1 $BarTrackW * ${PCT}
      IntOp $R1 $R1 / 100
      ${If} ${PCT} > 0
      ${AndIf} $R1 < 6
        StrCpy $R1 6
      ${EndIf}
      System::Call "user32::SetWindowPos(p $HwndFill, p 0, i $BarTrackX, i $BarTrackY, i R1, i $BarTrackH, i 0x0010)"
      ${If} ${PCT} >= 100
        SetCtlColors $HwndFill 0x24684C 0x24684C
      ${EndIf}
      System::Call "user32::SetWindowText(p $HwndPct, t '${PCT}%')"
      System::Call "user32::SetWindowText(p $HwndStep, t '${TEXT}')"
      System::Call "user32::InvalidateRect(p $HwndTrack, p 0, i 0)"
      System::Call "user32::InvalidateRect(p $HwndFill, p 0, i 1)"
      System::Call "user32::InvalidateRect(p $HwndPct, p 0, i 1)"
      System::Call "user32::InvalidateRect(p $HwndStep, p 0, i 1)"
      System::Call "user32::UpdateWindow(p $HwndCard)"
      !insertmacro PumpMessages
    ${EndIf}
  ${EndIf}
!macroend

; 非静默模式下完成态停留 650ms 并保持消息泵响应，让用户看清 100% 绿条后再切换启动
!macro PauseOnComplete
  ${IfNot} ${Silent}
    ${For} $R0 1 13
      !insertmacro PumpMessages
      Sleep 50
    ${Next}
  ${EndIf}
!macroend

!macro KillApp
  ; 只结束当前用户的 Nomi.exe。不要加 /T：应用内更新时 Setup 是 Nomi 的子进程，
  ; taskkill /T 会杀进程树并连坐自杀安装器（同 electron-builder #5445；/FI 挡不住 /T）。
  ; 退出码 0 = 真的结束了进程（128 = 没有匹配）：仅此时提示「正在关闭」并稍等文件释放。
  nsExec::Exec `"$SYSDIR\cmd.exe" /c taskkill /F /IM "${EXE}" /FI "USERNAME eq %USERNAME%"`
  Pop $R2
  ${If} $R2 == 0
    !insertmacro SetProgress 10 "$(StClosing)"
    Sleep 450
  ${EndIf}
!macroend

; 每一步的耗时写进 %TEMP%\nomi-install.log（排查「安装慢」用；CI 验收会打印出来）
!macro StepLog MSG
  System::Call "kernel32::GetTickCount() i .R9"
  IntOp $R8 $R9 - $R7
  FileWrite $R6 "$R8 ms	${MSG}$\r$\n"
!macroend

Function .onInit
  SetShellVarContext current
  ; 旧安装（2.0.4 Electron 或更早的 Go 版）：沿用其目录
  ReadRegStr $0 HKCU "Software\${APP_GUID}" "InstallLocation"
  ${If} $0 != ""
    StrCpy $INSTDIR $0
  ${EndIf}
  StrCpy $IsUpdateMode 0
  ${GetParameters} $R0
  ClearErrors
  ${GetOptions} $R0 "--updated" $R1
  ${IfNot} ${Errors}
    StrCpy $IsUpdateMode 1
  ${EndIf}
  ${IfNot} ${Silent}
    InitPluginsDir
    File /oname=$PLUGINSDIR\banner.bmp "${STAGE}\banner.bmp"
  ${EndIf}
FunctionEnd

Function InstShow
  ${If} $IsUpdateMode == 1
    !insertmacro InitModernCard "$(StTitleUpdate)" "$INSTDIR"
  ${Else}
    !insertmacro InitModernCard "$(StTitleInstall)" "$INSTDIR"
  ${EndIf}
FunctionEnd

Function .onGUIEnd
  ${If} $FontTitle != 0
    System::Call "gdi32::DeleteObject(p $FontTitle)"
  ${EndIf}
  ${If} $FontStep != 0
    System::Call "gdi32::DeleteObject(p $FontStep)"
  ${EndIf}
  ${If} $FontPath != 0
    System::Call "gdi32::DeleteObject(p $FontPath)"
  ${EndIf}
  ${If} $HBannerBmp != 0
    System::Call "gdi32::DeleteObject(p $HBannerBmp)"
  ${EndIf}
FunctionEnd

Section "Install"
  SetShellVarContext current
  System::Call "kernel32::GetTickCount() i .R7"
  FileOpen $R6 "$TEMP\nomi-install.log" w
  FileWrite $R6 "${PRODUCT} ${VERSION} setup$\r$\n"

  !insertmacro SetProgress 5 "$(StPreparing)"
  !insertmacro KillApp
  !insertmacro StepLog "close running app"

  !insertmacro SetProgress 16 "$(StRemoveOld)"
  ; 旧版本是 Electron（2.0.4 及更早）才跑它的卸载器：它清理的东西比本安装器多（自己的注册项、更新缓存）。
  ; 旧版本是 Go 版时它的卸载器做的事（结束进程、删快捷方式 / 注册项 / 安装目录）下面都会重做或覆盖，
  ; 不再把它拷到临时目录再启动一次（新拷出来的未签名 exe 还要被杀软完整扫一遍）
  ReadRegStr $1 HKCU "${UNKEY}" "UninstallString"
  ${If} $1 != ""
  ${AndIf} ${FileExists} "$INSTDIR\${UNINST}"
  ${AndIf} ${FileExists} "$INSTDIR\resources\app.asar"
    CopyFiles /SILENT "$INSTDIR\${UNINST}" "$PLUGINSDIR\old-uninstaller.exe"
    ExecWait '"$PLUGINSDIR\old-uninstaller.exe" /S /KEEP_APP_DATA --updated _?=$INSTDIR' $2
    DetailPrint "old uninstaller exit=$2"
    !insertmacro StepLog "old Electron uninstaller (exit $2)"
  ${EndIf}
  ; 旧文件（Go 版，或卸载器被跳过时的 Electron 残留）：只清本应用目录
  RMDir /r "$INSTDIR"
  !insertmacro StepLog "remove old files"

  ; 细粒度阶段拆解：主程序 -> 界面与图标资源 -> 角色与本地资源
  SetOutPath "$INSTDIR"
  !insertmacro SetProgress 30 "$(StExtractApp)"
  File "${STAGE}\${EXE}"

  !insertmacro SetProgress 52 "$(StExtractAssets)"
  SetOutPath "$INSTDIR\resources\assets"
  File /r "${STAGE}\resources\assets\*.*"

  !insertmacro SetProgress 74 "$(StExtractChars)"
  !if /FileExists "${STAGE}\resources\characters\*.*"
    SetOutPath "$INSTDIR\resources\characters"
    File /nonfatal /r "${STAGE}\resources\characters\*.*"
  !endif
  !if /FileExists "${STAGE}\resources\character-pack\*.*"
    SetOutPath "$INSTDIR\resources\character-pack"
    File /nonfatal /r "${STAGE}\resources\character-pack\*.*"
  !endif
  SetOutPath "$INSTDIR"
  WriteUninstaller "$INSTDIR\${UNINST}"
  !insertmacro SetProgress 86 "$(StExtractChars)"
  !insertmacro StepLog "extract files"

  ; WebView2 运行时（Win10 旧机器可能缺）：没有则跑随包的 Evergreen bootstrapper（静默，要从微软下载上百 MB）。
  ; 按微软的检测方式查三处，任一处有版本号就算装了，免得误判后每次安装都去下载：
  !define WV2_KEY "Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}"
  ReadRegStr $3 HKLM "SOFTWARE\WOW6432Node\${WV2_KEY}" "pv"
  ${If} $3 == ""
  ${OrIf} $3 == "0.0.0.0"
    ReadRegStr $3 HKLM "SOFTWARE\${WV2_KEY}" "pv"
  ${EndIf}
  ReadRegStr $4 HKCU "Software\${WV2_KEY}" "pv"
  ${If} $3 == "0.0.0.0"
    StrCpy $3 ""
  ${EndIf}
  ${If} $4 == "0.0.0.0"
    StrCpy $4 ""
  ${EndIf}
  FileWrite $R6 "webview2: hklm=$3 hkcu=$4$\r$\n"
  ${If} $3 == ""
  ${AndIf} $4 == ""
    SetOutPath "$PLUGINSDIR"
    File "${STAGE}\MicrosoftEdgeWebview2Setup.exe"
    !insertmacro SetProgress 88 "$(StWebView2)"
    ExecWait '"$PLUGINSDIR\MicrosoftEdgeWebview2Setup.exe" /silent /install'
    !insertmacro StepLog "install WebView2 runtime"
    SetOutPath "$INSTDIR"
  ${EndIf}

  !insertmacro SetProgress 94 "$(StShortcuts)"
  CreateShortCut "$DESKTOP\${PRODUCT}.lnk" "$INSTDIR\${EXE}" "" "$INSTDIR\${EXE}" 0
  CreateShortCut "$SMPROGRAMS\${PRODUCT}.lnk" "$INSTDIR\${EXE}" "" "$INSTDIR\${EXE}" 0

  ; nomi:// —— 与 electron-builder protocols 相同的 HKCU\Software\Classes 注册
  WriteRegStr HKCU "Software\Classes\nomi" "" "URL:Nomi"
  WriteRegStr HKCU "Software\Classes\nomi" "URL Protocol" ""
  WriteRegStr HKCU "Software\Classes\nomi\DefaultIcon" "" "$INSTDIR\${EXE},0"
  WriteRegStr HKCU "Software\Classes\nomi\shell\open\command" "" '"$INSTDIR\${EXE}" "%1"'

  WriteRegStr HKCU "Software\${APP_GUID}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNKEY}" "DisplayName" "${PRODUCT} ${VERSION}"
  WriteRegStr HKCU "${UNKEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${UNKEY}" "Publisher" "${PUBLISHER}"
  WriteRegStr HKCU "${UNKEY}" "DisplayIcon" "$INSTDIR\${EXE},0"
  WriteRegStr HKCU "${UNKEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNKEY}" "UninstallString" '"$INSTDIR\${UNINST}" /currentuser'
  WriteRegStr HKCU "${UNKEY}" "QuietUninstallString" '"$INSTDIR\${UNINST}" /currentuser /S'
  WriteRegDWORD HKCU "${UNKEY}" "NoModify" 1
  WriteRegDWORD HKCU "${UNKEY}" "NoRepair" 1
  ${GetSize} "$INSTDIR" "/S=0K" $5 $6 $7
  IntFmt $5 "0x%08X" $5
  WriteRegDWORD HKCU "${UNKEY}" "EstimatedSize" "$5"
  !insertmacro StepLog "shortcuts + registry"

  ; electron-builder oneClick：交互安装完成后启动应用；静默安装只有带 --force-run 才启动
  ${GetParameters} $8
  ClearErrors
  ${GetOptions} $8 "--force-run" $9
  ${IfNot} ${Silent}
  ${OrIfNot} ${Errors}
    !insertmacro SetProgress 100 "$(StDoneLaunch)"
    !insertmacro PauseOnComplete
    Exec '"$INSTDIR\${EXE}"'
  ${Else}
    !insertmacro SetProgress 100 "$(StDoneReady)"
  ${EndIf}
  !insertmacro StepLog "done"
  FileClose $R6
SectionEnd

Function un.onInit
  SetShellVarContext current
  ${IfNot} ${Silent}
    InitPluginsDir
    File /oname=$PLUGINSDIR\banner.bmp "${STAGE}\banner.bmp"
  ${EndIf}
FunctionEnd

Function un.InstShow
  !insertmacro InitModernCard "$(StTitleUninstall)" "$INSTDIR"
FunctionEnd

Function un.onGUIEnd
  ${If} $FontTitle != 0
    System::Call "gdi32::DeleteObject(p $FontTitle)"
  ${EndIf}
  ${If} $FontStep != 0
    System::Call "gdi32::DeleteObject(p $FontStep)"
  ${EndIf}
  ${If} $FontPath != 0
    System::Call "gdi32::DeleteObject(p $FontPath)"
  ${EndIf}
  ${If} $HBannerBmp != 0
    System::Call "gdi32::DeleteObject(p $HBannerBmp)"
  ${EndIf}
FunctionEnd

Section "Uninstall"
  SetShellVarContext current
  !insertmacro SetProgress 15 "$(StPreparing)"
  !insertmacro KillApp
  !insertmacro SetProgress 45 "$(StUninstalling)"
  Delete "$DESKTOP\${PRODUCT}.lnk"
  Delete "$SMPROGRAMS\${PRODUCT}.lnk"
  DeleteRegKey HKCU "Software\Classes\nomi"
  DeleteRegKey HKCU "${UNKEY}"
  DeleteRegKey HKCU "Software\${APP_GUID}"
  !insertmacro SetProgress 75 "$(StUninstalling)"
  ; 用户数据（%APPDATA%\Nomi、%APPDATA%\@nomi-ai\electron）不删：electron-builder deleteAppDataOnUninstall 默认 false
  RMDir /r "$INSTDIR"
  !insertmacro SetProgress 100 "$(StUninstallDone)"
  !insertmacro PauseOnComplete
SectionEnd
