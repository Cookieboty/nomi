import 'dart:async';
import 'dart:convert';

import 'package:material_ui/material_ui.dart';

import '../core/client.dart';
import '../core/errors.dart';
import '../core/models.dart';
import 'format.dart';
import 'haptics.dart';
import 'icons.dart';
import 'scope.dart';
import 'strings.dart';
import 'theme.dart';
import 'widgets.dart';

/// Pinned HITL approval card above the composer in BotChatScreen.
class BotApprovalCard extends StatefulWidget {
  const BotApprovalCard({
    super.key,
    required this.items,
    required this.onResolved,
    this.initialItemId,
  });

  final List<BotInboxItem> items;
  final VoidCallback onResolved;
  final String? initialItemId;

  @override
  State<BotApprovalCard> createState() => _BotApprovalCardState();
}

class _BotApprovalCardState extends State<BotApprovalCard> {
  String? _selectedId;
  String? _pendingInitialId;
  bool _busy = false;
  final Map<String, Map<String, dynamic>> _editedPayloads = {};

  @override
  void initState() {
    super.initState();
    _selectedId = widget.items.firstOrNull?.id;
    _pendingInitialId = widget.initialItemId;
    _applyPendingInitialSelection();
  }

  @override
  void didUpdateWidget(covariant BotApprovalCard oldWidget) {
    super.didUpdateWidget(oldWidget);
    final oldIndex = oldWidget.items.indexWhere(
      (item) => item.id == _selectedId,
    );
    if (widget.initialItemId != oldWidget.initialItemId) {
      _pendingInitialId = widget.initialItemId;
    }
    _applyPendingInitialSelection();
    if (!widget.items.any((item) => item.id == _selectedId)) {
      _selectedId = widget.items.isEmpty
          ? null
          : widget.items[oldIndex.clamp(0, widget.items.length - 1)].id;
    }
    _editedPayloads.removeWhere(
      (id, _) =>
          !widget.items.any((item) => item.id == id && !item.impactDiffClipped),
    );
  }

  int get _index => widget.items
      .indexWhere((item) => item.id == _selectedId)
      .clamp(0, widget.items.length - 1);
  BotInboxItem get _current => widget.items[_index];

  void _applyPendingInitialSelection() {
    final id = _pendingInitialId;
    if (id != null && widget.items.any((item) => item.id == id)) {
      _selectedId = id;
      _pendingInitialId = null;
    }
  }

  void _select(int index) => setState(() {
    _pendingInitialId = null;
    _selectedId = widget.items[index].id;
  });

  Map<String, dynamic> _originalParams(BotInboxItem item) {
    final diff = item.impactDiff;
    if (item.targetAction != 'hitl_gate' &&
        diff['action'] is String &&
        diff['params'] is Map) {
      return Map<String, dynamic>.from(diff['params'] as Map);
    }
    return Map<String, dynamic>.from(diff);
  }

  Future<bool> _submit({
    required BotInboxItem item,
    required String action,
    String? feedback,
    Map<String, dynamic>? payload,
  }) async {
    final client = AppScope.of(context).client;
    if (_busy || client.phase != Phase.online) return false;
    final latest = widget.items
        .where((current) => current.id == item.id)
        .firstOrNull;
    if (action == 'edit_payload' &&
        (item.impactDiffClipped ||
            latest == null ||
            latest.impactDiffClipped ||
            !latest.allowedActions.contains('edit_payload'))) {
      return false;
    }
    unawaited(NomiHaptics.medium());
    setState(() => _busy = true);
    try {
      await client.resolveBotInbox(
        id: item.id,
        action: action,
        feedback: feedback,
        payload: payload,
      );
      if (!mounted) return false;
      _editedPayloads.remove(item.id);
      widget.onResolved();
      return true;
    } on Object catch (e) {
      if (!mounted) return false;
      final unavailable = _approvalUnavailable(e);
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(
          content: Text(
            unavailable
                ? S.of(context).botsApprovalUnavailable
                : S.of(context).sendError(e),
          ),
        ),
      );
      if (unavailable) {
        _editedPayloads.remove(item.id);
        widget.onResolved();
      }
      return false;
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  bool _approvalUnavailable(Object error) {
    if (error is! RpcError) return false;
    if (const {
      'NOT_FOUND',
      'BOTS_NOT_FOUND',
      'ALREADY_RESOLVED',
      'ALREADY_PROCESSED',
      'ALREADY_HANDLED',
      'ALREADY_APPROVED',
      'ALREADY_REJECTED',
      'EXPIRED',
      'STALE',
    }.contains(error.code)) {
      return true;
    }
    final message = error.message.toLowerCase();
    return const [
      'already resolved',
      'already processed',
      'already handled',
      'already approved',
      'already rejected',
      'already been resolved',
      'already been processed',
      'already been handled',
      'has been resolved',
      'no longer pending',
      'not pending',
      'not found',
      'expired',
      'stale',
      '已处理',
      '已被处理',
      '已审批',
      '已被审批',
      '已批准',
      '已拒绝',
      '已失效',
      '已过期',
      '不存在',
      '不再待审批',
    ].any(message.contains);
  }

  Future<void> _openEditParams(BotInboxItem item) async {
    if (item.impactDiffClipped) return;
    final orig = _originalParams(item);
    final current = _editedPayloads[item.id] ?? orig;
    final res = await showModalBottomSheet<Map<String, dynamic>>(
      context: context,
      isScrollControlled: true,
      backgroundColor: Colors.transparent,
      builder: (_) => _EditParamsSheet(original: orig, initial: current),
    );
    if (res != null &&
        mounted &&
        widget.items.any(
          (current) =>
              current.id == item.id &&
              !current.impactDiffClipped &&
              current.allowedActions.contains('edit_payload'),
        )) {
      setState(() {
        if (jsonEncode(res) == jsonEncode(orig)) {
          _editedPayloads.remove(item.id);
        } else {
          _editedPayloads[item.id] = res;
        }
      });
    }
  }

  Future<void> _openDetails(BotInboxItem item) => showModalBottomSheet<void>(
    context: context,
    isScrollControlled: true,
    backgroundColor: Colors.transparent,
    builder: (_) => _ApprovalDetailsSheet(item: item),
  );

  Future<void> _openRejectSheet(BotInboxItem item) async {
    final s = S.of(context);
    final feedback = await showModalBottomSheet<String>(
      context: context,
      isScrollControlled: true,
      backgroundColor: Colors.transparent,
      builder: (_) => const _RejectFeedbackSheet(),
    );
    if (feedback == null || feedback.trim().isEmpty || !mounted) return;
    if (!mounted) return;
    final resolved = await _submit(
      item: item,
      action: 'reject_with_feedback',
      feedback: feedback.trim(),
    );
    if (mounted && resolved) {
      ScaffoldMessenger.of(context)
          .showSnackBar(SnackBar(content: Text(s.botsRejectSubmit)));
    }
  }

  Future<void> _confirmAbort(BotInboxItem item) async {
    final s = S.of(context);
    final ok = await confirmAction(
      context,
      title: s.botsAbortConfirmTitle,
      body: s.botsAbortConfirmBody,
      action: s.botsAbortAction,
    );
    if (ok && mounted) {
      await _submit(item: item, action: 'abort');
    }
  }

  @override
  Widget build(BuildContext context) {
    if (widget.items.isEmpty) return const SizedBox.shrink();
    final item = _current;
    final s = S.of(context);
    final c = context.colors;
    final t = context.type;
    final client = AppScope.of(context).client;
    final online = client.phase == Phase.online;
    final orig = _originalParams(item);
    final edited =
        item.impactDiffClipped || !item.allowedActions.contains('edit_payload')
        ? null
        : _editedPayloads[item.id];
    final hasEdit = edited != null;
    final allowed = item.allowedActions.toSet();
    final previewRows = _buildPreviewRows(item, edited ?? orig);

    return Container(
      key: Key('bot-approval-card-${item.id}'),
      constraints: BoxConstraints(
        maxHeight: MediaQuery.sizeOf(context).height * 0.6,
      ),
      margin: const EdgeInsets.fromLTRB(
        Space.page,
        Space.x1,
        Space.page,
        Space.x1_5,
      ),
      padding: const EdgeInsets.all(Space.x3),
      decoration: BoxDecoration(
        color: c.surface,
        borderRadius: BorderRadius.circular(Radii.lg),
        border: Border.all(color: c.accent.withValues(alpha: 0.4), width: 1),
        boxShadow: c.cardShadow,
      ),
      child: SingleChildScrollView(
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          mainAxisSize: MainAxisSize.min,
          children: [
            Row(
              children: [
                Container(
                  width: 8,
                  height: 8,
                  decoration: BoxDecoration(
                    color: c.accent,
                    shape: BoxShape.circle,
                  ),
                ),
                const SizedBox(width: Space.x1_5),
                Expanded(
                  child: Text(
                    item.title.isNotEmpty
                        ? item.title
                        : (item.targetAction.isNotEmpty
                              ? item.targetAction
                              : item.nodeId),
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: t.rowTitle.copyWith(fontWeight: FontWeight.w600),
                  ),
                ),
                if (widget.items.length > 1) ...[
                  IconButton(
                    padding: EdgeInsets.zero,
                    constraints: const BoxConstraints(
                      minWidth: 28,
                      minHeight: 28,
                    ),
                    icon: NomiIcon(
                      NomiIconData.chevronLeft,
                      size: IconSizes.sm,
                      color: c.textSecondary,
                    ),
                    key: const Key('bot-approval-previous'),
                    tooltip: s.botsPreviousApproval,
                    onPressed: _index > 0 ? () => _select(_index - 1) : null,
                  ),
                  Text(
                    '${_index.clamp(0, widget.items.length - 1) + 1}/${widget.items.length}',
                    style: t.caption.copyWith(fontWeight: FontWeight.w600),
                  ),
                  IconButton(
                    padding: EdgeInsets.zero,
                    constraints: const BoxConstraints(
                      minWidth: 28,
                      minHeight: 28,
                    ),
                    icon: NomiIcon(
                      NomiIconData.chevronRight,
                      size: IconSizes.sm,
                      color: c.textSecondary,
                    ),
                    key: const Key('bot-approval-next'),
                    tooltip: s.botsNextApproval,
                    onPressed: _index < widget.items.length - 1
                        ? () => _select(_index + 1)
                        : null,
                  ),
                ],
                if (allowed.contains('abort'))
                  PopupMenuButton<String>(
                    key: const Key('bot-approval-more'),
                    padding: EdgeInsets.zero,
                    icon: NomiIcon(
                      NomiIconData.dots,
                      size: IconSizes.sm,
                      color: c.textSecondary,
                    ),
                    onSelected: (v) {
                      if (v == 'abort') unawaited(_confirmAbort(item));
                    },
                    itemBuilder: (_) => [
                      PopupMenuItem<String>(
                        value: 'abort',
                        child: Text(
                          s.botsAbortAction,
                          style: TextStyle(color: c.danger),
                        ),
                      ),
                    ],
                  ),
              ],
            ),
            if (widget.items.length > 1) ...[
              const SizedBox(height: Space.x2),
              Notice(text: s.botsParallelApprovals(widget.items.length)),
            ],
            if (item.tainted) ...[
              const SizedBox(height: Space.x2),
              Notice(
                text: s.botsTaintedNotice,
                icon: NomiIconData.alertTriangle,
              ),
            ],
            if (item.summary.isNotEmpty) ...[
              const SizedBox(height: Space.x2),
              Text(
                item.summary,
                maxLines: 3,
                overflow: TextOverflow.ellipsis,
                style: t.subhead.copyWith(color: c.text),
              ),
            ],
            if (previewRows.isNotEmpty) ...[
              const SizedBox(height: Space.x2),
              Container(
                padding: const EdgeInsets.all(Space.x2_5),
                decoration: BoxDecoration(
                  color: c.surfaceMuted,
                  borderRadius: BorderRadius.circular(Radii.sm),
                ),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    for (final row in previewRows.take(3))
                      Padding(
                        padding: const EdgeInsets.only(bottom: 2),
                        child: Text(
                          '${row.$1}: ${row.$2}',
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: t.caption.copyWith(color: c.textSecondary),
                        ),
                      ),
                  ],
                ),
              ),
            ],
            Align(
              alignment: Alignment.centerLeft,
              child: TextButton(
                key: const Key('bot-approval-view-all'),
                onPressed: () => unawaited(_openDetails(item)),
                child: Text(s.botsViewAllDetails),
              ),
            ),
            if (item.impactDiffClipped) ...[
              Notice(
                text: s.botsClippedParamsNotice,
                icon: NomiIconData.alertTriangle,
              ),
              const SizedBox(height: Space.x2),
            ],
            if (allowed.contains('edit_payload') &&
                (item.impactDiffClipped ||
                    orig.isNotEmpty ||
                    !allowed.contains('approve')))
              Align(
                alignment: Alignment.centerLeft,
                child: TextButton.icon(
                  key: const Key('bot-approval-edit-params'),
                  onPressed: online && !_busy && !item.impactDiffClipped
                      ? () => unawaited(_openEditParams(item))
                      : null,
                  icon: NomiIcon(
                    NomiIconData.pencil,
                    size: IconSizes.xs,
                    color: c.accentText,
                  ),
                  label: Text(
                    hasEdit
                        ? '${s.botsEditParams} · ${s.botsEditApproveAction}'
                        : s.botsEditParams,
                    style: t.caption.copyWith(
                      color: c.accentText,
                      fontWeight: FontWeight.w600,
                    ),
                  ),
                ),
              )
            else
              const SizedBox(height: Space.x2_5),
            Row(
              children: [
                if (allowed.contains('reject_with_feedback'))
                  Expanded(
                    child: OutlinedButton(
                      key: const Key('bot-approval-reject'),
                      onPressed: online && !_busy
                          ? () => unawaited(_openRejectSheet(item))
                          : null,
                      child: Text(s.botsRejectAction),
                    ),
                  ),
                if (allowed.contains('reject_with_feedback') &&
                    (allowed.contains('approve') ||
                        allowed.contains('edit_payload')))
                  const SizedBox(width: Space.x2),
                if (allowed.contains('approve') ||
                    (hasEdit && allowed.contains('edit_payload')))
                  Expanded(
                    child: FilledButton(
                      key: const Key('bot-approval-approve'),
                      onPressed: online && !_busy
                          ? () => unawaited(
                              hasEdit
                                  ? _submit(
                                      item: item,
                                      action: 'edit_payload',
                                      payload: edited,
                                    )
                                  : _submit(item: item, action: 'approve'),
                            )
                          : null,
                      child: Text(
                        hasEdit ? s.botsEditApproveAction : s.botsApproveAction,
                      ),
                    ),
                  ),
              ],
            ),
          ],
        ),
      ),
    );
  }

  List<(String, String)> _buildPreviewRows(
    BotInboxItem item,
    Map<String, dynamic> params,
  ) {
    final rows = <(String, String)>[];
    if (item.targetAction.isNotEmpty && item.targetAction != 'hitl_gate') {
      rows.add(('action', item.targetAction));
    }
    for (final e in params.entries) {
      if (e.value == null) continue;
      final v = e.value is String ? e.value as String : jsonEncode(e.value);
      if (v.trim().isEmpty) continue;
      rows.add((e.key, v.replaceAll('\n', ' ')));
    }
    return rows;
  }
}

class _ApprovalDetailsSheet extends StatelessWidget {
  const _ApprovalDetailsSheet({required this.item});
  final BotInboxItem item;

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final c = context.colors;
    final t = context.type;
    final details = <(String, String)>[
      if (item.title.isNotEmpty) (s.botsDraftNameLabel, item.title),
      if (item.summary.isNotEmpty) (s.botsApprovalSummaryLabel, item.summary),
      if (item.targetAction.isNotEmpty)
        (s.botsTargetActionLabel, item.targetAction),
      if (item.nodeId.isNotEmpty) (s.botsNodeIdLabel, item.nodeId),
      (
        s.botsImpactDiffLabel,
        const JsonEncoder.withIndent('  ').convert(item.impactDiff),
      ),
      (s.botsAllowedActionsLabel, item.allowedActions.join(' · ')),
      (s.botsTaintedLabel, s.botsTaintedValue(item.tainted)),
      if (item.createdAt > 0)
        (
          s.botsCreatedAtLabel,
          DateTime.fromMillisecondsSinceEpoch(item.createdAt)
              .toLocal()
              .toString(),
        ),
    ];
    return Container(
      key: const Key('bot-approval-details-sheet'),
      constraints: BoxConstraints(
        maxHeight: MediaQuery.sizeOf(context).height * 0.85,
      ),
      padding: const EdgeInsets.fromLTRB(
        Space.page,
        Space.x4,
        Space.page,
        Space.x5,
      ),
      decoration: BoxDecoration(
        color: c.surface,
        borderRadius: const BorderRadius.vertical(
          top: Radius.circular(Radii.lg),
        ),
      ),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Row(
            children: [
              Expanded(
                child: Text(s.botsApprovalDetailsTitle, style: t.headline),
              ),
              IconButton(
                key: const Key('bot-approval-details-close'),
                tooltip: s.back,
                onPressed: () => Navigator.of(context).pop(),
                icon: NomiIcon(
                  NomiIconData.x,
                  size: IconSizes.md,
                  color: c.textSecondary,
                ),
              ),
            ],
          ),
          const SizedBox(height: Space.x2),
          Flexible(
            child: SingleChildScrollView(
              key: const Key('bot-approval-details-scroll'),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  if (item.impactDiffClipped) ...[
                    Notice(
                      text: s.botsClippedParamsNotice,
                      icon: NomiIconData.alertTriangle,
                    ),
                    const SizedBox(height: Space.x3),
                  ],
                  for (final detail in details) ...[
                    Text(
                      detail.$1,
                      style: t.caption.copyWith(
                        color: c.textSecondary,
                        fontWeight: FontWeight.w600,
                      ),
                    ),
                    const SizedBox(height: Space.x1),
                    SelectableText(
                      detail.$2,
                      style: detail.$1 == s.botsImpactDiffLabel
                          ? t.mono
                          : t.subhead,
                    ),
                    const SizedBox(height: Space.x3),
                  ],
                ],
              ),
            ),
          ),
        ],
      ),
    );
  }
}

class _EditParamsSheet extends StatefulWidget {
  const _EditParamsSheet({required this.original, required this.initial});
  final Map<String, dynamic> original;
  final Map<String, dynamic> initial;

  @override
  State<_EditParamsSheet> createState() => _EditParamsSheetState();
}

class _EditParamsSheetState extends State<_EditParamsSheet> {
  bool _rawMode = false;
  String _error = '';
  late final TextEditingController _jsonCtrl;
  late final Map<String, TextEditingController> _fieldCtrls;

  @override
  void initState() {
    super.initState();
    _jsonCtrl = TextEditingController(
      text: const JsonEncoder.withIndent('  ').convert(widget.initial),
    );
    _fieldCtrls = {
      for (final e in widget.initial.entries)
        e.key: TextEditingController(
          text: e.value is String ? e.value as String : jsonEncode(e.value),
        ),
    };
  }

  @override
  void dispose() {
    _jsonCtrl.dispose();
    for (final c in _fieldCtrls.values) {
      c.dispose();
    }
    super.dispose();
  }

  void _restore() {
    setState(() {
      _error = '';
      _jsonCtrl.text = const JsonEncoder.withIndent('  ')
          .convert(widget.original);
      for (final e in widget.original.entries) {
        _fieldCtrls[e.key]?.text = e.value is String
            ? e.value as String
            : jsonEncode(e.value);
      }
    });
  }

  void _save(S s) {
    Map<String, dynamic> parsed;
    if (_rawMode) {
      try {
        final raw = jsonDecode(_jsonCtrl.text);
        if (raw is! Map) {
          setState(() => _error = s.botsInvalidJson);
          return;
        }
        parsed = {for (final e in raw.entries) '${e.key}': e.value};
      } on FormatException {
        setState(() => _error = s.botsInvalidJson);
        return;
      }
    } else {
      parsed = {};
      for (final e in widget.original.entries) {
        final rawText = _fieldCtrls[e.key]?.text ?? '';
        if (e.value is String) {
          parsed[e.key] = rawText;
        } else {
          try {
            parsed[e.key] = jsonDecode(rawText);
          } on FormatException {
            parsed[e.key] = rawText;
          }
        }
      }
    }
    for (final key in widget.original.keys) {
      if (!parsed.containsKey(key)) {
        setState(() => _error = s.botsMissingParams);
        return;
      }
    }
    Navigator.of(context).pop(parsed);
  }

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final c = context.colors;
    final t = context.type;
    return Container(
      constraints: BoxConstraints(
        maxHeight: MediaQuery.sizeOf(context).height * 0.85,
      ),
      padding: EdgeInsets.fromLTRB(
        Space.page,
        Space.x4,
        Space.page,
        MediaQuery.viewInsetsOf(context).bottom + Space.x5,
      ),
      decoration: BoxDecoration(
        color: c.surface,
        borderRadius: const BorderRadius.vertical(
          top: Radius.circular(Radii.lg),
        ),
      ),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Row(
            children: [
              Expanded(child: Text(s.botsEditParamsTitle, style: t.headline)),
              TextButton(onPressed: _restore, child: Text(s.botsRestoreParams)),
              TextButton(
                onPressed: () {
                  if (!_rawMode) {
                    final m = <String, dynamic>{};
                    for (final e in widget.original.entries) {
                      final rawText = _fieldCtrls[e.key]?.text ?? '';
                      if (e.value is String) {
                        m[e.key] = rawText;
                      } else {
                        try {
                          m[e.key] = jsonDecode(rawText);
                        } on FormatException {
                          m[e.key] = rawText;
                        }
                      }
                    }
                    _jsonCtrl.text = const JsonEncoder.withIndent('  ')
                        .convert(m);
                  } else {
                    try {
                      final decoded = jsonDecode(_jsonCtrl.text);
                      if (decoded is Map) {
                        for (final e in widget.original.entries) {
                          if (decoded.containsKey(e.key)) {
                            final v = decoded[e.key];
                            _fieldCtrls[e.key]?.text = v is String
                                ? v
                                : jsonEncode(v);
                          }
                        }
                      }
                    } on FormatException {
                      // Keep existing field texts if JSON is malformed while toggling back.
                    }
                  }
                  setState(() {
                    _error = '';
                    _rawMode = !_rawMode;
                  });
                },
                child: Text(_rawMode ? s.botsFormView : s.botsRawJson),
              ),
            ],
          ),
          if (_error.isNotEmpty) ...[
            const SizedBox(height: Space.x2),
            Notice(text: _error, danger: true),
          ],
          const SizedBox(height: Space.x2),
          Flexible(
            child: SingleChildScrollView(
              child: _rawMode
                  ? TextField(
                      key: const Key('bot-params-raw-input'),
                      controller: _jsonCtrl,
                      maxLines: 12,
                      style: t.mono,
                      decoration: InputDecoration(
                        filled: true,
                        fillColor: c.surfaceSunken,
                        border: OutlineInputBorder(
                          borderRadius: BorderRadius.circular(Radii.md),
                        ),
                      ),
                    )
                  : Column(
                      crossAxisAlignment: CrossAxisAlignment.stretch,
                      children: [
                        for (final e in widget.original.entries) ...[
                          Text(
                            e.key,
                            style: t.caption.copyWith(
                              color: c.textSecondary,
                              fontWeight: FontWeight.w600,
                            ),
                          ),
                          const SizedBox(height: Space.x1),
                          TextField(
                            key: Key('bot-param-field-${e.key}'),
                            controller: _fieldCtrls[e.key],
                            maxLines:
                                e.value is String &&
                                    (e.value as String).length > 60
                                ? 4
                                : 1,
                            decoration: InputDecoration(
                              filled: true,
                              fillColor: c.surfaceMuted,
                              border: OutlineInputBorder(
                                borderRadius: BorderRadius.circular(Radii.sm),
                                borderSide: BorderSide.none,
                              ),
                            ),
                          ),
                          const SizedBox(height: Space.x2_5),
                        ],
                      ],
                    ),
            ),
          ),
          const SizedBox(height: Space.x3),
          FilledButton(
            key: const Key('bot-params-apply'),
            onPressed: () => _save(s),
            child: Text(s.save),
          ),
        ],
      ),
    );
  }
}

class _RejectFeedbackSheet extends StatefulWidget {
  const _RejectFeedbackSheet();

  @override
  State<_RejectFeedbackSheet> createState() => _RejectFeedbackSheetState();
}

class _RejectFeedbackSheetState extends State<_RejectFeedbackSheet> {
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
    return Container(
      padding: EdgeInsets.fromLTRB(
        Space.page,
        Space.x4,
        Space.page,
        MediaQuery.viewInsetsOf(context).bottom + Space.x5,
      ),
      decoration: BoxDecoration(
        color: c.surface,
        borderRadius: const BorderRadius.vertical(
          top: Radius.circular(Radii.lg),
        ),
      ),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Text(s.botsRejectSubmit, style: t.headline),
          const SizedBox(height: Space.x2_5),
          TextField(
            key: const Key('bot-reject-feedback-input'),
            controller: _ctrl,
            autofocus: true,
            maxLines: 3,
            onChanged: (_) => setState(() {}),
            decoration: InputDecoration(
              hintText: s.botsRejectHint,
              filled: true,
              fillColor: c.surfaceMuted,
              border: OutlineInputBorder(
                borderRadius: BorderRadius.circular(Radii.md),
                borderSide: BorderSide.none,
              ),
            ),
          ),
          const SizedBox(height: Space.x3),
          FilledButton(
            key: const Key('bot-reject-feedback-submit'),
            onPressed: _ctrl.text.trim().isEmpty
                ? null
                : () => Navigator.of(context).pop(_ctrl.text.trim()),
            child: Text(s.botsRejectSubmit),
          ),
        ],
      ),
    );
  }
}

/// Global HITL approval inbox across all Bots.
class BotInboxScreen extends StatefulWidget {
  const BotInboxScreen({super.key, this.onOpenBot});
  final ValueChanged<String>? onOpenBot;

  @override
  State<BotInboxScreen> createState() => _BotInboxScreenState();
}

class _BotInboxScreenState extends State<BotInboxScreen> {
  bool _loading = true;
  List<BotInboxItem> _items = const [];
  StreamSubscription<dynamic>? _sub;
  Timer? _eventTimer;
  Future<void>? _refreshTask;
  bool _pendingRefresh = false;
  int _reqSeq = 0;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted) return;
      final client = AppScope.of(context).client;
      _sub = client.botEvents.stream.listen((_) {
        _eventTimer?.cancel();
        _eventTimer = Timer(const Duration(milliseconds: 120), () {
          if (mounted) unawaited(_refresh());
        });
      });
      unawaited(_refresh());
    });
  }

  @override
  void dispose() {
    _eventTimer?.cancel();
    _sub?.cancel();
    super.dispose();
  }

  Future<void> _refresh() {
    if (_refreshTask != null) {
      _pendingRefresh = true;
      return _refreshTask!;
    }
    if (!mounted) return Future<void>.value();
    final client = AppScope.of(context).client;
    if (client.phase != Phase.online) {
      setState(() {
        _items = client.botInbox;
        _loading = false;
      });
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
    while (true) {
      _pendingRefresh = false;
      if (!mounted) return;
      final client = AppScope.of(context).client;
      if (client.phase != Phase.online) {
        if (mounted) {
          setState(() {
            _items = client.botInbox;
            _loading = false;
          });
        }
        return;
      }
      final seq = ++_reqSeq;
      try {
        final list = await client.listBotInbox();
        if (mounted && seq == _reqSeq) {
          setState(() {
            _items = list;
            _loading = false;
          });
        }
      } on Object {
        if (mounted && seq == _reqSeq) setState(() => _loading = false);
      }
      if (!_pendingRefresh || !mounted) break;
    }
  }

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final c = context.colors;
    final t = context.type;
    return WarmBackground(
      child: Scaffold(
        key: const Key('bot-inbox-screen'),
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
          title: Text(s.botsInboxTitle, style: t.headline),
        ),
        body: RefreshIndicator(
          onRefresh: _refresh,
          color: c.accent,
          child: _loading && _items.isEmpty
              ? const Center(child: CircularProgressIndicator())
              : _items.isEmpty
              ? ListView(
                  children: [
                    SizedBox(
                      height: MediaQuery.sizeOf(context).height * 0.6,
                      child: EmptyState(
                        icon: NomiIconData.shieldCheck,
                        title: s.botsInboxEmpty,
                        body: s.botsInboxEmptyBody,
                      ),
                    ),
                  ],
                )
              : ListView(
                  padding: const EdgeInsets.only(bottom: Space.x8),
                  children: [
                    for (final item in _items) ...[
                      Padding(
                        padding: const EdgeInsets.fromLTRB(
                          Space.page,
                          Space.x2,
                          Space.page,
                          0,
                        ),
                        child: Row(
                          children: [
                            Expanded(
                              child: Text(
                                '${item.botName.isNotEmpty ? item.botName : item.botId} · ${s.botsTriggerSourceLabel(item.triggerKind)} · ${ago(s, item.createdAt)}',
                                style: t.caption.copyWith(
                                  color: c.textSecondary,
                                  fontWeight: FontWeight.w600,
                                ),
                              ),
                            ),
                            if (widget.onOpenBot != null)
                              TextButton(
                                onPressed: () => widget.onOpenBot!(item.botId),
                                child: Text(s.botsOpenBotChat),
                              ),
                          ],
                        ),
                      ),
                      BotApprovalCard(
                        key: ValueKey(item.id),
                        items: [item],
                        onResolved: () => unawaited(_refresh()),
                      ),
                    ],
                  ],
                ),
        ),
      ),
    );
  }
}
