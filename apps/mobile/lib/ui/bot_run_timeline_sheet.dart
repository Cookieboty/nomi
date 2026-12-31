import 'dart:async';

import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';

import '../core/client.dart';
import '../core/models.dart';
import 'icons.dart';
import 'scope.dart';
import 'strings.dart';
import 'theme.dart';
import 'widgets.dart';

/// Mobile X-Ray vertical checkpoint timeline replacing desktop DAG canvas.
Future<void> showBotRunTimelineSheet(
  BuildContext context, {
  required String runId,
  String botName = '',
  VoidCallback? onChanged,
}) {
  return showModalBottomSheet<void>(
    context: context,
    isScrollControlled: true,
    backgroundColor: Colors.transparent,
    builder: (_) => _BotRunTimelineSheet(runId: runId, botName: botName, onChanged: onChanged),
  );
}

class _BotRunTimelineSheet extends StatefulWidget {
  const _BotRunTimelineSheet({required this.runId, this.botName = '', this.onChanged});
  final String runId;
  final String botName;
  final VoidCallback? onChanged;

  @override
  State<_BotRunTimelineSheet> createState() => _BotRunTimelineSheetState();
}

class _BotRunTimelineSheetState extends State<_BotRunTimelineSheet> {
  BotRunDetail? _detail;
  bool _loading = true;
  bool _busy = false;
  String _error = '';
  final Set<String> _expanded = {};

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) unawaited(_load());
    });
  }

  Future<void> _load() async {
    final client = AppScope.of(context).client;
    if (client.phase != Phase.online) {
      if (mounted) setState(() => _loading = false);
      return;
    }
    try {
      final d = await client.getBotRunDetail(widget.runId);
      if (mounted) {
        setState(() {
          _detail = d;
          _loading = false;
          _error = '';
        });
      }
    } on Object catch (e) {
      if (mounted) {
        setState(() {
          _loading = false;
          _error = S.of(context).sendError(e);
        });
      }
    }
  }

  Future<void> _cancelRun() async {
    final client = AppScope.of(context).client;
    if (_busy || client.phase != Phase.online) return;
    setState(() => _busy = true);
    try {
      await client.cancelBotRun(widget.runId);
      widget.onChanged?.call();
      await _load();
    } on Object catch (e) {
      if (mounted) setState(() => _error = S.of(context).sendError(e));
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _replayFromStep(String nodeId) async {
    final s = S.of(context);
    final ok = await confirmAction(
      context,
      title: s.botsReplayConfirmTitle,
      body: s.botsReplayConfirmBody,
      action: s.botsReplayFromHere,
      danger: false,
    );
    if (!ok || !mounted) return;
    final client = AppScope.of(context).client;
    setState(() => _busy = true);
    try {
      await client.replayBotStep(runId: widget.runId, nodeId: nodeId);
      widget.onChanged?.call();
      if (mounted) Navigator.of(context).pop();
    } on Object catch (e) {
      if (mounted) setState(() => _error = s.sendError(e));
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final c = context.colors;
    final t = context.type;
    final client = AppScope.of(context).client;
    final online = client.phase == Phase.online;
    final detail = _detail;
    final run = detail?.run;

    return Container(
      key: const Key('bot-run-timeline-sheet'),
      height: MediaQuery.sizeOf(context).height * 0.84,
      padding: const EdgeInsets.fromLTRB(Space.page, Space.x4, Space.page, Space.x5),
      decoration: BoxDecoration(
        color: c.surface,
        borderRadius: const BorderRadius.vertical(top: Radius.circular(Radii.lg)),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Row(
            children: [
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(s.botsTimelineTitle, style: t.headline),
                    if (widget.botName.isNotEmpty)
                      Text(widget.botName, style: t.footnote),
                  ],
                ),
              ),
              if (run != null && run.isActive && online)
                OutlinedButton(
                  key: const Key('bot-timeline-cancel'),
                  onPressed: _busy ? null : () => unawaited(_cancelRun()),
                  child: Text(s.stop),
                ),
              IconButton(
                onPressed: () => Navigator.of(context).pop(),
                icon: NomiIcon(NomiIconData.x, size: IconSizes.md, color: c.textSecondary),
              ),
            ],
          ),
          if (_error.isNotEmpty) ...[
            const SizedBox(height: Space.x2),
            Notice(text: _error, danger: true),
          ],
          const SizedBox(height: Space.x2_5),
          Expanded(
            child: _loading
                ? const Center(child: CircularProgressIndicator())
                : detail == null
                    ? Center(child: Text(s.noCacheBody, style: t.subhead))
                    : ListView(
                        children: [
                          _RunHeaderCard(run: detail.run),
                          const SizedBox(height: Space.x3),
                          for (var i = 0; i < detail.checkpoints.length; i++)
                            _CheckpointTile(
                              cp: detail.checkpoints[i],
                              expanded: _expanded.contains(detail.checkpoints[i].nodeId),
                              canReplay: online && !detail.run.isActive && !_busy &&
                                  (detail.checkpoints[i].status == 'completed' || detail.checkpoints[i].status == 'failed'),
                              onToggle: () {
                                setState(() {
                                  final id = detail.checkpoints[i].nodeId;
                                  if (!_expanded.remove(id)) _expanded.add(id);
                                });
                              },
                              onReplay: () => unawaited(_replayFromStep(detail.checkpoints[i].nodeId)),
                            ),
                        ],
                      ),
          ),
        ],
      ),
    );
  }
}

class _RunHeaderCard extends StatelessWidget {
  const _RunHeaderCard({required this.run});
  final BotRunSummary run;

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final c = context.colors;
    final t = context.type;
    final badgeColor = switch (run.status) {
      'completed' => c.success,
      'waiting_approval' => c.accentText,
      'failed' || 'cancelled' || 'dead_lettered' => c.danger,
      _ => c.textSecondary,
    };
    return Container(
      padding: const EdgeInsets.all(Space.x3),
      decoration: BoxDecoration(
        color: c.surfaceMuted,
        borderRadius: BorderRadius.circular(Radii.md),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Text(
                s.botsRunStatusLabel(run.status),
                style: t.rowTitle.copyWith(color: badgeColor, fontWeight: FontWeight.w600),
              ),
              const SizedBox(width: Space.x2),
              Text(
                s.botsTriggerSourceLabel(run.triggerKind),
                style: t.caption.copyWith(color: c.textSecondary),
              ),
              const Spacer(),
              if (run.workflowName.isNotEmpty)
                Text(run.workflowName, style: t.caption.copyWith(color: c.accentText)),
            ],
          ),
          const SizedBox(height: Space.x1_5),
          Text(
            '${run.stepCount} steps · ${run.durationMs}ms · ${run.totalTokens} tokens',
            style: t.caption.copyWith(color: c.textSecondary),
          ),
          if (run.taintedFromExternal) ...[
            const SizedBox(height: Space.x2),
            Notice(text: s.botsTaintedNotice, icon: NomiIconData.alertTriangle),
          ],
          if (run.error.isNotEmpty) ...[
            const SizedBox(height: Space.x2),
            Notice(text: run.error, danger: true),
          ],
        ],
      ),
    );
  }
}

class _CheckpointTile extends StatelessWidget {
  const _CheckpointTile({
    required this.cp,
    required this.expanded,
    required this.canReplay,
    required this.onToggle,
    required this.onReplay,
  });

  final BotStepCheckpoint cp;
  final bool expanded;
  final bool canReplay;
  final VoidCallback onToggle;
  final VoidCallback onReplay;

  NomiIconData _nodeIcon(String type) => switch (type) {
        'trigger' => NomiIconData.bulb,
        'router' => NomiIconData.gitBranch,
        'parallel_map' => NomiIconData.binaryTree2,
        'evaluator_loop' => NomiIconData.refresh,
        'hitl_gate' => NomiIconData.shieldCheck,
        'llm' => NomiIconData.sparkles,
        'agent' => NomiIconData.terminal2,
        'connector_action' => NomiIconData.world,
        'transform' => NomiIconData.fileCode,
        'ledger_op' => NomiIconData.table,
        'blackboard_op' => NomiIconData.layers,
        'emit_event' => NomiIconData.send,
        _ => NomiIconData.sparkles,
      };

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final c = context.colors;
    final t = context.type;
    final dotColor = switch (cp.status) {
      'completed' => c.success,
      'waiting_approval' => c.accent,
      'running' => c.accent,
      'failed' => c.danger,
      _ => c.textTertiary,
    };

    return Padding(
      padding: const EdgeInsets.only(bottom: Space.x2),
      child: AppCard(
        key: Key('bot-cp-${cp.nodeId}'),
        onTap: onToggle,
        padding: const EdgeInsets.all(Space.x3),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                Container(
                  width: 28,
                  height: 28,
                  decoration: BoxDecoration(
                    color: dotColor.withValues(alpha: 0.14),
                    borderRadius: BorderRadius.circular(Radii.xs),
                  ),
                  alignment: Alignment.center,
                  child: NomiIcon(_nodeIcon(cp.nodeType), size: IconSizes.sm, color: dotColor),
                ),
                const SizedBox(width: Space.x2_5),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        cp.nodeLabel.isNotEmpty ? cp.nodeLabel : cp.nodeId,
                        style: t.rowTitle.copyWith(fontWeight: FontWeight.w600),
                      ),
                      Text(
                        '${s.botsNodeTypeLabel(cp.nodeType)} · ${cp.durationMs}ms · ${cp.tokensUsed} tok',
                        style: t.caption.copyWith(color: c.textSecondary),
                      ),
                    ],
                  ),
                ),
                NomiIcon(
                  expanded ? NomiIconData.chevronUp : NomiIconData.chevronDown,
                  size: IconSizes.sm,
                  color: c.textTertiary,
                ),
              ],
            ),
            if (expanded) ...[
              const SizedBox(height: Space.x2_5),
              if (cp.selectedPorts.isNotEmpty)
                Padding(
                  padding: const EdgeInsets.only(bottom: Space.x1_5),
                  child: Text('${s.botsStepPorts}: ${cp.selectedPorts.join(', ')}', style: t.caption),
                ),
              if (cp.input.isNotEmpty) _CodeBlock(label: s.botsStepInput, text: cp.input),
              if (cp.output.isNotEmpty) _CodeBlock(label: s.botsStepOutput, text: cp.output),
              if (cp.error.isNotEmpty) Notice(text: cp.error, danger: true),
              if (canReplay)
                Align(
                  alignment: Alignment.centerRight,
                  child: TextButton.icon(
                    key: Key('bot-cp-replay-${cp.nodeId}'),
                    onPressed: onReplay,
                    icon: NomiIcon(NomiIconData.refresh, size: IconSizes.xs, color: c.accentText),
                    label: Text(
                      s.botsReplayFromHere,
                      style: t.caption.copyWith(color: c.accentText, fontWeight: FontWeight.w600),
                    ),
                  ),
                ),
            ],
          ],
        ),
      ),
    );
  }
}

class _CodeBlock extends StatelessWidget {
  const _CodeBlock({required this.label, required this.text});
  final String label;
  final String text;

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final c = context.colors;
    final t = context.type;
    return Padding(
      padding: const EdgeInsets.only(bottom: Space.x2),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Row(
            children: [
              Text(label, style: t.caption.copyWith(color: c.textSecondary, fontWeight: FontWeight.w600)),
              const Spacer(),
              GestureDetector(
                onTap: () {
                  unawaited(Clipboard.setData(ClipboardData(text: text)));
                  ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(s.copied)));
                },
                child: Text(s.copy, style: t.caption.copyWith(color: c.accentText)),
              ),
            ],
          ),
          const SizedBox(height: Space.x1),
          Container(
            padding: const EdgeInsets.all(Space.x2_5),
            decoration: BoxDecoration(
              color: c.surfaceSunken,
              borderRadius: BorderRadius.circular(Radii.sm),
              border: Border.all(color: c.cardBorder, width: 0.75),
            ),
            child: SelectableText(text, style: t.mono),
          ),
        ],
      ),
    );
  }
}
