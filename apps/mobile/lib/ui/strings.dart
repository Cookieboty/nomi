import 'package:material_ui/material_ui.dart';

import '../core/errors.dart';

/// All UI text, Chinese and English. Hand-written instead of gen-l10n: the app has one screen
/// family and two languages, and plain getters keep wording reviewable in one file.
class S {
  const S._(this.zh);
  final bool zh;

  static const supported = [Locale('zh'), Locale('en')];
  static const _zh = S._(true);
  static const _en = S._(false);

  static S forLocale(Locale l) => l.languageCode == 'zh' ? _zh : _en;
  static S of(BuildContext context) =>
      forLocale(Localizations.localeOf(context));

  String _t(String zh, String en) => this.zh ? zh : en;

  // ---- connection status line ----
  String get connecting => _t('正在连接…', 'Connecting…');
  String get directLan => _t('直连 · 局域网', 'Direct · local network');
  String get directTunnel => _t('直连 · 自建通道', 'Direct · your tunnel');
  String get directLoopback => _t('直连 · 本机', 'Direct · this computer');
  String get viaRelay => _t('经中继 · 端到端加密', 'Via relay · end-to-end encrypted');
  String get routeLan => _t('局域网', 'Local network');
  String get routeTunnel => _t('自建通道', 'Your tunnel');
  String get routeLoopback => _t('本机', 'This computer');
  String get routeRelay => _t('中继', 'Relay');
  String get offline => _t('离线 · 电脑要开着', 'Offline · computer must be on');
  String retryIn(int s) => _t('$s 秒后重试', 'retry in ${s}s');
  String get retryNow => _t('重试', 'Retry');
  String get fromCache => _t('显示的是上次的缓存', 'Showing the last cached copy');
  String get tryDirectLan => _t('尝试局域网直连', 'Try local direct');
  String get tryingDirectLan => _t('正在探测局域网…', 'Checking local network…');
  String get directLanSwitched => _t('已切换到局域网直连', 'Switched to local direct');
  String get directLanUnavailable => _t(
    '未在同一局域网，保持当前连接',
    'Not on the same local network; keeping current connection',
  );

  // ---- session list ----
  String get sessions => _t('会话', 'Sessions');
  String get settings => _t('设置', 'Settings');
  String get noSessions => _t('还没有会话', 'No sessions yet');
  String get noSessionsBody => _t(
    '在电脑上开始一个会话，这里会同步出现。',
    'Start a session on your computer and it shows up here.',
  );
  String get cannotReach => _t('连不上电脑', 'Can\'t reach your computer');
  String get cannotReachBody => _t(
    '电脑要开着并联网，手机和它在同一网络，或走你自己的通道 / 中继。',
    'Keep the computer on and online, on the same network as this phone, or reachable through your tunnel or relay.',
  );
  String get sectionWaiting => _t('待处理', 'Waiting on you');
  String get sectionRecent => _t('最近', 'Recent');
  String get yesterday => _t('昨天', 'Yesterday');
  List<String> get weekdays => zh
      ? const ['周一', '周二', '周三', '周四', '周五', '周六', '周日']
      : const ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'];
  String get needsYou => _t('等你批准', 'Needs you');
  String get running => _t('运行中', 'Running');
  String get idle => _t('空闲', 'Idle');
  String get failed => _t('出错', 'Error');
  String get untitled => _t('未命名会话', 'Untitled session');
  String get youPrefix => _t('你：', 'You: ');
  String get justNow => _t('刚刚', 'now');
  String minutesAgo(int n) => _t('$n 分钟前', '${n}m');
  String hoursAgo(int n) => _t('$n 小时前', '${n}h');
  String daysAgo(int n) => _t('$n 天前', '${n}d');

  // ---- session ----
  String get backToLatest => _t('回到最新', 'Back to latest');
  String get earlierOnComputer =>
      _t('更早的消息在电脑上', 'Earlier messages are on the computer');
  String images(int n) =>
      _t('[$n 张图片，请在电脑上查看]', '[$n image(s), view on the computer]');
  String get emptySession => _t('还没有消息', 'No messages yet');
  String get noCache => _t('这个会话还没有缓存', 'Nothing cached yet');
  String get noCacheBody =>
      _t('连上电脑后会同步这个会话。', 'This session syncs once the computer is reachable.');
  String get emptySessionBody => _t(
    '发一条消息，电脑上的这个会话会接着做。',
    'Send a message and the session on your computer picks it up.',
  );
  String get code => _t('代码', 'Code');
  String get copy => _t('复制', 'Copy');
  String get copied => _t('已复制', 'Copied');
  String get codeWrap => _t('切换自动换行', 'Toggle word wrap');
  String codeLines(int n) => _t('$n 行', '$n lines');
  String codeExpand(int n) => _t('展开全部（$n 行）', 'Show all ($n lines)');
  String get codeCollapse => _t('收起代码', 'Collapse');
  String get thinkingLabel => _t('思考过程', 'Thinking');
  String get alertNote => _t('提示', 'Note');
  String get alertTip => _t('建议', 'Tip');
  String get alertImportant => _t('重要', 'Important');
  String get alertWarning => _t('注意', 'Warning');
  String get alertCaution => _t('警告', 'Caution');
  String get mdImageFailed => _t('图片加载失败', 'Image failed to load');
  String get mdImageUnsupported => _t('不支持的图片链接', 'Unsupported image link');
  String get mdImageOnComputer =>
      _t('图片在电脑上，手机无法显示', 'Image is on the computer');
  String mdImageLocal(String path) =>
      _t('本地图片不可用：$path', 'Local image unavailable: $path');
  String get approvalEyebrow => _t('需要你批准', 'NEEDS YOUR APPROVAL');
  String get planTitle => _t('执行计划', 'Plan');
  String get composerHint => _t('继续这段会话···', 'Continue this session…');
  String get composerOffline => _t('离线时只能看缓存', 'Offline: read-only cache');
  String get send => _t('发送', 'Send');
  String get stop => _t('停止', 'Stop');
  String get sending => _t('发送中', 'Sending');
  String get sendFailed => _t('没发出去，请重试', 'Not sent, try again');
  String get stopFailed => _t('停止失败', 'Could not stop');
  String get approve => _t('批准', 'Approve');
  String get reject => _t('拒绝', 'Reject');
  String get planOnComputer => _t(
    '计划请在电脑上批准；这里只能拒绝',
    'Approve plans on the computer; you can only reject here',
  );
  String moreApprovals(int n) => _t('还有 $n 张', '$n more');
  String get answerFailed =>
      _t('没处理成功，请重试', 'That did not go through, try again');
  String toolWants(String tool) => _t('要运行 $tool', 'Wants to run $tool');
  String get answerNeedsOnline =>
      _t('连上电脑后才能处理', 'Connect to the computer to answer');
  String get approvalNeeded => _t('需要你的批准', 'Needs your approval');

  // ---- pairing ----
  String get pairTitle => _t('连接你的电脑', 'Connect your computer');
  String get pairBody => _t(
    '在电脑上打开 设置 → 实验性功能 → 允许手机连接，就会显示绑定二维码。同一 Wi-Fi 下直接扫；电脑开启中继后，在外面也能扫。',
    'On the computer, open Settings → Experimental features and turn on "Allow phone connections" to show the QR code. '
        'Scan on the same Wi‑Fi, or from any network when the relay is enabled.',
  );
  String get scan => _t('扫码配对', 'Scan to pair');
  String get scanInstead => _t('改用扫码', 'Scan instead');
  String get pasteFromClipboard => _t('从剪贴板粘贴', 'Paste from clipboard');
  String get pairTagline => _t(
    '在手机上看会话、批准操作、随时叫停。\n一切仍在你的电脑上运行。',
    'Follow sessions, approve actions and stop runs from your phone. Everything still runs on your computer.',
  );
  String get pairStep1 => _t(
    '在电脑上打开 设置 → 实验性功能',
    'On your computer, open Settings → Experimental features',
  );
  String get pairStep2 => _t(
    '打开「允许手机连接」显示二维码',
    'Turn on "Allow phone connections" to show the QR code',
  );
  String get pairStep3 =>
      _t('用这台手机扫描屏幕上的二维码', 'Scan the QR code on screen with this phone');
  String get pairFootnote => _t(
    '扫码即可绑定 · 凭据只存在系统钥匙串',
    'Scan to pair · credentials stay in the system keychain',
  );
  String get paste => _t('粘贴配对链接', 'Paste a pairing link');
  String get pasteHint => _t('nomi-phone://pair#… 或 nomi-link://v1#…', 'nomi-phone://pair#… or nomi-link://v1#…');
  String get pair => _t('配对', 'Pair');
  String get pairing => _t('正在配对…', 'Pairing…');
  String get scanHint =>
      _t('对准电脑上的配对二维码', 'Point at the pairing QR code on the computer');
  String get cameraUnavailable =>
      _t('打不开相机，可以改用粘贴链接', 'Camera unavailable; paste the link instead');
  String get badLink => _t('这不是配对链接', 'That is not a pairing link');
  String get enterCode =>
      _t('同一 Wi-Fi 下输入短码', 'Enter a short code (same Wi‑Fi)');
  String get codeLanOnlyHint => _t(
    '短码配对仅限同一 Wi-Fi（局域网）。不在同一网络或使用中继时，请改用扫码或粘贴配对链接。',
    'Short-code pairing only works on the same Wi‑Fi. On another network or over a relay, scan the QR code or paste the pairing link instead.',
  );
  String get codeHint => _t('例如 7K3M-9Q2P', 'e.g. 7K3M-9Q2P');
  String get codeSubmit => _t('发送到电脑', 'Send to the computer');
  String get codeWaiting => _t(
    '已发给电脑。请到电脑上确认这台设备。',
    'Sent to the computer. Confirm this device there.',
  );
  String codeWaitingFor(String name) => _t(
    '已发给「$name」。请到电脑上确认这台设备。',
    'Sent to “$name”. Confirm this device on the computer.',
  );
  String get codeNotFound => _t(
    '没有找到电脑。短码仅支持同一局域网，请确认手机和电脑连在同一 Wi-Fi 且电脑已开启「允许手机连接」；不在同一网络或使用中继时，请改用扫码或粘贴配对链接。',
    'No computer was found. Short codes only work on the same Wi‑Fi—check both devices are on the same network and “Allow phone connections” is on. On another network or over a relay, scan the QR code or paste the pairing link instead.',
  );
  String get codePick => _t(
    '找到多台电脑，请选择要配对的那一台。',
    'Several computers were found. Choose the one you want to pair with.',
  );
  String get badCode => _t(
    '请输入电脑上显示的 8 位短码',
    'Enter the 8-character short code shown on the computer',
  );
  String get codeRejected =>
      _t('电脑拒绝了这次配对', 'The computer declined this pairing');
  String get codeExpired => _t(
    '短码已过期或已作废，请在电脑上重新生成',
    'The short code expired or was voided; generate a new one on the computer',
  );
  String get codeUnavailable => _t(
    '电脑当前未开放短码配对，请确认电脑端设置，或改用扫码 / 粘贴配对链接',
    'Short-code pairing is currently unavailable on the computer; check settings, or scan the QR code or paste the pairing link instead',
  );
  String get revokedNotice =>
      _t('这台手机已被撤销，需要重新配对', 'This phone was revoked; pair again');
  String get replaceTitle => _t('添加这台电脑？', 'Add this computer?');
  String get replaceBody => _t(
    '配对后会切换到这台电脑。已配对的其他电脑仍会保留。',
    'After pairing, this phone switches to that computer. Other pairings on this phone are kept.',
  );
  String get cancel => _t('取消', 'Cancel');
  String get confirm => _t('确定', 'OK');

  String error(String code) => switch (code) {
    'PIN_MISMATCH' => _t(
      '证书指纹对不上，可能连到了别的设备；请在电脑上重新生成二维码',
      'The certificate fingerprint does not match; regenerate the QR code on the computer',
    ),
    'UNREACHABLE' || 'DISCONNECTED' || 'TIMEOUT' => _t(
      '连不上电脑：确认两边在同一网络，且电脑上手机访问已打开',
      'Cannot reach the computer: check you are on the same network and phone access is on',
    ),
    'UNAUTHORIZED' || 'PAIR_EXPIRED' || 'PAIR_INVALID' => _t(
      '配对链接已过期或已用过，请在电脑上重新生成',
      'The pairing link expired or was used; generate a new one on the computer',
    ),
    'PAIR_NO_RELAY' => _t(
      '连不上电脑：手机和电脑不在同一网络。请连同一个 Wi-Fi，或在电脑上开启中继并用最新版重新生成二维码。',
      'Can\'t reach the computer: the phone is not on the same network. Join the same Wi‑Fi, or turn on the relay on the computer (latest version) and generate a new QR code.',
    ),
    'PAIR_RELAY_FAILED' => _t(
      '直连和中继都连不上电脑：请确认电脑开着、中继状态正常（访问口令正确），然后重新生成二维码。',
      'Couldn\'t reach the computer directly or via the relay. Check that the computer is on and its relay is connected (correct access secret), then generate a new QR code.',
    ),
    'BAD_PAIR_LINK' => _t(
      '链接里没有证书指纹，请更新电脑上的应用',
      'The link has no certificate fingerprint; update the computer app',
    ),
    _ => _t('出错了（$code）', 'Something went wrong ($code)'),
  };

  // ---- settings ----
  String get computer => _t('电脑', 'Computer');
  String get name => _t('名称', 'Name');
  String get fingerprintFooter => _t(
    '和电脑设置页上显示的指纹一致，才说明连的是你的电脑。',
    'Matches the fingerprint shown in the computer\'s settings when it is really your computer.',
  );
  String get devicesFooter => _t(
    '在电脑上也可以随时撤销任何一台。',
    'You can revoke any of them on the computer as well.',
  );
  String get revokeAction => _t('撤销', 'Revoke');
  String get forgetAction => _t('忘记', 'Forget');
  String get revokeFooter => _t(
    '撤销会删除电脑上这台手机的凭据；忘记只清掉手机上的数据。',
    'Revoke deletes this phone\'s credential on the computer; Forget only clears this phone.',
  );
  String get about => _t('Nomi 手机 App · 1.0.0', 'Nomi for phone · 1.0.0');
  String get route => _t('连接', 'Connection');
  String get fingerprint => _t('证书指纹', 'Certificate fingerprint');
  String get devices => _t('已配对的设备', 'Paired devices');
  String get thisPhone => _t('本机', 'This phone');
  String get language => _t('语言', 'Language');
  String get followSystem => _t('跟随系统', 'System');
  String get appearance => _t('外观', 'Appearance');
  String get showMascot => _t('显示诺米形象', 'Show Nomi character');
  String get showMascotFooter => _t(
    '打开后工作台、Agents、设备等页面会显示诺米的插画。欢迎页始终显示。',
    'Shows Nomi illustrations on the workbench, Agents, devices and other pages. The welcome page always shows it.',
  );
  String get revoke => _t('撤销这台手机', 'Revoke this phone');
  String get revokeBody => _t(
    '电脑会删除这台手机的凭据，手机上的缓存也会清掉。之后要重新配对。',
    'The computer deletes this phone\'s credential and the phone clears its cache. You will need to pair again.',
  );
  String get revokeNeedsOnline => _t(
    '需要连着电脑才能撤销；也可以在电脑上撤销',
    'Connect to revoke, or revoke it on the computer',
  );
  String get forget => _t('忘记这台电脑', 'Forget this computer');
  String get forgetBody => _t(
    '只清掉手机上的凭据和缓存；电脑上的配对记录还在，可以在电脑上撤销。',
    'Clears the credential and cache on this phone only; revoke it on the computer to remove the pairing there.',
  );
  String get noDevices => _t('连上电脑后显示', 'Shown when connected');

  // ---- brand / welcome ----
  String get appName => _t('Nomi · 诺米', 'Nomi');
  String get welcomeTitle =>
      _t('让每一种 AI 能力，\n都为你所用。', 'Every AI capability,\nworking for you.');
  String get welcomeSub => 'One place. Every AI capability.';
  String get getStarted => _t('开始使用', 'Get started');
  String get skip => _t('跳过', 'Skip');
  String get back => _t('返回', 'Back');

  // ---- tabs (v2 four-tab IA) ----
  String get tabSessions => _t('会话', 'Chats');
  String get tabWorkbench => _t('工作台', 'Workbench');
  String get tabAgents => 'Agents';
  String get tabSettings => _t('设置', 'Settings');
  // Kept so older call sites / comments still compile if referenced.
  String get tabHome => tabWorkbench;
  String get tabTasks => tabAgents;
  String get tabMe => tabSettings;

  // ---- home ----
  String get greeting => _t('你好！有什么可以帮你的吗？', 'Hi! What can I help you with?');
  String get sessionsSubtitle =>
      _t('当前设备的对话记录', 'Conversations on this computer');
  String get newSession => _t('新建会话', 'New chat');
  String get newSessionSoon => _t(
    '手机还不能在电脑上新建会话，协议接通后这里会直接开一个。',
    'This phone cannot start a new session on the computer yet. The button will do that once the protocol supports it.',
  );
  String get pinnedSection => _t('置顶重点', 'Pinned');
  String runningNow(int n) =>
      _t('$n 项进行中', n == 1 ? '1 in progress' : '$n in progress');
  String get recentTimeline => _t('最近时间流', 'Recent');
  String sessionCount(int n) => _t('共 $n 条', n == 1 ? '1 chat' : '$n chats');
  String get selectDevice => _t('选择设备', 'Choose a computer');
  String get selectDeviceSub =>
      _t('切换当前工作空间关联的主机', 'Switch the computer linked to this workspace');
  String devicesOnlineCount(int n) =>
      _t('$n 台在线', n == 1 ? '1 online' : '$n online');
  String get currentDevice => _t('当前设备', 'Current');
  String get onlineCurrent => _t('在线 · 当前设备', 'Online · current');
  String get onlineFree => _t('在线 · 空闲', 'Online · idle');
  String offlineLastSeen(String when) =>
      _t('离线 · 上次连接 $when', 'Offline · last seen $when');
  String get deviceOfflineLocked => _t(
    '离线设备不能切换为当前工作空间',
    'An offline computer cannot be selected as the current workspace',
  );
  String get onlyThisComputer => _t(
    '已配对的电脑会列在这里。离线的只能查看，不能切换。',
    'Paired computers are listed here. Offline ones can be viewed but not selected.',
  );
  String get managePairing => _t('管理设备与配对权限', 'Manage pairing and permissions');

  String get myAgents => _t('我的 Agents', 'My Agents');
  String get viewAll => _t('查看全部', 'View all');
  String tasksRunning(int n) =>
      _t('$n 个任务正在运行', n == 1 ? '1 task running' : '$n tasks running');
  String waitingCount(int n) =>
      _t('$n 个任务等你批准', n == 1 ? '1 task needs you' : '$n tasks need you');
  String sessionsTotal(int n) => _t('共 $n 个会话，点开查看', '$n sessions in total');
  String get connectedComputers => _t('连接的电脑', 'Connected computers');
  String devicesOnline(int n) => _t('$n 台设备在线', '$n online');
  String get onlineWorking => _t('在线 · 工作中', 'Online · working');
  String get onlineIdle => _t('在线 · 空闲', 'Online · idle');
  String get onlineShort => _t('在线', 'Online');
  String get offlineShort => _t('离线', 'Offline');
  String get connectingShort => _t('正在连接', 'Connecting');
  String get quickTransfer => _t('文件传输', 'File transfer');
  String get quickAssist => _t('远程协助', 'Remote assist');
  String get quickSync => _t('任务同步', 'Task sync');
  String get workbench => _t('工作台', 'Workbench');
  String get mobileWorkspace => _t('移动工作空间', 'Mobile workspace');
  String get viewAllArrow => _t('查看全部 →', 'See all →');
  String get recentSessions => _t('最近会话', 'Recent chats');
  String get quickActionsGrid => _t('跨端工具', 'Tools');
  String get transferCardSub =>
      _t('手机传文件到电脑 · 接收 To Phone 文件', 'Send files or pull from To Phone');
  String get connectionAndAlerts => _t('设备与提醒', 'Devices & alerts');
  String pairedHostsCount(int n) =>
      _t('已配对 $n 台电脑', n == 1 ? '1 paired computer' : '$n paired computers');
  String pendingApprovalsBanner(int n) => _t(
    '$n 个操作正在等你批准',
    n == 1
        ? '1 action waiting for approval'
        : '$n actions waiting for approval',
  );
  String get pendingApprovalsTap => _t('点击立即处理', 'Tap to review');
  String get allSessionsLabel => _t('全部会话', 'Total');
  String get agentsSubtitle =>
      _t('查看助手进度与待确认事项', 'Progress and items waiting on you');
  String get runningLabel => _t('运行中', 'Running');
  String get confirmLabel => _t('待确认', 'Needs you');
  String get scanCode => _t('扫码', 'Scan');

  // ---- agents ----
  String get agents => 'Agents';
  String get filterAll => _t('全部', 'All');
  String get filterRunning => _t('运行中', 'Running');
  String get filterConfirm => _t('待确认', 'Needs you');
  String get filterDone => _t('已完成', 'Finished');
  String get noRunning => _t('现在没有运行中的任务', 'Nothing is running right now');
  String get noConfirm => _t('现在没有待确认的事项', 'Nothing is waiting on you');
  String get noDone => _t('还没有完成的任务', 'Nothing finished yet');
  String agentAction(String status) => status;
  String get promoTitle => _t('多个 Agents 并行工作', 'Agents working in parallel');
  String get promoBody => _t(
    '在电脑上同时开几个会话，\n这里一眼看全',
    'Start several on your computer\nand follow them all here',
  );

  // ---- coming soon / transfer ----
  String get comingSoon => _t('即将支持', 'Coming soon');
  String get comingSoonBody => _t(
    '这个功能还在路上，上线后会在这里打开。',
    'This is on its way and will open here once it ships.',
  );
  String get gotIt => _t('知道了', 'Got it');
  String get fileTransfer => _t('文件传输', 'File transfer');
  String get sendToComputer => _t('发送到电脑', 'Send to computer');
  String get receiveFromComputer => _t('从电脑接收', 'Receive');
  String get pickFile => _t('从手机选取文件', 'Choose files on this phone');
  String get pickPhoto => _t('选取照片', 'Choose photos');
  String get orDrop =>
      _t('文件或照片，单个不超过 25 MB', 'Files or photos, up to 25 MB each');
  String get receiveHint => _t(
    '电脑「Nomi Mobile / To Phone」文件夹里的文件会出现在这里。',
    'Files in the computer\'s Nomi Mobile / To Phone folder show up here.',
  );
  String get manyTypes => _t(
    '选取文件或照片，经已配对的连接传到电脑。',
    'Pick a file or photo to send over the paired link.',
  );
  String get recentTransfers => _t('最近传输', 'Recent transfers');
  String get transferTarget => _t('目标设备', 'Destination');
  String transferCount(int n) => _t('$n 个文件', n == 1 ? '1 file' : '$n files');
  String get transferSending => _t('正在发送…', 'Sending…');
  String get transferReceiving => _t('正在接收…', 'Receiving…');
  String get transferNone => _t('还没有传输记录', 'No transfers yet');
  String get transferNeedLink => _t(
    '先连上已配对的电脑，才能传输文件。',
    'Connect to a paired computer to transfer files.',
  );
  String get transferTooLarge =>
      _t('文件超过 25 MB，没有发送。', 'The file is larger than 25 MB and was not sent.');
  String get transferFailed => _t('传输失败', 'Transfer failed');
  String get transferEmptyList => _t(
    '电脑那边还没有可接收的文件。把文件放到「Nomi Mobile / To Phone」后再刷新。',
    'Nothing is waiting on the computer. Place files in Nomi Mobile / To Phone, then refresh.',
  );
  String get refreshList => _t('刷新列表', 'Refresh list');
  String transferProgress(String done, String total) =>
      _t('$done / $total', '$done / $total');
  String transferDelivered(String host, String size) =>
      _t('已送达 $host · $size', 'Delivered to $host · $size');
  String transferSavedOnPhone(String size) =>
      _t('已保存到本机 · $size', 'Saved on this phone · $size');

  // ---- devices ----
  String get myDevices => _t('我的设备', 'My devices');
  String get addDevice => _t('添加设备', 'Add device');
  String lastActive(String when) => _t('上次活跃：$when', 'Last active: $when');
  String get guideTitle => _t('设备连接指南', 'Connecting a device');
  String get guideBody => _t('三步把电脑连到手机', 'Three steps to link your computer');
  String get viewGuide => _t('查看教程', 'View guide');
  String get addDeviceTitle => _t('添加另一台电脑？', 'Add another computer?');
  String get addDeviceBody => _t(
    '扫描或粘贴新电脑上的配对链接。已配对的电脑都会保留，之后可以切换。',
    'Scan or paste the pairing link from the new computer. Existing pairings are kept, and you can switch later.',
  );
  String get addComputer => _t('添加电脑', 'Add a computer');
  String get viaRelayShort => _t('可经中继连接', 'Reachable via relay');
  String get continueAction => _t('继续', 'Continue');
  String get viewDetails => _t('查看详情', 'Details');
  String get metricsSoon => _t('指标即将支持', 'Metrics coming soon');
  String get memory => _t('内存', 'Memory');
  String get network => _t('网络', 'Network');
  String get quickActions => _t('常用操作', 'Quick actions');
  String get sendFile => _t('发送文件', 'Send file');
  String get viewScreen => _t('查看屏幕', 'View screen');
  String get recentActivity => _t('最近活动', 'Recent activity');
  String get noActivity => _t('还没有活动', 'No activity yet');
  String get connectionInfo => _t('连接信息', 'Connection');

  // ---- task sync ----
  String get syncTitle => _t('任务同步', 'Task sync');
  String get syncSub => _t(
    '把电脑上的任务状态同步到这台手机',
    'Bring task state from the computer onto this phone',
  );
  String get syncScope => _t('同步范围', 'What to sync');
  String syncSelected(int n, int total) =>
      _t('已选 $n/$total 项', '$n of $total selected');
  String get syncTasks => _t('当前任务', 'Current tasks');
  String get syncTasksNote =>
      _t('任务状态、进度与运行结果', 'Status, progress and results');
  String get syncHistory => _t('会话记录', 'Conversation history');
  String get syncHistoryNote => _t('此项目中的对话内容', 'Chats in this workspace');
  String get syncFiles => _t('文件与素材', 'Files and assets');
  String get syncFilesNote => _t(
    '电脑「To Phone」里你勾选的文件',
    'Files you pick from the computer’s To Phone folder',
  );
  String get startSync => _t('开始同步', 'Start sync');
  String get syncing => _t('正在同步数据...', 'Syncing…');
  String get syncCompleted => _t('已完成同步', 'Synced');
  String get syncPickOne => _t('请至少选择 1 项', 'Select at least one item');
  String get syncPickFiles =>
      _t('请勾选要同步到本机的文件', 'Check the files you want on this phone');
  String get lastSyncNever => _t('尚未同步', 'Not synced yet');
  String lastSyncAt(String when) => _t('上次同步于$when', 'Last synced $when');
  String get lastSyncJustNow => _t('上次同步于刚刚', 'Last synced just now');
  String lastSyncToday(String time) =>
      _t('上次同步于今天 $time', 'Last synced today $time');
  String get channelOk => _t('通道正常', 'Link is up');
  String get channelOff => _t('当前离线', 'Offline right now');
  String get syncNeedsOnline =>
      _t('连上电脑后才能同步', 'Connect to the computer to sync');
  String get syncFailed => _t('同步失败，请重试', 'Sync failed, try again');
  String get syncHint => _t(
    '电脑仍是运行主体。同步的是当前任务状态和最近会话记录（最多 30 段、每段 200 条），图片不会过来。文件只传你勾选的「To Phone」文件，不作为发指令的通道。',
    'The computer stays in charge. This copies current task state and recent chats (up to 30 sessions, 200 messages each). Images are not transferred. Only To Phone files you check are copied, and never used as a command channel.',
  );
  String syncSummary({
    required int tasks,
    required int histories,
    required int files,
    required int failed,
  }) {
    final parts = <String>[];
    if (tasks > 0) {
      parts.add(_t('$tasks 个任务', tasks == 1 ? '1 task' : '$tasks tasks'));
    }
    if (histories > 0) {
      parts.add(
        _t('$histories 段会话', histories == 1 ? '1 chat' : '$histories chats'),
      );
    }
    if (files > 0) {
      parts.add(_t('$files 个文件', files == 1 ? '1 file' : '$files files'));
    }
    if (failed > 0) {
      parts.add(_t('$failed 项失败', failed == 1 ? '1 failed' : '$failed failed'));
    }
    if (parts.isEmpty) return _t('没有新的内容', 'Nothing new');
    return _t('已同步 ${parts.join(" · ")}', 'Synced ${parts.join(" · ")}');
  }

  // ---- settings / me ----
  String get settingsSubtitle =>
      _t('此手机的连接与偏好', 'Connection and preferences on this phone');
  String get appearanceTheme => _t('外观主题', 'Appearance');
  String get themeLight => _t('浅色', 'Light');
  String get themeLightSub => _t('浅色底与深色文字', 'Light canvas, dark text');
  String get themeDark => _t('深色', 'Dark');
  String get themeDarkSub => _t('深色底与浅色文字', 'Dark canvas, light text');
  String get themeSystem => _t('跟随系统', 'System');
  String get themeSystemSub =>
      _t('随系统外观自动切换昼夜主题', 'Follow the system light or dark appearance');
  String get themeCurrent => _t('当前', 'Current');
  String get themeHighContrast => _t('高对比', 'Contrast');
  String get themeAuto => _t('自动', 'Auto');
  String get preferences => _t('偏好设置', 'Preferences');
  String get taskReminders => _t('任务提醒', 'Task alerts');
  String get taskRemindersSub =>
      _t('请求确认与运行完成提醒', 'Approvals and when a run finishes');
  String get taskRemindersFooter => _t(
    '默认关闭。电脑连接后默认实时传送状态与提醒；打开后会在应用内提示并响应深链接。如需离线后台推送，可在下方配置 ntfy。',
    'Off by default. The computer forwards live status and alerts automatically; turn this on for in-app alerts and deep links, or configure optional offline ntfy push below.',
  );
  String get liveApprovalAlert =>
      _t('有操作正在等你批准', 'An action is waiting for your approval');
  String get liveBotFailureAlert =>
      _t('Bot 执行失败，请查看详情', 'A Bot run failed. View details.');
  String get liveTurnDoneAlert =>
      _t('一个会话已完成本轮输出', 'A session finished its turn');
  String get viewAction => _t('查看', 'View');
  String get pushSettingsTitle =>
      _t('后台推送（ntfy，可选）', 'Background push (ntfy, optional)');
  String get pushSettingsSub =>
      _t('离开 App 时通过自建 ntfy 服务器提醒', 'Offline alerts via your own ntfy server');
  String get pushEnableTitle => _t('开启后台推送', 'Enable background push');
  String get pushEnableSub => _t(
    '仅发送固定提示，不含会话正文；保存在已连接电脑上',
    'Fixed alerts only, no chat content; stored on the computer',
  );
  String get pushUrlLabel => _t('ntfy 主题地址', 'ntfy topic URL');
  String get pushUrlHint => 'https://ntfy.example.com/your-topic';
  String get pushUrlInvalid => _t(
    '地址需为 https://服务器/主题（http:// 仅限本机测试）',
    'Must be https://host/topic (http:// on loopback only)',
  );
  String get pushTokenLabel => _t('访问令牌（可选）', 'Access token (optional)');
  String get pushTokenSaved =>
      _t('已存于电脑钥匙串（留空不修改）', 'Saved in computer keychain (leave blank to keep)');
  String get pushTokenHint => _t('无需认证可留空', 'Optional');
  String get pushClearToken => _t('清除令牌', 'Clear token');
  String get pushSave => _t('保存配置', 'Save settings');
  String get pushSavedNotice => _t('后台推送配置已保存', 'Push settings saved');
  String get pushTest => _t('发送测试推送', 'Send test push');
  String get pushTestSuccess => _t('测试推送已发送', 'Test push sent');
  String get pushNeedsOnline => _t(
    '连上电脑后才能读取或修改后台推送配置',
    'Connect to your computer to view or change push settings',
  );
  String get pushStatusOn => _t('后台推送已开启', 'Background push is on');
  String get pushStatusOff => _t('后台推送已关闭', 'Background push is off');
  String pushStatusError(String e) => _t('推送异常：$e', 'Push error: $e');
  String get pushFooter => _t(
    '订阅同一主题即可在未打开 App 时收到提醒。访问令牌仅存在电脑系统钥匙串里，不在手机留存。',
    'Subscribe to the same topic for alerts while away. Access tokens stay in the computer keychain only.',
  );
  String pairedWith(String host) => _t('已配对 $host', 'Paired with $host');
  String get notifications => _t('通知设置', 'Notifications');
  String get general => _t('通用设置', 'General');
  String get aboutNomi => _t('关于 Nomi', 'About Nomi');
  String get help => _t('帮助与反馈', 'Help & feedback');
  String get revokeThisPhone => _t('撤销本机', 'Revoke this phone');
  String get version => _t('版本', 'Version');
  String get aboutBody => _t(
    'Nomi 手机 App 让你在手机上跟进电脑上的 AI 会话：看进度、批准操作、随时叫停。所有工作仍在你的电脑上运行。',
    'Nomi for phone lets you follow the AI sessions on your computer: watch progress, approve actions and stop runs. All the work still happens on your computer.',
  );
  String get placeholderArt => _t(
    '界面插画为占位素材，正式发布前会替换。',
    'Illustrations are placeholders and will be replaced before release.',
  );
  String get revokeMeFooter => _t(
    '撤销后电脑会删除这台手机的凭据，之后要重新配对。',
    'The computer deletes this phone\'s credential; you will need to pair again.',
  );
  String get myComputer => _t('连接的电脑', 'Computer');
  String get pairedPhones => _t('已配对的手机', 'Paired phones');

  // ---- runtime switch & new session ----
  String get switchRuntimeTitle => _t('切换执行底座', 'Switch runtime');
  String get switchRuntimeSub =>
      _t('在内置对话与已配置的 CLI 间切换', 'Switch between Nomi and configured CLI agents');
  String get newSessionSub =>
      _t('选择底座与项目目录开启新对话', 'Choose a runtime and project folder');
  String get runtimeSectionTitle => _t('执行底座', 'Runtime');
  String get runtimeCurrent => _t('当前底座', 'Current');
  String get runtimeConfirmSwitch => _t('切换底座', 'Switch runtime');
  String get runtimeConfirmCreate => _t('开始对话', 'Start chat');
  String get runtimeProjectTitle => _t('项目文件夹', 'Project folder');
  String get projectRequiredBadge => _t('必选', 'Required');
  String get projectOptionalBadge => _t('可选', 'Optional');
  String get selectProjectPlaceholder =>
      _t('请选择项目文件夹', 'Choose a project folder');
  String get runtimeNeedsProject => _t(
    '电脑端尚未添加可用项目文件夹，请先在电脑端添加项目',
    'No project folder on the computer yet. Add one on the computer first.',
  );
  String get runtimeOnlineRequired =>
      _t('请先连接电脑后再切换底座', 'Connect to your computer to switch runtime');
  String get newSessionOnlineRequired =>
      _t('请先连接电脑后再新建会话', 'Connect to your computer to start a new chat');
  String get runtimeSessionTitleHint =>
      _t('会话标题（可选）', 'Session title (optional)');
  String get runtimeSwitchedNotice => _t('已切换底座', 'Runtime switched');
  String get runtimeLoading =>
      _t('正在读取电脑端可用底座…', 'Loading available runtimes…');
  String get runtimeLoadFailed => _t(
    '读取底座列表失败，请确认电脑端已更新并重试',
    'Could not load runtimes. Check your computer app is up to date.',
  );
  String get runtimeNeedsDesktopUpgrade => _t(
    '请先重启或更新电脑端 Nomi 以启用底座切换与新建会话',
    'Restart or update Nomi on your computer to switch runtimes or create chats.',
  );
  String get desktopUpgradeRequired => _t(
    '当前连接的电脑端版本不支持此功能，请升级桌面端或配对连接最新开发版 Nomi',
    'Your connected desktop app does not support this feature. Update Nomi Desktop or pair with the latest dev build.',
  );

  // ---- Dynamic Island / Live Updates ----
  String get liveIsland => _t('灵动岛与实时状态条', 'Dynamic Island & Live Updates');
  String get liveIslandSub => _t(
    '任务运行或待确认时在系统灵动岛与流体云胶囊实时显示',
    'Mirror active runs and approvals on Dynamic Island & Live Updates',
  );
  String get liveIslandFooter => _t(
    '支持系统实时活动的设备优先使用原生灵动岛 / 流体云；其余场景会在应用顶部显示兜底状态条。',
    'Uses native Dynamic Island / Live Updates when permitted, with an in-app pill fallback elsewhere.',
  );
  String get systemLiveUpdates =>
      _t('系统流体云 / 实时通知权限', 'System Live Updates permission');
  String get liveUpdatesReadySub => _t(
    '系统已允许实况胶囊显示（已关闭重复应用内状态条）',
    'System live capsule enabled (in-app duplicate hidden)',
  );
  String get liveUpdatesPermissionSub => _t(
    '未授予通知或实况权限，点击开启以启用系统流体云',
    'Notification or promoted permission missing; tap to enable',
  );
  String get backgroundKeepAlive =>
      _t('后台保活（防止切换后断连）', 'Background keep-alive');
  String get backgroundKeepAliveReadySub => _t(
    '已加入不受电池优化限制，切后台会尽量保持连接（进程被杀后需重新打开 App 或依赖推送）',
    'Battery optimization ignored; background keep-alive is best-effort (reopen app or use push after process death)',
  );
  String get backgroundKeepAliveNeedsSub => _t(
    '系统省电策略可能会冻结后台联网，点击允许后台不受限运行',
    'Battery restriction may freeze relay in background; tap to allow',
  );
  String get keepAliveDialogTitle =>
      _t('开启后台保活', 'Keep connection alive in background');
  String get keepAliveDialogIntro => _t(
    '部分国产手机（如一加 ColorOS、MIUI 等）会在切后台 5 秒后冻结进程并断开中继连接，建议完成以下设置：',
    'Some Android systems freeze background apps and close the relay after ~5s. Complete these steps:',
  );
  String get keepAliveStepBatteryTitle =>
      _t('1. 不受电池优化限制', '1. Ignore battery optimization');
  String get keepAliveStepBatteryAction => _t('去允许', 'Allow');
  String get keepAliveStepRomTitle =>
      _t('2. 允许完全后台行为与自启动', '2. Allow unrestricted background & auto-launch');
  String get keepAliveStepRomBody => _t(
    '不同品牌入口不同（小米自启动、华为/荣耀应用启动管理、OPPO/一加/ColorOS 后台活动、vivo 后台高耗电等）。点按钮直达系统页，开启「允许完全后台行为 / 自启动」，并在近期任务中锁定 Nomi。',
    'OEM menus differ (Xiaomi autostart, Huawei/Honor app launch, OPPO/OnePlus background activity, vivo background power). Tap to open the system page, allow unrestricted background / auto-start, and lock Nomi in Recents.',
  );
  String get keepAliveOpenAppDetails =>
      _t('打开后台/自启动设置', 'Open background / auto-start settings');
  String get keepAliveDialogDismiss => _t('暂不提醒', 'Not now');
  String get keepAliveDialogDone => _t('知道了', 'Got it');
  String get statusEnabled => _t('已开启', 'Enabled');
  String get statusNeedsSetup => _t('去开启', 'Enable');
  String get islandApprovalPending => _t('待确认操作', 'Action pending');
  String get islandRunning => _t('正在执行', 'Running');
  String get islandDone => _t('本轮已完成', 'Turn finished');
  String get islandFailed => _t('任务失败', 'Task failed');
  String get islandQuickApprove => _t('批准', 'Approve');
  String get quickApproveDone =>
      _t('已通过远程通知批准操作', 'Approved from quick action');
  String get quickRejectDone => _t('已通过远程通知拒绝操作', 'Rejected from quick action');
  String get quickActionSkipped =>
      _t('请进入会话页面处理此请求', 'Open the chat to handle this request');

  // ---- Workspace Diff & Changes ----
  String get diffChipLabel => _t('改动', 'Changes');
  String get diffTitle => _t('工作区文件改动', 'Workspace changes');
  String get diffEmpty =>
      _t('当前工作区没有未提交的改动', 'No uncommitted changes in this workspace');
  String get diffUnavailable =>
      _t('当前会话没有关联的 Git 工作区', 'No Git repository attached to this session');
  String diffFilesCount(int n) =>
      _t('$n 个文件改动', n == 1 ? '1 file changed' : '$n files changed');
  String get diffTruncatedNotice => _t(
    '部分过长改动已截断，请在电脑端查看完整 Diff',
    'Large patches were truncated; view full diff on computer',
  );

  // ---- Granular Approvals, Traces & Multimodal Composer ----
  String get planApproveReady => _t(
    '可以直接在手机端确认执行此计划',
    'You can approve this plan directly from your phone',
  );
  String get planModeManual => _t('逐步确认执行', 'Confirm steps');
  String get planModeAuto => _t('自动允许改文件', 'Auto-accept edits');
  String get allowForSession => _t('本会话始终允许', 'Allow for session');
  String get rejectWithFeedback => _t('附修改建议并拒绝', 'Reject with note');
  String get rejectFeedbackHint =>
      _t('告诉智能体为什么拒绝或如何调整…', 'Tell the agent what to change instead…');
  String get sendRejection => _t('发送拒绝说明', 'Send rejection');
  String get attachImage => _t('添加图片', 'Attach image');
  String get removeImage => _t('移除图片', 'Remove image');
  String get slashCommands => _t('快捷指令', 'Quick commands');
  String get voiceInput => _t('语音输入', 'Voice dictation');
  String get voiceListening => _t('正在聆听，点击停止…', 'Listening, tap to stop…');
  String get voiceRecordingHint =>
      _t('正在录音，再次点击麦克风结束并转写…', 'Recording… tap mic again to transcribe');
  String get voiceTranscribing => _t('正在识别语音…', 'Transcribing voice…');
  String get voicePermissionDenied => _t(
    '需要麦克风权限才能使用语音输入',
    'Microphone permission is required for voice input',
  );
  String get voiceDesktopRequired => _t(
    '当前手机无系统语音服务，需连接支持语音转写的电脑端或使用输入法语音',
    'No system speech service on this phone. Connect to a desktop with voice transcription enabled or use keyboard dictation.',
  );
  String get voiceUnavailable => _t(
    '当前设备不支持语音输入或未授权麦克风',
    'Speech recognition unavailable or permission denied',
  );
  String get loadOlder => _t('加载更早的消息', 'Load earlier messages');
  String get loadingOlder => _t('正在加载更早的消息…', 'Loading earlier messages…');
  String get searchSessions => _t('搜索会话', 'Search chats');
  String get searchSessionsHint =>
      _t('搜索标题、底座或项目…', 'Search chats, runtime or project…');
  String get noMatchingSessions => _t('没有匹配的会话', 'No matching chats');
  String get allProjectsFilter => _t('全部项目', 'All projects');
  String get noProjectOption => _t('不绑定项目文件夹', 'No project folder');
  String get noProjectOptionSub => _t(
    '以通用对话方式运行，无需访问本地代码仓库',
    'General chat without workspace folder binding',
  );
  String get agentTaskLabel => _t('子智能体', 'Subagent');
  String get stoppedTag => _t('已停止', 'Stopped');

  // ---- Session context ----
  String get contextTitle => _t('会话上下文', 'Session context');
  String get contextTooltip => _t('查看上下文用量', 'Inspect context usage');
  String get contextOverWindow => _t('已超窗口', 'Over window');
  String contextCacheHit(int pct) => _t('缓存命中 $pct%', 'Cache hit $pct%');
  String get contextBasisActual => _t('实时上报', 'Reported');
  String get contextBasisEstimate => _t('本地估算', 'Estimated');
  String get contextCompacted => _t('已压缩', 'Compacted');
  String contextMessagesCount(int n) =>
      _t('$n 条消息', n == 1 ? '1 message' : '$n messages');
  String get contextBreakdownTitle => _t('上下文构成', 'Context breakdown');
  String get contextEmptyHint => _t(
    '当前会话还没有消息，发送后将在此显示上下文占用与构成明细。',
    'No messages yet. Context usage and breakdown will appear here once the chat starts.',
  );
  String get contextEstimateNote => _t(
    '当前会话暂无模型上报的真实上下文用量，以下为估算值。',
    'No reported context usage yet; showing an estimate.',
  );
  String get contextUnclassifiedNote => _t(
    '未分类部分可能包含系统指令、工具定义、图片和未展示的工具结果。',
    'Unclassified context may include instructions, tool definitions, images and hidden tool results.',
  );
  String get contextWidenedNote => _t(
    '当前上下文窗口已按实际用量自动扩档估算。',
    'Window size was widened automatically to fit usage.',
  );
  String get contextDefaultWindowNote => _t(
    '未识别当前模型窗口，暂按默认窗口估算。',
    'Unknown model window; assuming the default window.',
  );
  String get contextCompactAction =>
      _t('压缩上下文 (/compact)', 'Compact context (/compact)');
  String get contextViewQuota => _t('查看底座额度', 'View quota');
  String contextCategoryLabel(String key) => switch (key) {
    'unclassified' => _t('未分类（估算）', 'Unclassified (estimated)'),
    'system' => _t('系统提示 / 工具 / 记忆', 'System / tools / memory'),
    'systemPrompt' => _t('系统提示', 'System prompt'),
    'toolDefs' => _t('工具定义', 'Tool definitions'),
    'memory' => _t('长期记忆', 'Long-term memory'),
    'user' => _t('用户消息', 'User'),
    'assistant' => _t('助手回复', 'Assistant'),
    'tools' => _t('工具调用', 'Tools'),
    'thinking' => _t('思考过程', 'Thinking'),
    _ => key,
  };

  // ---- Model selector, reasoning depth & subscription quotas ----
  String get modelSelectTitle => _t('选择模型与思考深度', 'Model & Thinking');
  String get modelSearchHint => _t('搜索模型或供应商…', 'Search models or providers…');
  String get modelFollowDefault => _t('跟随默认模型', 'Follow default');
  String get modelFollowDefaultSub =>
      _t('由当前底座或全局路由自动决定', 'Uses the default runtime model');
  String get modelEmpty =>
      _t('暂无可选模型，请检查电脑端供应商或 CLI 登录状态', 'No models available');
  String get modelLoading => _t('正在同步可用模型列表…', 'Loading available models…');
  String get modelAutoEffortNote => _t(
    '当前模型由系统自动调度思考深度',
    'Thinking depth is chosen automatically by this model',
  );
  String get thinkingDepthLabel => _t('思考深度', 'Thinking depth');
  String get sourceOfficial => _t('官方账号', 'Official');
  String get sourceLocal => _t('本机登录', 'Local login');
  String get sourceThirdParty => _t('第三方 API', 'Third-party');
  String get accountLabel => _t('账号', 'Account');
  String get localSignedIn => _t('本机 CLI 已登录', 'Local CLI signed in');
  String get localNotSignedIn =>
      _t('电脑端本机 CLI 尚未登录，请先在电脑端完成登录', 'Not signed in locally on the computer');
  String get quotaTitle => _t('账号与订阅额度', 'Account Quotas');
  String get quotaSub => _t(
    '查看 Antigravity / Claude / Codex / Grok 剩余额度',
    'Check subscription quota windows',
  );
  String get quotaRefresh => _t('刷新额度', 'Refresh');
  String get quotaRefreshing => _t('正在刷新…', 'Refreshing…');
  String get quotaExhausted => _t('已达限额', 'Limit reached');
  String get quotaEmpty => _t(
    '暂无订阅额度快照，点右上角刷新从电脑端获取',
    'No quota snapshot yet. Tap refresh to fetch.',
  );
  String quotaRemaining(int pct) => _t('剩余 $pct%', '$pct% left');
  String quotaThrottled(int secs) =>
      _t('请求过于频繁，${secs}s 后可重试', 'Throttled, retry in ${secs}s');

  // ---- Ask User Question Card ----
  String get questionTitle => _t('想问你', 'Quick question');
  String questionTimeLeft(String mmss) => _t('还剩 $mmss', '$mmss left');
  String get questionMultiHint => _t('可多选', 'Select all that apply');
  String get questionCustomHint => _t('自己写一个', 'Type your own answer');
  String get questionDetailsHint =>
      _t('再补充一点（可选）', 'Add extra context (optional)');
  String get questionSkip => _t('先跳过', 'Skip');
  String get questionNext => _t('下一题', 'Next');
  String get questionSubmit => _t('提交回答', 'Submit');
  String questionPage(int cur, int total) => '$cur / $total';
  String get questionFailed =>
      _t('提交回答失败，请重试', 'Could not submit answer, try again');

  // ---- Workspace Folder Browser ----
  String get folderPickerTitle => _t('选择电脑工作目录', 'Choose computer folder');
  String get folderBrowseComputer => _t('浏览电脑文件夹…', 'Browse computer folders…');
  String get folderSavedProjects => _t('常用项目', 'Saved projects');
  String get folderBrowseTab => _t('浏览目录', 'Browse');
  String get folderQuickLocations => _t('快捷位置', 'Locations');
  String get folderShortcutsTitle => _t('电脑常用位置', 'Quick locations');
  String get folderUpLevel => _t('上一级', 'Up');
  String get folderSearchHint => _t('筛选当前目录下的文件夹…', 'Filter subfolders…');
  String folderSelectCurrent(String name) => _t('选择「$name」', 'Use "$name"');
  String get folderUseCurrent => _t('选择此目录', 'Use folder');
  String get folderSelectPrompt =>
      _t('请先进入具体子文件夹后再选择', 'Open a specific subfolder to select');
  String get folderEmpty => _t('当前目录下没有子文件夹', 'No subfolders here');
  String get folderUnbound => _t('选择文件夹', 'Folder');
  String get folderAddedBadge => _t('已添加', 'Saved');
  String get folderLoadFailed =>
      _t('读取电脑文件夹失败', 'Could not list computer folders');
  String get folderSwitchedNotice =>
      _t('已更新会话工作目录', 'Updated session workspace folder');
  String get folderCreateNewSession =>
      _t('用此文件夹新建会话', 'New session in this folder');

  // ---- Unified Runtime & Model Workbench ----
  String get runtimeAndModelTitle => _t('底座与模型', 'Runtime & Model');
  String get allProvidersLabel => _t('全部', 'All');
  String get vendorAllLabel => _t('全部厂商', 'All vendors');
  String get vendorOtherLabel => _t('其他', 'Other');
  String get quotaExpandLabel => _t('展开', 'Details');
  String get quotaCollapseLabel => _t('收起', 'Hide');
  String get runtimeSectionLabel => _t('执行底座', 'Runtime');
  String switchToRuntimeBtn(String name) => _t('仅切换到 $name', 'Switch to $name');
  String get bindFolderToUseCli =>
      _t('该底座需要绑定电脑工作目录后才可使用', 'Select a computer folder to use this runtime');
  String get pickFolderAction => _t('选择电脑文件夹', 'Choose folder');
  String get viewAllQuotas => _t('全部额度', 'All quotas');

  // ---- Minimal Transcript Mode ----
  String minimalStepsWorked(String dur, int count) =>
      _t('已处理 $dur · $count 步', 'Worked $dur · $count steps');
  String minimalStepsDone(int count) => _t('已完成 $count 步', '$count steps');
  String minimalStepsRunning(int count, String action) => action.isNotEmpty
      ? _t('第 $count 步 · $action', 'Step $count · $action')
      : _t('第 $count 步', 'Step $count');
  String get minimalStepThinking => _t('思考中', 'Thinking');
  String minimalStepTool(String name) => _t('调用 $name', 'Running $name');
  String minimalStepsErrors(int count) => _t('$count 处异常', '$count failed');
  String quotaUpdatedAgo(double? updatedAtMs) {
    if (updatedAtMs == null || updatedAtMs <= 0) return '';
    final diffMin =
        ((DateTime.now().millisecondsSinceEpoch - updatedAtMs) / 60000).floor();
    if (diffMin <= 0) return _t('刚刚更新', 'Updated just now');
    if (diffMin < 60) return _t('$diffMin 分钟前更新', '${diffMin}m ago');
    final h = diffMin ~/ 60;
    return _t('$h 小时前更新', '${h}h ago');
  }

  String effortLabel(String effort) {
    switch (effort.trim().toLowerCase()) {
      case 'minimal':
        return _t('极简', 'Minimal');
      case 'low':
        return _t('轻度', 'Low');
      case 'medium':
        return _t('中', 'Medium');
      case 'high':
        return _t('高', 'High');
      case 'xhigh':
        return _t('极高', 'Extra high');
      case 'max':
        return _t('最高', 'Max');
      case 'ultra':
        return _t('ultra', 'Ultra');
      case 'on':
        return _t('思考开', 'On');
      default:
        return effort;
    }
  }

  String sendError(Object err) {
    if (err is RpcError) {
      if (err.code == 'DISCONNECTED' ||
          err.code == 'TIMEOUT' ||
          err.code == 'UNREACHABLE') {
        return _t(
          '已断开连接，请确认电脑在线后重试',
          'Disconnected. Check your computer is online and try again.',
        );
      }
      if (err.code == 'NOT_FOUND') {
        return _t(
          '电脑端未找到该会话（可能已删除或重启电脑端可恢复）',
          'Session not found on the computer',
        );
      }
      final msg = err.message.trim();
      if (msg.isNotEmpty) {
        if (msg == 'this conversation is not using the managed runtime') {
          return _t(
            '请更新或重启电脑端 Nomi，使旧对话支持从手机续聊',
            'Update or restart Nomi on your computer to reply to this chat',
          );
        }
        return _t('发送失败：$msg', 'Send failed: $msg');
      }
      return _t('发送失败（${err.code}）', 'Send failed (${err.code})');
    }
    return sendFailed;
  }

  // ---- Agents Board, Swarm & Continuous Tasks ----
  String get agentsBoardTitle => _t('Agent 看板', 'Agents Board');
  String get agentsBoardCardSub =>
      _t('运行中的助手、资源负载与蜂群拓扑', 'Running agents, load & swarm topology');
  String get tasksCenterTitle => _t('任务与定时', 'Tasks & Schedules');
  String get tasksCenterCardSub =>
      _t('后台与定时任务队列、审批与轨迹日志', 'Background tasks, schedules & logs');
  String get fleetViewAgents => _t('Agent 列表', 'Agents');
  String get fleetViewSwarms => _t('蜂群拓扑', 'Swarms');
  String get fleetAutoPause => _t('内存紧张自动暂停', 'Auto-pause on memory load');
  String get fleetPolicyLabel => _t('并发策略', 'Concurrency policy');
  String fleetPolicyName(String mode) => switch (mode) {
    'saver' => _t('省资源', 'Saver'),
    'balanced' => _t('均衡', 'Balanced'),
    'max' => _t('全速', 'Max'),
    _ => mode,
  };
  String fleetPressureLabel(String p) => switch (p) {
    'normal' => _t('内存正常', 'Mem normal'),
    'warn' => _t('内存偏高', 'Mem elevated'),
    'critical' => _t('内存紧张', 'Mem critical'),
    _ => _t('负载', 'Load'),
  };
  String get fleetColTodo => _t('待进行', 'Queued');
  String get fleetColRunning => _t('运行中', 'Running');
  String get fleetColPaused => _t('已暂停', 'Paused');
  String get fleetColDone => _t('已完成', 'Done');
  String get fleetPauseAction => _t('暂停', 'Pause');
  String get fleetResumeAction => _t('继续', 'Resume');
  String get fleetArchiveAction => _t('归档', 'Archive');
  String get fleetOpenChat => _t('进入会话', 'Open chat');
  String get fleetEmptyTitle => _t('暂无活跃 Agent', 'No active agents');
  String get fleetEmptyBody => _t(
    '当你委派后台任务或启动蜂群时，各 Agent 的状态与资源会显示在这里。',
    'Delegated agents and running sessions appear here.',
  );
  String get fleetDispatchSwarm => _t('派出蜂群', 'Dispatch Swarm');
  String get fleetDispatchSwarmGoalHint =>
      _t('输入蜂群协作总目标…', 'Enter swarm collaboration goal…');
  String get fleetStartSwarmBtn => _t('新建并启动蜂群', 'Start Swarm');
  String fleetSwarmsBanner(int clusters, int nomis, int workers) => _t(
    '$clusters 组蜂群 · $nomis 主对话 · $workers 子代理',
    '$clusters swarm(s) · $nomis hub(s) · $workers worker(s)',
  );

  String get swarmModeLabel => _t('蜂群', 'Swarm');
  String get swarmShortLabel => _t('蜂群', 'Swarm');
  String get orchestraModeLabel => _t('编排', 'Orchestra');
  String get joinableLabel => _t('可被蜂群', 'Joinable');
  String get joinableEnabledNotice =>
      _t('已标记「可被蜂群」，同工作区蜂群可见并可问询/续接', 'Marked joinable by workspace swarms');
  String get joinableDisabledNotice =>
      _t('已取消「可被蜂群」状态', 'Removed joinable status');
  String get joinableEnableConfirm => _t('开启可被蜂群', 'Enable Joinable');
  String get joinableRolePromptBtn => _t('角色提示词', 'Role prompt');
  String get joinableRolePromptTitle =>
      _t('开启「可被蜂群」并设置角色提示词', 'Enable Swarm Joinable & Role Prompt');
  String get joinableRolePromptDesc => _t(
    '选填本会话职责与被调用规则，将披露给同工作区蜂群并在被只读问询或自动交接唤醒时注入提示词；也可留空直接开启。',
    'Optionally describe this chat\'s specialty and contract for workspace swarms and prompt injection, or leave empty to enable.',
  );
  String get joinableRolePromptHint => _t(
    '例如：专职集成测试与回归：收到研发交接后执行端到端与契约验证，发现问题回传来源对话，不改业务源码。',
    'e.g. Dedicated QA: run E2E & contract tests on handoff, report failures back without editing app code.',
  );
  String get joinableRolePromptSaved =>
      _t('已保存蜂群角色提示词', 'Swarm role prompt saved');
  String get save => _t('保存', 'Save');
  String swarmJoinablesTitle(int n) =>
      _t('待命可被蜂群对话 ($n)', 'Standby joinable chats ($n)');
  String get swarmOverviewEmptyTitle => _t('还没有蜂群编组', 'No swarm clusters yet');
  String get swarmOverviewEmptyBody => _t(
    '在对话内将「编排」切为「蜂群」，或用 @点名其他主对话，即可组成多主协作蜂群。',
    'Switch Orchestra to Swarm or @mention another chat to collaborate.',
  );
  String swarmTurnsStat(int n) => _t('$n 轮', '$n turns');
  String swarmWorkersStat(int n) => _t('$n 成员', '$n workers');
  String swarmOverlapWarning(int n) =>
      _t('$n 个并行蜂群改动重叠', '$n overlapping swarm(s)');
  String swarmOverlapDetail(String list) => _t(
    '其他活跃蜂群也在修改相同文件：$list',
    'Other active swarms are editing overlapping files: $list',
  );
  String get swarmDrawerTitle => _t('蜂群协作与拓扑', 'Swarm Collaboration');
  String get swarmTabTrace => _t('调用轨迹', 'Call trace');
  String get swarmTabBoard => _t('消息板与协作', 'Board & Peers');
  String get swarmAllNodes => _t('全部节点', 'All nodes');
  String get swarmHopsEmpty => _t('暂无调用轨迹记录', 'No call hops recorded yet');
  String get swarmActionDispatch => _t('派发', 'Dispatch');
  String get swarmActionHandoff => _t('交接', 'Handoff');
  String get swarmActionReview => _t('互审', 'Review');
  String get swarmActionReport => _t('汇报', 'Report');
  String get swarmActionQuestion => _t('提问', 'Question');
  String get swarmActionDecision => _t('裁决', 'Decision');
  String get swarmActionConsult => _t('只读问询', 'Consult');
  String get swarmActionPeerNotify => _t('跨主通知', 'Cross-chat');
  String get swarmActionGuard => _t('护栏暂停', 'Guard');
  String get swarmActionMerge => _t('合并改动', 'Merge');
  String swarmActionLabel(String action) => switch (action) {
    'dispatch' => swarmActionDispatch,
    'handoff' => swarmActionHandoff,
    'review' => swarmActionReview,
    'report' => swarmActionReport,
    'question' => swarmActionQuestion,
    'decision' => swarmActionDecision,
    'consult' => swarmActionConsult,
    'peer_notify' => swarmActionPeerNotify,
    'guard' => swarmActionGuard,
    'merge' => swarmActionMerge,
    _ => action,
  };
  String get swarmWokenBadge => _t('已唤醒', 'Woken');
  String get swarmBoardInputHint =>
      _t('向消息板插话，可 @成员名 唤醒…', 'Post to board; @worker to wake…');
  String get swarmBoardEmpty => _t('消息板暂无动态', 'No board posts yet');
  String get swarmMergeBtn => _t('合并改动', 'Merge changes');
  String get swarmStopBtn => _t('停止蜂群', 'Stop swarm');
  String swarmMergeDone(int n) => _t('已合并 $n 个文件', 'Merged $n file(s)');
  String swarmMergeConflict(String err) =>
      _t('合并存在冲突：$err', 'Merge conflict: $err');
  String get swarmPeersTitle => _t('联结协作对话', 'Linked Chats');
  String get swarmLinkPeerBtn => _t('联结', 'Link');
  String get swarmUnlinkBtn => _t('解绑', 'Unlink');
  String get swarmNotifyPeerBtn => _t('通知/续接', 'Notify / Handoff');
  String swarmNotifySent(String title) =>
      _t('已向「$title」发送通知', 'Sent notification to "$title"');
  String get swarmAutoWakeToggle => _t('允许自动唤醒续接目标对话', 'Auto-wake target chat');
  String get swarmInboxTitle => _t('跨主对话通知', 'Cross-chat Notice');
  String swarmInboxFrom(String from) => _t('来自「$from」', 'From "$from"');
  String get swarmInboxWakeBtn => _t('让 Nomi 续接', 'Continue with Nomi');
  String get swarmInboxDismissBtn => _t('忽略', 'Dismiss');
  String get atPeerHeader => _t('点名对话加入蜂群', '@Mention chat into swarm');
  String get peerSearchHint => _t('搜索对话标题或目录…', 'Search chats or folders…');

  String get tasksFilterAll => _t('全部', 'All');
  String get tasksFilterInbox => _t('待我处理', 'Needs you');
  String get tasksFilterRunning => _t('运行中', 'Running');
  String get tasksFilterEnded => _t('已结束', 'Ended');
  String get tasksEmptyTitle => _t('暂无持续任务', 'No continuous tasks');
  String get tasksEmptyBody => _t(
    '点击右上角新建后台或定时任务，或从对话里将长耗时工作转交后台执行。',
    'Create a background or scheduled task from here.',
  );
  String get tasksNewBtn => _t('新建任务', 'New Task');
  String get tasksTitleField => _t('任务标题', 'Task title');
  String get tasksGoalField => _t('具体执行目标…', 'What should this task do…');
  String get tasksScheduleLabel => _t('执行方式', 'Schedule');
  String get tasksScheduleOnce => _t('立即运行一次', 'Run once now');
  String get tasksScheduleHourly => _t('每小时自动运行', 'Every hour');
  String get tasksScheduleDaily => _t('每天自动运行', 'Every day');
  String get tasksProjectOptional => _t('关联项目（可选）', 'Project (optional)');
  String get tasksNoProject => _t('不限制项目', 'No project');
  String get tasksCreateSubmit => _t('创建任务', 'Create Task');
  String get tasksRunNow => _t('立即运行', 'Run now');
  String get tasksAccept => _t('验收通过', 'Accept');
  String get tasksCancel => _t('取消', 'Cancel');
  String get tasksAck => _t('已知悉', 'Acknowledge');
  String get tasksTraceTitle => _t('最近运行日志', 'Recent Trace');
  String get tasksOpenOriginChat => _t('查看来源对话', 'Open source chat');
  String taskStatusLabel(String st) => switch (st) {
    'idle' => _t('待机', 'Idle'),
    'queued' => _t('排队中', 'Queued'),
    'running' => _t('运行中', 'Running'),
    'waiting_user' => _t('待审批', 'Waiting'),
    'needs_reconcile' => _t('待核对', 'Reconcile'),
    'awaiting_accept' => _t('待验收', 'Awaiting accept'),
    'done' => _t('已完成', 'Done'),
    'failed' => _t('失败', 'Failed'),
    'cancelled' => _t('已取消', 'Cancelled'),
    'expired' => _t('已过期', 'Expired'),
    _ => st,
  };

  // ---- Bots & Mobile Bot Mode ----
  String get tabBots => _t('Bots', 'Bots');
  String get botsTitle => _t('Bots', 'Bots');
  String get botsSearchHint =>
      _t('搜索 Bot、触发器或描述…', 'Search bots, triggers, or description…');
  String get botsEmptyTitle => _t('还没有 Bot', 'No bots yet');
  String get botsEmptyBody => _t(
    '用一句话对话即可创建一个轻量 Bot；复杂编排与外部连接器可在电脑端配置。',
    'Describe a bot in chat to create a lightweight assistant. Build complex DAG workflows on your computer.',
  );
  String get botsCreateFirst => _t('对话创建 Bot', 'Create Bot via Chat');
  String get botsFilterAll => _t('全部', 'All');
  String get botsFilterRunning => _t('运行中', 'Running');
  String get botsFilterWaiting => _t('待审批', 'Waiting');
  String get botsFilterFailed => _t('失败', 'Failed');
  String get botsFilterDisabled => _t('已停用', 'Disabled');
  String get botsWaitingSection => _t('等你审批', 'Waiting on you');
  String get botsMySection => _t('我的 Bots', 'My Bots');
  String get botsInboxTitle => _t('HITL 审批收件箱', 'Approval Inbox');
  String get botsInboxEmpty => _t('暂无待审批请求', 'No pending approvals');
  String get botsInboxEmptyBody => _t(
    '当 Bot 触发人工审批门或外部写操作时，审批卡会出现在这里。',
    'Approval requests appear here when a Bot pauses for confirmation.',
  );
  String get botsReviewAction => _t('查看并处理', 'Review');
  String botsWorkflowCount(int n) => _t('$n 个任务流', '$n workflows');
  String botsPendingCount(int n) => _t('$n 条待审批', '$n pending');
  String botsDlqCount(int n) => _t('$n 条失败任务', '$n failed');
  String get botsTaintedNotice => _t(
    '此操作使用了外部数据，请仔细核对目标与参数。',
    'This action uses external data. Verify the target and parameters carefully.',
  );
  String get botsEditParams => _t('查看 / 修改参数', 'Inspect / Edit Params');
  String get botsEditParamsTitle => _t('修改拟执行参数', 'Edit Action Parameters');
  String botsParallelApprovals(int n) => _t(
    '还有 $n 项待审批，全部处理完本轮才会继续',
    '$n approvals pending. This turn continues after all are resolved.',
  );
  String get botsPreviousApproval => _t('上一项审批', 'Previous Approval');
  String get botsNextApproval => _t('下一项审批', 'Next Approval');
  String get botsViewAllDetails => _t('查看全部', 'View All');
  String get botsApprovalDetailsTitle =>
      _t('审批详情（只读）', 'Approval Details (Read Only)');
  String get botsClippedParamsNotice => _t(
    '手机端展示的是裁剪后的参数，修改会丢失字段，请到电脑端编辑。',
    'These parameters were clipped for mobile. Editing would lose fields. Edit them on your computer.',
  );
  String get botsApprovalUnavailable => _t(
    '该审批已失效或已被处理，正在刷新待办。',
    'This approval expired or was already handled. Refreshing pending items.',
  );
  String get botsApprovalSummaryLabel => _t('摘要', 'Summary');
  String get botsTargetActionLabel => _t('目标操作', 'Target Action');
  String get botsNodeIdLabel => _t('节点 ID', 'Node ID');
  String get botsImpactDiffLabel => _t('操作参数', 'Impact Diff');
  String get botsAllowedActionsLabel => _t('允许操作', 'Allowed Actions');
  String get botsTaintedLabel => _t('使用外部数据', 'Uses External Data');
  String botsTaintedValue(bool value) => value ? _t('是', 'Yes') : _t('否', 'No');
  String get botsCreatedAtLabel => _t('创建时间', 'Created At');
  String get botsRawJson => _t('原始 JSON', 'Raw JSON');
  String get botsFormView => _t('表单视图', 'Form View');
  String get botsRestoreParams => _t('恢复原值', 'Restore');
  String get botsMissingParams => _t(
    '缺少原有参数字段，请修改值而不要删除字段。',
    'Original fields cannot be removed; edit values only.',
  );
  String get botsInvalidJson =>
      _t('请输入合法的 JSON 对象', 'Enter a valid JSON object');
  String get botsApproveAction => _t('批准执行', 'Approve');
  String get botsEditApproveAction => _t('按修改批准', 'Approve Edited');
  String get botsRejectAction => _t('打回…', 'Reject…');
  String get botsRejectSubmit => _t('带意见打回', 'Reject with Feedback');
  String get botsRejectHint =>
      _t('说明需要修改的地方（必填）…', 'Explain what needs to change (required)…');
  String get botsAbortAction => _t('中止此次运行', 'Abort Run');
  String get botsAbortConfirmTitle => _t('中止这次运行？', 'Abort this run?');
  String get botsAbortConfirmBody =>
      _t('运行将立即终止且无法恢复。', 'The run will stop immediately and cannot resume.');
  String get botsOpenBotChat => _t('进入 Bot 对话', 'Open Bot Chat');
  String get botsRouteAuto => _t('自动识别', 'Auto Route');
  String get botsRouteChat => _t('仅聊天', 'Chat Only');
  String get botsRouteModeTitle => _t('选择对话模式或任务流', 'Select Mode or Workflow');
  String get botsQuickRun => _t('运行任务', 'Run');
  String botsRunNamed(String name) => _t('运行「$name」', 'Run "$name"');
  String get botsShowExample => _t('示例', 'Example');
  String get botsExampleLabel => _t('示例预览 · 未运行', 'Example preview · not run');
  String get botsExampleUse => _t('填入输入框', 'Use in input');
  String get botsChatHint => _t('给 Bot 发消息…', 'Message this Bot…');
  String get botsWorkflowHint =>
      _t('输入任务内容，发送后运行工作流…', 'Enter task input to run workflow…');
  String get botsBufferedNotice =>
      _t('消息已加入队列，等待合并处理。', 'Message buffered for batch/reactive execution.');
  String get botsPausedBanner => _t('Bot 当前已停用', 'Bot is paused');
  String get botsEnableNow => _t('立即启用', 'Enable');
  String get botsEditRetry => _t('编辑后重试', 'Edit & Retry');
  String get botsDesktopHint => _t(
    '如需修改工作流或连接器，请前往电脑端 Bot 编排。',
    'Edit workflows or connectors in desktop Bot Studio.',
  );
  String get botsRunningStep => _t('正在执行流程…', 'Running workflow…');
  String get botsWaitingApproval =>
      _t('流程已暂停，等待你的审批', 'Waiting for your approval');
  String get botsRunCancelled => _t('运行已取消', 'Run cancelled');
  String get botsRunFailed => _t('运行失败', 'Run failed');
  String get botsEmptyOutput =>
      _t('运行已完成（无文本输出）', 'Completed with no text output');
  String get botsRunDetails => _t('详情', 'Details');
  String get botsTimelineTitle => _t('运行步骤详情', 'Run Step Timeline');
  String get botsReplayFromHere => _t('从此处重放', 'Replay from here');
  String get botsReplayConfirmTitle =>
      _t('从此步骤重新执行？', 'Replay from this step?');
  String get botsReplayConfirmBody =>
      _t('将基于此检查点启动一次新的运行。', 'Starts a new run reusing prior checkpoints.');
  String get botsStepInput => _t('步骤输入', 'Step Input');
  String get botsStepOutput => _t('步骤输出', 'Step Output');
  String get botsStepError => _t('步骤错误', 'Step Error');
  String get botsStepPorts => _t('命中端口', 'Ports');
  String get botsDetailTitle => _t('Bot 详情', 'Bot Details');
  String get botsRuntimeTitle => _t('运行基座（只读）', 'Runtime (Read Only)');
  String get botsRuntimeModelLabel => _t('模型', 'Model');
  String get botsRuntimeModelRefLabel => _t('模型引用', 'Model Reference');
  String get botsRuntimeSourceLabel => _t('来源', 'Source');
  String get botsRuntimeAccountLabel => _t('账号 ID', 'Account ID');
  String get botsRuntimeEffortLabel => _t('推理强度', 'Reasoning Effort');
  String botsRuntimeSource(String source) => switch (source) {
    'local' => _t('本地', 'Local'),
    'official' => _t('官方', 'Official'),
    'thirdParty' => _t('第三方', 'Third Party'),
    _ => source,
  };
  String get botsEnabledLabel => _t('启用 Bot', 'Enabled');
  String get botsScheduleLabel => _t('调度策略', 'Schedule');
  String get botsTriggersLabel => _t('触发器', 'Triggers');
  String get botsWorkflowsLabel => _t('任务流', 'Workflows');
  String get botsRunsHistory => _t('运行历史', 'Run History');
  String get botsDlqTitle => _t('失败任务 (DLQ)', 'Dead Letter Queue');
  String get botsDlqEmpty => _t('死信队列为空', 'No failed tasks in DLQ');
  String get botsDlqReplay => _t('重放任务', 'Replay');
  String get botsDlqDismiss => _t('归档忽略', 'Dismiss');
  String botsDlqRetries(int n) => _t('已重试 $n 次', '$n retries');
  String get botsLedgerTitle => _t('记录表', 'Records');
  String get botsLedgerEmpty => _t('暂无记录', 'No records yet');
  String get botsLedgerEmptyBody => _t(
    '保存此 Bot 跨次运行需要记住的条目与进度，可在桌面端工作流中自动写入。',
    'Stores items and statuses this Bot tracks across runs. Populated by workflow steps or on desktop.',
  );
  String get botsLedgerSearchHint =>
      _t('搜索编号、标题或标签…', 'Search ID, title, or tag…');
  String get botsBlackboardsTitle => _t('共享黑板', 'Blackboards');
  String get botsBlackboardsEmpty => _t('暂无共享黑板', 'No shared blackboards');
  String get botsLeasesTitle => _t('活跃租约', 'Active Leases');
  String get botsEntriesTitle => _t('黑板条目', 'Entries');
  String get botsReleaseLease => _t('释放租约', 'Release Lease');
  String get botsReleaseLeaseConfirm =>
      _t('确认强制释放这条租约吗？', 'Force release this blackboard lease?');
  String get botsCreateTitle => _t('对话创建 Bot', 'Create Bot');
  String get botsCreateManualToggle => _t('手动填写', 'Manual');
  String get botsCreateChatToggle => _t('返回对话', 'Back to Chat');
  String get botsCreateHeroTitle =>
      _t('想让这个 Bot 帮你做什么？', 'What should this Bot do for you?');
  String get botsCreateHeroBody => _t(
    '用一句话或语音描述目标与回复风格，我会生成可立即对话使用的轻量 Bot。',
    'Describe its goal and style in chat or voice to create a ready-to-chat Bot.',
  );
  String get botsCreateInputHint =>
      _t('描述你想创建的 Bot…', 'Describe the Bot you want…');
  String get botsDraftCardTitle => _t('Bot 草案预览', 'Bot Draft Preview');
  String get botsDraftNameLabel => _t('名称', 'Name');
  String get botsDraftPromptLabel => _t('系统提示词与角色设定', 'System Prompt & Role');
  String get botsDraftModelLabel => _t('模型（可选）', 'Model (optional)');
  String get botsDraftSubmit => _t('创建并开始对话', 'Create & Start Chat');
  String get botsDraftFooterNote => _t(
    '轻量对话 Bot（手动触发 + 智能回复）· 复杂流程可在电脑端扩展',
    'Conversational starter Bot (manual + LLM) · Extend in desktop Studio',
  );
  String get botsDualApprovalsTitle => _t('有两类待处理请求', 'Pending Approvals');
  String botsSessionApprovalsCount(int n) =>
      _t('会话待确认 ($n)', 'Session approvals ($n)');
  String botsBotApprovalsCount(int n) =>
      _t('Bot 待审批 ($n)', 'Bot approvals ($n)');
  String botsTriggerSourceLabel(String kind) => switch (kind) {
    'manual' => _t('手动触发', 'Manual'),
    'schedule' => _t('定时触发', 'Schedule'),
    'filewatch' => _t('文件监听', 'File Watch'),
    'webhook' => _t('Webhook', 'Webhook'),
    'github' => _t('GitHub 事件', 'GitHub'),
    'email' => _t('邮件触发', 'Email'),
    'blackboard_watch' => _t('黑板监听', 'Blackboard'),
    'bot_event' => _t('Bot 事件', 'Bot Event'),
    _ => kind,
  };
  String botsRunStatusLabel(String st) => switch (st) {
    'queued' => _t('排队中', 'Queued'),
    'running' => _t('运行中', 'Running'),
    'waiting_approval' => _t('待审批', 'Waiting'),
    'completed' => _t('已完成', 'Completed'),
    'failed' => _t('失败', 'Failed'),
    'cancelled' => _t('已取消', 'Cancelled'),
    'dead_lettered' => _t('已进死信', 'Dead Lettered'),
    _ => st,
  };
  String botsNodeTypeLabel(String kind) => switch (kind) {
    'trigger' => _t('触发器', 'Trigger'),
    'router' => _t('路由分流', 'Router'),
    'parallel_map' => _t('并行扇出', 'Parallel Map'),
    'evaluator_loop' => _t('评估闭环', 'Evaluator Loop'),
    'hitl_gate' => _t('人工审批门', 'Approval Gate'),
    'llm' => _t('大模型步骤', 'LLM Step'),
    'agent' => _t('Agent 执行', 'Agent'),
    'connector_action' => _t('连接器动作', 'Connector'),
    'transform' => _t('确定性转换', 'Transform'),
    'ledger_op' => _t('读写记录', 'Records'),
    'blackboard_op' => _t('共享黑板', 'Blackboard'),
    'emit_event' => _t('发出事件', 'Emit Event'),
    _ => kind,
  };
  List<({String label, String prompt})> get botsCreateStarterChips => [
    (
      label: _t('通用助理', 'Assistant'),
      prompt: _t(
        '做一个随时待命的个人工作助理，帮我梳理思路、起草文档和拆解任务，先给结论再给下一步。',
        'Create a concise personal work assistant to organize ideas, draft docs, and list actionable next steps.',
      ),
    ),
    (
      label: _t('会议纪要助手', 'Meeting Notes'),
      prompt: _t(
        '从我发的会议记录中提取决定事项、待办清单、负责人和截止时间，没提到的内容标为待确认。',
        'Extract decisions, action items, owners, and due dates from meeting notes; mark missing details as TBD.',
      ),
    ),
    (
      label: _t('随身助教', 'Study Tutor'),
      prompt: _t(
        '做一个随身学习助教：先用一个直观例子讲清我发来的知识点，再出一道小练习，等我作答后给点评。',
        'Explain concepts I send with one clear example, give a short quiz question, then review my answer.',
      ),
    ),
    (
      label: _t('今日计划助手', 'Daily Planner'),
      prompt: _t(
        '根据我的待办和可用时间排出优先级，每天先帮我定出最重要的三件事。',
        'Prioritize my tasks and available time, highlighting the top 3 things to focus on today.',
      ),
    ),
  ];

  // ---- session lifecycle, recovery, rewind, outbox & workspace files ----
  String get filterArchived => _t('已归档', 'Archived');
  String get renameSession => _t('重命名', 'Rename');
  String get renameSessionTitle => _t('重命名会话', 'Rename Session');
  String get pinSession => _t('置顶会话', 'Pin Session');
  String get unpinSession => _t('取消置顶', 'Unpin Session');
  String get archiveSession => _t('归档会话', 'Archive Session');
  String get unarchiveSession => _t('取消归档', 'Unarchive Session');
  String get deleteSession => _t('删除会话', 'Delete Session');
  String get deleteSessionConfirm => _t('确定永久删除这个会话吗？此操作无法撤销。', 'Delete this session permanently? This cannot be undone.');
  String get sessionPinnedBadge => _t('已置顶', 'Pinned');
  String get recoveryNewSession => _t('新开会话', 'New Session');
  String get recoveryRollback => _t('回滚切换', 'Rollback');
  String get recoveryAbandon => _t('放弃恢复', 'Abandon');
  String get editAndResend => _t('编辑并重发', 'Edit & Resend');
  String get regenerateReply => _t('重新生成', 'Regenerate');
  String get copyMessage => _t('复制内容', 'Copy');
  String get copiedNotice => _t('已复制到剪贴板', 'Copied to clipboard');
  String get attachmentTooLarge => _t('文档附件不能超过 64 KB', 'Document attachment must be under 64 KB');
  String get attachmentLimitReached => _t('单条消息最多附加 4 个文档', 'Up to 4 document attachments per message');
  String get attachmentBinaryUnsupported => _t('仅支持 UTF-8 文本或代码文档附件', 'Only UTF-8 text or code documents are supported');
  String get outboxQueueAction => _t('加入待发', 'Queue');
  String outboxPendingBanner(int n) => _t('离线待发 $n 条，重连后自动发送', '$n queued offline — sends when back online');
  String get workspaceFilesTitle => _t('工作区文件', 'Workspace Files');
  String get quoteFileTitle => _t('引用文件', 'Reference File');
  String get workspaceFilesSearchHint => _t('搜索项目文件…', 'Search project files…');
  String get workspaceFilesEmpty => _t('没有匹配的文件', 'No matching files');
  String get workspaceBinaryFile => _t('二进制文件不支持文本预览', 'Binary file cannot be previewed as text');
  String get workspaceFileTruncated => _t('文件较大，仅展示前 128 KB', 'Large file truncated to first 128 KB');
  String get quoteToChat => _t('引用', 'Quote');
  String get attachTextFile => _t('文档/代码附件', 'Text/Code File');
  String get attachPhoto => _t('图片', 'Photo');
  String get diagramView => _t('图表', 'Diagram');
  String get sourceView => _t('源码', 'Source');

  // ---- gateway balances, host metrics, memory, kb & bot edit ----
  String get gatewayBalancesTitle => _t('API 供应商余额', 'API Balances');
  String gatewayTodayRequests(int n) => _t('今日请求 $n 次', '$n requests today');
  String get hostMetricsTitle => _t('主机实时状态', 'Host System Metrics');
  String get metricCpu => _t('CPU 占用', 'CPU Usage');
  String get metricMemory => _t('可用内存', 'Available Memory');
  String get metricDisk => _t('磁盘可用', 'Disk Free');
  String get metricUptime => _t('运行时间', 'Uptime');
  String get memoryKbTitle => _t('记忆与知识库', 'Memory & Knowledge');
  String get memoryKbCardSub => _t('管理长期记忆、检索本地知识库文档', 'Manage long-term memory and search local docs');
  String get memoryTab => _t('记忆', 'Memory');
  String get kbTab => _t('知识库', 'Knowledge Base');
  String get memoryEnabledTitle => _t('启用长期记忆', 'Enable Memory');
  String memoryCountSummary(int facts, int eps) => _t('$facts 条事实 · $eps 段摘要', '$facts facts · $eps episodes');
  String get memorySearchHint => _t('筛选记忆内容…', 'Filter memories…');
  String get memoryAddShort => _t('新增', 'Add');
  String get memoryAddFact => _t('新增长期记忆', 'Add Memory Fact');
  String get memoryAddFactHint => _t('例如：回答尽量简洁，优先使用 Go…', 'e.g. Prefer concise answers using Go…');
  String get memoryEmpty => _t('暂无匹配的记忆', 'No matching memories');
  String get memoryFactsHeader => _t('记忆事实', 'Facts');
  String get memoryEpisodesHeader => _t('对话摘要', 'Episodes');
  String get kbSearchHint => _t('搜索知识库文档片段…', 'Search knowledge base chunks…');
  String get kbSearchAction => _t('检索', 'Search');
  String kbHitsHeader(int n) => _t('命中 $n 条片段', '$n Matching Chunks');
  String kbStatsSummary(int docs, int chunks) => _t('$docs 篇文档 · $chunks 个片段', '$docs docs · $chunks chunks');
  String kbIndexingProgress(int d, int t) => _t('正在索引 $d/$t…', 'Indexing $d/$t…');
  String get kbLocalOnlyLabel => _t('仅本地索引（隐私优先）', 'Local-only index');
  String get kbCloudEmbedLabel => _t('已启用云端向量', 'Cloud embeddings enabled');
  String get kbReindex => _t('重建索引', 'Reindex');
  String get kbSourcesHeader => _t('数据源', 'Sources');
  String get kbSourcesEmpty => _t('暂未添加数据源，请在电脑端添加目录', 'No sources yet — add folders on desktop');
  String get botEditAction => _t('编辑 Bot', 'Edit Bot');
  String get botsNameLabel => _t('名称', 'Name');
  String get botsDescLabel => _t('描述', 'Description');
  String get botDeleteAction => _t('删除 Bot', 'Delete Bot');
  String get botDeleteConfirm => _t('确定永久删除该 Bot 吗？', 'Permanently delete this Bot?');
  String get botPromptLabel => _t('系统提示词', 'System Prompt');
  String get offlineReadOnly => _t('当前离线，仅可浏览缓存', 'Offline — showing cached data');
  String get selectSessionPrompt => _t('选择左侧会话开始查看', 'Select a session to view');
  String get selectBotPrompt => _t('选择左侧 Bot 开始对话', 'Select a Bot to start chatting');
  String get ohosScanStarting => _t('正在打开系统扫码…', 'Opening system scanner…');
  String get ohosScanRetry => _t('重新扫码', 'Scan Again');
  String get switchComputer => _t('切换', 'Switch');
  String get exportReceivedFile => _t('另存为 / 分享', 'Save / Share');
  String get exportReceivedDone => _t('已导出文件', 'File exported');
  String get systemNotifications => _t('系统通知权限', 'System Notifications');
  String get systemNotificationsReadySub => _t('已允许发送任务提醒与状态通知', 'Allowed for task alerts and live status');
  String get systemNotificationsNeedsSub => _t('未开启，点击授权或前往系统设置', 'Disabled — tap to enable in settings');
}
