import 'dart:async';
import 'dart:convert';

import 'package:material_ui/material_ui.dart';

import '../core/client.dart';
import '../core/models.dart';
import 'bot_avatar.dart';
import 'bot_run_timeline_sheet.dart';
import 'format.dart';
import 'icons.dart';
import 'scope.dart';
import 'strings.dart';
import 'theme.dart';
import 'widgets.dart';

/// Bot details BottomSheet: enable/disable Switch, read-only schedule/triggers/workflows,
/// and grouped entries to Run History, DLQ, and Entity Ledger.
Future<void> showBotDetailSheet(
  BuildContext context, {
  required BotSummary bot,
  List<BotRunSummary> runs = const [],
  ValueChanged<bool>? onEnabledChanged,
  Future<void> Function(String workflowId)? onRunWorkflow,
}) {
  return showModalBottomSheet<void>(
    context: context,
    isScrollControlled: true,
    backgroundColor: Colors.transparent,
    builder: (_) => _BotDetailSheet(
      bot: bot,
      runs: runs,
      onEnabledChanged: onEnabledChanged,
      onRunWorkflow: onRunWorkflow,
    ),
  );
}

class _BotDetailSheet extends StatefulWidget {
  const _BotDetailSheet({
    required this.bot,
    required this.runs,
    this.onEnabledChanged,
    this.onRunWorkflow,
  });

  final BotSummary bot;
  final List<BotRunSummary> runs;
  final ValueChanged<bool>? onEnabledChanged;
  final Future<void> Function(String workflowId)? onRunWorkflow;

  @override
  State<_BotDetailSheet> createState() => _BotDetailSheetState();
}

class _BotDetailSheetState extends State<_BotDetailSheet> {
  late bool _enabled = widget.bot.enabled;
  bool _toggling = false;
  String _toggleErr = '';

  Future<void> _toggle(bool next) async {
    final client = AppScope.of(context).client;
    if (_toggling || client.phase != Phase.online) return;
    setState(() {
      _toggling = true;
      _toggleErr = '';
    });
    try {
      final actual = await client.setBotEnabled(widget.bot.id, next);
      if (!mounted) return;
      setState(() {
        _enabled = actual;
        _toggling = false;
      });
      widget.onEnabledChanged?.call(actual);
    } on Object catch (e) {
      if (!mounted) return;
      setState(() {
        _toggling = false;
        _toggleErr = S.of(context).sendError(e);
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final c = context.colors;
    final t = context.type;
    final client = AppScope.of(context).client;
    final online = client.phase == Phase.online;
    final runtime = widget.bot.runtime;

    return Container(
      key: const Key('bot-detail-sheet'),
      constraints: BoxConstraints(
        maxHeight: MediaQuery.sizeOf(context).height * 0.85,
      ),
      padding: const EdgeInsets.fromLTRB(
        Space.page,
        Space.x4,
        Space.page,
        Space.x6,
      ),
      decoration: BoxDecoration(
        color: c.surface,
        borderRadius: const BorderRadius.vertical(
          top: Radius.circular(Radii.lg),
        ),
      ),
      child: SingleChildScrollView(
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Row(
              children: [
                BotAvatarWidget(
                  seed: widget.bot.id,
                  icon: widget.bot.icon,
                  size: 46,
                  badge: _enabled
                      ? (widget.bot.isRunning ? 'running' : 'none')
                      : 'disabled',
                ),
                const SizedBox(width: Space.x3),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(widget.bot.name, style: t.headline),
                      if (widget.bot.description.isNotEmpty)
                        Text(
                          widget.bot.description,
                          maxLines: 2,
                          overflow: TextOverflow.ellipsis,
                          style: t.footnote,
                        ),
                    ],
                  ),
                ),
                IconButton(
                  onPressed: () => Navigator.of(context).pop(),
                  icon: NomiIcon(
                    NomiIconData.x,
                    size: IconSizes.md,
                    color: c.textSecondary,
                  ),
                ),
              ],
            ),
            if (_toggleErr.isNotEmpty) ...[
              const SizedBox(height: Space.x2_5),
              Notice(text: _toggleErr, danger: true),
            ],
            const SizedBox(height: Space.x3),
            GroupedSection(
              padded: false,
              children: [
                GroupedRow(
                  title: s.botsEnabledLabel,
                  icon: NomiIconData.sparkles,
                  trailing: Switch(
                    key: const Key('bot-detail-enabled-switch'),
                    value: _enabled,
                    onChanged: online && !_toggling
                        ? (v) => unawaited(_toggle(v))
                        : null,
                  ),
                ),
                GroupedRow(
                  title: s.botsScheduleLabel,
                  icon: NomiIconData.clock,
                  value: widget.bot.scheduleMode,
                ),
                if (widget.bot.triggers.isNotEmpty)
                  GroupedRow(
                    title: s.botsTriggersLabel,
                    icon: NomiIconData.bulb,
                    value: widget.bot.triggers
                        .map(
                          (tr) => tr.summary.isNotEmpty
                              ? tr.summary
                              : s.botsTriggerSourceLabel(tr.kind),
                        )
                        .join(' · '),
                  ),
              ],
            ),
            if (runtime != null) ...[
              const SizedBox(height: Space.x3),
              GroupedSection(
                key: const Key('bot-detail-runtime'),
                header: s.botsRuntimeTitle,
                padded: false,
                children: [
                  GroupedRow(
                    title: s.runtimeSectionLabel,
                    icon: NomiIconData.sparkles,
                    value: runtime.kind == 'nomi' ? 'Nomi' : 'CLI',
                  ),
                  if (runtime.model.isNotEmpty)
                    GroupedRow(
                      title: s.botsRuntimeModelLabel,
                      value: runtime.model,
                    ),
                  if (runtime.modelRef.isNotEmpty)
                    GroupedRow(
                      title: s.botsRuntimeModelRefLabel,
                      value: runtime.modelRef,
                    ),
                  if (runtime.cli.isNotEmpty)
                    GroupedRow(title: 'CLI', value: runtime.cli),
                  if (runtime.source.isNotEmpty)
                    GroupedRow(
                      title: s.botsRuntimeSourceLabel,
                      value: s.botsRuntimeSource(runtime.source),
                    ),
                  if (runtime.accountId.isNotEmpty)
                    GroupedRow(
                      title: s.botsRuntimeAccountLabel,
                      value: runtime.accountId,
                    ),
                  if (runtime.reasoningEffort.isNotEmpty)
                    GroupedRow(
                      title: s.botsRuntimeEffortLabel,
                      value: runtime.reasoningEffort,
                    ),
                ],
              ),
            ],
            if (widget.bot.workflows.isNotEmpty) ...[
              const SizedBox(height: Space.x3),
              GroupedSection(
                header: s.botsWorkflowsLabel,
                padded: false,
                children: [
                  for (final wf in widget.bot.workflows)
                    GroupedRow(
                      title: wf.name,
                      subtitle: wf.description.isEmpty ? null : wf.description,
                      icon: NomiIconData.gitBranch,
                      trailing: IconButton(
                        key: Key('bot-detail-run-wf-${wf.id}'),
                        onPressed:
                            online && _enabled && widget.onRunWorkflow != null
                            ? () async {
                                Navigator.of(context).pop();
                                await widget.onRunWorkflow!(wf.id);
                              }
                            : null,
                        icon: NomiIcon(
                          NomiIconData.playerPlay,
                          size: IconSizes.sm,
                          color: c.accentText,
                        ),
                      ),
                    ),
                ],
              ),
            ],
            const SizedBox(height: Space.x3),
            GroupedSection(
              padded: false,
              children: [
                GroupedRow(
                  key: const Key('bot-detail-runs'),
                  title: s.botsRunsHistory,
                  icon: NomiIconData.history,
                  value: widget.runs.isEmpty ? null : '${widget.runs.length}',
                  onTap: () {
                    Navigator.of(context).pop();
                    push(
                      context,
                      BotRunsScreen(bot: widget.bot, initialRuns: widget.runs),
                    );
                  },
                ),
                GroupedRow(
                  key: const Key('bot-detail-dlq'),
                  title: s.botsDlqTitle,
                  icon: NomiIconData.alertTriangle,
                  value: widget.bot.openDlqCount > 0
                      ? '${widget.bot.openDlqCount}'
                      : null,
                  onTap: () {
                    Navigator.of(context).pop();
                    push(
                      context,
                      BotDlqScreen(
                        botId: widget.bot.id,
                        botName: widget.bot.name,
                      ),
                    );
                  },
                ),
                GroupedRow(
                  key: const Key('bot-detail-ledger'),
                  title: s.botsLedgerTitle,
                  icon: NomiIconData.table,
                  onTap: () {
                    Navigator.of(context).pop();
                    push(
                      context,
                      BotLedgerScreen(
                        botId: widget.bot.id,
                        botName: widget.bot.name,
                      ),
                    );
                  },
                ),
                GroupedRow(
                  key: const Key('bot-detail-edit'),
                  title: s.botEditAction,
                  icon: NomiIconData.pencil,
                  enabled: online,
                  onTap: online ? () => unawaited(_editBot()) : null,
                ),
                GroupedRow(
                  key: const Key('bot-detail-delete'),
                  title: s.botDeleteAction,
                  icon: NomiIconData.trash,
                  enabled: online,
                  onTap: online ? () => unawaited(_deleteBot()) : null,
                ),
              ],
            ),
            const SizedBox(height: Space.x3),
            Text(
              s.botsDesktopHint,
              style: t.caption.copyWith(color: c.textTertiary),
              textAlign: TextAlign.center,
            ),
          ],
        ),
      ),
    );
  }

  Future<void> _editBot() async {
    final s = S.of(context);
    final client = AppScope.of(context).client;
    final nameCtrl = TextEditingController(text: widget.bot.name);
    final descCtrl = TextEditingController(text: widget.bot.description);
    final promptCtrl = TextEditingController();
    final saved = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: Text(s.botEditAction),
        content: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            TextField(controller: nameCtrl, decoration: InputDecoration(labelText: s.botsNameLabel)),
            const SizedBox(height: Space.x2),
            TextField(controller: descCtrl, maxLines: 2, decoration: InputDecoration(labelText: s.botsDescLabel)),
            const SizedBox(height: Space.x2),
            TextField(controller: promptCtrl, maxLines: 3, decoration: InputDecoration(labelText: s.botPromptLabel)),
          ],
        ),
        actions: [
          TextButton(onPressed: () => Navigator.pop(ctx, false), child: Text(s.cancel)),
          FilledButton(onPressed: () => Navigator.pop(ctx, true), child: Text(s.save)),
        ],
      ),
    );
    final name = nameCtrl.text.trim();
    final desc = descCtrl.text.trim();
    final prompt = promptCtrl.text.trim();
    nameCtrl.dispose();
    descCtrl.dispose();
    promptCtrl.dispose();
    if (saved != true || !mounted) return;
    try {
      await client.updateBotMeta(
        botId: widget.bot.id,
        name: name.isNotEmpty ? name : null,
        description: desc,
        systemPrompt: prompt.isNotEmpty ? prompt : null,
      );
      if (mounted) Navigator.of(context).pop();
    } on Object catch (e) {
      if (mounted) setState(() => _toggleErr = s.sendError(e));
    }
  }

  Future<void> _deleteBot() async {
    final s = S.of(context);
    final client = AppScope.of(context).client;
    final nav = Navigator.of(context);
    final ok = await confirmAction(
      context,
      title: s.botDeleteAction,
      body: s.botDeleteConfirm,
      action: s.botDeleteAction,
    );
    if (!ok || !mounted) return;
    try {
      await client.deleteBot(widget.bot.id);
      if (mounted) nav.pop();
    } on Object catch (e) {
      if (mounted) setState(() => _toggleErr = s.sendError(e));
    }
  }
}

/// Run history list for a Bot.
class BotRunsScreen extends StatefulWidget {
  const BotRunsScreen({
    super.key,
    required this.bot,
    this.initialRuns = const [],
  });
  final BotSummary bot;
  final List<BotRunSummary> initialRuns;

  @override
  State<BotRunsScreen> createState() => _BotRunsScreenState();
}

class _BotRunsScreenState extends State<BotRunsScreen> {
  late List<BotRunSummary> _runs = List.of(widget.initialRuns);
  bool _loading = false;
  int _filter = 0; // 0: all, 1: active, 2: failed
  Future<void>? _refreshTask;
  int _reqSeq = 0;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) unawaited(_refresh());
    });
  }

  Future<void> _refresh() {
    if (_refreshTask != null) return _refreshTask!;
    if (!mounted) return Future<void>.value();
    final client = AppScope.of(context).client;
    if (client.phase != Phase.online) return Future<void>.value();
    late final Future<void> task;
    task = _doRefresh().whenComplete(() {
      if (identical(_refreshTask, task)) _refreshTask = null;
    });
    _refreshTask = task;
    return task;
  }

  Future<void> _doRefresh() async {
    final seq = ++_reqSeq;
    try {
      final client = AppScope.of(context).client;
      if (client.phase != Phase.online) return;
      setState(() => _loading = true);
      final tl = await client.getBotTimeline(widget.bot.id);
      if (mounted && seq == _reqSeq) {
        setState(() {
          if (tl != null) _runs = tl.runs.reversed.toList();
          _loading = false;
        });
      }
    } on Object {
      if (mounted && seq == _reqSeq) setState(() => _loading = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final c = context.colors;
    final t = context.type;
    final shown = switch (_filter) {
      1 => _runs.where((r) => r.isActive || r.isWaiting).toList(),
      2 => _runs.where((r) => r.isFailed).toList(),
      _ => _runs,
    };
    return WarmBackground(
      child: Scaffold(
        key: const Key('bot-runs-screen'),
        backgroundColor: Colors.transparent,
        appBar: AppBar(
          leading: IconButton(
            key: const Key('page-back'),
            tooltip: s.back,
            icon: NomiIcon(
              NomiIconData.arrowLeft,
              size: IconSizes.lg,
              color: c.text,
            ),
            onPressed: () => Navigator.of(context).maybePop(),
          ),
          title: Text(
            '${widget.bot.name} · ${s.botsRunsHistory}',
            style: t.headline,
          ),
        ),
        body: Column(
          children: [
            Padding(
              padding: const EdgeInsets.fromLTRB(
                Space.page,
                Space.x1,
                Space.page,
                Space.x2,
              ),
              child: Row(
                children: [
                  for (final entry in [
                    (0, s.botsFilterAll),
                    (1, s.botsFilterRunning),
                    (2, s.botsFilterFailed),
                  ])
                    Padding(
                      padding: const EdgeInsets.only(right: Space.x2),
                      child: ChoiceChip(
                        label: Text(entry.$2),
                        selected: _filter == entry.$1,
                        onSelected: (_) => setState(() => _filter = entry.$1),
                      ),
                    ),
                ],
              ),
            ),
            Expanded(
              child: RefreshIndicator(
                onRefresh: _refresh,
                color: c.accent,
                child: _loading && shown.isEmpty
                    ? const Center(child: CircularProgressIndicator())
                    : ListView.builder(
                        padding: const EdgeInsets.fromLTRB(
                          Space.page,
                          0,
                          Space.page,
                          Space.x8,
                        ),
                        itemCount: shown.length,
                        itemBuilder: (_, i) {
                          final r = shown[i];
                          return Padding(
                            padding: const EdgeInsets.only(bottom: Space.x2),
                            child: AppCard(
                              onTap: () => unawaited(
                                showBotRunTimelineSheet(
                                  context,
                                  runId: r.id,
                                  botName: widget.bot.name,
                                  onChanged: () => unawaited(_refresh()),
                                ),
                              ),
                              child: Column(
                                crossAxisAlignment: CrossAxisAlignment.start,
                                children: [
                                  Row(
                                    children: [
                                      Expanded(
                                        child: Text(
                                          '${s.botsRunStatusLabel(r.status)} · ${s.botsTriggerSourceLabel(r.triggerKind)}',
                                          style: t.rowTitle.copyWith(
                                            fontWeight: FontWeight.w600,
                                          ),
                                        ),
                                      ),
                                      Text(
                                        ago(s, r.startedAt),
                                        style: t.caption,
                                      ),
                                    ],
                                  ),
                                  if (r.triggerText.isNotEmpty ||
                                      r.replyText.isNotEmpty ||
                                      r.error.isNotEmpty) ...[
                                    const SizedBox(height: Space.x1),
                                    Text(
                                      r.error.isNotEmpty
                                          ? r.error
                                          : (r.replyText.isNotEmpty
                                                ? r.replyText
                                                : r.triggerText),
                                      maxLines: 2,
                                      overflow: TextOverflow.ellipsis,
                                      style: t.footnote,
                                    ),
                                  ],
                                ],
                              ),
                            ),
                          );
                        },
                      ),
              ),
            ),
          ],
        ),
      ),
    );
  }
}

/// P1: Dead Letter Queue viewer with payload override replay & dismiss.
class BotDlqScreen extends StatefulWidget {
  const BotDlqScreen({
    super.key,
    this.botId = '',
    this.botName = '',
    this.initialItemId,
  });
  final String botId;
  final String botName;
  final String? initialItemId;

  @override
  State<BotDlqScreen> createState() => _BotDlqScreenState();
}

class _BotDlqScreenState extends State<BotDlqScreen> {
  bool _loading = true;
  bool _busy = false;
  List<BotDlqItem> _items = const [];
  Future<void>? _refreshTask;
  int _reqSeq = 0;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) unawaited(_refresh());
    });
  }

  Future<void> _refresh() {
    if (_refreshTask != null) return _refreshTask!;
    if (!mounted) return Future<void>.value();
    final client = AppScope.of(context).client;
    if (client.phase != Phase.online) {
      if (_loading) setState(() => _loading = false);
      return Future<void>.value();
    }
    late final Future<void> task;
    task = _doRefresh().whenComplete(() {
      if (identical(_refreshTask, task)) _refreshTask = null;
    });
    _refreshTask = task;
    return task;
  }

  Future<void> _doRefresh() async {
    final seq = ++_reqSeq;
    try {
      final client = AppScope.of(context).client;
      if (client.phase != Phase.online) {
        if (mounted) setState(() => _loading = false);
        return;
      }
      final list = await client.listBotDlq(botId: widget.botId);
      if (mounted && seq == _reqSeq) {
        setState(() {
          _items = [
            ...list.where((item) => item.id == widget.initialItemId),
            ...list.where((item) => item.id != widget.initialItemId),
          ];
          _loading = false;
        });
      }
    } on Object {
      if (mounted && seq == _reqSeq) setState(() => _loading = false);
    }
  }

  Future<void> _replay(BotDlqItem item) async {
    final client = AppScope.of(context).client;
    if (_busy || client.phase != Phase.online) return;
    setState(() => _busy = true);
    try {
      Map<String, dynamic>? payload;
      if (item.triggerPayload.trim().startsWith('{')) {
        final decoded = jsonDecode(item.triggerPayload);
        if (decoded is Map) {
          payload = {for (final e in decoded.entries) '${e.key}': e.value};
        }
      }
      await client.replayBotDlq(id: item.id, payload: payload);
      await _refresh();
    } on Object catch (e) {
      if (mounted) {
        ScaffoldMessenger.of(context)
            .showSnackBar(SnackBar(content: Text(S.of(context).sendError(e))));
      }
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _dismiss(BotDlqItem item) async {
    final client = AppScope.of(context).client;
    if (_busy || client.phase != Phase.online) return;
    setState(() => _busy = true);
    try {
      await client.dismissBotDlq(item.id);
      await _refresh();
    } on Object catch (e) {
      if (mounted) {
        ScaffoldMessenger.of(context)
            .showSnackBar(SnackBar(content: Text(S.of(context).sendError(e))));
      }
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final c = context.colors;
    final t = context.type;
    return WarmBackground(
      child: Scaffold(
        key: const Key('bot-dlq-screen'),
        backgroundColor: Colors.transparent,
        appBar: AppBar(
          leading: IconButton(
            key: const Key('page-back'),
            tooltip: s.back,
            icon: NomiIcon(
              NomiIconData.arrowLeft,
              size: IconSizes.lg,
              color: c.text,
            ),
            onPressed: () => Navigator.of(context).maybePop(),
          ),
          title: Text(
            widget.botName.isEmpty
                ? s.botsDlqTitle
                : '${widget.botName} · ${s.botsDlqTitle}',
            style: t.headline,
          ),
        ),
        body: RefreshIndicator(
          onRefresh: _refresh,
          color: c.accent,
          child: _loading
              ? const Center(child: CircularProgressIndicator())
              : _items.isEmpty
              ? ListView(
                  children: [
                    SizedBox(
                      height: MediaQuery.sizeOf(context).height * 0.55,
                      child: EmptyState(
                        icon: NomiIconData.circleCheck,
                        title: s.botsDlqEmpty,
                      ),
                    ),
                  ],
                )
              : ListView.builder(
                  padding: const EdgeInsets.fromLTRB(
                    Space.page,
                    Space.x2,
                    Space.page,
                    Space.x8,
                  ),
                  itemCount: _items.length,
                  itemBuilder: (_, i) {
                    final item = _items[i];
                    return Padding(
                      key: ValueKey(item.id),
                      padding: const EdgeInsets.only(bottom: Space.x2_5),
                      child: AppCard(
                        key: Key('bot-dlq-${item.id}'),
                        borderColor: item.id == widget.initialItemId
                            ? c.accent
                            : null,
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: [
                            Row(
                              children: [
                                Expanded(
                                  child: Text(
                                    item.failedNodeId.isNotEmpty
                                        ? item.failedNodeId
                                        : item.runId,
                                    style: t.rowTitle.copyWith(
                                      fontWeight: FontWeight.w600,
                                    ),
                                  ),
                                ),
                                Text(
                                  s.botsDlqRetries(item.retryCount),
                                  style: t.caption,
                                ),
                              ],
                            ),
                            const SizedBox(height: Space.x1_5),
                            Notice(text: item.errorMessage, danger: true),
                            const SizedBox(height: Space.x2_5),
                            Row(
                              children: [
                                Expanded(
                                  child: OutlinedButton(
                                    key: Key('bot-dlq-dismiss-${item.id}'),
                                    onPressed: _busy
                                        ? null
                                        : () => unawaited(_dismiss(item)),
                                    child: Text(s.botsDlqDismiss),
                                  ),
                                ),
                                const SizedBox(width: Space.x2),
                                Expanded(
                                  child: FilledButton(
                                    key: Key('bot-dlq-replay-${item.id}'),
                                    onPressed: _busy
                                        ? null
                                        : () => unawaited(_replay(item)),
                                    child: Text(s.botsDlqReplay),
                                  ),
                                ),
                              ],
                            ),
                          ],
                        ),
                      ),
                    );
                  },
                ),
        ),
      ),
    );
  }
}

/// P1: Read-only Entity Ledger search screen.
class BotLedgerScreen extends StatefulWidget {
  const BotLedgerScreen({
    super.key,
    required this.botId,
    required this.botName,
  });
  final String botId;
  final String botName;

  @override
  State<BotLedgerScreen> createState() => _BotLedgerScreenState();
}

class _BotLedgerScreenState extends State<BotLedgerScreen> {
  final _searchCtrl = TextEditingController();
  bool _loading = true;
  List<BotLedgerRecord> _records = const [];
  Timer? _searchDebounce;
  int _reqSeq = 0;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) unawaited(_refresh());
    });
  }

  @override
  void dispose() {
    _searchDebounce?.cancel();
    _searchCtrl.dispose();
    super.dispose();
  }

  void _onSearchChanged() {
    _searchDebounce?.cancel();
    _searchDebounce = Timer(const Duration(milliseconds: 250), () {
      if (mounted) unawaited(_refresh());
    });
  }

  Future<void> _refresh() async {
    final client = AppScope.of(context).client;
    if (client.phase != Phase.online) {
      if (mounted) setState(() => _loading = false);
      return;
    }
    final seq = ++_reqSeq;
    try {
      final list = await client.listBotLedger(
        botId: widget.botId,
        query: _searchCtrl.text.trim(),
      );
      if (mounted && seq == _reqSeq) {
        setState(() {
          _records = list;
          _loading = false;
        });
      }
    } on Object {
      if (mounted && seq == _reqSeq) setState(() => _loading = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final c = context.colors;
    final t = context.type;
    return WarmBackground(
      child: Scaffold(
        key: const Key('bot-ledger-screen'),
        backgroundColor: Colors.transparent,
        appBar: AppBar(
          leading: IconButton(
            key: const Key('page-back'),
            tooltip: s.back,
            icon: NomiIcon(
              NomiIconData.arrowLeft,
              size: IconSizes.lg,
              color: c.text,
            ),
            onPressed: () => Navigator.of(context).maybePop(),
          ),
          title: Text(
            '${widget.botName} · ${s.botsLedgerTitle}',
            style: t.headline,
          ),
        ),
        body: Column(
          children: [
            Padding(
              padding: const EdgeInsets.fromLTRB(
                Space.page,
                Space.x1,
                Space.page,
                Space.x2,
              ),
              child: TextField(
                key: const Key('bot-ledger-search'),
                controller: _searchCtrl,
                onChanged: (_) => _onSearchChanged(),
                decoration: InputDecoration(
                  hintText: s.botsLedgerSearchHint,
                  isDense: true,
                  filled: true,
                  fillColor: c.surfaceMuted,
                  prefixIcon: Padding(
                    padding: const EdgeInsets.all(Space.x2_5),
                    child: NomiIcon(
                      NomiIconData.search,
                      size: IconSizes.sm,
                      color: c.textTertiary,
                    ),
                  ),
                  border: OutlineInputBorder(
                    borderRadius: BorderRadius.circular(Radii.pill),
                    borderSide: BorderSide.none,
                  ),
                ),
              ),
            ),
            Expanded(
              child: _loading
                  ? const Center(child: CircularProgressIndicator())
                  : _records.isEmpty
                  ? EmptyState(
                      icon: NomiIconData.table,
                      title: s.botsLedgerEmpty,
                      body: _searchCtrl.text.trim().isEmpty
                          ? s.botsLedgerEmptyBody
                          : null,
                    )
                  : ListView.builder(
                      padding: const EdgeInsets.fromLTRB(
                        Space.page,
                        0,
                        Space.page,
                        Space.x8,
                      ),
                      itemCount: _records.length,
                      itemBuilder: (_, i) {
                        final r = _records[i];
                        return Padding(
                          padding: const EdgeInsets.only(bottom: Space.x2),
                          child: AppCard(
                            child: Column(
                              crossAxisAlignment: CrossAxisAlignment.start,
                              children: [
                                Row(
                                  children: [
                                    Expanded(
                                      child: Text(
                                        r.title.isNotEmpty
                                            ? r.title
                                            : r.entityKey,
                                        style: t.rowTitle.copyWith(
                                          fontWeight: FontWeight.w600,
                                        ),
                                      ),
                                    ),
                                    Container(
                                      padding: const EdgeInsets.symmetric(
                                        horizontal: Space.x2,
                                        vertical: 2,
                                      ),
                                      decoration: BoxDecoration(
                                        color: c.accentSoft,
                                        borderRadius: BorderRadius.circular(
                                          Radii.pill,
                                        ),
                                      ),
                                      child: Text(
                                        r.status,
                                        style: t.caption.copyWith(
                                          color: c.accentText,
                                        ),
                                      ),
                                    ),
                                  ],
                                ),
                                const SizedBox(height: 2),
                                Text(
                                  '${r.entityKey} · v${r.version}',
                                  style: t.caption.copyWith(
                                    color: c.textSecondary,
                                  ),
                                ),
                                if (r.data.isNotEmpty) ...[
                                  const SizedBox(height: Space.x1_5),
                                  Text(
                                    jsonEncode(r.data),
                                    maxLines: 3,
                                    overflow: TextOverflow.ellipsis,
                                    style: t.mono,
                                  ),
                                ],
                              ],
                            ),
                          ),
                        );
                      },
                    ),
            ),
          ],
        ),
      ),
    );
  }
}

/// P2: Multi-Bot Shared Blackboard viewer & emergency lease release.
class BlackboardsScreen extends StatefulWidget {
  const BlackboardsScreen({super.key});

  @override
  State<BlackboardsScreen> createState() => _BlackboardsScreenState();
}

class _BlackboardsScreenState extends State<BlackboardsScreen> {
  bool _loading = true;
  List<BlackboardSummary> _boards = const [];
  String _selectedId = '';
  BlackboardEntriesData? _detail;
  int _reqSeq = 0;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) unawaited(_refresh());
    });
  }

  Future<void> _refresh() async {
    final client = AppScope.of(context).client;
    if (client.phase != Phase.online) {
      if (mounted) setState(() => _loading = false);
      return;
    }
    final seq = ++_reqSeq;
    try {
      final list = await client.listBlackboards();
      if (!mounted || seq != _reqSeq) return;
      final nextId =
          (_selectedId.isNotEmpty && list.any((b) => b.id == _selectedId))
          ? _selectedId
          : (list.isNotEmpty ? list.first.id : '');
      BlackboardEntriesData? detail;
      if (nextId.isNotEmpty) {
        detail = await client.getBlackboardEntries(nextId);
      }
      if (!mounted || seq != _reqSeq) return;
      setState(() {
        _boards = list;
        _selectedId = nextId;
        _detail = detail;
        _loading = false;
      });
    } on Object {
      if (mounted && seq == _reqSeq) setState(() => _loading = false);
    }
  }

  Future<void> _releaseLease(BlackboardLease lease) async {
    final s = S.of(context);
    final ok = await confirmAction(
      context,
      title: s.botsReleaseLease,
      body: s.botsReleaseLeaseConfirm,
      action: s.botsReleaseLease,
    );
    if (!ok || !mounted) return;
    final client = AppScope.of(context).client;
    await client.releaseBlackboardLease(boardId: lease.boardId, key: lease.key);
    if (mounted) await _refresh();
  }

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final c = context.colors;
    final t = context.type;
    final detail = _detail;
    return WarmBackground(
      child: Scaffold(
        key: const Key('blackboards-screen'),
        backgroundColor: Colors.transparent,
        appBar: AppBar(
          leading: IconButton(
            key: const Key('page-back'),
            tooltip: s.back,
            icon: NomiIcon(
              NomiIconData.arrowLeft,
              size: IconSizes.lg,
              color: c.text,
            ),
            onPressed: () => Navigator.of(context).maybePop(),
          ),
          title: Text(s.botsBlackboardsTitle, style: t.headline),
        ),
        body: RefreshIndicator(
          onRefresh: _refresh,
          color: c.accent,
          child: _loading
              ? const Center(child: CircularProgressIndicator())
              : _boards.isEmpty
              ? ListView(
                  children: [
                    SizedBox(
                      height: MediaQuery.sizeOf(context).height * 0.55,
                      child: EmptyState(
                        icon: NomiIconData.layers,
                        title: s.botsBlackboardsEmpty,
                      ),
                    ),
                  ],
                )
              : ListView(
                  padding: const EdgeInsets.fromLTRB(
                    Space.page,
                    Space.x1,
                    Space.page,
                    Space.x8,
                  ),
                  children: [
                    SingleChildScrollView(
                      scrollDirection: Axis.horizontal,
                      child: Row(
                        children: [
                          for (final b in _boards)
                            Padding(
                              padding: const EdgeInsets.only(right: Space.x2),
                              child: ChoiceChip(
                                label: Text('${b.name} (${b.entryCount})'),
                                selected: b.id == _selectedId,
                                onSelected: (_) {
                                  setState(() => _selectedId = b.id);
                                  unawaited(_refresh());
                                },
                              ),
                            ),
                        ],
                      ),
                    ),
                    if (detail != null && detail.leases.isNotEmpty) ...[
                      const SizedBox(height: Space.x3),
                      SectionHeader(title: s.botsLeasesTitle),
                      for (final lease in detail.leases)
                        Padding(
                          padding: const EdgeInsets.only(bottom: Space.x2),
                          child: AppCard(
                            child: Row(
                              children: [
                                Expanded(
                                  child: Column(
                                    crossAxisAlignment:
                                        CrossAxisAlignment.start,
                                    children: [
                                      Text(
                                        lease.key,
                                        style: t.rowTitle.copyWith(
                                          fontWeight: FontWeight.w600,
                                        ),
                                      ),
                                      Text(
                                        'Bot: ${lease.botId}',
                                        style: t.caption,
                                      ),
                                    ],
                                  ),
                                ),
                                OutlinedButton(
                                  key: Key('bb-release-${lease.key}'),
                                  onPressed: () =>
                                      unawaited(_releaseLease(lease)),
                                  child: Text(s.botsReleaseLease),
                                ),
                              ],
                            ),
                          ),
                        ),
                    ],
                    if (detail != null) ...[
                      const SizedBox(height: Space.x3),
                      SectionHeader(title: s.botsEntriesTitle),
                      for (final entry in detail.entries)
                        Padding(
                          padding: const EdgeInsets.only(bottom: Space.x2),
                          child: AppCard(
                            child: Column(
                              crossAxisAlignment: CrossAxisAlignment.start,
                              children: [
                                Row(
                                  children: [
                                    Expanded(
                                      child: Text(
                                        entry.key,
                                        style: t.rowTitle.copyWith(
                                          fontWeight: FontWeight.w600,
                                        ),
                                      ),
                                    ),
                                    Text(
                                      'v${entry.version} · hop ${entry.hopCount}',
                                      style: t.caption,
                                    ),
                                  ],
                                ),
                                const SizedBox(height: Space.x1),
                                Text(
                                  entry.value,
                                  maxLines: 4,
                                  overflow: TextOverflow.ellipsis,
                                  style: t.mono,
                                ),
                              ],
                            ),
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
