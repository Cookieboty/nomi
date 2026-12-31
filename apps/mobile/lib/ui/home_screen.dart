import 'dart:async';

import 'package:material_ui/material_ui.dart';

import '../core/client.dart';
import '../core/models.dart';
import '../core/store.dart';
import 'agents_board_screen.dart';
import 'bot_approval_card.dart';
import 'bot_chat_screen.dart';
import 'bots_screen.dart';
import 'chrome.dart';
import 'devices_screen.dart';
import 'features_screen.dart';
import 'format.dart';
import 'icons.dart';
import 'memory_kb_screen.dart';
import 'model_sheet.dart';
import 'push_settings_screen.dart';
import 'scope.dart';
import 'session_screen.dart';
import 'sessions_screen.dart';
import 'settings_screen.dart';
import 'strings.dart';
import 'tasks_screen.dart';
import 'theme.dart';
import 'transfer_scope.dart';
import 'widgets.dart';

/// Pull sessions from the computer; offline it nudges a reconnect.
Future<void> refreshAll(NomiClient c, {bool quiet = false}) async {
  if (c.phase != Phase.online) {
    if (!quiet) {
      c.resume();
      await c.connect();
    }
    return;
  }
  try {
    await Future.wait([
      c.refreshSessions(),
      if (c.supportsBots) c.refreshBots(),
    ]);
  } on Object {
    // The status line already says what went wrong.
  }
}

/// Three tabs on legacy hosts (Sessions / Workbench / Settings), or four tabs when the host
/// supports Bots (Sessions / Bots / Workbench / Settings). Secondary screens push full-screen.
class HomeShell extends StatefulWidget {
  const HomeShell({super.key});
  @override
  State<HomeShell> createState() => _HomeShellState();
}

class _HomeShellState extends State<HomeShell> {
  int _tab = 0;
  bool? _lastSupportsBots;
  AgentFilter _filter = AgentFilter.all;
  SessionSummary? _selectedSession;
  BotSummary? _selectedBot;
  Timer? _poll;
  AppLifecycleListener? _lifecycle;
  bool _foreground = true;
  bool _pollInFlight = false;

  @override
  void initState() {
    super.initState();
    final state = WidgetsBinding.instance.lifecycleState;
    _foreground = state == null || state == AppLifecycleState.resumed || state == AppLifecycleState.inactive;
    _lifecycle = AppLifecycleListener(
      onHide: _onBackground,
      onPause: _onBackground,
      onShow: _onForeground,
      onResume: _onForeground,
    );
    _startPoll();
  }

  void _startPoll() {
    if (_poll != null || !_foreground) return;
    _poll = Timer.periodic(const Duration(seconds: 20), (_) => unawaited(_tickPoll()));
  }

  void _stopPoll() {
    _poll?.cancel();
    _poll = null;
  }

  void _onBackground() {
    _foreground = false;
    _stopPoll();
  }

  void _onForeground() {
    final wasBg = !_foreground;
    _foreground = true;
    _startPoll();
    if (wasBg) unawaited(_tickPoll());
  }

  Future<void> _tickPoll() async {
    if (!mounted || !_foreground || _pollInFlight) return;
    final client = AppScope.of(context).client;
    if (client.phase != Phase.online || client.isSuspended) return;
    _pollInFlight = true;
    try {
      await refreshAll(client, quiet: true);
    } finally {
      _pollInFlight = false;
    }
  }

  @override
  void dispose() {
    _stopPoll();
    _lifecycle?.dispose();
    super.dispose();
  }

  void _go(int i) => setState(() => _tab = i);

  void _openSessions([AgentFilter? filter]) {
    setState(() {
      if (filter != null) _filter = filter;
      _tab = 0;
    });
  }

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final client = AppScope.of(context).client;
    return SignalBuilder(
      signal: client.changed,
      builder: (context) {
        final hasBots = client.supportsBots;
        if (_lastSupportsBots != null && _lastSupportsBots != hasBots) {
          if (hasBots && _tab >= 1) {
            _tab += 1;
          } else if (!hasBots) {
            if (_tab == 1) {
              _tab = 0;
            } else if (_tab >= 2) {
              _tab -= 1;
            }
          }
        }
        _lastSupportsBots = hasBots;
        final safeIndex = _tab.clamp(0, hasBots ? 3 : 2);
        final hasPendingSessions = client.sessions.any((x) => x.needsYou);
        final hasPendingBots = client.pendingBotInboxCount > 0 || client.openBotDlqCount > 0;
        final isWide = MediaQuery.sizeOf(context).width >= 720;
        final c = context.colors;

        final navItems = [
          (
            key: 'tab-sessions',
            label: s.tabSessions,
            icon: NomiIconData.messageCircle,
            selected: NomiIconData.messageCircle,
            badge: hasPendingSessions,
          ),
          if (hasBots)
            (
              key: 'tab-bots',
              label: s.tabBots,
              icon: NomiIconData.sparkles,
              selected: NomiIconData.sparkles,
              badge: hasPendingBots,
            ),
          (
            key: 'tab-workbench',
            label: s.tabWorkbench,
            icon: NomiIconData.layoutGrid,
            selected: NomiIconData.layoutGrid,
            badge: false,
          ),
          (
            key: 'tab-settings',
            label: s.tabSettings,
            icon: NomiIconData.adjustmentsHorizontal,
            selected: NomiIconData.adjustmentsHorizontal,
            badge: false,
          ),
        ];

        final sessionsContent = isWide
            ? Row(
                children: [
                  SizedBox(
                    width: 340,
                    child: SessionsTab(
                      filter: _filter,
                      onFilterChanged: (f) => setState(() => _filter = f),
                      selectedSessionId: _selectedSession?.id,
                      onSelectSession: (sess) => setState(() => _selectedSession = sess),
                    ),
                  ),
                  VerticalDivider(width: 1, thickness: Sizes.hairline, color: c.separator),
                  Expanded(
                    child: _selectedSession != null
                        ? SessionScreen(
                            key: ValueKey('pane-${_selectedSession!.id}'),
                            summary: _selectedSession!,
                            embedded: true,
                          )
                        : Center(
                            child: Text(s.selectSessionPrompt, style: context.type.subhead),
                          ),
                  ),
                ],
              )
            : SessionsTab(
                filter: _filter,
                onFilterChanged: (f) => setState(() => _filter = f),
              );

        final botsContent = isWide
            ? Row(
                children: [
                  SizedBox(
                    width: 340,
                    child: BotsTab(
                      selectedBotId: _selectedBot?.id,
                      onSelectBot: (bot) => setState(() => _selectedBot = bot),
                    ),
                  ),
                  VerticalDivider(width: 1, thickness: Sizes.hairline, color: c.separator),
                  Expanded(
                    child: _selectedBot != null
                        ? BotChatScreen(
                            key: ValueKey('bot-pane-${_selectedBot!.id}'),
                            botId: _selectedBot!.id,
                            initialBot: _selectedBot,
                            embedded: true,
                          )
                        : Center(
                            child: Text(s.selectBotPrompt, style: context.type.subhead),
                          ),
                  ),
                ],
              )
            : const BotsTab();

        final stack = IndexedStack(
          index: safeIndex,
          children: [
            sessionsContent,
            if (hasBots) botsContent,
            WorkbenchTab(onOpenSessions: _openSessions),
            const SettingsTab(),
          ],
        );

        if (isWide) {
          return WarmScaffold(
            key: const Key('home'),
            body: Row(
              children: [
                NavigationRail(
                  selectedIndex: safeIndex,
                  onDestinationSelected: _go,
                  backgroundColor: c.surface,
                  labelType: NavigationRailLabelType.all,
                  destinations: [
                    for (final item in navItems)
                      NavigationRailDestination(
                        icon: NomiIcon(item.icon, size: IconSizes.md, color: c.textSecondary),
                        selectedIcon: NomiIcon(item.selected, size: IconSizes.md, color: c.accentText),
                        label: Text(item.label),
                      ),
                  ],
                ),
                VerticalDivider(width: 1, thickness: Sizes.hairline, color: c.separator),
                Expanded(child: stack),
              ],
            ),
          );
        }

        return WarmScaffold(
          key: const Key('home'),
          body: stack,
          bottom: BottomTabs(
            index: safeIndex,
            onTap: _go,
            items: navItems,
          ),
        );
      },
    );
  }
}

class WorkbenchTab extends StatelessWidget {
  const WorkbenchTab({super.key, required this.onOpenSessions});
  final void Function([AgentFilter? filter]) onOpenSessions;

  @override
  Widget build(BuildContext context) {
    final client = AppScope.of(context).client;
    final syncStore = TransferScope.maybeOf(context)?.syncStore;
    final s = S.of(context);
    final c = context.colors;
    final t = context.type;
    return SafeArea(
      bottom: false,
      child: SignalBuilder(
        signal: client.changed,
        builder: (context) {
          final online = client.phase == Phase.online;
          final sessions = client.sessions;
          final running = sessions.where((x) => x.status == SessionStatus.running && !x.needsYou).length;
          final waitingList = sessions.where((x) => x.needsYou).toList();
          final waiting = waitingList.length;
          final botWaiting = client.supportsBots ? client.pendingBotInboxCount : 0;
          final totalWaiting = waiting + botWaiting;
          final total = sessions.length;
          final hid = client.conn == null ? '' : hostId(client.conn!);
          final lastSync = hid.isEmpty ? null : syncStore?.of(hid);
          final syncSubtitle = lastSync != null ? lastSyncStamp(s, lastSync.at) : s.syncSub;

          return RefreshIndicator(
            onRefresh: () => refreshAll(client),
            color: c.accent,
            backgroundColor: c.surface,
            child: ListView(
              key: const Key('workbench'),
              padding: const EdgeInsets.only(bottom: Space.x8),
              children: [
                ShellHeader(
                  title: s.workbench,
                  onDeviceTap: () => showDeviceSheet(context),
                  action: const ScanButton(),
                  subtitle: Text(
                    '${hostLabel(client, s)} · ${s.mobileWorkspace}',
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: t.footnote,
                  ),
                ),
                Padding(
                  padding: const EdgeInsets.symmetric(horizontal: Space.page),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: [
                      if (mascotOn(context)) ...[
                        const _WorkbenchMascot(),
                        const SizedBox(height: Space.x3),
                      ],
                      if (totalWaiting > 0) ...[
                        _PendingApprovalsBanner(
                          count: totalWaiting,
                          onTap: () {
                            if (waiting > 0 && botWaiting > 0) {
                              unawaited(_showApprovalChooser(context, waitingList));
                            } else if (botWaiting > 0) {
                              push(
                                context,
                                BotInboxScreen(
                                  onOpenBot: (botId) {
                                    final match = client.bots.where((b) => b.id == botId).firstOrNull;
                                    push(context, BotChatScreen(botId: botId, initialBot: match));
                                  },
                                ),
                              );
                            } else if (waitingList.length == 1) {
                              push(context, SessionScreen(summary: waitingList.first));
                            } else {
                              onOpenSessions(AgentFilter.confirm);
                            }
                          },
                        ),
                        const SizedBox(height: Space.x3),
                      ],
                      _HostOverviewCard(
                        hostName: hostLabel(client, s),
                        running: running,
                        waiting: waiting,
                        total: total,
                        cached: !online && sessions.isNotEmpty,
                        onOpenRunning: () => onOpenSessions(AgentFilter.running),
                        onOpenConfirm: () => onOpenSessions(AgentFilter.confirm),
                        onOpenAll: () => onOpenSessions(AgentFilter.all),
                        onOpenHost: () => push(context, const DeviceDetailScreen()),
                      ),
                      if (online) ...[
                        const SizedBox(height: Space.x3),
                        _HomeQuotaCard(client: client),
                      ],
                      const SizedBox(height: Space.x4),
                      SectionHeader(title: s.quickActionsGrid),
                      if (client.supportsBots) ...[
                        _ToolCard(
                          key: const Key('quick-bot-inbox'),
                          icon: NomiIconData.inbox,
                          title: s.botsInboxTitle,
                          subtitle: client.pendingBotInboxCount > 0
                              ? s.botsPendingCount(client.pendingBotInboxCount)
                              : s.botsInboxEmpty,
                          onTap: () => push(
                            context,
                            BotInboxScreen(
                              onOpenBot: (botId) {
                                final match = client.bots.where((b) => b.id == botId).firstOrNull;
                                push(context, BotChatScreen(botId: botId, initialBot: match));
                              },
                            ),
                          ),
                        ),
                        const SizedBox(height: Space.x2),
                      ],
                      _ToolCard(
                        key: const Key('quick-agents-board'),
                        icon: NomiIconData.binaryTree2,
                        title: s.agentsBoardTitle,
                        subtitle: s.agentsBoardCardSub,
                        onTap: () => push(context, const AgentsBoardScreen()),
                      ),
                      const SizedBox(height: Space.x2),
                      _ToolCard(
                        key: const Key('quick-tasks'),
                        icon: NomiIconData.clock,
                        title: s.tasksCenterTitle,
                        subtitle: s.tasksCenterCardSub,
                        onTap: () => push(context, const TasksScreen()),
                      ),
                      const SizedBox(height: Space.x2),
                      _ToolCard(
                        key: const Key('quick-memory-kb'),
                        icon: NomiIconData.brain,
                        title: s.memoryKbTitle,
                        subtitle: s.memoryKbCardSub,
                        onTap: () => push(context, const MemoryKbScreen()),
                      ),
                      const SizedBox(height: Space.x2),
                      _ToolCard(
                        key: const Key('quick-transfer'),
                        icon: NomiIconData.fileUpload,
                        title: s.quickTransfer,
                        subtitle: s.transferCardSub,
                        onTap: () => push(context, const FileTransferScreen()),
                      ),
                      const SizedBox(height: Space.x2),
                      _ToolCard(
                        key: const Key('quick-sync'),
                        icon: NomiIconData.refresh,
                        title: s.quickSync,
                        subtitle: syncSubtitle,
                        onTap: () => push(context, const TaskSyncScreen()),
                      ),
                      const SizedBox(height: Space.x4),
                      GroupedSection(
                        header: s.connectionAndAlerts,
                        padded: false,
                        inset: GroupedRow.iconInset,
                        children: [
                          GroupedRow(
                            key: const Key('wb-devices'),
                            icon: NomiIconData.deviceLaptop,
                            title: s.myDevices,
                            subtitle: s.pairedHostsCount(client.pairedHosts.length),
                            onTap: () => push(context, const MyDevicesScreen()),
                          ),
                          GroupedRow(
                            key: const Key('wb-push'),
                            icon: NomiIconData.cloud,
                            title: s.pushSettingsTitle,
                            subtitle: s.pushSettingsSub,
                            onTap: () => push(context, const PushSettingsScreen()),
                          ),
                        ],
                      ),
                    ],
                  ),
                ),
              ],
            ),
          );
        },
      ),
    );
  }
  Future<void> _showApprovalChooser(BuildContext context, List<SessionSummary> waitingList) {
    final client = AppScope.of(context).client;
    final s = S.of(context);
    return showModalBottomSheet<void>(
      context: context,
      backgroundColor: Colors.transparent,
      builder: (ctx) {
        final c = ctx.colors;
        final t = ctx.type;
        return Container(
          padding: const EdgeInsets.fromLTRB(Space.page, Space.x4, Space.page, Space.x6),
          decoration: BoxDecoration(
            color: c.surface,
            borderRadius: const BorderRadius.vertical(top: Radius.circular(Radii.lg)),
          ),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              Text(s.botsDualApprovalsTitle, style: t.headline),
              const SizedBox(height: Space.x2_5),
              ListTile(
                leading: NomiIcon(NomiIconData.messageCircle, color: c.accentText),
                title: Text(s.botsSessionApprovalsCount(waitingList.length)),
                onTap: () {
                  Navigator.of(ctx).pop();
                  if (waitingList.length == 1) {
                    push(context, SessionScreen(summary: waitingList.first));
                  } else {
                    onOpenSessions(AgentFilter.confirm);
                  }
                },
              ),
              ListTile(
                leading: NomiIcon(NomiIconData.sparkles, color: c.accentText),
                title: Text(s.botsBotApprovalsCount(client.pendingBotInboxCount)),
                onTap: () {
                  Navigator.of(ctx).pop();
                  push(
                    context,
                    BotInboxScreen(
                      onOpenBot: (botId) {
                        final match = client.bots.where((b) => b.id == botId).firstOrNull;
                        push(context, BotChatScreen(botId: botId, initialBot: match));
                      },
                    ),
                  );
                },
              ),
            ],
          ),
        );
      },
    );
  }
}

class _WorkbenchMascot extends StatelessWidget {
  const _WorkbenchMascot();
  @override
  Widget build(BuildContext context) {
    return const Align(
      alignment: Alignment.centerRight,
      child: ArtImage(Art.homeMascot, width: 88, height: 88, circle: true, alignment: Alignment(0.3, 0)),
    );
  }
}

class _PendingApprovalsBanner extends StatelessWidget {
  const _PendingApprovalsBanner({required this.count, required this.onTap});
  final int count;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final c = context.colors;
    final t = context.type;
    return AppCard(
      key: const Key('wb-pending-banner'),
      onTap: onTap,
      color: c.accentSoft,
      borderColor: c.accent.withValues(alpha: 0.35),
      padding: const EdgeInsets.symmetric(horizontal: Space.x3, vertical: Space.x2_5),
      child: Row(
        children: [
          Container(
            width: Sizes.cardIconTile,
            height: Sizes.cardIconTile,
            decoration: BoxDecoration(color: c.accent, borderRadius: BorderRadius.circular(Radii.xs + 2)),
            alignment: Alignment.center,
            child: NomiIcon(NomiIconData.listCheck, size: IconSizes.sm, color: c.onAccent),
          ),
          const SizedBox(width: Space.x2_5),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(s.pendingApprovalsBanner(count), style: t.rowTitle.copyWith(color: c.accentText, fontWeight: FontWeight.w600)),
                const SizedBox(height: 1),
                Text(s.pendingApprovalsTap, style: t.footnote),
              ],
            ),
          ),
          NomiIcon(NomiIconData.chevronRight, size: IconSizes.sm, color: c.accentText),
        ],
      ),
    );
  }
}

class _HostOverviewCard extends StatelessWidget {
  const _HostOverviewCard({
    required this.hostName,
    required this.running,
    required this.waiting,
    required this.total,
    required this.cached,
    required this.onOpenRunning,
    required this.onOpenConfirm,
    required this.onOpenAll,
    required this.onOpenHost,
  });
  final String hostName;
  final int running;
  final int waiting;
  final int total;
  final bool cached;
  final VoidCallback onOpenRunning;
  final VoidCallback onOpenConfirm;
  final VoidCallback onOpenAll;
  final VoidCallback onOpenHost;

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final c = context.colors;
    final t = context.type;
    return AppCard(
      key: const Key('agents-card'),
      padding: const EdgeInsets.all(Space.x3_5),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          InkWell(
            onTap: onOpenHost,
            borderRadius: BorderRadius.circular(Radii.sm),
            child: Padding(
              padding: const EdgeInsets.only(bottom: Space.x2_5),
              child: Row(
                children: [
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Text(hostName, maxLines: 1, overflow: TextOverflow.ellipsis, style: t.headline),
                        const SizedBox(height: 2),
                        const StatusLine(),
                      ],
                    ),
                  ),
                  NomiIcon(NomiIconData.chevronRight, size: IconSizes.sm, color: c.textTertiary),
                ],
              ),
            ),
          ),
          Container(height: Sizes.hairline, color: c.separator),
          const SizedBox(height: Space.x2_5),
          Row(
            children: [
              Expanded(
                child: _MetricTile(
                  key: const Key('wb-running-count'),
                  value: running,
                  label: s.runningLabel,
                  color: running > 0 ? c.success : c.text,
                  onTap: onOpenRunning,
                ),
              ),
              const SizedBox(width: Space.x2),
              Expanded(
                child: _MetricTile(
                  key: const Key('wb-confirm-count'),
                  value: waiting,
                  label: s.confirmLabel,
                  color: waiting > 0 ? c.accentText : c.text,
                  onTap: onOpenConfirm,
                ),
              ),
              const SizedBox(width: Space.x2),
              Expanded(
                child: _MetricTile(
                  key: const Key('wb-total-count'),
                  value: total,
                  label: s.allSessionsLabel,
                  color: c.text,
                  onTap: onOpenAll,
                ),
              ),
            ],
          ),
          if (cached) ...[
            const SizedBox(height: Space.x2_5),
            Text(s.fromCache, style: t.caption),
          ],
        ],
      ),
    );
  }
}

class _MetricTile extends StatelessWidget {
  const _MetricTile({
    super.key,
    required this.value,
    required this.label,
    required this.color,
    required this.onTap,
  });
  final int value;
  final String label;
  final Color color;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    final t = context.type;
    return Pressable(
      onTap: onTap,
      borderRadius: BorderRadius.circular(Radii.sm),
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: Space.x2_5, vertical: Space.x2),
        decoration: BoxDecoration(
          color: c.surfaceMuted,
          borderRadius: BorderRadius.circular(Radii.sm),
        ),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(
              '$value',
              style: t.title.copyWith(
                color: color,
                fontFeatures: const [FontFeature.tabularFigures()],
              ),
            ),
            const SizedBox(height: 2),
            Text(label, maxLines: 1, overflow: TextOverflow.ellipsis, style: t.caption),
          ],
        ),
      ),
    );
  }
}

class _ToolCard extends StatelessWidget {
  const _ToolCard({
    super.key,
    required this.icon,
    required this.title,
    required this.subtitle,
    required this.onTap,
  });
  final NomiIconData icon;
  final String title;
  final String subtitle;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    final t = context.type;
    return AppCard(
      onTap: onTap,
      padding: const EdgeInsets.symmetric(horizontal: Space.x3, vertical: Space.x2_5),
      child: Row(
        children: [
          Container(
            width: Sizes.cardIconTile,
            height: Sizes.cardIconTile,
            decoration: BoxDecoration(color: c.accentSoft, borderRadius: BorderRadius.circular(Radii.xs + 2)),
            alignment: Alignment.center,
            child: NomiIcon(icon, size: IconSizes.sm, color: c.accent),
          ),
          const SizedBox(width: Space.x2_5),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(title, style: t.rowTitle),
                const SizedBox(height: 2),
                Text(subtitle, maxLines: 1, overflow: TextOverflow.ellipsis, style: t.footnote),
              ],
            ),
          ),
          const SizedBox(width: Space.x2),
          NomiIcon(NomiIconData.chevronRight, size: IconSizes.sm, color: c.textTertiary),
        ],
      ),
    );
  }
}

class _HomeQuotaCard extends StatefulWidget {
  const _HomeQuotaCard({required this.client});
  final NomiClient client;

  @override
  State<_HomeQuotaCard> createState() => _HomeQuotaCardState();
}

class _HomeQuotaCardState extends State<_HomeQuotaCard> {
  List<QuotaEntry> _entries = const [];
  bool _supported = true;
  bool _refreshing = false;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) => _load());
  }

  Future<void> _load() async {
    try {
      final list = await widget.client.listQuotas();
      if (!mounted) return;
      setState(() {
        _entries = list;
        _supported = true;
      });
    } on Object {
      if (mounted) setState(() => _supported = false);
    }
  }

  Future<void> _refreshAll() async {
    if (_refreshing || !mounted) return;
    setState(() => _refreshing = true);
    try {
      final rep = await widget.client.refreshQuota();
      if (!mounted) return;
      setState(() {
        _entries = rep.entries;
        _refreshing = false;
      });
    } on Object {
      if (mounted) setState(() => _refreshing = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    if (!_supported) return const SizedBox.shrink();
    final s = S.of(context);
    final c = context.colors;
    final t = context.type;
    final active = _entries.where((e) => e.windows.isNotEmpty || e.id == 'antigravity').toList();
    if (_entries.isEmpty && !_refreshing) {
      return AppCard(
        key: const Key('home-quota-card'),
        onTap: () => unawaited(showQuotaSheet(context, client: widget.client)),
        padding: const EdgeInsets.symmetric(horizontal: Space.x3, vertical: Space.x2_5),
        child: Row(
          children: [
            Container(
              width: Sizes.cardIconTile,
              height: Sizes.cardIconTile,
              decoration: BoxDecoration(color: c.accentSoft, borderRadius: BorderRadius.circular(Radii.xs + 2)),
              alignment: Alignment.center,
              child: NomiIcon(NomiIconData.sparkles, size: IconSizes.sm, color: c.accentText),
            ),
            const SizedBox(width: Space.x2_5),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(s.quotaTitle, style: t.rowTitle),
                  const SizedBox(height: 2),
                  Text(s.quotaSub, maxLines: 1, overflow: TextOverflow.ellipsis, style: t.footnote),
                ],
              ),
            ),
            NomiIcon(NomiIconData.chevronRight, size: IconSizes.sm, color: c.textTertiary),
          ],
        ),
      );
    }

    final displayList = active.isNotEmpty ? active : _entries.take(2).toList();
    return AppCard(
      key: const Key('home-quota-card'),
      onTap: () => unawaited(showQuotaSheet(context, client: widget.client)),
      padding: const EdgeInsets.all(Space.x3),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Row(
            children: [
              NomiIcon(NomiIconData.sparkles, size: IconSizes.sm, color: c.accentText),
              const SizedBox(width: Space.x2),
              Expanded(
                child: Text(s.quotaTitle, style: t.rowTitle.copyWith(fontWeight: FontWeight.w600)),
              ),
              Pressable(
                onTap: _refreshing ? () {} : _refreshAll,
                borderRadius: BorderRadius.circular(Radii.pill),
                child: Padding(
                  padding: const EdgeInsets.all(4),
                  child: _refreshing
                      ? const SizedBox(width: 14, height: 14, child: CircularProgressIndicator(strokeWidth: 1.8))
                      : NomiIcon(NomiIconData.refresh, size: IconSizes.sm, color: c.textSecondary),
                ),
              ),
            ],
          ),
          const SizedBox(height: Space.x2_5),
          for (var i = 0; i < displayList.length; i++) ...[
            if (i > 0) const SizedBox(height: Space.x2),
            _HomeQuotaSummaryRow(entry: displayList[i]),
          ],
        ],
      ),
    );
  }
}

class _HomeQuotaSummaryRow extends StatelessWidget {
  const _HomeQuotaSummaryRow({required this.entry});
  final QuotaEntry entry;

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final c = context.colors;
    final t = context.type;
    final name = entry.label.isNotEmpty ? entry.label : entry.id;
    final rem = entry.minRemainingPercent;
    final tight = entry.tightestWindow;
    final color = (tight?.isDanger ?? false)
        ? c.danger
        : ((tight?.isWarning ?? false) ? const Color(0xFFD97706) : c.accentText);

    return Row(
      children: [
        AgentIcon(backend: entry.id, fallback: NomiIconData.sparkles, size: 18),
        const SizedBox(width: Space.x2),
        Expanded(
          child: Row(
            children: [
              Flexible(
                child: Text(
                  name,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: t.caption.copyWith(color: c.text, fontWeight: FontWeight.w500),
                ),
              ),
              if (entry.plan.isNotEmpty) ...[
                const SizedBox(width: 4),
                Text(
                  entry.plan,
                  style: t.caption.copyWith(color: c.accentText, fontSize: 10, fontWeight: FontWeight.w600),
                ),
              ],
            ],
          ),
        ),
        Text(
          rem != null ? s.quotaRemaining(rem) : (entry.status == 'unavailable' ? '—' : s.quotaRefresh),
          style: t.caption.copyWith(
            color: rem != null ? color : c.textTertiary,
            fontWeight: FontWeight.w600,
          ),
        ),
      ],
    );
  }
}
