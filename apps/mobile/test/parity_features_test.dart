import 'dart:convert';
import 'dart:io';
import 'dart:math';

import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:nomi_mobile/core/b64.dart';
import 'package:nomi_mobile/core/client.dart';
import 'package:nomi_mobile/core/models.dart';
import 'package:nomi_mobile/core/outbox.dart';
import 'package:nomi_mobile/core/relay_crypto.dart';
import 'package:nomi_mobile/core/store.dart';
import 'package:nomi_mobile/ui/md/mermaid_diagram.dart';

import 'fake_server.dart';
import 'ui_harness.dart';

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

  test('NomiClient exercises parity RPCs and OutboxQueue flush against fake server', () async {
    final srv = fakeComputer();
    Map<String, dynamic>? lastSend;
    srv.handlers['sessions.send'] = (p) {
      lastSend = p;
      return {'ok': true};
    };
    final dialer = FakeDialer(srv)..directResults['10.0.0.2:47800'] = 'ok';
    final secrets = MemorySecretStore()
      ..values[storageKey] = jsonEncode({
        'v': 1,
        'conn': {
          'host': '10.0.0.2',
          'port': 47800,
          'token': 'tok',
          'tlsPin': pin,
          'deviceId': 'dev1',
          'deviceName': 'Pixel 9',
          'hostname': 'studio-mac',
        },
      });
    final client = NomiClient(
      secrets: secrets,
      cache: MemoryCache(),
      dialer: dialer,
      discover: () async => [],
      random: Random(1),
      deviceName: 'Pixel 9',
    );
    final outbox = OutboxQueue(client: client);
    try {
      await client.start();
      expect(client.phase, Phase.online);

      final renamed = await client.renameSession('c:a', 'Renamed');
      expect(renamed?.title, 'Renamed');
      final pinned = await client.pinSession('c:a', true);
      expect(pinned?.pinned, isTrue);
      final archived = await client.archiveSession('c:a', true);
      expect(archived?.archived, isTrue);
      final deleted = await client.deleteSession('c:a');
      expect(deleted, isTrue);

      final rewind = await client.rewindSession(
        sessionId: 'c:b',
        messageId: 'm1',
        editText: 'updated prompt',
      );
      expect(rewind.resent, isTrue);
      expect(rewind.resentText, 'updated prompt');

      final files = await client.listWorkspaceFiles(sessionId: 'c:b');
      expect(files.entries, isNotEmpty);
      final content = await client.readWorkspaceFile(sessionId: 'c:b', relPath: 'lib/main.dart');
      expect(content.content, contains('void main()'));

      final balances = await client.getGatewayBalances();
      expect(balances.entries.first.providerId, 'openai');
      expect(balances.todayRequests, 7);
      final metrics = await client.getHostMetrics();
      expect(metrics.numCpu, 8);

      final mem = await client.listMemories();
      expect(mem.facts, isNotEmpty);
      final added = await client.upsertMemoryFact(text: 'Use tabs');
      expect(added?.text, 'Use tabs');

      final kb = await client.getKbState();
      expect(kb.docs, 12);
      final hits = await client.searchKb('guide');
      expect(hits.hits.first.text, contains('guide'));

      await outbox.enqueue(
        hostKey: hostId(client.conn!),
        sessionId: 'c:b',
        text: 'queued message',
        fileRefs: ['lib/main.dart'],
        attachments: const [SendTextAttachment(name: 'note.md', mime: 'text/markdown', content: '# hi')],
      );
      await outbox.flush(client);
      expect(outbox.items, isEmpty);
      expect(lastSend?['text'], 'queued message');
      expect(lastSend?['fileRefs'], ['lib/main.dart']);
      expect((lastSend?['attachments'] as List).length, 1);
    } finally {
      outbox.dispose();
      await client.dispose();
    }
  });

  test('StaticLink.parse validates nomi-link://v1 and NomiClient pins TLS fingerprint from relay hello', () async {
    final key = List<int>.generate(32, (i) => i + 1);
    final payload = {
      'v': 1,
      'k': b64urlEncode(key),
      'r': 'wss://relay.example.com',
      'a': 'sec-token',
      'n': 'gpu-server',
    };
    final uri = 'nomi-link://v1#${b64urlEncode(utf8.encode(jsonEncode(payload)))}';
    final parsed = StaticLink.parse(uri);
    expect(parsed, isNotNull);
    expect(parsed!.relayUrl, 'wss://relay.example.com');
    expect(parsed.access, 'sec-token');
    expect(parsed.name, 'gpu-server');
    expect(() => StaticLink.parse('nomi-link://v1#not-json'), throwsFormatException);
    expect(StaticLink.parse('nomi-phone://pair#abc'), isNull);

    final derived = await deriveStaticLinkCreds(key);
    expect(derived.deviceId.startsWith('lnk-'), isTrue);
    expect(derived.deviceToken.startsWith('nomi-dev-'), isTrue);

    final srv = fakeComputer();
    final dialer = FakeDialer(srv);
    final secrets = MemorySecretStore();
    final client = NomiClient(
      secrets: secrets,
      cache: MemoryCache(),
      dialer: dialer,
      discover: () async => [],
      random: Random(2),
      deviceName: 'HarmonyOS',
    );
    try {
      await client.importStaticLink(parsed);
      expect(client.phase, Phase.online);
      expect(client.route, 'relay');
      expect(client.conn?.tlsPin, pin);
      expect(client.pairedHosts.length, 1);
      final saved = HostBook.decode(await secrets.read(storageKey));
      expect(saved.hosts.length, 1);
      expect(saved.current?.tlsPin, pin);
    } finally {
      await client.dispose();
    }
  });

  testWidgets('MyDevicesScreen exposes switch action for other paired hosts', (tester) async {
    final h = await boot(tester);
    final pinB = '2' * 64;
    final serverB = fakeComputer()
      ..handlers['hello'] = (_) => {
            'protocol': 1,
            'reachability': 'lan',
            'tls': {'spkiSha256': pinB},
          };
    h.dialer.directResults['10.0.0.3:47800'] = 'ok';
    h.dialer.servers['10.0.0.3:47800'] = serverB;

    await h.client.pair(
      PairLink(
        host: '10.0.0.3',
        port: 47800,
        secret: 's',
        hostname: 'Linux-B',
        tlsPin: pinB,
      ),
    );
    await settle(tester);
    expect(h.client.conn?.tlsPin, pinB);

    await openSettings(tester);
    await tester.tap(find.byKey(const Key('open-devices')));
    await settle(tester);

    expect(find.byKey(Key('paired-host-$pin')), findsOneWidget);
    expect(find.byKey(Key('switch-host-$pin')), findsOneWidget);
    await tester.tap(find.byKey(Key('switch-host-$pin')));
    await settle(tester);
    expect(h.client.conn?.tlsPin, pin);

    await h.close(tester);
  });
}
