import 'dart:async';

import 'package:material_ui/material_ui.dart';

import '../core/client.dart';
import '../core/errors.dart';
import '../core/models.dart';
import 'chrome.dart';
import 'icons.dart';
import 'scope.dart';
import 'session_screen.dart';
import 'strings.dart';
import 'theme.dart';
import 'widgets.dart';

/// 移动端 Agents 看板与多主 Nomi 蜂群拓扑页。
class AgentsBoardScreen extends StatefulWidget {
  const AgentsBoardScreen({super.key, this.initialTab = 0});
  final int initialTab;

  @override
  State<AgentsBoardScreen> createState() => _AgentsBoardScreenState();
}

class _AgentsBoardScreenState extends State<AgentsBoardScreen> {
  late int _tab = widget.initialTab;
  String _colFilter = 'all';
  bool _loading = true;
  bool _busy = false;
  String _error = '';
  MobileFleetState? _fleet;
  MobileSwarmOverview? _swarms;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) => unawaited(_refresh()));
  }

  Future<void> _refresh() async {
    final client = AppScope.of(context).client;
    if (client.phase != Phase.online) {
      if (mounted) setState(() => _loading = false);
      return;
    }
    setState(() {
      _loading = true;
      _error = '';
    });
    try {
      final results = await Future.wait<Object?>([
        client.getFleetState().catchError((_) => const MobileFleetState()),
        client.getSwarmOverview().catchError((_) => const MobileSwarmOverview()),
      ]);
      if (!mounted) return;
      setState(() {
        _fleet = results[0] as MobileFleetState;
        _swarms = results[1] as MobileSwarmOverview;
        _loading = false;
      });
    } on Object catch (e) {
      if (!mounted) return;
      final msg = e is RpcError && e.code == 'NOT_FOUND' ? S.of(context).desktopUpgradeRequired : '$e';
      setState(() {
        _loading = false;
        _error = msg;
      });
    }
  }

  Future<void> _controlFleet(String action, {String? id, bool? enabled, String? mode}) async {
    final client = AppScope.of(context).client;
    if (_busy || client.phase != Phase.online) return;
    setState(() => _busy = true);
    try {
      final next = await client.controlFleet(action: action, id: id, enabled: enabled, mode: mode);
      if (mounted) setState(() => _fleet = next);
    } on Object catch (e) {
      if (!mounted) return;
      final msg = e is RpcError && e.code == 'NOT_FOUND' ? S.of(context).desktopUpgradeRequired : '$e';
      ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(msg)));
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _openSession(String sessionId) async {
    if (sessionId.isEmpty) return;
    final client = AppScope.of(context).client;
    var target = client.sessions.where((x) => x.id == sessionId).firstOrNull;
    if (target == null && client.phase == Phase.online) {
      await client.refreshSessions().catchError((_) {});
      target = client.sessions.where((x) => x.id == sessionId).firstOrNull;
    }
    target ??= SessionSummary(id: sessionId, kind: sessionId.startsWith('t:') ? 'agentTab' : 'conversation');
    if (!mounted) return;
    await Navigator.of(context).push(MaterialPageRoute<void>(builder: (_) => SessionScreen(summary: target!)));
    if (mounted) unawaited(_refresh());
  }

  Future<void> _dispatchSwarm() async {
    final client = AppScope.of(context).client;
    if (client.phase != Phase.online) return;
    final goal = await showModalBottomSheet<String>(
      context: context,
      isScrollControlled: true,
      backgroundColor: Colors.transparent,
      builder: (_) => const _DispatchSwarmSheet(),
    );
    if (goal == null || goal.isEmpty || !mounted) return;
    try {
      final created = await client.createSession(backend: 'api', title: goal.length > 24 ? '${goal.substring(0, 24)}…' : goal);
      final stream = await client.openSession(created.id);
      await client.send(stream, goal, swarm: true);
      client.closeSession(stream);
      if (!mounted) return;
      await Navigator.of(context).push(MaterialPageRoute<void>(builder: (_) => SessionScreen(summary: created)));
      if (mounted) unawaited(_refresh());
    } on Object catch (e) {
      if (!mounted) return;
      final msg = e is RpcError && e.code == 'NOT_FOUND' ? S.of(context).desktopUpgradeRequired : '$e';
      ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(msg)));
    }
  }

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final c = context.colors;
    final t = context.type;
    final client = AppScope.of(context).client;

    return WarmBackground(
      child: Scaffold(
        key: const Key('agents-board-screen'),
        backgroundColor: Colors.transparent,
        appBar: AppBar(
          leading: IconButton(
            key: const Key('page-back'),
            tooltip: s.back,
            icon: NomiIcon(NomiIconData.arrowLeft, size: IconSizes.lg, color: c.text),
            onPressed: () => Navigator.of(context).maybePop(),
          ),
          title: Text(s.agentsBoardTitle, style: t.headline),
          actions: [
            Padding(
              padding: const EdgeInsets.only(right: Space.x3),
              child: TextButton.icon(
                key: const Key('fleet-dispatch-swarm-btn'),
                onPressed: client.phase == Phase.online ? _dispatchSwarm : null,
                icon: NomiIcon(NomiIconData.binaryTree2, size: IconSizes.sm, color: c.accentText),
                label: Text(s.fleetDispatchSwarm, style: t.caption.copyWith(color: c.accentText, fontWeight: FontWeight.w600)),
              ),
            ),
          ],
        ),
        body: Column(
          children: [
            Padding(
              padding: const EdgeInsets.fromLTRB(Space.page, Space.x1, Space.page, Space.x2),
              child: SlidingSegmented(
                labels: [s.fleetViewAgents, s.fleetViewSwarms],
                index: _tab,
                keys: const [Key('fleet-tab-agents'), Key('fleet-tab-swarms')],
                onChanged: (i) => setState(() => _tab = i),
              ),
            ),
            if (_error.isNotEmpty)
              Padding(
                padding: const EdgeInsets.symmetric(horizontal: Space.page, vertical: Space.x1),
                child: Notice(text: _error, danger: true),
              ),
            Expanded(
              child: RefreshIndicator(
                onRefresh: _refresh,
                color: c.accent,
                child: _loading && _fleet == null && _swarms == null
                    ? const Center(child: CircularProgressIndicator())
                    : _tab == 0
                        ? _buildAgentsList(context, s, c, t)
                        : _buildSwarmClusters(context, s, c, t),
              ),
            ),
          ],
        ),
      ),
    );
  }

  Widget _buildAgentsList(BuildContext context, S s, NomiColors c, NomiType t) {
    final fleet = _fleet ?? const MobileFleetState();
    final swarms = _swarms;
    final filtered = fleet.agents
        .where((a) => _colFilter == 'all' || a.column == _colFilter)
        .toList();

    return ListView(
      padding: const EdgeInsets.fromLTRB(Space.page, Space.x1, Space.page, Space.x8),
      children: [
        // 系统资源 & 守护策略卡片
        AppCard(
          key: const Key('fleet-system-card'),
          padding: const EdgeInsets.all(Space.x3),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Row(
                children: [
                  Container(
                    padding: const EdgeInsets.symmetric(horizontal: Space.x2, vertical: 3),
                    decoration: BoxDecoration(
                      color: fleet.system.pressure == 'critical'
                          ? c.dangerSoft
                          : (fleet.system.pressure == 'warn' ? c.accentSoft : c.surfaceMuted),
                      borderRadius: BorderRadius.circular(Radii.pill),
                    ),
                    child: Text(
                      s.fleetPressureLabel(fleet.system.pressure),
                      style: t.caption.copyWith(
                        color: fleet.system.pressure == 'critical' ? c.danger : c.textSecondary,
                        fontWeight: FontWeight.w600,
                      ),
                    ),
                  ),
                  const SizedBox(width: Space.x2),
                  Text(
                    'CPU ${fleet.system.cpuPercent.toStringAsFixed(0)}%',
                    style: t.caption.copyWith(color: c.textSecondary),
                  ),
                  if (fleet.system.availablePercent != null) ...[
                    const SizedBox(width: Space.x2),
                    Text(
                      '${fleet.system.availablePercent!.toStringAsFixed(0)}% free',
                      style: t.caption.copyWith(color: c.textTertiary),
                    ),
                  ],
                ],
              ),
              const SizedBox(height: Space.x2),
              Row(
                children: [
                  Expanded(child: Text(s.fleetAutoPause, style: t.subhead)),
                  Switch(
                    key: const Key('fleet-autopause-switch'),
                    value: fleet.autoPause,
                    onChanged: _busy ? null : (v) => unawaited(_controlFleet('setAutoPause', enabled: v)),
                  ),
                ],
              ),
              const SizedBox(height: Space.x2),
              Wrap(
                spacing: Space.x1_5,
                children: [
                  for (final opt in (fleet.policyOptions.isNotEmpty
                      ? fleet.policyOptions
                      : const [
                          MobileFleetPolicy(mode: 'saver', maxParallel: 5),
                          MobileFleetPolicy(mode: 'balanced', maxParallel: 10),
                          MobileFleetPolicy(mode: 'max', maxParallel: 0),
                        ]))
                    ChoiceChip(
                      key: Key('fleet-policy-${opt.mode}'),
                      label: Text(s.fleetPolicyName(opt.mode)),
                      selected: fleet.policy.mode == opt.mode,
                      onSelected: _busy ? null : (_) => unawaited(_controlFleet('setPolicy', mode: opt.mode)),
                    ),
                ],
              ),
            ],
          ),
        ),
        if (swarms != null && swarms.clusters.isNotEmpty) ...[
          const SizedBox(height: Space.x2_5),
          AppCard(
            key: const Key('fleet-swarm-summary-banner'),
            color: c.accentSoft,
            borderColor: c.accent.withValues(alpha: 0.3),
            padding: const EdgeInsets.symmetric(horizontal: Space.x3, vertical: Space.x2_5),
            onTap: () => setState(() => _tab = 1),
            child: Row(
              children: [
                NomiIcon(NomiIconData.binaryTree2, size: IconSizes.sm, color: c.accentText),
                const SizedBox(width: Space.x2),
                Expanded(
                  child: Text(
                    s.fleetSwarmsBanner(
                      swarms.clusters.length,
                      swarms.clusters.fold(0, (a, b) => a + b.nomiCount),
                      swarms.clusters.fold(0, (a, b) => a + b.workerCount),
                    ),
                    style: t.caption.copyWith(color: c.accentText, fontWeight: FontWeight.w600),
                  ),
                ),
                NomiIcon(NomiIconData.chevronRight, size: IconSizes.xs, color: c.accentText),
              ],
            ),
          ),
        ],
        const SizedBox(height: Space.x3),
        SingleChildScrollView(
          scrollDirection: Axis.horizontal,
          child: Row(
            spacing: Space.x1_5,
            children: [
              for (final f in [
                ('all', s.allProvidersLabel),
                ('running', s.fleetColRunning),
                ('todo', s.fleetColTodo),
                ('paused', s.fleetColPaused),
                ('done', s.fleetColDone),
              ])
                FilterChip(
                  key: Key('fleet-col-${f.$1}'),
                  label: Text(f.$2),
                  selected: _colFilter == f.$1,
                  onSelected: (_) => setState(() => _colFilter = f.$1),
                ),
            ],
          ),
        ),
        const SizedBox(height: Space.x2_5),
        if (filtered.isEmpty)
          EmptyState(icon: NomiIconData.subtask, title: s.fleetEmptyTitle, body: s.fleetEmptyBody)
        else
          for (final a in filtered) ...[
            _FleetAgentCard(
              agent: a,
              busy: _busy,
              onOpen: a.sessionId.isNotEmpty ? () => unawaited(_openSession(a.sessionId)) : null,
              onPause: a.pausable && a.column != 'paused'
                  ? () => unawaited(_controlFleet('pause', id: a.id))
                  : null,
              onResume: a.column == 'paused' ? () => unawaited(_controlFleet('resume', id: a.id)) : null,
              onArchive: a.column == 'done' && a.needsYou.isEmpty
                  ? () => unawaited(_controlFleet('archive', id: a.id))
                  : null,
            ),
            const SizedBox(height: Space.x2),
          ],
      ],
    );
  }

  Widget _buildSwarmClusters(BuildContext context, S s, NomiColors c, NomiType t) {
    final overview = _swarms ?? const MobileSwarmOverview();
    return ListView(
      padding: const EdgeInsets.fromLTRB(Space.page, Space.x1, Space.page, Space.x8),
      children: [
        if (overview.joinables.isNotEmpty) ...[
          Container(
            key: const Key('mobile-swarm-joinables'),
            padding: const EdgeInsets.all(Space.x3),
            decoration: BoxDecoration(
              color: c.success.withValues(alpha: 0.1),
              borderRadius: BorderRadius.circular(Radii.md),
              border: Border.all(color: c.success.withValues(alpha: 0.35), width: 0.75),
            ),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Row(
                  children: [
                    NomiIcon(NomiIconData.binaryTree2, size: IconSizes.sm, color: c.success),
                    const SizedBox(width: Space.x1_5),
                    Text(
                      s.swarmJoinablesTitle(overview.joinables.length),
                      style: t.caption.copyWith(color: c.success, fontWeight: FontWeight.w600),
                    ),
                  ],
                ),
                const SizedBox(height: Space.x2),
                Wrap(
                  spacing: Space.x1_5,
                  runSpacing: Space.x1_5,
                  children: [
                    for (final j in overview.joinables)
                      ActionChip(
                        key: Key('mobile-joinable-${j.conversationId}'),
                        tooltip: j.rolePrompt.isNotEmpty
                            ? j.rolePrompt
                            : (j.brief.isNotEmpty ? j.brief : null),
                        label: Text(
                          () {
                            final title = j.title.isNotEmpty ? j.title : j.conversationId;
                            return j.projectName.isNotEmpty ? '$title · ${j.projectName}' : title;
                          }(),
                        ),
                        onPressed: () => unawaited(_openSession(j.sessionId)),
                      ),
                  ],
                ),
                for (final j in overview.joinables)
                  if (j.rolePrompt.isNotEmpty || j.brief.isNotEmpty) ...[
                    const SizedBox(height: Space.x1_5),
                    Text(
                      '${j.title.isNotEmpty ? j.title : j.conversationId}：${j.rolePrompt.isNotEmpty ? j.rolePrompt : j.brief}',
                      maxLines: 2,
                      overflow: TextOverflow.ellipsis,
                      style: t.caption.copyWith(color: c.textSecondary),
                    ),
                  ],
              ],
            ),
          ),
          const SizedBox(height: Space.x3),
        ],
        if (overview.clusters.isEmpty)
          EmptyState(
            icon: NomiIconData.binaryTree2,
            title: s.swarmOverviewEmptyTitle,
            body: s.swarmOverviewEmptyBody,
          )
        else
          for (final cl in overview.clusters) ...[
            _MobileSwarmClusterCard(
              cluster: cl,
              onOpenSession: (sid) => unawaited(_openSession(sid)),
            ),
            const SizedBox(height: Space.x3),
          ],
      ],
    );
  }
}

class _FleetAgentCard extends StatelessWidget {
  const _FleetAgentCard({
    required this.agent,
    required this.busy,
    this.onOpen,
    this.onPause,
    this.onResume,
    this.onArchive,
  });

  final MobileFleetAgent agent;
  final bool busy;
  final VoidCallback? onOpen;
  final VoidCallback? onPause;
  final VoidCallback? onResume;
  final VoidCallback? onArchive;

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final c = context.colors;
    final t = context.type;
    final colColor = switch (agent.column) {
      'running' => c.success,
      'paused' => c.warning,
      'todo' => c.accentText,
      _ => c.textTertiary,
    };
    return AppCard(
      key: Key('fleet-agent-${agent.id}'),
      onTap: onOpen,
      padding: const EdgeInsets.all(Space.x3),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              AgentIcon(backend: agent.backend, fallback: NomiIconData.subtask, size: 32),
              const SizedBox(width: Space.x2_5),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      agent.title.isNotEmpty ? agent.title : backendName(agent.backend),
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: t.rowTitle,
                    ),
                    const SizedBox(height: 2),
                    Text(
                      [
                        backendName(agent.backend),
                        if (agent.folder.isNotEmpty) agent.folder,
                        if (agent.usage != null && agent.usage!.rssBytes > 0)
                          '${(agent.usage!.rssBytes / (1024 * 1024)).round()} MB',
                      ].join(' · '),
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: t.footnote,
                    ),
                  ],
                ),
              ),
              Container(
                padding: const EdgeInsets.symmetric(horizontal: Space.x2, vertical: 2),
                decoration: BoxDecoration(
                  color: c.surfaceMuted,
                  borderRadius: BorderRadius.circular(Radii.pill),
                ),
                child: Text(
                  switch (agent.column) {
                    'running' => s.fleetColRunning,
                    'paused' => s.fleetColPaused,
                    'todo' => s.fleetColTodo,
                    _ => s.fleetColDone,
                  },
                  style: t.caption.copyWith(color: colColor, fontWeight: FontWeight.w600),
                ),
              ),
            ],
          ),
          if (agent.summary.isNotEmpty) ...[
            const SizedBox(height: Space.x2),
            Text(agent.summary, maxLines: 2, overflow: TextOverflow.ellipsis, style: t.footnote),
          ],
          if (onPause != null || onResume != null || onArchive != null || onOpen != null) ...[
            const SizedBox(height: Space.x2),
            Wrap(
              spacing: Space.x2,
              runSpacing: Space.x1_5,
              children: [
                if (onPause != null)
                  OutlinedButton(
                    key: Key('fleet-pause-${agent.id}'),
                    style: CardButtonStyles.secondary(context, compact: true),
                    onPressed: busy ? null : onPause,
                    child: CardButtonLabel(label: s.fleetPauseAction),
                  ),
                if (onResume != null)
                  FilledButton(
                    key: Key('fleet-resume-${agent.id}'),
                    style: CardButtonStyles.primary(context, compact: true),
                    onPressed: busy ? null : onResume,
                    child: CardButtonLabel(label: s.fleetResumeAction),
                  ),
                if (onArchive != null)
                  TextButton(
                    key: Key('fleet-archive-${agent.id}'),
                    style: CardButtonStyles.ghost(context, compact: true),
                    onPressed: busy ? null : onArchive,
                    child: CardButtonLabel(label: s.fleetArchiveAction),
                  ),
                if (onOpen != null)
                  TextButton(
                    style: CardButtonStyles.ghost(context, compact: true),
                    onPressed: onOpen,
                    child: CardButtonLabel(label: s.fleetOpenChat),
                  ),
              ],
            ),
          ],
        ],
      ),
    );
  }
}

class _MobileSwarmClusterCard extends StatefulWidget {
  const _MobileSwarmClusterCard({required this.cluster, required this.onOpenSession});
  final MobileSwarmCluster cluster;
  final ValueChanged<String> onOpenSession;

  @override
  State<_MobileSwarmClusterCard> createState() => _MobileSwarmClusterCardState();
}

class _MobileSwarmClusterCardState extends State<_MobileSwarmClusterCard> {
  String? _selectedNodeId;

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final c = context.colors;
    final t = context.type;
    final cl = widget.cluster;

    final filteredHops = _selectedNodeId == null
        ? cl.hops
        : cl.hops.where((h) => h.fromId == _selectedNodeId || h.toId == _selectedNodeId).toList();

    return AppCard(
      key: Key('mobile-swarm-cluster-${cl.clusterId}'),
      padding: const EdgeInsets.all(Space.x3),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              NomiIcon(NomiIconData.binaryTree2, size: IconSizes.md, color: c.accentText),
              const SizedBox(width: Space.x2),
              Expanded(child: Text(cl.title, style: t.rowTitle)),
              Text(
                '${s.swarmWorkersStat(cl.workerCount)} · ${s.swarmTurnsStat(cl.totalTurns)}',
                style: t.caption.copyWith(color: c.textTertiary),
              ),
            ],
          ),
          const SizedBox(height: Space.x2_5),
          for (final sa in cl.superagents) ...[
            InkWell(
              onTap: () => setState(() => _selectedNodeId = _selectedNodeId == 'nomi:${sa.conversationId}' ? null : 'nomi:${sa.conversationId}'),
              borderRadius: BorderRadius.circular(Radii.sm),
              child: Container(
                padding: const EdgeInsets.all(Space.x2),
                decoration: BoxDecoration(
                  color: _selectedNodeId == 'nomi:${sa.conversationId}' ? c.accentSoft : c.surfaceSunken,
                  borderRadius: BorderRadius.circular(Radii.sm),
                  border: Border.all(
                    color: _selectedNodeId == 'nomi:${sa.conversationId}' ? c.accent : c.cardBorder,
                    width: 0.75,
                  ),
                ),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Row(
                      children: [
                        Expanded(
                          child: Text(sa.title.isNotEmpty ? sa.title : sa.conversationId, style: t.subhead.copyWith(fontWeight: FontWeight.w600)),
                        ),
                        TextButton(
                          onPressed: () => widget.onOpenSession(sa.sessionId),
                          child: Text(s.fleetOpenChat),
                        ),
                      ],
                    ),
                    if (sa.workers.isNotEmpty)
                      Wrap(
                        spacing: Space.x1_5,
                        runSpacing: Space.x1,
                        children: [
                          for (final w in sa.workers)
                            FilterChip(
                              key: Key('swarm-node-${sa.conversationId}-${w.name}'),
                              selected: _selectedNodeId == 'worker:${sa.conversationId}:${w.name}',
                              label: Text('@${w.name}'),
                              onSelected: (sel) => setState(
                                () => _selectedNodeId = sel ? 'worker:${sa.conversationId}:${w.name}' : null,
                              ),
                            ),
                        ],
                      ),
                  ],
                ),
              ),
            ),
            const SizedBox(height: Space.x2),
          ],
          if (filteredHops.isEmpty)
            Text(s.swarmHopsEmpty, style: t.footnote)
          else
            for (final hop in filteredHops)
              Padding(
                padding: const EdgeInsets.only(bottom: Space.x1_5),
                child: Container(
                  key: Key('mobile-swarm-hop-${hop.id}'),
                  padding: const EdgeInsets.symmetric(horizontal: Space.x2_5, vertical: Space.x2),
                  decoration: BoxDecoration(
                    color: c.surfaceMuted,
                    borderRadius: BorderRadius.circular(Radii.sm),
                  ),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Row(
                        children: [
                          Container(
                            padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
                            decoration: BoxDecoration(color: c.accentSoft, borderRadius: BorderRadius.circular(Radii.pill)),
                            child: Text(
                              s.swarmActionLabel(hop.action),
                              style: t.caption.copyWith(color: c.accentText, fontWeight: FontWeight.w600),
                            ),
                          ),
                          const SizedBox(width: Space.x1_5),
                          Expanded(
                            child: Text(
                              '${hop.fromLabel} → ${hop.toLabel}',
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                              style: t.caption.copyWith(color: c.text, fontWeight: FontWeight.w500),
                            ),
                          ),
                          if (hop.triggered)
                            Text(
                              s.swarmWokenBadge,
                              style: t.caption.copyWith(color: c.success, fontWeight: FontWeight.w600),
                            ),
                        ],
                      ),
                      if (hop.summary.isNotEmpty) ...[
                        const SizedBox(height: 4),
                        Text(hop.summary, maxLines: 2, overflow: TextOverflow.ellipsis, style: t.footnote),
                      ],
                      if (hop.targetSessionId.isNotEmpty)
                        Align(
                          alignment: Alignment.centerRight,
                          child: TextButton(
                            key: Key('mobile-hop-open-${hop.id}'),
                            onPressed: () => widget.onOpenSession(hop.targetSessionId),
                            child: Text(s.fleetOpenChat),
                          ),
                        ),
                    ],
                  ),
                ),
              ),
        ],
      ),
    );
  }
}

class _DispatchSwarmSheet extends StatefulWidget {
  const _DispatchSwarmSheet();

  @override
  State<_DispatchSwarmSheet> createState() => _DispatchSwarmSheetState();
}

class _DispatchSwarmSheetState extends State<_DispatchSwarmSheet> {
  final _ctrl = TextEditingController();

  @override
  void dispose() {
    _ctrl.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final c = context.colors;
    final t = context.type;
    return Padding(
      padding: EdgeInsets.only(bottom: MediaQuery.viewInsetsOf(context).bottom),
      child: Container(
        padding: const EdgeInsets.fromLTRB(Space.page, Space.x4, Space.page, Space.x6),
        decoration: BoxDecoration(
          color: c.surface,
          borderRadius: const BorderRadius.vertical(top: Radius.circular(Radii.lg)),
        ),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Text(s.fleetDispatchSwarm, style: t.headline),
            const SizedBox(height: Space.x3),
            TextField(
              key: const Key('dispatch-swarm-goal-input'),
              controller: _ctrl,
              minLines: 2,
              maxLines: 4,
              autofocus: true,
              decoration: InputDecoration(
                hintText: s.fleetDispatchSwarmGoalHint,
                filled: true,
                fillColor: c.surfaceMuted,
                border: OutlineInputBorder(borderRadius: BorderRadius.circular(Radii.md), borderSide: BorderSide.none),
              ),
            ),
            const SizedBox(height: Space.x4),
            FilledButton(
              key: const Key('dispatch-swarm-submit'),
              onPressed: () {
                final g = _ctrl.text.trim();
                if (g.isNotEmpty) Navigator.of(context).pop(g);
              },
              child: Text(s.fleetStartSwarmBtn),
            ),
          ],
        ),
      ),
    );
  }
}
