import 'dart:async';

import 'package:material_ui/material_ui.dart';

import '../core/client.dart';
import '../core/errors.dart';
import '../core/models.dart';
import 'chrome.dart';
import 'format.dart';
import 'icons.dart';
import 'scope.dart';
import 'session_screen.dart';
import 'strings.dart';
import 'theme.dart';
import 'widgets.dart';

/// 移动端持续任务与定时任务中心。
class TasksScreen extends StatefulWidget {
  const TasksScreen({super.key});

  @override
  State<TasksScreen> createState() => _TasksScreenState();
}

class _TasksScreenState extends State<TasksScreen> {
  int _filter = 0; // 0: all, 1: inbox, 2: running, 3: ended
  bool _loading = true;
  bool _busy = false;
  String _error = '';
  List<MobileTaskItem> _tasks = const [];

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
      final list = await client.listTasks();
      if (!mounted) return;
      setState(() {
        _tasks = list;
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

  Future<void> _cmd(String taskId, String action, {String? requestId, bool? approve, String? input}) async {
    final client = AppScope.of(context).client;
    if (_busy || client.phase != Phase.online) return;
    setState(() => _busy = true);
    try {
      await client.runTaskCommand(
        id: taskId,
        action: action,
        requestId: requestId,
        approve: approve,
        input: input,
      );
      await _refresh();
    } on Object catch (e) {
      if (!mounted) return;
      final msg = e is RpcError && e.code == 'NOT_FOUND' ? S.of(context).desktopUpgradeRequired : '$e';
      ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(msg)));
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _openCreateSheet() async {
    final client = AppScope.of(context).client;
    if (client.phase != Phase.online) return;
    List<ProjectOption> projects = const [];
    try {
      final rt = await client.getSessionRuntimes();
      projects = rt.projects;
    } on Object {
      // ignore optional project load failure
    }
    if (!mounted) return;

    final created = await showModalBottomSheet<bool>(
      context: context,
      isScrollControlled: true,
      backgroundColor: Colors.transparent,
      builder: (_) => _NewTaskSheet(client: client, projects: projects),
    );
    if (created == true && mounted) unawaited(_refresh());
  }

  Future<void> _openDetail(MobileTaskItem task) async {
    final client = AppScope.of(context).client;
    MobileTaskDetail? detail;
    if (client.phase == Phase.online) {
      detail = await client.getTaskDetail(task.id).catchError((_) => null);
    }
    if (!mounted) return;
    final current = detail?.task ?? task;
    final trace = detail?.traceLines ?? const <String>[];
    await showModalBottomSheet<void>(
      context: context,
      isScrollControlled: true,
      backgroundColor: Colors.transparent,
      builder: (ctx) {
        final s = S.of(ctx);
        final c = ctx.colors;
        final t = ctx.type;
        return Container(
          constraints: BoxConstraints(maxHeight: MediaQuery.sizeOf(ctx).height * 0.78),
          padding: const EdgeInsets.fromLTRB(Space.page, Space.x4, Space.page, Space.x6),
          decoration: BoxDecoration(
            color: c.surface,
            borderRadius: const BorderRadius.vertical(top: Radius.circular(Radii.lg)),
          ),
          child: SingleChildScrollView(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Row(
                  children: [
                    Expanded(child: Text(current.title, style: t.headline)),
                    Container(
                      padding: const EdgeInsets.symmetric(horizontal: Space.x2, vertical: 3),
                      decoration: BoxDecoration(color: c.accentSoft, borderRadius: BorderRadius.circular(Radii.pill)),
                      child: Text(
                        s.taskStatusLabel(current.status),
                        style: t.caption.copyWith(color: c.accentText, fontWeight: FontWeight.w600),
                      ),
                    ),
                  ],
                ),
                const SizedBox(height: Space.x2_5),
                Text(current.goal, style: t.body),
                if (current.errorMessage.isNotEmpty) ...[
                  const SizedBox(height: Space.x2),
                  Notice(text: current.errorMessage, danger: true),
                ],
                const SizedBox(height: Space.x3),
                Wrap(
                  spacing: Space.x2,
                  runSpacing: Space.x1_5,
                  children: [
                    if (current.status == 'idle' || current.isEnded)
                      FilledButton(
                        key: Key('task-detail-run-${current.id}'),
                        onPressed: () {
                          Navigator.of(ctx).pop();
                          unawaited(_cmd(current.id, 'runNow'));
                        },
                        child: Text(s.tasksRunNow),
                      ),
                    if (current.status == 'running' || current.status == 'queued')
                      OutlinedButton(
                        key: Key('task-detail-pause-${current.id}'),
                        onPressed: () {
                          Navigator.of(ctx).pop();
                          unawaited(_cmd(current.id, 'pause'));
                        },
                        child: Text(s.fleetPauseAction),
                      ),
                    if (current.status == 'waiting_user' && current.waitRequestId.isNotEmpty) ...[
                      FilledButton(
                        onPressed: () {
                          Navigator.of(ctx).pop();
                          unawaited(_cmd(current.id, 'decide', requestId: current.waitRequestId, approve: true));
                        },
                        child: Text(s.approve),
                      ),
                      OutlinedButton(
                        onPressed: () {
                          Navigator.of(ctx).pop();
                          unawaited(_cmd(current.id, 'decide', requestId: current.waitRequestId, approve: false));
                        },
                        child: Text(s.reject),
                      ),
                    ],
                    if (current.status == 'awaiting_accept')
                      FilledButton(
                        key: Key('task-detail-accept-${current.id}'),
                        onPressed: () {
                          Navigator.of(ctx).pop();
                          unawaited(_cmd(current.id, 'accept'));
                        },
                        child: Text(s.tasksAccept),
                      ),
                    if (current.sessionId.isNotEmpty)
                      TextButton(
                        onPressed: () async {
                          Navigator.of(ctx).pop();
                          var sum = client.sessions.where((x) => x.id == current.sessionId).firstOrNull;
                          sum ??= SessionSummary(id: current.sessionId, kind: 'conversation');
                          if (mounted) {
                            await Navigator.of(context).push(MaterialPageRoute<void>(builder: (_) => SessionScreen(summary: sum!)));
                          }
                        },
                        child: Text(s.tasksOpenOriginChat),
                      ),
                  ],
                ),
                if (trace.isNotEmpty) ...[
                  const SizedBox(height: Space.x4),
                  Text(s.tasksTraceTitle, style: t.caption.copyWith(color: c.textSecondary, fontWeight: FontWeight.w600)),
                  const SizedBox(height: Space.x1_5),
                  Container(
                    width: double.infinity,
                    padding: const EdgeInsets.all(Space.x3),
                    decoration: BoxDecoration(
                      color: c.surfaceSunken,
                      borderRadius: BorderRadius.circular(Radii.md),
                      border: Border.all(color: c.cardBorder, width: 0.75),
                    ),
                    child: Text(trace.join('\n'), style: t.mono),
                  ),
                ],
              ],
            ),
          ),
        );
      },
    );
  }

  List<MobileTaskItem> _filteredTasks() {
    return switch (_filter) {
      1 => _tasks.where((t) => t.needsYou).toList(),
      2 => _tasks.where((t) => t.status == 'running' || t.status == 'queued').toList(),
      3 => _tasks.where((t) => t.isEnded).toList(),
      _ => _tasks,
    };
  }

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final c = context.colors;
    final t = context.type;
    final client = AppScope.of(context).client;
    final shown = _filteredTasks();

    return WarmBackground(
      child: Scaffold(
        key: const Key('tasks-screen'),
        backgroundColor: Colors.transparent,
        appBar: AppBar(
          leading: IconButton(
            key: const Key('page-back'),
            tooltip: s.back,
            icon: NomiIcon(NomiIconData.arrowLeft, size: IconSizes.lg, color: c.text),
            onPressed: () => Navigator.of(context).maybePop(),
          ),
          title: Text(s.tasksCenterTitle, style: t.headline),
          actions: [
            Padding(
              padding: const EdgeInsets.only(right: Space.x3),
              child: TextButton.icon(
                key: const Key('new-task-btn'),
                onPressed: client.phase == Phase.online ? _openCreateSheet : null,
                icon: NomiIcon(NomiIconData.plus, size: IconSizes.sm, color: c.accentText),
                label: Text(s.tasksNewBtn, style: t.caption.copyWith(color: c.accentText, fontWeight: FontWeight.w600)),
              ),
            ),
          ],
        ),
        body: Column(
          children: [
            Padding(
              padding: const EdgeInsets.fromLTRB(Space.page, Space.x1, Space.page, Space.x2),
              child: SlidingSegmented(
                labels: [s.tasksFilterAll, s.tasksFilterInbox, s.tasksFilterRunning, s.tasksFilterEnded],
                index: _filter,
                keys: const [
                  Key('tasks-filter-all'),
                  Key('tasks-filter-inbox'),
                  Key('tasks-filter-running'),
                  Key('tasks-filter-ended'),
                ],
                onChanged: (i) => setState(() => _filter = i),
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
                child: _loading && _tasks.isEmpty
                    ? const Center(child: CircularProgressIndicator())
                    : shown.isEmpty
                        ? ListView(
                            children: [
                              const SizedBox(height: Space.x10),
                              EmptyState(icon: NomiIconData.clock, title: s.tasksEmptyTitle, body: s.tasksEmptyBody),
                            ],
                          )
                        : ListView.separated(
                            padding: const EdgeInsets.fromLTRB(Space.page, Space.x1, Space.page, Space.x8),
                            itemCount: shown.length,
                            separatorBuilder: (_, _) => const SizedBox(height: Space.x2),
                            itemBuilder: (_, i) {
                              final item = shown[i];
                              return AppCard(
                                key: Key('task-card-${item.id}'),
                                onTap: () => unawaited(_openDetail(item)),
                                padding: const EdgeInsets.all(Space.x3),
                                color: item.needsYou ? c.accentSoft : null,
                                borderColor: item.needsYou ? c.accent.withValues(alpha: 0.35) : null,
                                child: Column(
                                  crossAxisAlignment: CrossAxisAlignment.start,
                                  children: [
                                    Row(
                                      children: [
                                        NomiIcon(
                                          item.triggerKind == 'schedule' ? NomiIconData.clock : NomiIconData.listCheck,
                                          size: IconSizes.sm,
                                          color: item.needsYou ? c.accentText : c.textSecondary,
                                        ),
                                        const SizedBox(width: Space.x2),
                                        Expanded(child: Text(item.title, maxLines: 1, overflow: TextOverflow.ellipsis, style: t.rowTitle)),
                                        Container(
                                          padding: const EdgeInsets.symmetric(horizontal: Space.x2, vertical: 2),
                                          decoration: BoxDecoration(color: c.surfaceMuted, borderRadius: BorderRadius.circular(Radii.pill)),
                                          child: Text(
                                            s.taskStatusLabel(item.status),
                                            style: t.caption.copyWith(
                                              color: item.needsYou ? c.accentText : c.textSecondary,
                                              fontWeight: FontWeight.w600,
                                            ),
                                          ),
                                        ),
                                      ],
                                    ),
                                    if (item.goal.isNotEmpty) ...[
                                      const SizedBox(height: Space.x1_5),
                                      Text(item.goal, maxLines: 2, overflow: TextOverflow.ellipsis, style: t.footnote),
                                    ],
                                    const SizedBox(height: Space.x2),
                                    Row(
                                      children: [
                                        if (item.everyMinutes > 0)
                                          Text(
                                            item.everyMinutes >= 1440 ? s.tasksScheduleDaily : s.tasksScheduleHourly,
                                            style: t.caption.copyWith(color: c.textTertiary),
                                          ),
                                        if (item.updatedAt > 0) ...[
                                          if (item.everyMinutes > 0) const SizedBox(width: Space.x2),
                                          Text(listTime(s, item.updatedAt), style: t.caption.copyWith(color: c.textTertiary)),
                                        ],
                                        const Spacer(),
                                        if (item.status == 'idle' || item.isEnded)
                                          TextButton(
                                            key: Key('task-run-${item.id}'),
                                            onPressed: _busy ? null : () => unawaited(_cmd(item.id, 'runNow')),
                                            child: Text(s.tasksRunNow),
                                          ),
                                        if (item.status == 'awaiting_accept')
                                          TextButton(
                                            key: Key('task-accept-${item.id}'),
                                            onPressed: _busy ? null : () => unawaited(_cmd(item.id, 'accept')),
                                            child: Text(s.tasksAccept),
                                          ),
                                      ],
                                    ),
                                  ],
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

class _NewTaskSheet extends StatefulWidget {
  const _NewTaskSheet({required this.client, required this.projects});
  final NomiClient client;
  final List<ProjectOption> projects;

  @override
  State<_NewTaskSheet> createState() => _NewTaskSheetState();
}

class _NewTaskSheetState extends State<_NewTaskSheet> {
  final _titleCtrl = TextEditingController();
  final _goalCtrl = TextEditingController();
  int _everyMinutes = 0;
  String _projectId = '';
  bool _submitting = false;

  @override
  void dispose() {
    _titleCtrl.dispose();
    _goalCtrl.dispose();
    super.dispose();
  }

  Future<void> _submit() async {
    final tt = _titleCtrl.text.trim();
    final gg = _goalCtrl.text.trim();
    if (tt.isEmpty || gg.isEmpty || _submitting) return;
    setState(() => _submitting = true);
    try {
      await widget.client.createTask(
        title: tt,
        goal: gg,
        projectId: _projectId.isEmpty ? null : _projectId,
        everyMinutes: _everyMinutes > 0 ? _everyMinutes : null,
      );
      if (mounted) Navigator.of(context).pop(true);
    } on Object catch (e) {
      if (!mounted) return;
      final msg = e is RpcError && e.code == 'NOT_FOUND' ? S.of(context).desktopUpgradeRequired : '$e';
      ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(msg)));
      setState(() => _submitting = false);
    }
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
        child: SingleChildScrollView(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              Text(s.tasksNewBtn, style: t.headline),
              const SizedBox(height: Space.x3),
              TextField(
                key: const Key('task-create-title'),
                controller: _titleCtrl,
                decoration: InputDecoration(
                  hintText: s.tasksTitleField,
                  filled: true,
                  fillColor: c.surfaceMuted,
                  border: OutlineInputBorder(borderRadius: BorderRadius.circular(Radii.md), borderSide: BorderSide.none),
                ),
              ),
              const SizedBox(height: Space.x2_5),
              TextField(
                key: const Key('task-create-goal'),
                controller: _goalCtrl,
                minLines: 2,
                maxLines: 4,
                decoration: InputDecoration(
                  hintText: s.tasksGoalField,
                  filled: true,
                  fillColor: c.surfaceMuted,
                  border: OutlineInputBorder(borderRadius: BorderRadius.circular(Radii.md), borderSide: BorderSide.none),
                ),
              ),
              const SizedBox(height: Space.x3),
              Text(s.tasksScheduleLabel, style: t.caption.copyWith(color: c.textSecondary, fontWeight: FontWeight.w600)),
              const SizedBox(height: Space.x1_5),
              Wrap(
                spacing: Space.x1_5,
                children: [
                  for (final opt in [
                    (0, s.tasksScheduleOnce),
                    (60, s.tasksScheduleHourly),
                    (1440, s.tasksScheduleDaily),
                  ])
                    ChoiceChip(
                      key: Key('task-schedule-${opt.$1}'),
                      label: Text(opt.$2),
                      selected: _everyMinutes == opt.$1,
                      onSelected: (_) => setState(() => _everyMinutes = opt.$1),
                    ),
                ],
              ),
              if (widget.projects.isNotEmpty) ...[
                const SizedBox(height: Space.x3),
                Text(s.tasksProjectOptional, style: t.caption.copyWith(color: c.textSecondary, fontWeight: FontWeight.w600)),
                const SizedBox(height: Space.x1_5),
                Wrap(
                  spacing: Space.x1_5,
                  children: [
                    ChoiceChip(
                      label: Text(s.tasksNoProject),
                      selected: _projectId.isEmpty,
                      onSelected: (_) => setState(() => _projectId = ''),
                    ),
                    for (final p in widget.projects)
                      ChoiceChip(
                        label: Text(p.name),
                        selected: _projectId == p.id,
                        onSelected: (_) => setState(() => _projectId = p.id),
                      ),
                  ],
                ),
              ],
              const SizedBox(height: Space.x4),
              FilledButton(
                key: const Key('task-create-submit'),
                onPressed: _submitting ? null : () => unawaited(_submit()),
                child: Text(s.tasksCreateSubmit),
              ),
            ],
          ),
        ),
      ),
    );
  }
}
