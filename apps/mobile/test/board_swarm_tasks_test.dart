import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';

import 'ui_harness.dart';

void main() {
  testWidgets('工作台 Agents 看板支持策略切换、暂停恢复与蜂群拓扑展示', (t) async {
    final srv = fakeComputer();
    var autoPause = false;
    var policyMode = 'balanced';
    var agentColumn = 'running';
    final fleetControlCalls = <Map<String, dynamic>>[];

    Map<String, Object?> fleetPayload() => {
          'agents': [
            {
              'id': 'a1',
              'kind': 'cli',
              'backend': 'codex',
              'title': '前端联调 Agent',
              'column': agentColumn,
              'sessionId': 'c:a',
              'folder': 'nomi-ai',
              'pausable': agentColumn == 'running',
              'summary': '正在执行 UI 对齐',
            },
            {
              'id': 'a2',
              'kind': 'nomi',
              'backend': 'api',
              'title': '已完成总结 Agent',
              'column': 'done',
              'sessionId': 'c:b',
              'summary': '处理完毕',
            },
          ],
          'system': {
            'totalMemBytes': 16 * 1024 * 1024 * 1024,
            'cores': 8,
            'cpuPercent': 18.0,
            'pressure': 'normal',
            'availablePercent': 62.0,
          },
          'autoPause': autoPause,
          'policy': {'mode': policyMode, 'maxParallel': policyMode == 'saver' ? 5 : 10},
          'policyOptions': [
            {'mode': 'saver', 'maxParallel': 5},
            {'mode': 'balanced', 'maxParallel': 10},
            {'mode': 'max', 'maxParallel': 0},
          ],
        };

    srv.handlers['fleet.state'] = (_) => fleetPayload();
    srv.handlers['fleet.control'] = (p) {
      fleetControlCalls.add(Map<String, dynamic>.from(p));
      final action = '${p['action'] ?? ''}';
      if (action == 'setPolicy') {
        policyMode = '${p['mode'] ?? 'balanced'}';
      } else if (action == 'setAutoPause') {
        autoPause = p['enabled'] == true;
      } else if (action == 'pause') {
        agentColumn = 'paused';
      } else if (action == 'resume') {
        agentColumn = 'running';
      }
      return fleetPayload();
    };
    srv.handlers['swarm.overview'] = (_) => {
          'clusters': [
            {
              'clusterId': 'cl-1',
              'title': '联调集群',
              'status': 'active',
              'nomiCount': 2,
              'workerCount': 1,
              'activeWorkerCount': 1,
              'hopCount': 1,
              'totalTurns': 4,
              'superagents': [
                {
                  'conversationId': 'a',
                  'sessionId': 'c:a',
                  'title': '后端开发',
                  'swarmId': 'sw-a',
                  'status': 'active',
                  'workers': [
                    {'name': 'coder', 'cli': 'codex', 'status': 'working', 'turns': 3},
                  ],
                },
              ],
              'hops': [
                {
                  'id': 'hop-1',
                  'fromId': 'nomi:a',
                  'fromLabel': '后端开发',
                  'toId': 'nomi:b',
                  'toLabel': 'QA 验证',
                  'action': 'consult',
                  'targetSessionId': 'c:b',
                  'summary': '向 QA 确认接口字段',
                },
              ],
            },
          ],
          'joinables': [
            {
              'conversationId': 'b',
              'sessionId': 'c:b',
              'title': 'QA 验证',
              'joinable': true,
              'brief': '负责验收回归测试',
              'rolePrompt': '负责发布前回归验证与缺陷汇报',
            },
          ],
        };

    final h = await boot(t, server: srv);
    await openWorkbench(t);

    final quickAgents = find.byKey(const Key('quick-agents-board'));
    expect(quickAgents, findsOneWidget);
    await t.tap(quickAgents);
    await settle(t);

    expect(find.byKey(const Key('agents-board-screen')), findsOneWidget);
    expect(find.text('前端联调 Agent'), findsOneWidget);

    await t.tap(find.byKey(const Key('fleet-policy-saver')));
    await settle(t);
    expect(
      fleetControlCalls.any((c) => c['action'] == 'setPolicy' && c['mode'] == 'saver'),
      isTrue,
    );

    await t.tap(find.byKey(const Key('fleet-autopause-switch')));
    await settle(t);
    expect(
      fleetControlCalls.any((c) => c['action'] == 'setAutoPause' && c['enabled'] == true),
      isTrue,
    );

    await t.tap(find.byKey(const Key('fleet-pause-a1')));
    await settle(t);
    expect(
      fleetControlCalls.any((c) => c['action'] == 'pause' && c['id'] == 'a1'),
      isTrue,
    );
    expect(find.byKey(const Key('fleet-resume-a1')), findsOneWidget);

    await t.tap(find.byKey(const Key('fleet-tab-swarms')));
    await settle(t);

    expect(find.byKey(const Key('mobile-swarm-joinables')), findsOneWidget);
    expect(find.byKey(const Key('mobile-joinable-b')), findsOneWidget);
    expect(find.textContaining('负责发布前回归验证与缺陷汇报'), findsOneWidget);
    expect(find.byKey(const Key('mobile-swarm-cluster-cl-1')), findsOneWidget);
    expect(find.byKey(const Key('mobile-swarm-hop-hop-1')), findsOneWidget);

    await h.close(t);
  });

  testWidgets('持续任务中心支持创建周期任务、查看轨迹日志与指令控制', (t) async {
    final srv = fakeComputer();
    final tasks = <Map<String, Object?>>[
      {
        'id': 't1',
        'title': ' nightly 巡检',
        'goal': '检查构建与测试结果',
        'status': 'running',
        'triggerKind': 'schedule',
        'everyMinutes': 60,
        'updatedAt': DateTime.now().millisecondsSinceEpoch,
      },
      {
        'id': 't2',
        'title': '等待验收的任务',
        'goal': '核对变更摘要',
        'status': 'awaiting_accept',
        'needsYou': true,
        'updatedAt': DateTime.now().millisecondsSinceEpoch,
      },
    ];
    final createCalls = <Map<String, dynamic>>[];
    final cmdCalls = <Map<String, dynamic>>[];

    srv.handlers['tasks.list'] = (_) => {'tasks': tasks};
    srv.handlers['tasks.detail'] = (p) => {
          'task': tasks.firstWhere((e) => e['id'] == p['id'], orElse: () => tasks.first),
          'traceLines': ['[10:01] 启动巡检', '[10:02] 检查完成'],
        };
    srv.handlers['tasks.create'] = (p) {
      createCalls.add(Map<String, dynamic>.from(p));
      final created = <String, Object?>{
        'id': 't3',
        'title': '${p['title'] ?? ''}',
        'goal': '${p['goal'] ?? ''}',
        'status': 'idle',
        'triggerKind': (p['everyMinutes'] ?? 0) is int && (p['everyMinutes'] as int) > 0 ? 'schedule' : 'manual',
        'everyMinutes': p['everyMinutes'] ?? 0,
        'updatedAt': DateTime.now().millisecondsSinceEpoch,
      };
      tasks.insert(0, created);
      return {'task': created};
    };
    srv.handlers['tasks.command'] = (p) {
      cmdCalls.add(Map<String, dynamic>.from(p));
      final target = tasks.firstWhere((e) => e['id'] == p['id']);
      if (p['action'] == 'pause') target['status'] = 'paused';
      return {'task': target};
    };
    srv.handlers['sessions.runtimes'] = (_) => {'projects': <Object>[]};

    final h = await boot(t, server: srv);
    await openWorkbench(t);

    await t.tap(find.byKey(const Key('quick-tasks')));
    await settle(t);

    expect(find.byKey(const Key('tasks-screen')), findsOneWidget);
    expect(find.byKey(const Key('task-card-t1')), findsOneWidget);
    expect(find.byKey(const Key('task-card-t2')), findsOneWidget);

    await t.tap(find.byKey(const Key('new-task-btn')));
    await settle(t);

    await t.enterText(find.byKey(const Key('task-create-title')), '每小时巡检');
    await t.enterText(find.byKey(const Key('task-create-goal')), '检查构建状态');
    await t.tap(find.byKey(const Key('task-schedule-60')));
    await settle(t);
    await t.tap(find.byKey(const Key('task-create-submit')));
    await settle(t);

    expect(createCalls.length, 1);
    expect(createCalls.first['title'], '每小时巡检');
    expect(createCalls.first['goal'], '检查构建状态');
    expect(createCalls.first['everyMinutes'], 60);
    expect(find.byKey(const Key('task-card-t3')), findsOneWidget);

    await t.tap(find.byKey(const Key('task-card-t1')));
    await settle(t);
    expect(find.textContaining('[10:01] 启动巡检'), findsOneWidget);

    await t.tap(find.byKey(const Key('task-detail-pause-t1')));
    await settle(t);
    expect(cmdCalls.any((c) => c['id'] == 't1' && c['action'] == 'pause'), isTrue);

    await h.close(t);
  });

  testWidgets('会话列表徽标与会话内蜂群、@对话联结、重叠告警与通知唤醒全链路', (t) async {
    final srv = fakeComputer();
    final now = DateTime.now().millisecondsSinceEpoch;
    var joinableA = false;
    final sentPayloads = <Map<String, dynamic>>[];
    final joinableCalls = <Map<String, dynamic>>[];
    final ackCalls = <Map<String, dynamic>>[];
    final boardPostCalls = <Map<String, dynamic>>[];
    final swarmControlCalls = <Map<String, dynamic>>[];
    final notes = <Map<String, Object?>>[
      {
        'id': 'note-1',
        'fromTitle': '前端会话',
        'title': '接口已对齐',
        'content': '请跑回归',
        'status': 'unread',
      },
    ];

    srv.handlers['sessions.list'] = (_) => {
          'sessions': [
            {
              'id': 'c:a',
              'title': '整理发布说明',
              'status': 'idle',
              'backend': 'api',
              'updatedAt': now - 60000,
              'swarmActive': true,
              'swarmWorkers': 2,
              'unreadSwarmNotes': notes.length,
            },
            {
              'id': 'c:b',
              'title': '修复登录超时',
              'status': 'waitingApproval',
              'backend': 'codex',
              'projectId': 'p1',
              'projectName': 'nomi-ai',
              'updatedAt': now - 120000,
              'joinable': true,
            },
          ],
        };

    srv.handlers['swarm.session'] = (p) => {
          'sessionId': '${p['sessionId'] ?? 'c:a'}',
          'joinable': joinableA,
          'swarm': {
            'id': 'sw-a',
            'conversationId': 'a',
            'sessionId': 'c:a',
            'title': '发布说明蜂群',
            'status': 'active',
            'totalTurns': 3,
            'workers': [
              {'name': 'writer', 'cli': 'claude', 'status': 'working', 'turns': 2},
            ],
            'overlappingSwarms': [
              {
                'swarmId': 'sw-other',
                'conversationId': 'b',
                'sessionId': 'c:b',
                'title': '并行会话',
                'files': ['api.go'],
              },
            ],
            'linkedPeers': [
              {
                'conversationId': 'b',
                'sessionId': 'c:b',
                'title': '修复登录超时',
                'projectId': 'p1',
                'projectName': 'nomi-ai',
              },
            ],
            'board': [],
          },
          'notifications': notes,
          'availablePeers': [
            {
              'conversationId': 'b',
              'sessionId': 'c:b',
              'title': '修复登录超时',
              'projectId': 'p1',
              'projectName': 'nomi-ai',
            },
          ],
        };

    srv.handlers['swarm.setJoinable'] = (p) {
      joinableCalls.add(Map<String, dynamic>.from(p));
      joinableA = p['joinable'] == true;
      return {'ok': true};
    };
    srv.handlers['swarm.ackNotification'] = (p) {
      ackCalls.add(Map<String, dynamic>.from(p));
      notes.clear();
      return {'ok': true};
    };
    srv.handlers['swarm.post'] = (p) {
      boardPostCalls.add(Map<String, dynamic>.from(p));
      return {'ok': true};
    };
    srv.handlers['swarm.control'] = (p) {
      swarmControlCalls.add(Map<String, dynamic>.from(p));
      return {'swarm': null};
    };
    srv.handlers['sessions.send'] = (p) {
      sentPayloads.add(Map<String, dynamic>.from(p));
      return {'ok': true};
    };

    final h = await boot(t, server: srv);

    expect(find.byKey(const Key('session-swarm-notify-c:a')), findsOneWidget);
    expect(find.byKey(const Key('session-swarm-badge-c:a')), findsOneWidget);
    expect(find.byKey(const Key('session-joinable-badge-c:b')), findsOneWidget);

    await t.tap(find.byKey(const Key('session-c:a')));
    await settle(t);

    expect(find.byKey(const Key('mobile-swarm-overview-bar')), findsOneWidget);
    expect(find.byKey(const Key('mobile-swarm-overlap-warning')), findsOneWidget);
    expect(find.byKey(const Key('mobile-swarm-inbox-note-1')), findsOneWidget);

    await t.tap(find.byKey(const Key('mobile-inbox-wake-note-1')));
    await settle(t);
    expect(
      ackCalls.any((c) => c['notificationId'] == 'note-1' && c['status'] == 'acknowledged' && c['wake'] == true),
      isTrue,
    );

    await t.tap(find.byKey(const Key('session-joinable-pill')));
    await settle(t);
    expect(find.byKey(const Key('mobile-role-prompt-input')), findsOneWidget);
    await t.enterText(find.byKey(const Key('mobile-role-prompt-input')), '专职集成验收测试');
    await t.tap(find.byKey(const Key('mobile-role-prompt-save')));
    await settle(t);
    expect(
      joinableCalls.any(
        (c) => c['sessionId'] == 'c:a' && c['joinable'] == true && c['rolePrompt'] == '专职集成验收测试',
      ),
      isTrue,
    );
    // 等待 SnackBar 提示自动收起，避免遮挡底部输入栏
    await t.pump(const Duration(seconds: 5));
    await settle(t);

    await t.enterText(find.byKey(const Key('composer')), '@nomi');
    await settle(t);
    expect(find.byKey(const Key('composer-at-peer-bar')), findsOneWidget);
    expect(find.byKey(const Key('at-peer-chip-c:b')), findsOneWidget);
    expect(find.textContaining('nomi-ai'), findsWidgets);

    await t.tap(find.byKey(const Key('at-peer-chip-c:b')));
    await settle(t);
    await t.tap(find.byKey(const Key('composer-send')));
    await settle(t);

    expect(sentPayloads.length, 1);
    expect(sentPayloads.first['swarm'], isTrue);
    expect(sentPayloads.first['linkedPeerIds'], ['c:b']);
    expect('${sentPayloads.first['text']}', contains('@[修复登录超时]'));

    await t.tap(find.byKey(const Key('mobile-swarm-overview-bar')));
    await settle(t);
    expect(find.byKey(const Key('mobile-swarm-detail-sheet')), findsOneWidget);
    expect(find.byKey(const Key('mobile-sheet-role-prompt-btn')), findsNothing);

    await t.tap(find.byKey(const Key('mobile-swarm-tab-board')));
    await settle(t);
    expect(find.byKey(const Key('mobile-peer-search-input')), findsOneWidget);
    await t.enterText(find.byKey(const Key('mobile-swarm-board-input')), '@writer 汇报进度');
    await t.tap(find.byKey(const Key('mobile-swarm-board-send')));
    await settle(t);
    expect(
      boardPostCalls.any((c) => c['swarmId'] == 'sw-a' && c['content'] == '@writer 汇报进度'),
      isTrue,
    );

    await t.tap(find.byKey(const Key('mobile-swarm-pause-btn')));
    await settle(t);
    expect(
      swarmControlCalls.any((c) => c['swarmId'] == 'sw-a' && c['action'] == 'pauseAll'),
      isTrue,
    );

    await h.close(t);
  });
}
