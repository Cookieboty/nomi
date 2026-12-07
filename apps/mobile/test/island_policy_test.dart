import 'package:flutter_test/flutter_test.dart';
import 'package:nomi_mobile/platform/island_policy.dart';

void main() {
  group('classifyIsland', () {
    test('mirrors desktop Classify status switch', () {
      expect(classifyIsland(status: 'running'), IslandClass.progress);
      expect(classifyIsland(status: 'waitingApproval'), IslandClass.actionable);
      expect(classifyIsland(status: 'approval'), IslandClass.actionable);
      expect(classifyIsland(status: 'failed'), IslandClass.alert);
      expect(classifyIsland(status: 'error'), IslandClass.alert);
      expect(classifyIsland(status: 'done'), IslandClass.completion);
    });

    test('idle has no dedicated branch; falls through like desktop kind switch (M3)', () {
      // Desktop Classify: unknown status → kind. agent/reminder → completion.
      expect(classifyIsland(status: 'idle'), IslandClass.completion);
      expect(classifyIsland(status: 'idle', kind: 'agent'), IslandClass.completion);
      expect(classifyIsland(status: 'idle', kind: 'reminder'), IslandClass.completion);
      expect(classifyIsland(status: 'idle', kind: 'message'), IslandClass.other);
      expect(classifyIsland(status: 'idle', kind: 'info'), IslandClass.other);
    });
  });

  group('shouldShowIsland', () {
    const hidden = IslandScreen.hidden;
    const visibleUnfocused = IslandScreen(workbenchVisible: true);
    const otherSession = IslandScreen(workbenchVisible: true, foregroundSession: 'tab-b');
    const sameSession = IslandScreen(workbenchVisible: true, foregroundSession: 'tab-a');

    test('matches desktop ShouldShow matrix', () {
      const rows = <(IslandClass, bool, bool, bool, bool)>[
        (IslandClass.progress, false, false, false, false),
        (IslandClass.completion, true, false, false, false),
        (IslandClass.other, true, false, false, false),
        (IslandClass.actionable, true, true, true, false),
        (IslandClass.alert, true, true, true, false),
      ];
      for (final row in rows) {
        final (c, whenHidden, whenVisible, whenOther, whenSame) = row;
        expect(shouldShowIsland(classification: c, sessionId: 'tab-a', screen: hidden), whenHidden, reason: '$c hidden');
        expect(shouldShowIsland(classification: c, sessionId: 'tab-a', screen: visibleUnfocused), whenVisible, reason: '$c visible');
        expect(shouldShowIsland(classification: c, sessionId: 'tab-a', screen: otherSession), whenOther, reason: '$c other');
        expect(shouldShowIsland(classification: c, sessionId: 'tab-a', screen: sameSession), whenSame, reason: '$c same');
      }
    });

    test('sessionless actionable/alert still show while workbench visible', () {
      const sc = IslandScreen(workbenchVisible: true, foregroundSession: 'main');
      expect(shouldShowIsland(classification: IslandClass.alert, sessionId: '', screen: sc), isTrue);
      expect(shouldShowIsland(classification: IslandClass.actionable, sessionId: '', screen: sc), isTrue);
      expect(shouldShowIsland(classification: IslandClass.completion, sessionId: '', screen: sc), isFalse);
    });

    test('foreground session without visible workbench is not viewing', () {
      expect(
        shouldShowIsland(
          classification: IslandClass.completion,
          sessionId: 'main',
          screen: const IslandScreen(foregroundSession: 'main'),
        ),
        isTrue,
      );
    });
  });
}
