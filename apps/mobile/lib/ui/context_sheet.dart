import 'dart:async';
import 'dart:math' as math;

import 'package:material_ui/material_ui.dart';

import '../core/client.dart';
import '../core/errors.dart';
import '../core/models.dart';
import 'chrome.dart';
import 'icons.dart';
import 'scope.dart';
import 'strings.dart';
import 'theme.dart';
import 'widgets.dart';

Color _contextToneColor(NomiColors c, SessionContext ctx) {
  if (ctx.isHigh) return c.danger;
  if (ctx.isMid) return c.warning;
  return c.accent;
}

Color _categoryColor(NomiColors c, String key) => switch (key) {
  'system' || 'systemPrompt' => const Color(0xFF60A5FA),
  'toolDefs' => const Color(0xFF818CF8),
  'memory' => const Color(0xFFF472B6),
  'user' => const Color(0xFF38BDF8),
  'assistant' => const Color(0xFFA78BFA),
  'tools' => const Color(0xFF34D399),
  'thinking' => const Color(0xFFFBBF24),
  _ => c.accent,
};

/// Composer 工具栏右侧紧凑的上下文占用环形指示器，点击可展开上下文详情抽屉。
class ContextUsagePill extends StatelessWidget {
  const ContextUsagePill({
    super.key,
    required this.contextUsage,
    required this.onTap,
  });

  final SessionContext contextUsage;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    final t = context.type;
    final s = S.of(context);
    final pct = contextUsage.percent.clamp(0, 100);
    final tone = _contextToneColor(c, contextUsage);

    return Tooltip(
      message: s.contextTooltip,
      child: Pressable(
        onTap: onTap,
        borderRadius: BorderRadius.circular(Radii.pill),
        child: Container(
          key: const Key('session-context-pill'),
          height: 32,
          padding: const EdgeInsets.symmetric(horizontal: Space.x2),
          alignment: Alignment.center,
          decoration: BoxDecoration(
            color: contextUsage.isHigh ? c.dangerSoft : c.surfaceMuted.withValues(alpha: 0.65),
            borderRadius: BorderRadius.circular(Radii.pill),
            border: Border.all(
              color: contextUsage.isHigh ? c.danger.withValues(alpha: 0.4) : c.cardBorder,
              width: 0.75,
            ),
          ),
          child: Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              SizedBox(
                width: 14,
                height: 14,
                child: CustomPaint(
                  painter: _ContextRingPainter(
                    progress: pct / 100.0,
                    track: c.border,
                    value: tone,
                    strokeWidth: 2.2,
                  ),
                ),
              ),
              const SizedBox(width: 5),
              Text(
                '$pct%',
                style: t.caption.copyWith(
                  color: contextUsage.isHigh ? c.danger : c.textSecondary,
                  fontWeight: FontWeight.w600,
                  fontFeatures: const [FontFeature.tabularFigures()],
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

class _ContextRingPainter extends CustomPainter {
  _ContextRingPainter({
    required this.progress,
    required this.track,
    required this.value,
    this.strokeWidth = 6,
  });

  final double progress;
  final Color track;
  final Color value;
  final double strokeWidth;

  @override
  void paint(Canvas canvas, Size size) {
    final center = size.center(Offset.zero);
    final radius = (math.min(size.width, size.height) - strokeWidth) / 2;
    final rect = Rect.fromCircle(center: center, radius: radius);
    final basePaint = Paint()
      ..color = track
      ..style = PaintingStyle.stroke
      ..strokeWidth = strokeWidth
      ..strokeCap = StrokeCap.round;
    canvas.drawArc(rect, -math.pi / 2, math.pi * 2, false, basePaint);
    final clamped = progress.clamp(0.0, 1.0);
    if (clamped > 0) {
      final fillPaint = Paint()
        ..color = value
        ..style = PaintingStyle.stroke
        ..strokeWidth = strokeWidth
        ..strokeCap = StrokeCap.round;
      canvas.drawArc(rect, -math.pi / 2, math.pi * 2 * clamped, false, fillPaint);
    }
  }

  @override
  bool shouldRepaint(_ContextRingPainter old) =>
      old.progress != progress || old.track != track || old.value != value || old.strokeWidth != strokeWidth;
}

Future<void> showSessionContextSheet(
  BuildContext context, {
  required String sessionId,
  required SessionContext initial,
  required List<HistoryMessage> Function() messagesProvider,
  required String model,
  required String backend,
  required bool online,
  required bool running,
  ValueChanged<SessionContext>? onLoaded,
  VoidCallback? onCompact,
  VoidCallback? onOpenQuota,
}) {
  return showModalBottomSheet<void>(
    context: context,
    isScrollControlled: true,
    useSafeArea: true,
    backgroundColor: Colors.transparent,
    barrierColor: context.colors.text.withValues(alpha: 0.35),
    builder: (_) => SessionContextSheet(
      sessionId: sessionId,
      initial: initial,
      messagesProvider: messagesProvider,
      model: model,
      backend: backend,
      online: online,
      running: running,
      onLoaded: onLoaded,
      onCompact: onCompact,
      onOpenQuota: onOpenQuota,
    ),
  );
}

class SessionContextSheet extends StatefulWidget {
  const SessionContextSheet({
    super.key,
    required this.sessionId,
    required this.initial,
    required this.messagesProvider,
    required this.model,
    required this.backend,
    required this.online,
    required this.running,
    this.onLoaded,
    this.onCompact,
    this.onOpenQuota,
  });

  final String sessionId;
  final SessionContext initial;
  final List<HistoryMessage> Function() messagesProvider;
  final String model;
  final String backend;
  final bool online;
  final bool running;
  final ValueChanged<SessionContext>? onLoaded;
  final VoidCallback? onCompact;
  final VoidCallback? onOpenQuota;

  @override
  State<SessionContextSheet> createState() => _SessionContextSheetState();
}

class _SessionContextSheetState extends State<SessionContextSheet> {
  late SessionContext _ctx;
  bool _loading = false;

  @override
  void initState() {
    super.initState();
    _ctx = widget.initial;
    if (widget.online) {
      WidgetsBinding.instance.addPostFrameCallback((_) => unawaited(_refresh()));
    }
  }

  Future<void> _refresh() async {
    if (!mounted) return;
    final client = AppScope.of(context).client;
    if (client.phase != Phase.online) {
      setState(() {
        _ctx = SessionContext.estimateLocal(
          messages: widget.messagesProvider(),
          model: widget.model,
          backend: widget.backend,
        );
        _loading = false;
      });
      return;
    }
    setState(() => _loading = true);
    try {
      final res = await client.getSessionContext(widget.sessionId);
      if (!mounted) return;
      setState(() {
        _ctx = res;
        _loading = false;
      });
      widget.onLoaded?.call(res);
    } on RpcError {
      if (!mounted) return;
      final est = SessionContext.estimateLocal(
        messages: widget.messagesProvider(),
        model: widget.model,
        backend: widget.backend,
      );
      setState(() {
        _ctx = est;
        _loading = false;
      });
      widget.onLoaded?.call(est);
    } on Object {
      if (!mounted) return;
      setState(() => _loading = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    final t = context.type;
    final s = S.of(context);
    final ctx = _ctx;
    final tone = _contextToneColor(c, ctx);
    final maxHeight = MediaQuery.sizeOf(context).height * 0.86;
    final totalCatTokens = ctx.categories.fold<int>(0, (sum, item) => sum + math.max(0, item.tokens));

    final modelText = ctx.model.isNotEmpty
        ? ctx.model
        : (widget.model.isNotEmpty ? widget.model : backendName(ctx.backend.isNotEmpty ? ctx.backend : widget.backend));

    final basisNotes = <String>[
      if (ctx.basis != 'actual' && ctx.messageCount > 0) s.contextEstimateNote,
      if (ctx.windowWidened) s.contextWidenedNote else if (ctx.windowSource == 'default') s.contextDefaultWindowNote,
    ];

    final canCompact = widget.online && !widget.running && widget.onCompact != null && (ctx.usedTokens > 0 || ctx.messageCount > 0);

    return SafeArea(
      top: false,
      child: Container(
        key: const Key('session-context-sheet'),
        margin: const EdgeInsets.fromLTRB(Space.x3, 0, Space.x3, Space.x3),
        constraints: BoxConstraints(maxHeight: maxHeight),
        padding: const EdgeInsets.fromLTRB(Space.x4, Space.x3, Space.x4, Space.x4),
        decoration: BoxDecoration(
          color: c.surface,
          borderRadius: BorderRadius.circular(Radii.xl),
          border: Border.all(color: c.cardBorder, width: 0.75),
          boxShadow: c.cardShadow,
        ),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Row(
              children: [
                RoundIconButton(
                  key: const Key('context-sheet-close'),
                  icon: NomiIconData.x,
                  tooltip: s.back,
                  onPressed: () => Navigator.of(context).maybePop(),
                ),
                const SizedBox(width: Space.x3),
                Expanded(
                  child: Text(s.contextTitle, style: t.headline),
                ),
                RoundIconButton(
                  key: const Key('session-context-refresh'),
                  icon: NomiIconData.refresh,
                  tooltip: s.refreshList,
                  onPressed: _loading ? () {} : () => unawaited(_refresh()),
                ),
              ],
            ),
            const SizedBox(height: Space.x3),
            Flexible(
              child: SingleChildScrollView(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: [
                    Container(
                      padding: const EdgeInsets.all(Space.x3_5),
                      decoration: BoxDecoration(
                        color: c.surfaceMuted.withValues(alpha: 0.55),
                        borderRadius: BorderRadius.circular(Radii.md),
                        border: Border.all(color: c.cardBorder, width: 0.75),
                      ),
                      child: Row(
                        children: [
                          SizedBox(
                            width: 72,
                            height: 72,
                            child: Stack(
                              alignment: Alignment.center,
                              children: [
                                CustomPaint(
                                  size: const Size(72, 72),
                                  painter: _ContextRingPainter(
                                    progress: ctx.percent / 100.0,
                                    track: c.border,
                                    value: tone,
                                    strokeWidth: 6.5,
                                  ),
                                ),
                                Text(
                                  '${ctx.percent}%',
                                  style: t.headline.copyWith(
                                    color: tone,
                                    fontFeatures: const [FontFeature.tabularFigures()],
                                  ),
                                ),
                              ],
                            ),
                          ),
                          const SizedBox(width: Space.x3_5),
                          Expanded(
                            child: Column(
                              crossAxisAlignment: CrossAxisAlignment.start,
                              children: [
                                Row(
                                  children: [
                                    Flexible(
                                      child: Text(
                                        '${formatTokenCount(ctx.usedTokens)} / ${formatContextWindow(ctx.windowTokens)}',
                                        style: t.title.copyWith(
                                          fontFeatures: const [FontFeature.tabularFigures()],
                                        ),
                                      ),
                                    ),
                                    if (ctx.overWindow) ...[
                                      const SizedBox(width: Space.x2),
                                      _MetaBadge(label: s.contextOverWindow, bg: c.dangerSoft, fg: c.danger),
                                    ],
                                  ],
                                ),
                                if (modelText.isNotEmpty) ...[
                                  const SizedBox(height: 2),
                                  Text(
                                    modelText,
                                    maxLines: 1,
                                    overflow: TextOverflow.ellipsis,
                                    style: t.caption.copyWith(color: c.textSecondary),
                                  ),
                                ],
                                const SizedBox(height: Space.x2),
                                Wrap(
                                  spacing: Space.x1_5,
                                  runSpacing: Space.x1,
                                  children: [
                                    _MetaBadge(
                                      label: ctx.basis == 'actual' ? s.contextBasisActual : s.contextBasisEstimate,
                                      bg: ctx.basis == 'actual' ? c.accentSoft : c.surface,
                                      fg: ctx.basis == 'actual' ? c.accentText : c.textSecondary,
                                    ),
                                    if (ctx.cacheHitPct != null)
                                      _MetaBadge(
                                        key: const Key('context-cache-hit-badge'),
                                        label: s.contextCacheHit(ctx.cacheHitPct!),
                                        bg: c.success.withValues(alpha: 0.12),
                                        fg: c.success,
                                      ),
                                    if (ctx.compacted)
                                      _MetaBadge(
                                        label: s.contextCompacted,
                                        bg: c.surface,
                                        fg: c.textSecondary,
                                      ),
                                    if (ctx.messageCount > 0)
                                      _MetaBadge(
                                        label: s.contextMessagesCount(ctx.messageCount),
                                        bg: c.surface,
                                        fg: c.textSecondary,
                                      ),
                                  ],
                                ),
                              ],
                            ),
                          ),
                        ],
                      ),
                    ),
                    const SizedBox(height: Space.x3_5),
                    if (ctx.categories.isEmpty)
                      Padding(
                        padding: const EdgeInsets.symmetric(vertical: Space.x4),
                        child: Text(
                          s.contextEmptyHint,
                          style: t.subhead,
                          textAlign: TextAlign.center,
                        ),
                      )
                    else ...[
                      Text(
                        s.contextBreakdownTitle,
                        style: t.footnote.copyWith(color: c.textSecondary, fontWeight: FontWeight.w600),
                      ),
                      const SizedBox(height: Space.x2),
                      if (totalCatTokens > 0)
                        ClipRRect(
                          borderRadius: BorderRadius.circular(Radii.pill),
                          child: SizedBox(
                            height: 8,
                            child: Row(
                              children: [
                                for (final cat in ctx.categories.where((e) => e.tokens > 0))
                                  Expanded(
                                    flex: math.max(1, ((cat.tokens / totalCatTokens) * 1000).round()),
                                    child: Container(color: _categoryColor(c, cat.key)),
                                  ),
                              ],
                            ),
                          ),
                        ),
                      const SizedBox(height: Space.x2_5),
                      Container(
                        padding: const EdgeInsets.symmetric(horizontal: Space.x3, vertical: Space.x2),
                        decoration: BoxDecoration(
                          color: c.surfaceMuted.withValues(alpha: 0.35),
                          borderRadius: BorderRadius.circular(Radii.md),
                          border: Border.all(color: c.cardBorder, width: 0.75),
                        ),
                        child: Column(
                          children: [
                            for (var i = 0; i < ctx.categories.length; i++) ...[
                              if (i > 0) Divider(height: Space.x2_5, thickness: Sizes.hairline, color: c.separator),
                              _CategoryRow(
                                color: _categoryColor(c, ctx.categories[i].key),
                                label: s.contextCategoryLabel(ctx.categories[i].key),
                                tokens: ctx.categories[i].tokens,
                                total: totalCatTokens > 0 ? totalCatTokens : ctx.usedTokens,
                              ),
                            ],
                          ],
                        ),
                      ),
                    ],
                    if (basisNotes.isNotEmpty) ...[
                      const SizedBox(height: Space.x2_5),
                      for (final note in basisNotes)
                        Padding(
                          padding: const EdgeInsets.only(bottom: 2),
                          child: Text(note, style: t.caption.copyWith(color: c.textTertiary)),
                        ),
                    ],
                    if (canCompact || widget.onOpenQuota != null) ...[
                      const SizedBox(height: Space.x3),
                      Row(
                        children: [
                          if (canCompact)
                            Expanded(
                              child: OutlinedButton.icon(
                                key: const Key('context-compact-action'),
                                style: OutlinedButton.styleFrom(
                                  minimumSize: const Size(0, Sizes.buttonSm),
                                  side: BorderSide(color: c.accent.withValues(alpha: 0.4)),
                                  foregroundColor: c.accentText,
                                ),
                                onPressed: () {
                                  Navigator.of(context).pop();
                                  widget.onCompact?.call();
                                },
                                icon: NomiIcon(NomiIconData.sparkles, size: IconSizes.sm, color: c.accentText),
                                label: Text(s.contextCompactAction),
                              ),
                            ),
                          if (canCompact && widget.onOpenQuota != null) const SizedBox(width: Space.x2),
                          if (widget.onOpenQuota != null)
                            OutlinedButton(
                              key: const Key('context-open-quota'),
                              style: OutlinedButton.styleFrom(
                                minimumSize: const Size(0, Sizes.buttonSm),
                              ),
                              onPressed: () {
                                Navigator.of(context).pop();
                                widget.onOpenQuota?.call();
                              },
                              child: Text(s.contextViewQuota),
                            ),
                        ],
                      ),
                    ],
                  ],
                ),
              ),
            ),
          ],
        ),
      ),
    );
  }
}

class _MetaBadge extends StatelessWidget {
  const _MetaBadge({super.key, required this.label, required this.bg, required this.fg});
  final String label;
  final Color bg;
  final Color fg;

  @override
  Widget build(BuildContext context) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
      decoration: BoxDecoration(
        color: bg,
        borderRadius: BorderRadius.circular(Radii.pill),
      ),
      child: Text(
        label,
        style: context.type.caption.copyWith(color: fg, fontWeight: FontWeight.w600, fontSize: 11),
      ),
    );
  }
}

class _CategoryRow extends StatelessWidget {
  const _CategoryRow({
    required this.color,
    required this.label,
    required this.tokens,
    required this.total,
  });

  final Color color;
  final String label;
  final int tokens;
  final int total;

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    final t = context.type;
    final sharePct = total > 0 ? ((tokens / total) * 100).round().clamp(0, 100) : 0;
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 2),
      child: Row(
        children: [
          Container(
            width: 8,
            height: 8,
            decoration: BoxDecoration(color: color, shape: BoxShape.circle),
          ),
          const SizedBox(width: Space.x2),
          Expanded(
            child: Text(
              label,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: t.subhead.copyWith(color: c.text),
            ),
          ),
          Text(
            '$sharePct%',
            style: t.caption.copyWith(
              color: c.textTertiary,
              fontFeatures: const [FontFeature.tabularFigures()],
            ),
          ),
          const SizedBox(width: Space.x2_5),
          SizedBox(
            width: 52,
            child: Text(
              formatTokenCount(tokens),
              textAlign: TextAlign.right,
              style: t.subhead.copyWith(
                color: c.text,
                fontWeight: FontWeight.w600,
                fontFeatures: const [FontFeature.tabularFigures()],
              ),
            ),
          ),
        ],
      ),
    );
  }
}
