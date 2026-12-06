import 'dart:async';

import 'package:material_ui/material_ui.dart';

import '../core/client.dart';
import '../core/errors.dart';
import '../core/models.dart';
import 'chrome.dart';
import 'icons.dart';
import 'strings.dart';
import 'theme.dart';
import 'widgets.dart';

/// 会话顶部的蜂群概览胶囊条（含并行重叠告警与点击打开抽屉）。
class SwarmMobileOverviewBar extends StatelessWidget {
  const SwarmMobileOverviewBar({
    super.key,
    required this.swarm,
    required this.onTap,
  });

  final MobileSwarmSessionSnapshot swarm;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final c = context.colors;
    final t = context.type;
    final overlaps = swarm.overlappingSwarms;
    return Padding(
      padding: const EdgeInsets.fromLTRB(Space.page, Space.x1, Space.page, Space.x1),
      child: Pressable(
        onTap: onTap,
        borderRadius: BorderRadius.circular(Radii.md),
        child: Container(
          key: const Key('mobile-swarm-overview-bar'),
          padding: const EdgeInsets.symmetric(horizontal: Space.x3, vertical: Space.x2),
          decoration: BoxDecoration(
            color: c.surface,
            borderRadius: BorderRadius.circular(Radii.md),
            border: Border.all(
              color: overlaps.isNotEmpty ? c.warning.withValues(alpha: 0.55) : c.accent.withValues(alpha: 0.3),
              width: 0.85,
            ),
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Row(
                children: [
                  NomiIcon(NomiIconData.binaryTree2, size: IconSizes.sm, color: c.accentText),
                  const SizedBox(width: Space.x1_5),
                  Expanded(
                    child: Text(
                      swarm.title.isNotEmpty ? swarm.title : s.swarmDrawerTitle,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: t.caption.copyWith(color: c.text, fontWeight: FontWeight.w600),
                    ),
                  ),
                  Text(
                    '${s.swarmWorkersStat(swarm.workers.length)} · ${s.swarmTurnsStat(swarm.totalTurns)}',
                    style: t.caption.copyWith(color: c.textTertiary),
                  ),
                  const SizedBox(width: Space.x1),
                  NomiIcon(NomiIconData.chevronRight, size: IconSizes.xs, color: c.textTertiary),
                ],
              ),
              if (overlaps.isNotEmpty) ...[
                const SizedBox(height: Space.x1_5),
                Container(
                  key: const Key('mobile-swarm-overlap-warning'),
                  padding: const EdgeInsets.symmetric(horizontal: Space.x2, vertical: 3),
                  decoration: BoxDecoration(
                    color: c.warning.withValues(alpha: 0.14),
                    borderRadius: BorderRadius.circular(Radii.sm),
                  ),
                  child: Row(
                    children: [
                      NomiIcon(NomiIconData.alertTriangle, size: IconSizes.xs, color: c.warning),
                      const SizedBox(width: Space.x1_5),
                      Expanded(
                        child: Text(
                          '${s.swarmOverlapWarning(overlaps.length)} · ${overlaps.map((o) => o.files.take(2).join(', ')).where((x) => x.isNotEmpty).join('; ')}',
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: t.caption.copyWith(color: c.warning, fontWeight: FontWeight.w600),
                        ),
                      ),
                    ],
                  ),
                ),
              ],
            ],
          ),
        ),
      ),
    );
  }
}

/// 跨主对话通知收件箱条：支持一键「让 Nomi 续接」或「忽略」。
class SwarmMobileInboxBanner extends StatelessWidget {
  const SwarmMobileInboxBanner({
    super.key,
    required this.notifications,
    required this.busy,
    required this.onWake,
    required this.onDismiss,
  });

  final List<MobileSwarmNotification> notifications;
  final bool busy;
  final ValueChanged<MobileSwarmNotification> onWake;
  final ValueChanged<MobileSwarmNotification> onDismiss;

  @override
  Widget build(BuildContext context) {
    if (notifications.isEmpty) return const SizedBox.shrink();
    final note = notifications.first;
    final s = S.of(context);
    final c = context.colors;
    final t = context.type;

    return Padding(
      padding: const EdgeInsets.fromLTRB(Space.page, Space.x1, Space.page, Space.x1),
      child: Container(
        key: Key('mobile-swarm-inbox-${note.id}'),
        padding: const EdgeInsets.all(Space.x3),
        decoration: BoxDecoration(
          color: c.accentSoft,
          borderRadius: BorderRadius.circular(Radii.md),
          border: Border.all(color: c.accent.withValues(alpha: 0.35), width: 0.8),
        ),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                NomiIcon(NomiIconData.bell, size: IconSizes.sm, color: c.accentText),
                const SizedBox(width: Space.x1_5),
                Expanded(
                  child: Text(
                    s.swarmInboxFrom(note.fromTitle.isNotEmpty ? note.fromTitle : note.fromConversationId),
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: t.caption.copyWith(color: c.accentText, fontWeight: FontWeight.w600),
                  ),
                ),
                if (notifications.length > 1)
                  Text(
                    '+${notifications.length - 1}',
                    style: t.caption.copyWith(color: c.accentText, fontWeight: FontWeight.w600),
                  ),
              ],
            ),
            const SizedBox(height: Space.x1),
            Text(note.content, maxLines: 2, overflow: TextOverflow.ellipsis, style: t.footnote.copyWith(color: c.text)),
            const SizedBox(height: Space.x2),
            Row(
              mainAxisAlignment: MainAxisAlignment.end,
              children: [
                TextButton(
                  key: Key('mobile-inbox-dismiss-${note.id}'),
                  style: CardButtonStyles.ghost(context, compact: true),
                  onPressed: busy ? null : () => onDismiss(note),
                  child: CardButtonLabel(label: s.swarmInboxDismissBtn),
                ),
                const SizedBox(width: Space.x1_5),
                FilledButton(
                  key: Key('mobile-inbox-wake-${note.id}'),
                  style: CardButtonStyles.primary(context, compact: true),
                  onPressed: busy ? null : () => onWake(note),
                  child: CardButtonLabel(label: s.swarmInboxWakeBtn),
                ),
              ],
            ),
          ],
        ),
      ),
    );
  }
}

/// 打开底部蜂群协作与拓扑抽屉。
Future<void> showSwarmDetailSheet(
  BuildContext context, {
  required NomiClient client,
  required MobileSwarmSessionState initialState,
  required ValueChanged<MobileSwarmSessionState> onStateUpdated,
  required ValueChanged<String> onOpenSession,
}) async {
  await showModalBottomSheet<void>(
    context: context,
    isScrollControlled: true,
    backgroundColor: Colors.transparent,
    builder: (_) => _SwarmDetailSheet(
      client: client,
      initialState: initialState,
      onStateUpdated: onStateUpdated,
      onOpenSession: onOpenSession,
    ),
  );
}

class _SwarmDetailSheet extends StatefulWidget {
  const _SwarmDetailSheet({
    required this.client,
    required this.initialState,
    required this.onStateUpdated,
    required this.onOpenSession,
  });

  final NomiClient client;
  final MobileSwarmSessionState initialState;
  final ValueChanged<MobileSwarmSessionState> onStateUpdated;
  final ValueChanged<String> onOpenSession;

  @override
  State<_SwarmDetailSheet> createState() => _SwarmDetailSheetState();
}

class _SwarmDetailSheetState extends State<_SwarmDetailSheet> {
  late MobileSwarmSessionState _state = widget.initialState;
  int _tab = 0; // 0: trace, 1: board & peers
  String? _selectedNodeId;
  bool _busy = false;
  final _postCtrl = TextEditingController();
  final _peerSearchCtrl = TextEditingController();
  String _peerQuery = '';

  @override
  void dispose() {
    _postCtrl.dispose();
    _peerSearchCtrl.dispose();
    super.dispose();
  }

  Future<void> _reload() async {
    try {
      final fresh = await widget.client.getSwarmSession(_state.sessionId);
      if (!mounted) return;
      setState(() => _state = fresh);
      widget.onStateUpdated(fresh);
    } on Object {
      // ignore transient error
    }
  }

  Future<void> _control(String action) async {
    final sw = _state.swarm;
    if (sw == null || _busy) return;
    setState(() => _busy = true);
    try {
      final res = await widget.client.controlSwarm(swarmId: sw.id, action: action);
      if (action == 'merge' && res.merge != null && mounted) {
        final s = S.of(context);
        final msg = res.merge!.ok
            ? s.swarmMergeDone(res.merge!.mergedFiles.length)
            : s.swarmMergeConflict(res.merge!.error);
        ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(msg)));
      }
      await _reload();
    } on Object catch (e) {
      if (!mounted) return;
      final msg = e is RpcError && e.code == 'NOT_FOUND' ? S.of(context).desktopUpgradeRequired : '$e';
      ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(msg)));
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _postBoard() async {
    final sw = _state.swarm;
    final text = _postCtrl.text.trim();
    if (sw == null || text.isEmpty || _busy) return;
    setState(() => _busy = true);
    try {
      await widget.client.postSwarmBoard(swarmId: sw.id, content: text);
      _postCtrl.clear();
      await _reload();
    } on Object catch (e) {
      if (!mounted) return;
      final msg = e is RpcError && e.code == 'NOT_FOUND' ? S.of(context).desktopUpgradeRequired : '$e';
      ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(msg)));
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _notifyPeer(MobileSwarmLinkedPeer peer) async {
    final s = S.of(context);
    final payload = await showDialog<(String, bool)>(
      context: context,
      builder: (_) => const _NotifyPeerDialog(),
    );
    if (payload == null || !mounted) return;
    setState(() => _busy = true);
    try {
      await widget.client.notifySwarmPeer(
        fromSessionId: _state.sessionId,
        toSessionId: peer.sessionId,
        content: payload.$1,
        autoWake: payload.$2,
      );
      if (mounted) {
        ScaffoldMessenger.of(context).showSnackBar(
          SnackBar(content: Text(s.swarmNotifySent(peer.title.isNotEmpty ? peer.title : peer.conversationId))),
        );
      }
      await _reload();
    } on Object catch (e) {
      if (!mounted) return;
      final msg = e is RpcError && e.code == 'NOT_FOUND' ? S.of(context).desktopUpgradeRequired : '$e';
      ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(msg)));
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _editRolePrompt() async {
    final s = S.of(context);
    final nextPrompt = await showJoinableRolePromptDialog(
      context,
      initialValue: _state.joinableRolePrompt,
    );
    if (nextPrompt == null || !mounted) return;
    final trimmed = nextPrompt.trim();
    setState(() => _busy = true);
    try {
      await widget.client.setSessionJoinable(
        _state.sessionId,
        true,
        rolePrompt: trimmed,
      );
      if (mounted && trimmed.isNotEmpty) {
        ScaffoldMessenger.of(context).showSnackBar(
          SnackBar(content: Text(s.joinableRolePromptSaved)),
        );
      }
      await _reload();
    } on Object catch (e) {
      if (!mounted) return;
      final msg = e is RpcError && e.code == 'NOT_FOUND' ? S.of(context).desktopUpgradeRequired : '$e';
      ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(msg)));
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _toggleJoinable(bool enable) async {
    final s = S.of(context);
    String? rolePrompt;
    if (enable) {
      final raw = await showJoinableRolePromptDialog(
        context,
        initialValue: _state.joinableRolePrompt,
        confirmLabel: s.joinableEnableConfirm,
      );
      if (raw == null || !mounted) return;
      rolePrompt = raw.trim();
    }
    setState(() => _busy = true);
    try {
      await widget.client.setSessionJoinable(
        _state.sessionId,
        enable,
        rolePrompt: rolePrompt,
      );
      if (mounted && enable && (rolePrompt?.isNotEmpty ?? false)) {
        ScaffoldMessenger.of(context).showSnackBar(
          SnackBar(content: Text(s.joinableRolePromptSaved)),
        );
      }
      await _reload();
    } on Object catch (e) {
      if (!mounted) return;
      final msg = e is RpcError && e.code == 'NOT_FOUND' ? S.of(context).desktopUpgradeRequired : '$e';
      ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(msg)));
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final c = context.colors;
    final t = context.type;
    final sw = _state.swarm;
    final cluster = _state.cluster;

    return Container(
      key: const Key('mobile-swarm-detail-sheet'),
      constraints: BoxConstraints(maxHeight: MediaQuery.sizeOf(context).height * 0.85),
      padding: EdgeInsets.fromLTRB(
        Space.page,
        Space.x4,
        Space.page,
        Space.x4 + MediaQuery.viewInsetsOf(context).bottom,
      ),
      decoration: BoxDecoration(
        color: c.surface,
        borderRadius: const BorderRadius.vertical(top: Radius.circular(Radii.lg)),
      ),
      child: Column(
        children: [
          Row(
            children: [
              NomiIcon(NomiIconData.binaryTree2, size: IconSizes.md, color: c.accentText),
              const SizedBox(width: Space.x2),
              Expanded(child: Text(s.swarmDrawerTitle, style: t.headline)),
              FilterChip(
                key: const Key('mobile-sheet-joinable-toggle'),
                selected: _state.joinable,
                label: Text(s.joinableLabel),
                onSelected: _busy ? null : (v) => unawaited(_toggleJoinable(v)),
              ),
            ],
          ),
          if (_state.joinable && _state.joinableRolePrompt.isNotEmpty) ...[
            const SizedBox(height: Space.x1_5),
            InkWell(
              key: const Key('mobile-sheet-role-prompt-card'),
              onTap: _busy ? null : () => unawaited(_editRolePrompt()),
              borderRadius: BorderRadius.circular(Radii.sm),
              child: Container(
                width: double.infinity,
                padding: const EdgeInsets.symmetric(horizontal: Space.x2_5, vertical: Space.x1_5),
                decoration: BoxDecoration(
                  color: c.accentSoft.withValues(alpha: 0.45),
                  borderRadius: BorderRadius.circular(Radii.sm),
                  border: Border.all(color: c.accent.withValues(alpha: 0.25), width: 0.75),
                ),
                child: Text(
                  _state.joinableRolePrompt,
                  maxLines: 2,
                  overflow: TextOverflow.ellipsis,
                  style: t.caption.copyWith(color: c.textSecondary),
                ),
              ),
            ),
          ],
          const SizedBox(height: Space.x2_5),
          SlidingSegmented(
            labels: [s.swarmTabTrace, s.swarmTabBoard],
            index: _tab,
            keys: const [Key('mobile-swarm-tab-trace'), Key('mobile-swarm-tab-board')],
            onChanged: (i) => setState(() => _tab = i),
          ),
          const SizedBox(height: Space.x2_5),
          if (sw != null && sw.overlappingSwarms.isNotEmpty) ...[
            Notice(
              text: s.swarmOverlapDetail(sw.overlappingSwarms.map((o) => o.files.take(2).join(', ')).join('; ')),
            ),
            const SizedBox(height: Space.x2),
          ],
          Expanded(
            child: _tab == 0
                ? _buildTraceTab(s, c, t, cluster, sw)
                : _buildBoardAndPeersTab(s, c, t, sw),
          ),
          if (sw != null) ...[
            const SizedBox(height: Space.x2),
            Wrap(
              spacing: Space.x2,
              runSpacing: Space.x1_5,
              children: [
                if (sw.status == 'active')
                  OutlinedButton(
                    key: const Key('mobile-swarm-pause-btn'),
                    onPressed: _busy ? null : () => unawaited(_control('pauseAll')),
                    child: Text(s.fleetPauseAction),
                  ),
                if (sw.status == 'paused')
                  FilledButton(
                    key: const Key('mobile-swarm-resume-btn'),
                    onPressed: _busy ? null : () => unawaited(_control('resumeAll')),
                    child: Text(s.fleetResumeAction),
                  ),
                if (sw.workers.any((w) => w.workspaceMode == 'worktree'))
                  OutlinedButton(
                    key: const Key('mobile-swarm-merge-btn'),
                    onPressed: _busy ? null : () => unawaited(_control('merge')),
                    child: Text(s.swarmMergeBtn),
                  ),
                if (sw.status == 'active' || sw.status == 'paused')
                  TextButton(
                    key: const Key('mobile-swarm-stop-btn'),
                    onPressed: _busy ? null : () => unawaited(_control('stop')),
                    child: Text(s.swarmStopBtn),
                  ),
              ],
            ),
          ],
        ],
      ),
    );
  }

  Widget _buildTraceTab(
    S s,
    NomiColors c,
    NomiType t,
    MobileSwarmCluster? cluster,
    MobileSwarmSessionSnapshot? sw,
  ) {
    final hops = cluster?.hops ?? const <MobileSwarmHop>[];
    final shownHops = _selectedNodeId == null
        ? hops
        : hops.where((h) => h.fromId == _selectedNodeId || h.toId == _selectedNodeId).toList();
    return ListView(
      children: [
        if (sw != null && sw.workers.isNotEmpty) ...[
          Wrap(
            spacing: Space.x1_5,
            runSpacing: Space.x1,
            children: [
              ChoiceChip(
                label: Text(s.swarmAllNodes),
                selected: _selectedNodeId == null,
                onSelected: (_) => setState(() => _selectedNodeId = null),
              ),
              for (final w in sw.workers)
                ChoiceChip(
                  label: Text('@${w.name}'),
                  selected: _selectedNodeId == 'worker:${sw.conversationId}:${w.name}',
                  onSelected: (sel) => setState(
                    () => _selectedNodeId = sel ? 'worker:${sw.conversationId}:${w.name}' : null,
                  ),
                ),
            ],
          ),
          const SizedBox(height: Space.x2_5),
        ],
        if (shownHops.isEmpty)
          Text(s.swarmHopsEmpty, style: t.footnote)
        else
          for (final h in shownHops)
            Container(
              key: Key('mobile-sheet-hop-${h.id}'),
              margin: const EdgeInsets.only(bottom: Space.x1_5),
              padding: const EdgeInsets.all(Space.x2_5),
              decoration: BoxDecoration(color: c.surfaceSunken, borderRadius: BorderRadius.circular(Radii.sm)),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Row(
                    children: [
                      Text(
                        s.swarmActionLabel(h.action),
                        style: t.caption.copyWith(color: c.accentText, fontWeight: FontWeight.w600),
                      ),
                      const SizedBox(width: Space.x1_5),
                      Expanded(
                        child: Text(
                          '${h.fromLabel} → ${h.toLabel}',
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: t.caption.copyWith(color: c.text),
                        ),
                      ),
                    ],
                  ),
                  if (h.summary.isNotEmpty) ...[
                    const SizedBox(height: 4),
                    Text(h.summary, style: t.footnote),
                  ],
                  if (h.targetSessionId.isNotEmpty)
                    Align(
                      alignment: Alignment.centerRight,
                      child: TextButton(
                        onPressed: () {
                          Navigator.of(context).pop();
                          widget.onOpenSession(h.targetSessionId);
                        },
                        child: Text(s.fleetOpenChat),
                      ),
                    ),
                ],
              ),
            ),
      ],
    );
  }

  Widget _buildBoardAndPeersTab(S s, NomiColors c, NomiType t, MobileSwarmSessionSnapshot? sw) {
    final linked = sw?.linkedPeers ?? const <MobileSwarmLinkedPeer>[];
    final linkedIds = {for (final p in linked) p.conversationId};
    final unlinked = _state.availablePeers.where((p) => !linkedIds.contains(p.conversationId)).toList();
    final peerByConvId = {for (final p in _state.availablePeers) p.conversationId: p};
    final tokens = _peerQuery.trim().toLowerCase().split(RegExp(r'\s+')).where((e) => e.isNotEmpty).toList();
    bool matchPeer(MobileSwarmLinkedPeer p, String folderName) {
      if (tokens.isEmpty) return true;
      final hay = '${p.title} $folderName ${p.conversationId}'.toLowerCase();
      return tokens.every((tok) => hay.contains(tok));
    }
    final filteredLinked = linked.where((p) {
      final f = p.projectName.isNotEmpty ? p.projectName : (peerByConvId[p.conversationId]?.projectName ?? '');
      return matchPeer(p, f);
    }).toList();
    final filteredUnlinked = unlinked.where((p) => matchPeer(p, p.projectName)).toList();

    return ListView(
      children: [
        if (sw != null) ...[
          Row(
            children: [
              Expanded(
                child: TextField(
                  key: const Key('mobile-swarm-board-input'),
                  controller: _postCtrl,
                  decoration: InputDecoration(
                    hintText: s.swarmBoardInputHint,
                    isDense: true,
                    filled: true,
                    fillColor: c.surfaceMuted,
                    border: OutlineInputBorder(borderRadius: BorderRadius.circular(Radii.md), borderSide: BorderSide.none),
                  ),
                ),
              ),
              const SizedBox(width: Space.x1_5),
              FilledButton(
                key: const Key('mobile-swarm-board-send'),
                onPressed: _busy ? null : _postBoard,
                child: Text(s.send),
              ),
            ],
          ),
          const SizedBox(height: Space.x2_5),
          if (sw.board.isEmpty)
            Text(s.swarmBoardEmpty, style: t.footnote)
          else
            for (final post in sw.board)
              Container(
                margin: const EdgeInsets.only(bottom: Space.x1_5),
                padding: const EdgeInsets.all(Space.x2_5),
                decoration: BoxDecoration(color: c.surfaceSunken, borderRadius: BorderRadius.circular(Radii.sm)),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text('${post.from} · ${post.kind}', style: t.caption.copyWith(color: c.accentText, fontWeight: FontWeight.w600)),
                    const SizedBox(height: 3),
                    Text(post.content, style: t.footnote.copyWith(color: c.text)),
                  ],
                ),
              ),
          const SizedBox(height: Space.x3),
        ],
        Text(s.swarmPeersTitle, style: t.caption.copyWith(color: c.textSecondary, fontWeight: FontWeight.w600)),
        const SizedBox(height: Space.x1_5),
        if (linked.isNotEmpty || unlinked.isNotEmpty) ...[
          TextField(
            key: const Key('mobile-peer-search-input'),
            controller: _peerSearchCtrl,
            onChanged: (v) => setState(() => _peerQuery = v),
            decoration: InputDecoration(
              hintText: s.peerSearchHint,
              isDense: true,
              filled: true,
              fillColor: c.surfaceMuted,
              prefixIcon: Padding(
                padding: const EdgeInsets.only(left: Space.x2_5, right: Space.x1),
                child: NomiIcon(NomiIconData.search, size: IconSizes.sm, color: c.textTertiary),
              ),
              prefixIconConstraints: const BoxConstraints(minWidth: 32, minHeight: 32),
              border: OutlineInputBorder(borderRadius: BorderRadius.circular(Radii.md), borderSide: BorderSide.none),
            ),
          ),
          const SizedBox(height: Space.x1_5),
        ],
        for (final p in filteredLinked)
          ListTile(
            contentPadding: EdgeInsets.zero,
            title: Text(p.title.isNotEmpty ? p.title : p.conversationId, style: t.subhead),
            subtitle: Text(
              () {
                final f = p.projectName.isNotEmpty
                    ? p.projectName
                    : (peerByConvId[p.conversationId]?.projectName ?? '');
                return f.isNotEmpty ? f : s.folderUnbound;
              }(),
              style: t.caption.copyWith(color: c.textSecondary),
            ),
            trailing: Row(
              mainAxisSize: MainAxisSize.min,
              children: [
                TextButton(
                  key: Key('mobile-peer-notify-${p.conversationId}'),
                  onPressed: _busy ? null : () => unawaited(_notifyPeer(p)),
                  child: Text(s.swarmNotifyPeerBtn),
                ),
                TextButton(
                  onPressed: _busy
                      ? null
                      : () async {
                          await widget.client.linkSwarmPeer(
                            sessionId: _state.sessionId,
                            peerSessionId: p.sessionId,
                            unlink: true,
                          );
                          await _reload();
                        },
                  child: Text(s.swarmUnlinkBtn),
                ),
              ],
            ),
          ),
        for (final p in filteredUnlinked)
          ListTile(
            contentPadding: EdgeInsets.zero,
            title: Text(p.title.isNotEmpty ? p.title : p.conversationId, style: t.subhead),
            subtitle: Text(
              p.projectName.isNotEmpty ? p.projectName : s.folderUnbound,
              style: t.caption.copyWith(color: c.textSecondary),
            ),
            trailing: Wrap(
              spacing: Space.x1,
              children: [
                if (sw != null)
                  OutlinedButton(
                    key: Key('mobile-peer-link-${p.conversationId}'),
                    onPressed: _busy
                        ? null
                        : () async {
                            await widget.client.linkSwarmPeer(
                              sessionId: _state.sessionId,
                              peerSessionId: p.sessionId,
                            );
                            await _reload();
                          },
                    child: Text(s.swarmLinkPeerBtn),
                  ),
                TextButton(
                  key: Key('mobile-peer-notify-${p.conversationId}'),
                  onPressed: _busy ? null : () => unawaited(_notifyPeer(p)),
                  child: Text(s.swarmNotifyPeerBtn),
                ),
              ],
            ),
          ),
      ],
    );
  }
}

class _NotifyPeerDialog extends StatefulWidget {
  const _NotifyPeerDialog();

  @override
  State<_NotifyPeerDialog> createState() => _NotifyPeerDialogState();
}

class _NotifyPeerDialogState extends State<_NotifyPeerDialog> {
  final _ctrl = TextEditingController();
  bool _autoWake = true;

  @override
  void dispose() {
    _ctrl.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    return AlertDialog(
      title: Text(s.swarmNotifyPeerBtn),
      content: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          TextField(
            key: const Key('mobile-peer-notify-input'),
            controller: _ctrl,
            minLines: 2,
            maxLines: 4,
            autofocus: true,
          ),
          const SizedBox(height: Space.x2),
          CheckboxListTile(
            contentPadding: EdgeInsets.zero,
            value: _autoWake,
            onChanged: (v) => setState(() => _autoWake = v ?? true),
            title: Text(s.swarmAutoWakeToggle, style: context.type.footnote),
          ),
        ],
      ),
      actions: [
        TextButton(onPressed: () => Navigator.of(context).pop(), child: Text(s.cancel)),
        FilledButton(
          key: const Key('mobile-peer-notify-send'),
          onPressed: () {
            final t = _ctrl.text.trim();
            if (t.isNotEmpty) Navigator.of(context).pop((t, _autoWake));
          },
          child: Text(s.send),
        ),
      ],
    );
  }
}

/// 弹出「可被蜂群」角色提示词多行输入框（开启时合二为一选用，或已开启后微调）。
Future<String?> showJoinableRolePromptDialog(
  BuildContext context, {
  String initialValue = '',
  String? confirmLabel,
}) =>
    showDialog<String>(
      context: context,
      builder: (_) => _RolePromptDialog(initialValue: initialValue, confirmLabel: confirmLabel),
    );

class _RolePromptDialog extends StatefulWidget {
  const _RolePromptDialog({required this.initialValue, this.confirmLabel});
  final String initialValue;
  final String? confirmLabel;

  @override
  State<_RolePromptDialog> createState() => _RolePromptDialogState();
}

class _RolePromptDialogState extends State<_RolePromptDialog> {
  late final _ctrl = TextEditingController(text: widget.initialValue);

  @override
  void dispose() {
    _ctrl.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    return AlertDialog(
      title: Text(s.joinableRolePromptTitle),
      content: Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(s.joinableRolePromptDesc, style: context.type.footnote),
          const SizedBox(height: Space.x2),
          TextField(
            key: const Key('mobile-role-prompt-input'),
            controller: _ctrl,
            minLines: 3,
            maxLines: 5,
            autofocus: true,
            decoration: InputDecoration(hintText: s.joinableRolePromptHint),
          ),
        ],
      ),
      actions: [
        TextButton(onPressed: () => Navigator.of(context).pop(), child: Text(s.cancel)),
        FilledButton(
          key: const Key('mobile-role-prompt-save'),
          onPressed: () => Navigator.of(context).pop(_ctrl.text),
          child: Text(widget.confirmLabel ?? s.save),
        ),
      ],
    );
  }
}
