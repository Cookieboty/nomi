import 'dart:async';

import 'package:material_ui/material_ui.dart';

import 'chrome.dart';
import 'icons.dart';
import 'scope.dart';
import 'strings.dart';
import 'theme.dart';

/// Guides Android users through both the standard battery-optimization exemption
/// and OEM background / auto-launch permissions (e.g. ColorOS / OnePlus).
Future<void> showKeepAliveSetupDialog(
  BuildContext context, {
  bool markSeenOnDismiss = false,
}) async {
  final scope = AppScope.of(context);
  final liveActivity = scope.liveActivity;
  final prefs = scope.prefs;
  if (liveActivity == null) return;

  await showDialog<void>(
    context: context,
    barrierDismissible: true,
    builder: (dialogContext) {
      final s = S.of(dialogContext);
      final c = dialogContext.colors;
      final t = dialogContext.type;
      return SignalBuilder(
        signal: liveActivity.changed,
        builder: (context) {
          final batteryReady = liveActivity.ignoringBatteryOptimizations;
          return AlertDialog(
            key: const Key('keepalive-dialog'),
            backgroundColor: c.surface,
            shape: RoundedRectangleBorder(
              borderRadius: BorderRadius.circular(Radii.lg),
              side: BorderSide(color: c.cardBorder, width: 0.75),
            ),
            title: Row(
              children: [
                NomiIcon(NomiIconData.bulb, size: IconSizes.md, color: c.accentText),
                const SizedBox(width: Space.x2),
                Expanded(
                  child: Text(
                    s.keepAliveDialogTitle,
                    style: t.title.copyWith(color: c.text),
                  ),
                ),
              ],
            ),
            content: SingleChildScrollView(
              child: Column(
                mainAxisSize: MainAxisSize.min,
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  Text(
                    s.keepAliveDialogIntro,
                    style: t.footnote.copyWith(color: c.textSecondary, height: 1.45),
                  ),
                  const SizedBox(height: Space.x3),
                  _KeepAliveStepCard(
                    title: s.keepAliveStepBatteryTitle,
                    statusLabel: batteryReady ? s.statusEnabled : s.keepAliveStepBatteryAction,
                    done: batteryReady,
                    onAction: batteryReady
                        ? null
                        : () => unawaited(liveActivity.requestIgnoreBatteryOptimizations()),
                    actionKey: const Key('keepalive-dialog-battery'),
                  ),
                  const SizedBox(height: Space.x2_5),
                  _KeepAliveStepCard(
                    title: s.keepAliveStepRomTitle,
                    body: s.keepAliveStepRomBody,
                    statusLabel: s.keepAliveOpenAppDetails,
                    done: false,
                    onAction: () => unawaited(liveActivity.openOemBackgroundSettings()),
                    actionKey: const Key('keepalive-dialog-details'),
                  ),
                ],
              ),
            ),
            actions: [
              TextButton(
                key: const Key('keepalive-dialog-dismiss'),
                onPressed: () {
                  if (markSeenOnDismiss) {
                    unawaited(prefs.setKeepAliveGuideSeen(true));
                  }
                  Navigator.pop(dialogContext);
                },
                child: Text(
                  markSeenOnDismiss ? s.keepAliveDialogDismiss : s.keepAliveDialogDone,
                  style: TextStyle(color: c.textSecondary),
                ),
              ),
              FilledButton(
                key: const Key('keepalive-dialog-primary'),
                onPressed: () {
                  if (markSeenOnDismiss) {
                    unawaited(prefs.setKeepAliveGuideSeen(true));
                  }
                  if (!batteryReady) {
                    unawaited(liveActivity.requestIgnoreBatteryOptimizations());
                  } else {
                    Navigator.pop(dialogContext);
                    unawaited(liveActivity.openOemBackgroundSettings());
                  }
                },
                style: FilledButton.styleFrom(
                  backgroundColor: c.accent,
                  foregroundColor: c.onAccent,
                ),
                child: Text(
                  batteryReady ? s.keepAliveOpenAppDetails : s.keepAliveStepBatteryAction,
                ),
              ),
            ],
          );
        },
      );
    },
  );

  if (markSeenOnDismiss && !prefs.keepAliveGuideSeen) {
    await prefs.setKeepAliveGuideSeen(true);
  }
}

class _KeepAliveStepCard extends StatelessWidget {
  const _KeepAliveStepCard({
    required this.title,
    this.body,
    required this.statusLabel,
    required this.done,
    required this.onAction,
    this.actionKey,
  });

  final String title;
  final String? body;
  final String statusLabel;
  final bool done;
  final VoidCallback? onAction;
  final Key? actionKey;

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    final t = context.type;
    return Container(
      padding: const EdgeInsets.all(Space.x3),
      decoration: BoxDecoration(
        color: c.surfaceMuted,
        borderRadius: BorderRadius.circular(Radii.md),
        border: Border.all(
          color: done ? c.success.withValues(alpha: 0.4) : c.cardBorder,
          width: 0.75,
        ),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Expanded(
                child: Text(
                  title,
                  style: t.footnote.copyWith(color: c.text, fontWeight: FontWeight.w600),
                ),
              ),
              const SizedBox(width: Space.x2),
              if (done)
                Container(
                  padding: const EdgeInsets.symmetric(horizontal: Space.x2, vertical: 3),
                  decoration: BoxDecoration(
                    color: c.success.withValues(alpha: 0.14),
                    borderRadius: BorderRadius.circular(Radii.pill),
                  ),
                  child: Row(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      NomiIcon(NomiIconData.check, size: 12, color: c.success),
                      const SizedBox(width: Space.x1),
                      Text(
                        statusLabel,
                        style: t.caption.copyWith(color: c.success, fontWeight: FontWeight.w600),
                      ),
                    ],
                  ),
                )
              else if (onAction != null)
                Pressable(
                  key: actionKey,
                  onTap: onAction!,
                  borderRadius: BorderRadius.circular(Radii.pill),
                  child: Container(
                    padding: const EdgeInsets.symmetric(horizontal: Space.x2_5, vertical: 4),
                    decoration: BoxDecoration(
                      color: c.accentSoft,
                      borderRadius: BorderRadius.circular(Radii.pill),
                      border: Border.all(color: c.accent.withValues(alpha: 0.35), width: 0.75),
                    ),
                    child: Text(
                      statusLabel,
                      style: t.caption.copyWith(color: c.accentText, fontWeight: FontWeight.w600),
                    ),
                  ),
                ),
            ],
          ),
          if (body != null && body!.isNotEmpty) ...[
            const SizedBox(height: Space.x1_5),
            Text(
              body!,
              style: t.caption.copyWith(color: c.textSecondary, height: 1.4),
            ),
          ],
        ],
      ),
    );
  }
}
