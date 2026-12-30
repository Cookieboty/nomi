import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:nomi_mobile/core/models.dart';
import 'package:nomi_mobile/core/outbox.dart';
import 'package:nomi_mobile/ui/md/mermaid_diagram.dart';

void main() {
  test('SessionSummary preserves pinned and archived flags', () {
    final s = SessionSummary.fromJson({
      'id': 'c:demo',
      'title': 'Pinned Thread',
      'status': 'idle',
      'pinned': true,
      'archived': true,
    });
    expect(s, isNotNull);
    expect(s!.pinned, isTrue);
    expect(s.archived, isTrue);
    final j = s.toJson();
    expect(j['pinned'], isTrue);
    expect(j['archived'], isTrue);
  });

  test('Mermaid parser handles flowchart and sequenceDiagram and falls back safely', () {
    final flow = parseMermaidFlow('flowchart LR\n  A[Start] --> B[End]');
    expect(flow, isNotNull);
    expect(flow!.direction, 'LR');
    expect(flow.edges.length, 1);

    final seq = parseMermaidSequence('sequenceDiagram\n  User->>Host: Hello\n  Host-->>User: OK');
    expect(seq, isNotNull);
    expect(seq!.participants, ['User', 'Host']);
    expect(seq.steps.length, 2);

    expect(canRenderMermaidDiagram('gantt\n  title unsupported'), isFalse);
  });

  test('OutboxQueue persists and removes queued messages', () async {
    final tmp = await Directory.systemTemp.createTemp('nomi-outbox-');
    try {
      final path = '${tmp.path}${Platform.pathSeparator}outbox.json';
      final q = OutboxQueue(path: path);
      final item = await q.enqueue(
        hostKey: 'host1',
        sessionId: 'c:1',
        text: 'hello offline',
        fileRefs: ['lib/main.dart'],
      );
      expect(q.forSession('c:1', hostKey: 'host1').length, 1);

      final reloaded = OutboxQueue(path: path);
      await reloaded.load();
      expect(reloaded.items.length, 1);
      expect(reloaded.items.first.text, 'hello offline');
      expect(reloaded.items.first.fileRefs, ['lib/main.dart']);

      await reloaded.remove(item.id);
      expect(reloaded.items, isEmpty);
    } finally {
      await tmp.delete(recursive: true);
    }
  });
}
