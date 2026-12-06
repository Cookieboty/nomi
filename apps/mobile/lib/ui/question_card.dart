import 'dart:async';

import 'package:material_ui/material_ui.dart';

import '../core/models.dart';
import 'chrome.dart';
import 'haptics.dart';
import 'icons.dart';
import 'strings.dart';
import 'theme.dart';
import 'widgets.dart';

typedef QuestionSubmitCallback = Future<void> Function(
  PendingQuestion question, {
  required String action,
  required List<QuestionAnswerPick> answers,
  String? details,
});

/// 结构化人机协同提问卡（对齐桌面端 `UserQuestionCard`：想问你 · 倒计时 · A/B/C 单选多选 · 自定义填写 · 补充说明）。
class QuestionCard extends StatefulWidget {
  const QuestionCard({
    super.key,
    required this.question,
    required this.busy,
    required this.offline,
    required this.onSubmit,
  });

  final PendingQuestion question;
  final bool busy;
  final bool offline;
  final QuestionSubmitCallback onSubmit;

  @override
  State<QuestionCard> createState() => _QuestionCardState();
}

class _QuestionCardState extends State<QuestionCard> {
  int _page = 0;
  final Map<String, Set<String>> _selected = {};
  final Map<String, TextEditingController> _customCtrls = {};
  final TextEditingController _detailsCtrl = TextEditingController();
  Timer? _timer;
  int _nowMs = DateTime.now().millisecondsSinceEpoch;

  @override
  void initState() {
    super.initState();
    _syncTimer();
  }

  @override
  void didUpdateWidget(QuestionCard oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.question.id != widget.question.id) {
      _page = 0;
      _selected.clear();
      for (final c in _customCtrls.values) {
        c.dispose();
      }
      _customCtrls.clear();
      _detailsCtrl.clear();
      _nowMs = DateTime.now().millisecondsSinceEpoch;
      _syncTimer();
    }
  }

  @override
  void dispose() {
    _timer?.cancel();
    for (final c in _customCtrls.values) {
      c.dispose();
    }
    _detailsCtrl.dispose();
    super.dispose();
  }

  void _syncTimer() {
    _timer?.cancel();
    if (widget.question.expiresAt <= 0) return;
    _timer = Timer.periodic(const Duration(seconds: 1), (_) {
      if (!mounted) return;
      setState(() => _nowMs = DateTime.now().millisecondsSinceEpoch);
    });
  }

  TextEditingController _customCtrlFor(String qid) =>
      _customCtrls.putIfAbsent(qid, TextEditingController.new);

  String _letterOf(int idx) =>
      (idx >= 0 && idx < 26) ? String.fromCharCode(65 + idx) : '${idx + 1}';

  void _toggleOption(QuestionItem q, QuestionOption opt) {
    if (widget.busy || widget.offline) return;
    unawaited(NomiHaptics.selection());
    setState(() {
      final cur = _selected.putIfAbsent(q.id, () => <String>{});
      if (q.multi) {
        if (!cur.add(opt.id)) cur.remove(opt.id);
      } else {
        cur
          ..clear()
          ..add(opt.id);
        final ctrl = _customCtrls[q.id];
        if (ctrl != null && ctrl.text.isNotEmpty) ctrl.clear();
      }
    });
  }

  List<QuestionAnswerPick> _buildAnswers() {
    return [
      for (final q in widget.question.questions)
        QuestionAnswerPick(
          questionId: q.id,
          selected: (_selected[q.id] ?? const <String>{}).toList(),
          custom: _customCtrls[q.id]?.text ?? '',
        ),
    ];
  }

  void _onNextOrSubmit() {
    if (widget.busy || widget.offline) return;
    final total = widget.question.questions.length;
    if (_page < total - 1) {
      unawaited(NomiHaptics.selection());
      setState(() => _page++);
      return;
    }
    unawaited(NomiHaptics.medium());
    unawaited(
      widget.onSubmit(
        widget.question,
        action: 'answer',
        answers: _buildAnswers(),
        details: _detailsCtrl.text,
      ),
    );
  }

  void _onSkip() {
    if (widget.busy || widget.offline) return;
    unawaited(NomiHaptics.light());
    unawaited(
      widget.onSubmit(
        widget.question,
        action: 'skip',
        answers: const [],
        details: _detailsCtrl.text,
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final qs = widget.question.questions;
    if (qs.isEmpty) return const SizedBox.shrink();
    final safePage = _page.clamp(0, qs.length - 1);
    final q = qs[safePage];
    final c = context.colors;
    final t = context.type;
    final s = S.of(context);
    final pickedSet = _selected[q.id] ?? const <String>{};
    final customCtrl = _customCtrlFor(q.id);
    final disabled = widget.busy || widget.offline;

    var timerText = '';
    if (widget.question.expiresAt > 0) {
      final secs = ((widget.question.expiresAt - _nowMs) / 1000).ceil().clamp(0, 36000);
      final mm = secs ~/ 60;
      final ss = (secs % 60).toString().padLeft(2, '0');
      timerText = s.questionTimeLeft('$mm:$ss');
    }

    final optionMaxHeight = (MediaQuery.sizeOf(context).height * 0.28).clamp(180.0, 260.0);
    final isLastPage = safePage >= qs.length - 1;

    return Padding(
      padding: const EdgeInsets.fromLTRB(Space.page, Space.x1_5, Space.page, Space.x2),
      child: Container(
        key: const Key('user-question-card'),
        padding: const EdgeInsets.fromLTRB(Space.x3_5, Space.x3, Space.x3_5, Space.x3),
        decoration: BoxDecoration(
          color: c.surface,
          borderRadius: BorderRadius.circular(Radii.lg),
          border: Border.all(color: c.accent.withValues(alpha: 0.35), width: 1.0),
          boxShadow: [
            BoxShadow(
              color: c.accent.withValues(alpha: 0.12),
              blurRadius: 24,
              spreadRadius: -6,
              offset: const Offset(0, 6),
            ),
          ],
        ),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          mainAxisSize: MainAxisSize.min,
          children: [
            Row(
              children: [
                Container(
                  width: 22,
                  height: 22,
                  alignment: Alignment.center,
                  decoration: BoxDecoration(
                    color: c.accentSoft,
                    borderRadius: BorderRadius.circular(Radii.xs),
                  ),
                  child: NomiIcon(NomiIconData.helpCircle, size: 13, color: c.accentText),
                ),
                const SizedBox(width: Space.x1_5),
                Text(
                  s.questionTitle,
                  style: t.footnote.copyWith(color: c.text, fontWeight: FontWeight.w700),
                ),
                if (q.header.isNotEmpty) ...[
                  const SizedBox(width: Space.x1_5),
                  Flexible(
                    child: Container(
                      padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
                      decoration: BoxDecoration(
                        color: c.surfaceMuted,
                        borderRadius: BorderRadius.circular(Radii.xs),
                      ),
                      child: Text(
                        q.header,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: t.caption.copyWith(color: c.textSecondary, fontWeight: FontWeight.w600),
                      ),
                    ),
                  ),
                ],
                const Spacer(),
                if (timerText.isNotEmpty) ...[
                  Text(
                    timerText,
                    key: const Key('question-timer'),
                    style: t.caption.copyWith(color: c.textTertiary),
                  ),
                ],
                if (qs.length > 1) ...[
                  if (timerText.isNotEmpty) const SizedBox(width: Space.x1_5),
                  Container(
                    height: 24,
                    padding: const EdgeInsets.symmetric(horizontal: 2),
                    decoration: BoxDecoration(
                      color: c.surfaceMuted,
                      borderRadius: BorderRadius.circular(Radii.xs),
                      border: Border.all(color: c.cardBorder, width: 0.6),
                    ),
                    child: Row(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        IconButton(
                          key: const Key('question-prev-page'),
                          tooltip: s.back,
                          visualDensity: VisualDensity.compact,
                          constraints: const BoxConstraints.tightFor(width: 22, height: 22),
                          padding: EdgeInsets.zero,
                          onPressed: safePage > 0
                              ? () => setState(() => _page = safePage - 1)
                              : null,
                          icon: NomiIcon(
                            NomiIconData.chevronUp,
                            size: IconSizes.xs,
                            color: safePage > 0 ? c.textSecondary : c.textTertiary,
                          ),
                        ),
                        Padding(
                          padding: const EdgeInsets.symmetric(horizontal: 3),
                          child: Text(
                            s.questionPage(safePage + 1, qs.length),
                            style: t.caption.copyWith(color: c.textSecondary, fontWeight: FontWeight.w600),
                          ),
                        ),
                        IconButton(
                          key: const Key('question-next-page'),
                          tooltip: s.questionNext,
                          visualDensity: VisualDensity.compact,
                          constraints: const BoxConstraints.tightFor(width: 22, height: 22),
                          padding: EdgeInsets.zero,
                          onPressed: safePage < qs.length - 1
                              ? () => setState(() => _page = safePage + 1)
                              : null,
                          icon: NomiIcon(
                            NomiIconData.chevronDown,
                            size: IconSizes.xs,
                            color: safePage < qs.length - 1 ? c.textSecondary : c.textTertiary,
                          ),
                        ),
                      ],
                    ),
                  ),
                ],
              ],
            ),
            const SizedBox(height: Space.x2),
            Text(
              '${safePage + 1}. ${q.prompt}',
              style: t.bodyStrong.copyWith(fontSize: 14.5, height: 1.38),
            ),
            if (q.multi) ...[
              const SizedBox(height: 2),
              Text(
                s.questionMultiHint,
                style: t.caption.copyWith(color: c.accentText),
              ),
            ],
            const SizedBox(height: Space.x2),
            ConstrainedBox(
              constraints: BoxConstraints(maxHeight: optionMaxHeight),
              child: SingleChildScrollView(
                primary: false,
                child: Column(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    for (var i = 0; i < q.options.length; i++) ...[
                      if (i > 0) const SizedBox(height: Space.x1_5),
                      _QuestionOptionRow(
                        key: Key('question-option-${q.options[i].id}'),
                        letter: _letterOf(i),
                        label: q.options[i].label,
                        description: q.options[i].description,
                        selected: pickedSet.contains(q.options[i].id),
                        enabled: !disabled,
                        onTap: () => _toggleOption(q, q.options[i]),
                      ),
                    ],
                    if (q.options.isNotEmpty) const SizedBox(height: Space.x1_5),
                    _CustomAnswerRow(
                      letter: _letterOf(q.options.length),
                      controller: customCtrl,
                      hintText: s.questionCustomHint,
                      enabled: !disabled,
                      onChanged: (val) {
                        setState(() {
                          if (!q.multi && val.isNotEmpty) {
                            _selected[q.id]?.clear();
                          }
                        });
                      },
                    ),
                  ],
                ),
              ),
            ),
            const SizedBox(height: Space.x2),
            Container(
              decoration: BoxDecoration(
                color: c.surfaceSunken,
                borderRadius: BorderRadius.circular(Radii.sm),
                border: Border.all(color: c.cardBorder, width: 0.75),
              ),
              padding: const EdgeInsets.symmetric(horizontal: Space.x2_5),
              child: Row(
                children: [
                  NomiIcon(NomiIconData.pencil, size: IconSizes.xs, color: c.textTertiary),
                  const SizedBox(width: Space.x2),
                  Expanded(
                    child: TextField(
                      key: const Key('question-details-field'),
                      controller: _detailsCtrl,
                      enabled: !disabled,
                      style: t.footnote.copyWith(color: c.text),
                      decoration: InputDecoration(
                        hintText: s.questionDetailsHint,
                        hintStyle: t.footnote.copyWith(color: c.textTertiary),
                        border: InputBorder.none,
                        isDense: true,
                        contentPadding: const EdgeInsets.symmetric(vertical: 8),
                      ),
                    ),
                  ),
                ],
              ),
            ),
            if (widget.offline) ...[
              const SizedBox(height: Space.x2),
              Text(s.answerNeedsOnline, style: t.caption.copyWith(color: c.danger)),
            ],
            const SizedBox(height: Space.x2_5),
            Container(height: Sizes.hairline, color: c.separator),
            const SizedBox(height: Space.x2_5),
            Row(
              children: [
                Expanded(
                  flex: 2,
                  child: OutlinedButton(
                    key: const Key('question-skip'),
                    style: CardButtonStyles.secondary(context),
                    onPressed: disabled ? null : _onSkip,
                    child: CardButtonLabel(label: s.questionSkip),
                  ),
                ),
                const SizedBox(width: Space.x2),
                Expanded(
                  flex: 3,
                  child: FilledButton(
                    key: const Key('question-submit'),
                    style: CardButtonStyles.primary(context),
                    onPressed: disabled ? null : _onNextOrSubmit,
                    child: CardButtonLabel(
                      icon: isLastPage ? NomiIconData.check : NomiIconData.arrowRight,
                      label: isLastPage ? s.questionSubmit : s.questionNext,
                      color: disabled ? c.textTertiary : c.onAccent,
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
}

class _QuestionOptionRow extends StatelessWidget {
  const _QuestionOptionRow({
    super.key,
    required this.letter,
    required this.label,
    this.description = '',
    required this.selected,
    required this.enabled,
    required this.onTap,
  });

  final String letter;
  final String label;
  final String description;
  final bool selected;
  final bool enabled;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    final t = context.type;
    return Pressable(
      onTap: enabled ? onTap : () {},
      borderRadius: BorderRadius.circular(Radii.md),
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: Space.x2_5, vertical: 9),
        decoration: BoxDecoration(
          color: selected ? c.accentSoft : c.surfaceMuted.withValues(alpha: 0.55),
          borderRadius: BorderRadius.circular(Radii.md),
          border: Border.all(
            color: selected ? c.accent : c.cardBorder,
            width: selected ? 1.0 : 0.75,
          ),
        ),
        child: Row(
          children: [
            Container(
              width: 24,
              height: 24,
              alignment: Alignment.center,
              decoration: BoxDecoration(
                color: selected ? c.accent : c.surface,
                shape: BoxShape.circle,
                border: Border.all(color: selected ? c.accent : c.border, width: 0.75),
              ),
              child: Text(
                letter,
                style: t.caption.copyWith(
                  color: selected ? c.onAccent : c.textSecondary,
                  fontWeight: FontWeight.w700,
                ),
              ),
            ),
            const SizedBox(width: Space.x2_5),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    label,
                    style: t.callout.copyWith(
                      color: selected ? c.accentText : c.text,
                      fontWeight: selected ? FontWeight.w600 : FontWeight.w500,
                    ),
                  ),
                  if (description.isNotEmpty) ...[
                    const SizedBox(height: 1),
                    Text(
                      description,
                      maxLines: 2,
                      overflow: TextOverflow.ellipsis,
                      style: t.caption.copyWith(color: c.textSecondary),
                    ),
                  ],
                ],
              ),
            ),
            if (selected)
              NomiIcon(NomiIconData.check, size: IconSizes.sm, color: c.accentText),
          ],
        ),
      ),
    );
  }
}

class _CustomAnswerRow extends StatelessWidget {
  const _CustomAnswerRow({
    required this.letter,
    required this.controller,
    required this.hintText,
    required this.enabled,
    required this.onChanged,
  });

  final String letter;
  final TextEditingController controller;
  final String hintText;
  final bool enabled;
  final ValueChanged<String> onChanged;

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    final t = context.type;
    final hasValue = controller.text.trim().isNotEmpty;
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: Space.x2_5, vertical: 3),
      decoration: BoxDecoration(
        color: hasValue ? c.accentSoft.withValues(alpha: 0.7) : c.surfaceMuted.withValues(alpha: 0.45),
        borderRadius: BorderRadius.circular(Radii.md),
        border: Border.all(
          color: hasValue ? c.accent : c.cardBorder,
          width: hasValue ? 1.0 : 0.75,
        ),
      ),
      child: Row(
        children: [
          Container(
            width: 24,
            height: 24,
            alignment: Alignment.center,
            decoration: BoxDecoration(
              color: hasValue ? c.accent : c.surface,
              shape: BoxShape.circle,
              border: Border.all(color: hasValue ? c.accent : c.border, width: 0.75),
            ),
            child: Text(
              letter,
              style: t.caption.copyWith(
                color: hasValue ? c.onAccent : c.textSecondary,
                fontWeight: FontWeight.w700,
              ),
            ),
          ),
          const SizedBox(width: Space.x2_5),
          Expanded(
            child: TextField(
              key: const Key('question-custom-field'),
              controller: controller,
              enabled: enabled,
              onChanged: onChanged,
              style: t.callout,
              decoration: InputDecoration(
                hintText: hintText,
                hintStyle: t.callout.copyWith(color: c.textTertiary),
                border: InputBorder.none,
                isDense: true,
                contentPadding: const EdgeInsets.symmetric(vertical: 8),
              ),
            ),
          ),
        ],
      ),
    );
  }
}
