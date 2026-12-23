import 'dart:async';
import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:nomi_mobile/core/errors.dart';
import 'package:nomi_mobile/core/models.dart';
import 'package:nomi_mobile/ui/bot_approval_card.dart';
import 'package:nomi_mobile/ui/bot_detail_sheet.dart';
import 'package:nomi_mobile/ui/strings.dart';
import 'package:nomi_mobile/ui/widgets.dart';

import 'fake_server.dart';
import 'ui_harness.dart';

FakeServer _botServer({
  bool withRouting = false,
  bool withBlackboards = true,
  bool emptyBots = false,
  Map<String, Object?>? runtime,
  List<Map<String, Object?>>? initialInbox,
}) {
  final srv = fakeComputer();
  srv.handlers['hello'] = (_) => {
    'protocol': 1,
    'reachability': 'lan',
    'tls': {'spkiSha256': pin},
    'methods': {
      'hello': {'status': 'ready'},
      'sessions.list': {'status': 'ready'},
      'bots.list': {'status': 'ready'},
      'bots.timeline': {'status': 'ready'},
      'bots.chat': {'status': 'ready'},
      'bots.trigger': {'status': 'ready'},
      'bots.cancelRun': {'status': 'ready'},
      'bots.runDetail': {'status': 'ready'},
      'bots.inboxList': {'status': 'ready'},
      'bots.resolveInbox': {'status': 'ready'},
      'bots.setEnabled': {'status': 'ready'},
      'bots.draftFromChat': {'status': 'ready'},
      'bots.createSimple': {'status': 'ready'},
      'bots.replayStep': {'status': 'ready'},
      'bots.dlqList': {'status': 'ready'},
      'bots.replayDlq': {'status': 'ready'},
      'bots.dismissDlq': {'status': 'ready'},
      'bots.ledgerList': {'status': 'ready'},
      'bots.example': {'status': 'ready'},
      if (withBlackboards) ...{
        'blackboards.list': {'status': 'ready'},
        'blackboards.entries': {'status': 'ready'},
        'blackboards.releaseLease': {'status': 'ready'},
      },
    },
  };

  final bots = <Map<String, Object?>>[
    if (!emptyBots)
      {
        'id': 'b1',
        'name': 'GitHub 协作助手',
        'description': '自动分拣 Issue 与起草回复',
        'icon': 'nomi:1',
        'enabled': true,
        'scheduleMode': 'serial',
        'routing': withRouting,
        'runtime': ?runtime,
        'triggers': [
          {'kind': 'github', 'enabled': true, 'summary': 'nomi-ai'},
        ],
        'workflows': withRouting
            ? [
                {'id': 'wf_fix', 'name': '代码修复', 'description': '分析并修复 Issue'},
              ]
            : const <Object>[],
        'pendingInboxCount': 1,
        'openDlqCount': 1,
        'runningCount': 0,
        'lastPreview': '等待审批：在 #128 发表评论',
        'updatedAt': DateTime.now().millisecondsSinceEpoch,
      },
  ];

  final inbox =
      initialInbox ??
      <Map<String, Object?>>[
        if (!emptyBots)
          {
            'id': 'in1',
            'botId': 'b1',
            'botName': 'GitHub 协作助手',
            'runId': 'r1',
            'nodeId': 'n_comment',
            'title': 'GitHub 评论审批',
            'targetAction': 'github.comment',
            'status': 'pending',
            'triggerKind': 'github',
            'summary': '拟在 Issue #128 发表回复',
            'tainted': true,
            'impactDiff': {
              'action': 'github.comment',
              'params': {'repo': 'nomi-ai', 'body': '已定位连接池超时原因'},
            },
            'allowedActions': [
              'approve',
              'edit_payload',
              'reject_with_feedback',
              'abort',
            ],
            'createdAt': DateTime.now().millisecondsSinceEpoch,
          },
      ];

  final dlq = <Map<String, Object?>>[
    if (!emptyBots)
      {
        'id': 'dlq1',
        'botId': 'b1',
        'botName': 'GitHub 协作助手',
        'runId': 'r_fail',
        'failedNodeId': 'n_llm',
        'errorMessage': 'rate limit exceeded',
        'triggerKind': 'github',
        'retryCount': 2,
        'status': 'open',
        'triggerPayload': '{"issue":128}',
        'createdAt': DateTime.now().millisecondsSinceEpoch,
      },
  ];

  final ledger = <Map<String, Object?>>[
    {
      'botId': 'b1',
      'entityKey': 'issue-128',
      'status': 'triaged',
      'title': '连接池超时排查',
      'data': {'severity': 'high'},
      'version': 2,
      'updatedAt': DateTime.now().millisecondsSinceEpoch,
    },
  ];

  final leases = <Map<String, Object?>>[
    {
      'boardId': 'bb1',
      'key': 'triage/issue-128',
      'botId': 'b1',
      'runId': 'r1',
      'expiresAt': DateTime.now().millisecondsSinceEpoch + 60000,
    },
  ];

  srv.handlers['bots.list'] = (_) => {
    'bots': bots,
    'pendingInboxCount': inbox.length,
    'openDlqCount': dlq.length,
  };
  srv.handlers['bots.inboxList'] = (p) {
    final bid = '${p['botId'] ?? ''}';
    return {
      'items': bid.isEmpty
          ? inbox
          : inbox.where((e) => e['botId'] == bid).toList(),
    };
  };
  srv.handlers['bots.timeline'] = (p) {
    final bid = '${p['botId'] ?? ''}';
    final bot = bots.firstWhere(
      (b) => b['id'] == bid,
      orElse: () => bots.first,
    );
    return {
      'bot': bot,
      'routing': bot['routing'] == true,
      'dialogue': [
        if (withRouting)
          {
            'id': 'd1',
            'message': '帮我修一下 #128',
            'reply': '这个问题可以先运行代码修复任务流。',
            'workflowId': 'wf_fix',
            'createdAt': DateTime.now().millisecondsSinceEpoch - 5000,
          },
      ],
      'runs': [
        {
          'id': 'r1',
          'botId': bid,
          'status': 'completed',
          'triggerKind': 'schedule',
          'replyText': '今日新增 2 条 Issue。',
          'stepCount': 2,
          'durationMs': 1200,
          'totalTokens': 420,
          'startedAt': DateTime.now().millisecondsSinceEpoch - 10000,
        },
      ],
      'inbox': inbox.where((e) => e['botId'] == bid).toList(),
    };
  };
  srv.handlers['bots.runDetail'] = (p) => {
    'run': {
      'id': '${p['runId'] ?? 'r1'}',
      'botId': 'b1',
      'status': 'completed',
      'triggerKind': 'schedule',
      'stepCount': 2,
      'durationMs': 1200,
      'totalTokens': 420,
      'startedAt': DateTime.now().millisecondsSinceEpoch - 10000,
    },
    'checkpoints': [
      {
        'runId': '${p['runId'] ?? 'r1'}',
        'nodeId': 'n_trigger',
        'nodeType': 'trigger',
        'nodeLabel': '定时触发',
        'attempt': 1,
        'status': 'completed',
        'durationMs': 10,
        'tokensUsed': 0,
        'startedAt': DateTime.now().millisecondsSinceEpoch - 10000,
      },
      {
        'runId': '${p['runId'] ?? 'r1'}',
        'nodeId': 'n_llm',
        'nodeType': 'llm',
        'nodeLabel': '汇总分析',
        'attempt': 1,
        'status': 'completed',
        'input': '{"issues": 2}',
        'output': '{"summary": "ok"}',
        'durationMs': 1190,
        'tokensUsed': 420,
        'startedAt': DateTime.now().millisecondsSinceEpoch - 9900,
      },
    ],
  };
  srv.handlers['bots.resolveInbox'] = (p) {
    final id = '${p['id'] ?? ''}';
    inbox.removeWhere((e) => e['id'] == id);
    return {
      'item': {'id': id, 'botId': 'b1', 'runId': 'r1', 'status': 'approved'},
    };
  };
  srv.handlers['bots.setEnabled'] = (p) {
    final bid = '${p['botId'] ?? ''}';
    final en = p['enabled'] == true;
    for (final b in bots) {
      if (b['id'] == bid) b['enabled'] = en;
    }
    return {'enabled': en};
  };
  srv.handlers['bots.chat'] = (p) => {
    'turn': {
      'id': 'd_new',
      'message': '${p['message'] ?? ''}',
      'reply': '已收到：${p['message'] ?? ''}',
      'createdAt': DateTime.now().millisecondsSinceEpoch,
    },
  };
  srv.handlers['bots.trigger'] = (p) => {
    'run': {
      'id': 'r_new',
      'botId': '${p['botId'] ?? 'b1'}',
      'status': 'queued',
      'triggerKind': 'manual',
      'triggerText': '${p['message'] ?? ''}',
      'startedAt': DateTime.now().millisecondsSinceEpoch,
    },
  };
  srv.handlers['bots.replayStep'] = (p) => {
    'run': {
      'id': 'r_replay',
      'botId': 'b1',
      'status': 'queued',
      'triggerKind': 'manual',
      'startedAt': DateTime.now().millisecondsSinceEpoch,
    },
  };
  srv.handlers['bots.dlqList'] = (_) => {'items': dlq};
  srv.handlers['bots.replayDlq'] = (p) {
    dlq.removeWhere((d) => d['id'] == p['id']);
    return {
      'run': {
        'id': 'r_dlq',
        'botId': 'b1',
        'status': 'queued',
        'triggerKind': 'manual',
        'startedAt': DateTime.now().millisecondsSinceEpoch,
      },
    };
  };
  srv.handlers['bots.dismissDlq'] = (p) {
    dlq.removeWhere((d) => d['id'] == p['id']);
    return {'dismissed': true};
  };
  srv.handlers['bots.ledgerList'] = (p) {
    final q = '${p['query'] ?? ''}'.toLowerCase();
    return {
      'records': q.isEmpty
          ? ledger
          : ledger
                .where((r) => '${r['title']}'.toLowerCase().contains(q))
                .toList(),
    };
  };
  srv.handlers['bots.example'] = (_) => {
    'input': '今天待办很多',
    'result': '1. 优先处理核心任务',
  };
  srv.handlers['sessions.modelCatalog'] = (_) => {'models': const <Object>[]};
  srv.handlers['bots.draftFromChat'] = (p) {
    final msgs = p['messages'] as List;
    if (msgs.length == 1) {
      return {'reply': '你想主要用它整理什么类型的信息？', 'ready': false};
    }
    return {
      'reply': '已生成轻量级 Bot 草案，请确认后创建：',
      'ready': true,
      'draft': {
        'name': '周报小助手',
        'description': '整理每周工作要点',
        'systemPrompt': '将工作记录整理为三条进展与下周计划',
        'icon': 'nomi:2',
        'starterPrompts': ['整理本周进展'],
        'needsDesktopNote': '如需每周五定时自动发送，可在电脑端补充定时触发器。',
      },
    };
  };
  srv.handlers['bots.createSimple'] = (p) {
    final created = {
      'id': 'b_simple',
      'name': '${p['name'] ?? ''}',
      'description': '${p['description'] ?? ''}',
      'icon': '${p['icon'] ?? 'nomi:0'}',
      'enabled': true,
      'scheduleMode': 'serial',
      'routing': false,
      'triggers': [
        {'kind': 'manual', 'enabled': true, 'summary': 'manual'},
      ],
      'workflows': const <Object>[],
      'pendingInboxCount': 0,
      'openDlqCount': 0,
      'runningCount': 0,
      'updatedAt': DateTime.now().millisecondsSinceEpoch,
    };
    bots.insert(0, created);
    return {'bot': created};
  };
  srv.handlers['blackboards.list'] = (_) => {
    'boards': [
      {
        'id': 'bb1',
        'name': 'intel-board',
        'scope': 'global',
        'entryCount': 1,
        'leaseCount': leases.length,
        'updatedAt': DateTime.now().millisecondsSinceEpoch,
      },
    ],
  };
  srv.handlers['blackboards.entries'] = (_) => {
    'board': {
      'id': 'bb1',
      'name': 'intel-board',
      'scope': 'global',
      'entryCount': 1,
      'leaseCount': leases.length,
    },
    'entries': [
      {
        'boardId': 'bb1',
        'key': 'triage/issue-128',
        'kind': 'finding',
        'value': '{"status":"ready"}',
        'version': 1,
        'authorType': 'bot',
        'authorId': 'b1',
        'hopCount': 1,
      },
    ],
    'leases': leases,
  };
  srv.handlers['blackboards.releaseLease'] = (p) {
    leases.removeWhere((l) => l['key'] == p['key']);
    return {'released': true};
  };
  return srv;
}

Map<String, Object?> _approval(
  String id, {
  bool clipped = false,
  String summary = '',
  Map<String, Object?>? diff,
}) => {
  'id': id,
  'botId': 'b1',
  'runId': 'r1',
  'nodeId': 'node-$id',
  'title': 'Approval $id',
  'targetAction': 'github.comment',
  'status': 'pending',
  'summary': summary,
  'impactDiff': diff ?? {'body': 'comment $id'},
  'impactDiffClipped': clipped,
  'allowedActions': ['approve', 'edit_payload', 'reject_with_feedback'],
  'createdAt': 1730000000000,
};

Future<void> _openTestBot(WidgetTester t) async {
  await t.tap(find.byKey(const Key('tab-bots')));
  await settle(t);
  await t.tap(find.byKey(const Key('bot-card-b1')));
  await settle(t);
}

void main() {
  for (final language in ['zh', 'en']) {
    testWidgets(
      'live botFailure opens the Bot and locates its DLQ ($language)',
      (t) async {
        final h = await boot(t, server: _botServer(), language: language);
        await h.prefs.setTaskReminders(true);
        h.server.push('session.reminder', {
          'kind': 'botFailure',
          'botId': 'b1',
          'itemId': 'dlq1',
        });
        await settle(t);
        final s = S.forLocale(Locale(language));
        expect(find.text(s.liveBotFailureAlert), findsOneWidget);
        await t.tap(find.byKey(const Key('live-reminder-view')));
        await t.pumpAndSettle();
        expect(find.byKey(const Key('bot-dlq-screen')), findsOneWidget);
        expect(
          t.widget<BotDlqScreen>(find.byType(BotDlqScreen)).initialItemId,
          'dlq1',
        );
        expect(
          t.widget<AppCard>(find.byKey(const Key('bot-dlq-dlq1'))).borderColor,
          isNotNull,
        );
        await t.tap(find.byKey(const Key('page-back')));
        await settle(t);
        expect(find.byKey(const Key('bot-chat-screen-b1')), findsOneWidget);
        await h.close(t);
      },
    );
  }

  testWidgets(
    'live Bot reminders locate approvals and tolerate missing failure items',
    (t) async {
      final h = await boot(
        t,
        server: _botServer(initialInbox: [_approval('in1'), _approval('in2')]),
      );
      await h.prefs.setTaskReminders(true);
      h.server.push('session.reminder', {
        'kind': 'approval',
        'botId': 'b1',
        'itemId': 'in2',
      });
      await settle(t);
      expect(
        find.text(S.forLocale(const Locale('zh')).liveApprovalAlert),
        findsOneWidget,
      );
      await t.tap(find.byKey(const Key('live-reminder-view')));
      await t.pumpAndSettle();
      expect(find.byKey(const Key('bot-approval-card-in2')), findsOneWidget);
      h.server.push('session.reminder', {
        'kind': 'botFailure',
        'botId': 'b1',
        'itemId': 'missing',
        'sessionId': 'c:b',
      });
      await settle(t);
      await t.tap(find.byKey(const Key('live-reminder-view')));
      await t.pumpAndSettle();
      expect(find.byKey(const Key('bot-chat-screen-b1')), findsOneWidget);
      expect(find.byKey(const Key('bot-dlq-screen')), findsNothing);
      expect(find.byKey(const Key('session-screen-c:b')), findsNothing);
      expect(t.takeException(), isNull);
      await h.close(t);
    },
  );

  testWidgets('notification Bot route preserves its approval item', (t) async {
    final h = await boot(
      t,
      server: _botServer(initialInbox: [_approval('in1'), _approval('in2')]),
    );
    final route = Uri(
      scheme: 'bot',
      path: 'b1',
      queryParameters: {'kind': 'approval', 'itemId': 'in2'},
    );
    h.links.add(
      Uri(
        scheme: 'nomi-phone',
        host: 'session',
        queryParameters: {'sessionId': route.toString()},
      ),
    );
    await settle(t);
    expect(find.byKey(const Key('bot-chat-screen-b1')), findsOneWidget);
    expect(find.byKey(const Key('bot-approval-card-in2')), findsOneWidget);
    await h.close(t);
  });

  for (final scenario in [
    (
      name: 'notification selects approval B arriving after cached approval A',
      cachedIds: ['a'],
      liveIds: ['a', 'b'],
      cachedSelection: 'a',
      refreshedSelection: 'b',
      manualNext: false,
    ),
    (
      name: 'notification selects approval B already in the cached timeline',
      cachedIds: ['a', 'b'],
      liveIds: ['b', 'a'],
      cachedSelection: 'b',
      refreshedSelection: 'b',
      manualNext: false,
    ),
    (
      name: 'manual approval navigation cancels pending notification selection',
      cachedIds: ['a', 'c'],
      liveIds: ['a', 'b', 'c'],
      cachedSelection: 'a',
      refreshedSelection: 'c',
      manualNext: true,
    ),
    (
      name: 'missing notification approval keeps the cached fallback after refresh',
      cachedIds: ['a'],
      liveIds: ['c', 'a'],
      cachedSelection: 'a',
      refreshedSelection: 'a',
      manualNext: false,
    ),
  ]) {
    testWidgets(scenario.name, (t) async {
      final srv = _botServer(
        initialInbox: scenario.liveIds.map(_approval).toList(),
      );
      final timeline = await srv.handlers['bots.timeline']!({'botId': 'b1'});
      final refresh = Completer<Object?>();
      srv.handlers['bots.timeline'] = (_) => refresh.future;
      final h = await boot(t, server: srv);
      final cached = BotTimeline.fromJson({
        ...timeline as Map<String, Object?>,
        'inbox': scenario.cachedIds.map(_approval).toList(),
      })!;
      await h.client.cache.saveBotTimeline('b1', cached);
      final route = Uri(
        scheme: 'bot',
        path: 'b1',
        queryParameters: {'kind': 'approval', 'itemId': 'b'},
      );
      h.links.add(
        Uri(
          scheme: 'nomi-phone',
          host: 'session',
          queryParameters: {'sessionId': route.toString()},
        ),
      );
      await settle(t);
      expect(
        find.byKey(Key('bot-approval-card-${scenario.cachedSelection}')),
        findsOneWidget,
      );
      if (scenario.manualNext) {
        await t.tap(find.byKey(const Key('bot-approval-next')));
        await settle(t);
        expect(find.byKey(const Key('bot-approval-card-c')), findsOneWidget);
      }
      refresh.complete(timeline);
      await settle(t);
      expect(
        find.byKey(Key('bot-approval-card-${scenario.refreshedSelection}')),
        findsOneWidget,
      );
      expect(t.takeException(), isNull);
      await h.close(t);
    });
  }

  for (final kind in ['nomi', 'cli']) {
    testWidgets('Bot details show read-only runtime fields ($kind)', (t) async {
      final runtime = {
        'kind': kind,
        'modelRef': 'provider/model',
        'model': 'model-1',
        'cli': 'codex',
        'source': 'thirdParty',
        'accountId': 'account-1',
        'reasoningEffort': 'high',
      };
      final h = await boot(t, server: _botServer(runtime: runtime));
      await _openTestBot(t);
      await t.tap(find.byKey(const Key('bot-chat-info')));
      await settle(t);
      expect(find.byKey(const Key('bot-detail-runtime')), findsOneWidget);
      for (final text in [
        'provider/model',
        'model-1',
        'codex',
        '第三方',
        'account-1',
        'high',
      ]) {
        expect(find.text(text), findsOneWidget);
      }
      expect(find.text(kind == 'nomi' ? 'Nomi' : 'CLI'), findsWidgets);
      await h.close(t);
    });
  }

  testWidgets('Bot details omit missing runtime and empty optional rows', (
    t,
  ) async {
    final h = await boot(t, server: _botServer());
    await _openTestBot(t);
    await t.tap(find.byKey(const Key('bot-chat-info')));
    await settle(t);
    expect(find.byKey(const Key('bot-detail-runtime')), findsNothing);
    await h.close(t);
    final minimal = await boot(
      t,
      server: _botServer(runtime: {'kind': 'nomi'}),
    );
    await _openTestBot(t);
    await t.tap(find.byKey(const Key('bot-chat-info')));
    await settle(t);
    expect(find.byKey(const Key('bot-detail-runtime')), findsOneWidget);
    expect(find.text('账号 ID'), findsNothing);
    expect(find.text('模型引用'), findsNothing);
    await minimal.close(t);
  });

  testWidgets(
    'approval selection survives reorder and falls back after removal or resolution',
    (t) async {
      final a = _approval('a');
      final b = _approval('b');
      final c = _approval('c');
      final items = [a, b, c];
      final h = await boot(t, server: _botServer(initialInbox: items));
      await _openTestBot(t);
      final s = S.forLocale(const Locale('zh'));
      expect(find.text(s.botsParallelApprovals(3)), findsOneWidget);
      await t.tap(find.byKey(const Key('bot-approval-next')));
      await settle(t);
      expect(find.byKey(const Key('bot-approval-card-b')), findsOneWidget);
      items
        ..clear()
        ..addAll([c, a, b]);
      h.server.push('bots.inboxChanged', {'botId': 'b1'});
      await settle(t);
      expect(find.byKey(const Key('bot-approval-card-b')), findsOneWidget);
      expect(find.text('3/3'), findsOneWidget);
      items.remove(b);
      h.server.push('bots.inboxChanged', {'botId': 'b1'});
      await settle(t);
      expect(find.byKey(const Key('bot-approval-card-a')), findsOneWidget);
      expect(find.text(s.botsParallelApprovals(2)), findsOneWidget);
      await t.ensureVisible(find.byKey(const Key('bot-approval-approve')));
      await t.tap(find.byKey(const Key('bot-approval-approve')));
      await settle(t);
      expect(find.byKey(const Key('bot-approval-card-c')), findsOneWidget);
      expect(find.text(s.botsParallelApprovals(2)), findsNothing);
      await t.ensureVisible(find.byKey(const Key('bot-approval-approve')));
      await t.tap(find.byKey(const Key('bot-approval-approve')));
      await settle(t);
      expect(find.byType(BotApprovalCard), findsNothing);
      expect(t.takeException(), isNull);
      await h.close(t);
    },
  );

  testWidgets(
    'clipped approval disables editing and exposes complete read-only scrollable details',
    (t) async {
      final summary = '完整的长摘要，包含所有需要审阅的内容。\n' * 50;
      final diff = {
        'body': '完整参数内容\n' * 80,
        'nested': {'flag': true},
      };
      final srv = _botServer(
        initialInbox: [
          _approval('in1', clipped: true, summary: summary, diff: diff),
        ],
      );
      final submitted = <Map<String, dynamic>>[];
      final resolve = srv.handlers['bots.resolveInbox']!;
      srv.handlers['bots.resolveInbox'] = (params) {
        submitted.add(Map.of(params));
        return resolve(params);
      };
      final h = await boot(t, server: srv);
      await _openTestBot(t);
      expect(
        t
            .widget<TextButton>(
              find.byKey(const Key('bot-approval-edit-params')),
            )
            .onPressed,
        isNull,
      );
      final s = S.forLocale(const Locale('zh'));
      expect(find.text(s.botsClippedParamsNotice), findsOneWidget);
      await t.ensureVisible(find.byKey(const Key('bot-approval-view-all')));
      await t.tap(find.byKey(const Key('bot-approval-view-all')));
      await settle(t);
      expect(
        find.byKey(const Key('bot-approval-details-sheet')),
        findsOneWidget,
      );
      expect(
        find.byWidgetPredicate((w) => w is SelectableText && w.data == summary),
        findsOneWidget,
      );
      final json = const JsonEncoder.withIndent('  ').convert(diff);
      final fullDiff = find.byWidgetPredicate(
        (w) => w is SelectableText && w.data == json,
      );
      expect(fullDiff, findsOneWidget);
      await t.ensureVisible(fullDiff);
      await settle(t, 2);
      expect(find.text('github.comment'), findsOneWidget);
      expect(find.text('node-in1'), findsOneWidget);
      expect(
        find.text('approve · edit_payload · reject_with_feedback'),
        findsOneWidget,
      );
      expect(submitted, isEmpty);
      await t.tap(find.byKey(const Key('bot-approval-details-close')));
      await settle(t);
      await t.ensureVisible(find.byKey(const Key('bot-approval-approve')));
      await t.tap(find.byKey(const Key('bot-approval-approve')));
      await settle(t);
      expect(submitted.single['action'], 'approve');
      expect(submitted.single.containsKey('payload'), isFalse);
      expect(t.takeException(), isNull);
      await h.close(t);
    },
  );

  testWidgets(
    'editing cannot retain a payload when the refreshed approval becomes clipped',
    (t) async {
      final item = _approval('in1');
      final srv = _botServer(initialInbox: [item]);
      final submitted = <Map<String, dynamic>>[];
      final resolve = srv.handlers['bots.resolveInbox']!;
      srv.handlers['bots.resolveInbox'] = (params) {
        submitted.add(Map.of(params));
        return resolve(params);
      };
      final h = await boot(t, server: srv);
      await _openTestBot(t);
      await t.tap(find.byKey(const Key('bot-approval-edit-params')));
      await settle(t);
      await t.enterText(
        find.byKey(const Key('bot-param-field-body')),
        'edited before clipping',
      );
      item['impactDiffClipped'] = true;
      h.server.push('bots.inboxChanged', {'botId': 'b1'});
      await settle(t);
      await t.tap(find.byKey(const Key('bot-params-apply')));
      await settle(t);
      expect(
        t
            .widget<TextButton>(
              find.byKey(const Key('bot-approval-edit-params')),
            )
            .onPressed,
        isNull,
      );
      await t.ensureVisible(find.byKey(const Key('bot-approval-approve')));
      await t.tap(find.byKey(const Key('bot-approval-approve')));
      await settle(t);
      expect(submitted.single['action'], 'approve');
      expect(submitted.single.containsKey('payload'), isFalse);
      await h.close(t);
    },
  );

  testWidgets('single-item inbox cards carry stable item keys', (t) async {
    final h = await boot(
      t,
      server: _botServer(initialInbox: [_approval('in1'), _approval('in2')]),
    );
    await t.tap(find.byKey(const Key('tab-bots')));
    await settle(t);
    await t.tap(find.byKey(const Key('bots-inbox-btn')));
    await settle(t);
    final cards = t
        .widgetList<BotApprovalCard>(find.byType(BotApprovalCard))
        .toList();
    expect(cards.map((card) => card.key), [
      const ValueKey('in1'),
      const ValueKey('in2'),
    ]);
    expect(cards.every((card) => card.items.length == 1), isTrue);
    await h.close(t);
  });

  testWidgets('other approval failures retain the original snackbar and item', (
    t,
  ) async {
    final srv = _botServer(initialInbox: [_approval('in1')]);
    srv.handlers['bots.resolveInbox'] = (_) =>
        throw RpcError('FORBIDDEN', 'approval is forbidden');
    final h = await boot(t, server: srv);
    await _openTestBot(t);
    final before = srv.calls
        .where((method) => method == 'bots.timeline')
        .length;
    await t.ensureVisible(find.byKey(const Key('bot-approval-approve')));
    await t.tap(find.byKey(const Key('bot-approval-approve')));
    await settle(t);
    expect(find.textContaining('approval is forbidden'), findsOneWidget);
    expect(find.byKey(const Key('bot-approval-card-in1')), findsOneWidget);
    expect(
      srv.calls.where((method) => method == 'bots.timeline'),
      hasLength(before),
    );
    await h.close(t);
  });

  for (final error in [
    RpcError('NOT_FOUND'),
    RpcError('BAD_INPUT', 'approval is already resolved'),
  ]) {
    testWidgets(
      'stale approval prompts and refreshes remaining items (${error.code})',
      (t) async {
        final items = [_approval('in1'), _approval('in2')];
        final srv = _botServer(initialInbox: items);
        srv.handlers['bots.resolveInbox'] = (params) {
          items.removeWhere((item) => item['id'] == params['id']);
          throw error;
        };
        final h = await boot(t, server: srv);
        await _openTestBot(t);
        await t.ensureVisible(find.byKey(const Key('bot-approval-approve')));
        await t.tap(find.byKey(const Key('bot-approval-approve')));
        await settle(t);
        expect(
          find.text(S.forLocale(const Locale('zh')).botsApprovalUnavailable),
          findsOneWidget,
        );
        expect(find.byKey(const Key('bot-approval-card-in2')), findsOneWidget);
        expect(find.byKey(const Key('bot-approval-card-in1')), findsNothing);
        await h.close(t);
      },
    );
  }

  testWidgets('旧版桌面保持 3 栏，新版桌面展示 4 栏并带 Bots 入口', (t) async {
    final legacySrv = fakeComputer();
    final h1 = await boot(t, server: legacySrv);
    expect(find.byKey(const Key('tab-bots')), findsNothing);
    await h1.close(t);

    final botSrv = _botServer();
    final h2 = await boot(t, server: botSrv);
    expect(find.byKey(const Key('tab-bots')), findsOneWidget);
    await h2.close(t);
  });

  testWidgets('P0 纯对话生成轻量级 Bot 完整链路', (t) async {
    final srv = _botServer(emptyBots: true);
    final h = await boot(t, server: srv);

    await t.tap(find.byKey(const Key('tab-bots')));
    await settle(t);
    await t.tap(find.byKey(const Key('bots-empty-create-btn')));
    await settle(t);
    expect(find.byKey(const Key('bot-quick-create-screen')), findsOneWidget);

    // 第一轮追问
    await t.enterText(find.byKey(const Key('bot-create-input')), '帮我做个总结助手');
    await settle(t, 2);
    await t.tap(find.byKey(const Key('bot-create-send')));
    await settle(t);
    expect(find.textContaining('什么类型的信息'), findsOneWidget);

    // 第二轮产出草案预览卡与桌面提示
    await t.enterText(find.byKey(const Key('bot-create-input')), '每周五整理研发周报');
    await settle(t, 2);
    await t.tap(find.byKey(const Key('bot-create-send')));
    await settle(t);
    expect(find.byKey(const Key('bot-draft-preview-card')), findsOneWidget);
    expect(find.textContaining('电脑端补充定时触发器'), findsOneWidget);

    await t.ensureVisible(find.byKey(const Key('bot-draft-name-input')));
    await settle(t, 2);
    await t.enterText(find.byKey(const Key('bot-draft-name-input')), '研发周报助手');
    await settle(t, 2);
    await t.ensureVisible(find.byKey(const Key('bot-draft-create-submit')));
    await settle(t, 2);
    await t.tap(find.byKey(const Key('bot-draft-create-submit')));
    await settle(t);

    expect(srv.calls.contains('bots.createSimple'), isTrue);
    expect(find.byKey(const Key('bot-chat-screen-b_simple')), findsOneWidget);
    await h.close(t);
  });

  testWidgets('Bot 对话路由、钉底污点审批改参与 X-Ray 步骤重放', (t) async {
    final srv = _botServer(withRouting: true);
    final h = await boot(t, server: srv);

    await t.tap(find.byKey(const Key('tab-bots')));
    await settle(t);
    expect(find.byKey(const Key('bots-pinned-inbox-in1')), findsOneWidget);

    await t.tap(find.byKey(const Key('bot-card-b1')));
    await settle(t);
    expect(find.byKey(const Key('bot-chat-screen-b1')), findsOneWidget);
    expect(find.byKey(const Key('bot-route-mode-chip')), findsOneWidget);
    expect(find.byKey(const Key('bot-suggest-run-wf_fix')), findsOneWidget);

    // 钉底审批卡显示污点警告，支持改参后按修改批准
    expect(find.byKey(const Key('bot-approval-card-in1')), findsOneWidget);
    await t.tap(find.byKey(const Key('bot-approval-edit-params')));
    await settle(t);
    await t.enterText(
      find.byKey(const Key('bot-param-field-body')),
      '移动端修订后的评论',
    );
    await settle(t, 2);
    await t.tap(find.byKey(const Key('bot-params-apply')));
    await settle(t);
    await t.tap(find.byKey(const Key('bot-approval-approve')));
    await settle(t);
    expect(srv.calls.contains('bots.resolveInbox'), isTrue);

    // 打开 X-Ray 竖屏时间线并从步骤重放
    await t.tap(find.byKey(const Key('bot-run-detail-r1')));
    await settle(t);
    expect(find.byKey(const Key('bot-run-timeline-sheet')), findsOneWidget);
    await t.tap(find.byKey(const Key('bot-cp-n_llm')));
    await settle(t);
    await t.ensureVisible(find.byKey(const Key('bot-cp-replay-n_llm')));
    await settle(t, 2);
    await t.tap(find.byKey(const Key('bot-cp-replay-n_llm')));
    await settle(t);
    await t.tap(find.byKey(const Key('confirm-action')));
    await settle(t);
    expect(srv.calls.contains('bots.replayStep'), isTrue);

    await h.close(t);
  });

  testWidgets('Bot 详情抽屉、DLQ 重放、账本搜索与共享黑板释放租约', (t) async {
    final srv = _botServer(withBlackboards: true);
    final h = await boot(t, server: srv);

    await t.tap(find.byKey(const Key('tab-bots')));
    await settle(t);

    // 共享黑板释放租约
    await t.tap(find.byKey(const Key('bots-blackboards-btn')));
    await settle(t);
    expect(find.byKey(const Key('blackboards-screen')), findsOneWidget);
    await t.tap(find.byKey(const Key('bb-release-triage/issue-128')));
    await settle(t);
    await t.tap(find.byKey(const Key('confirm-action')));
    await settle(t);
    expect(srv.calls.contains('blackboards.releaseLease'), isTrue);
    await t.tap(find.byKey(const Key('page-back')));
    await settle(t);

    // 进入 Bot 详情 -> DLQ -> 账本
    await t.tap(find.byKey(const Key('bot-card-b1')));
    await settle(t);
    await t.tap(find.byKey(const Key('bot-chat-info')));
    await settle(t);
    expect(find.byKey(const Key('bot-detail-sheet')), findsOneWidget);
    await t.tap(find.byKey(const Key('bot-detail-dlq')));
    await settle(t);
    expect(find.byKey(const Key('bot-dlq-screen')), findsOneWidget);
    await t.tap(find.byKey(const Key('bot-dlq-replay-dlq1')));
    await settle(t);
    expect(srv.calls.contains('bots.replayDlq'), isTrue);
    await t.tap(find.byKey(const Key('page-back')));
    await settle(t);

    await t.tap(find.byKey(const Key('bot-chat-info')));
    await settle(t);
    await t.tap(find.byKey(const Key('bot-detail-ledger')));
    await settle(t);
    expect(find.byKey(const Key('bot-ledger-screen')), findsOneWidget);
    expect(find.text('连接池超时排查'), findsOneWidget);

    await h.close(t);
  });

  testWidgets('支持 nomi-phone://bot/<id> 与 bot-inbox 深链接直达', (t) async {
    final srv = _botServer();
    final h = await boot(
      t,
      server: srv,
      initialLink: Uri.parse('nomi-phone://bot/b1'),
    );
    await settle(t);
    expect(find.byKey(const Key('bot-chat-screen-b1')), findsOneWidget);

    h.links.add(Uri.parse('nomi-phone://bot-inbox'));
    await settle(t);
    expect(find.byKey(const Key('bot-inbox-screen')), findsOneWidget);
    await h.close(t);
  });
}
