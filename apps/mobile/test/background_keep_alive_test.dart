import 'dart:convert';
import 'dart:math';

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:nomi_mobile/core/client.dart';
import 'package:nomi_mobile/core/store.dart';
import 'package:nomi_mobile/platform/background_keep_alive.dart';
import 'package:nomi_mobile/platform/live_activity.dart';
import 'package:nomi_mobile/ui/prefs.dart';

import 'fake_server.dart';

final _pin = 'ab' * 32;

FakeServer _server({String status = 'running'}) {
  final s = FakeServer();
  s.handlers['hello'] = (_) => {
    'protocol': 1,
    'reachability': 'lan',
    'tls': {'spkiSha256': _pin},
  };
  s.handlers['sessions.list'] = (_) => {
    'sessions': [
      {
        'id': 'c:a',
        'title': '开发任务',
        'status': status,
        'backend': 'claude',
        'updatedAt': 10,
      },
    ],
  };
  s.handlers['devices.list'] = (_) => {'devices': []};
  s.handlers['relay.info'] = (_) => {'enabled': false};
  return s;
}

Future<NomiClient> _onlineClient(FakeServer server) async {
  final store = MemorySecretStore();
  store.values[storageKey] = jsonEncode({
    'v': 1,
    'conn': {
      'host': '10.0.0.2',
      'port': 47800,
      'token': 'tok',
      'tlsPin': _pin,
      'deviceId': 'dev1',
    },
  });
  final dialer = FakeDialer(server)..directResults['10.0.0.2:47800'] = 'ok';
  final c = NomiClient(
    secrets: store,
    cache: MemoryCache(),
    dialer: dialer,
    discover: () async => [],
    random: Random(1),
  );
  await c.start();
  await Future<void>.delayed(const Duration(milliseconds: 10));
  return c;
}

class _RecordedCall {
  _RecordedCall(this.method, this.args);
  final String method;
  final Object? args;
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  for (final language in ['zh', 'en']) {
    test(
      'background Bot reminders deduplicate by kind, bot and item ($language)',
      () async {
        final server = _server(status: 'idle');
        final client = await _onlineClient(server);
        final prefs = Prefs(MemoryPrefsStore())..language = language;
        await prefs.setTaskReminders(true);
        final live = LiveActivityController(
          client: client,
          prefs: prefs,
          channel: MethodChannel('test/live_bot_$language'),
        );
        final bgChannel = MethodChannel('test/bg_bot_$language');
        final calls = <_RecordedCall>[];
        TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
            .setMockMethodCallHandler(bgChannel, (call) async {
              calls.add(_RecordedCall(call.method, call.arguments));
              return true;
            });
        final ctrl = BackgroundKeepAliveController(
          client: client,
          prefs: prefs,
          liveActivity: live,
          channel: bgChannel,
          graceDuration: const Duration(seconds: 10),
          isAndroidOverride: false,
          isIOSOverride: true,
        );
        addTearDown(() async {
          ctrl.dispose();
          live.dispose();
          await client.dispose();
          TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
              .setMockMethodCallHandler(bgChannel, null);
        });
        await ctrl.onAppPause();
        for (final event in [
          {'kind': 'approval', 'botId': 'b1', 'itemId': 'in1'},
          {'kind': 'approval', 'botId': 'b1', 'itemId': 'in1'},
          {'kind': 'approval', 'botId': 'b1', 'itemId': 'in2'},
          {'kind': 'botFailure', 'botId': 'b1', 'itemId': 'dlq1'},
          {'kind': 'botFailure', 'botId': 'b1', 'itemId': 'dlq1'},
          {'kind': 'botFailure', 'botId': 'b1', 'itemId': 'dlq2'},
          {'kind': 'botFailure', 'botId': 'b2', 'itemId': 'dlq1'},
          {'kind': 'botFailure', 'botId': 'b1', 'itemId': 'in1'},
        ]) {
          server.push('session.reminder', event);
        }
        await Future<void>.delayed(const Duration(milliseconds: 20));
        final notifications = calls
            .where((call) => call.method == 'notifyReminder')
            .toList();
        expect(notifications, hasLength(6));
        final routes = <String>{};
        for (final notification in notifications) {
          final args = notification.args as Map;
          final route = Uri.parse(args['sessionId'] as String);
          expect(route.scheme, 'bot');
          expect(route.path, args['botId']);
          expect(route.queryParameters['itemId'], args['itemId']);
          expect(route.queryParameters['kind'], args['kind']);
          routes.add(route.toString());
          if (args['kind'] == 'botFailure') {
            expect(
              args['body'],
              contains(language == 'en' ? 'Bot run failed' : 'Bot 执行失败'),
            );
          }
        }
        expect(
          routes,
          hasLength(6),
          reason: 'native notification identities must also stay distinct',
        );
        await ctrl.onAppResume();
        server.push('session.reminder', {
          'kind': 'approval',
          'botId': 'b1',
          'itemId': 'in3',
        });
        await Future<void>.delayed(const Duration(milliseconds: 10));
        expect(
          calls.where((call) => call.method == 'notifyReminder'),
          hasLength(6),
        );
      },
    );
  }

  test('short background pause keeps connection alive during grace period and cancels pause on resume', () async {
    final server = _server(status: 'idle');
    final client = await _onlineClient(server);
    final prefs = Prefs(MemoryPrefsStore());
    final live = LiveActivityController(
      client: client,
      prefs: prefs,
      channel: const MethodChannel('test/live_grace'),
    );
    const bgChannel = MethodChannel('test/bg_grace');
    final calls = <_RecordedCall>[];
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(bgChannel, (call) async {
          calls.add(_RecordedCall(call.method, call.arguments));
          return true;
        });

    final ctrl = BackgroundKeepAliveController(
      client: client,
      prefs: prefs,
      liveActivity: live,
      channel: bgChannel,
      graceDuration: const Duration(milliseconds: 120),
      isAndroidOverride: false,
      isIOSOverride: true,
    );

    await ctrl.onAppPause();
    expect(ctrl.inBackground, isTrue);
    expect(calls.map((c) => c.method), contains('beginBackgroundTask'));
    expect(client.phase, Phase.online);

    await Future<void>.delayed(const Duration(milliseconds: 40));
    expect(client.phase, Phase.online, reason: 'still inside grace period');

    await ctrl.onAppResume();
    expect(ctrl.inBackground, isFalse);
    expect(calls.map((c) => c.method), contains('endBackgroundTask'));
    await Future<void>.delayed(const Duration(milliseconds: 120));
    expect(
      client.phase,
      Phase.online,
      reason: 'grace timer cancelled on resume',
    );

    ctrl.dispose();
    live.dispose();
    await client.dispose();
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(bgChannel, null);
  });

  test('grace period expiry and iOS onBackgroundExpiring both pause connection cleanly', () async {
    final server = _server(status: 'idle');
    final client = await _onlineClient(server);
    final prefs = Prefs(MemoryPrefsStore());
    final live = LiveActivityController(
      client: client,
      prefs: prefs,
      channel: const MethodChannel('test/live_exp'),
    );
    const bgChannel = MethodChannel('test/bg_exp');
    final calls = <_RecordedCall>[];
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(bgChannel, (call) async {
          calls.add(_RecordedCall(call.method, call.arguments));
          return true;
        });

    final ctrl = BackgroundKeepAliveController(
      client: client,
      prefs: prefs,
      liveActivity: live,
      channel: bgChannel,
      graceDuration: const Duration(milliseconds: 60),
      isAndroidOverride: false,
      isIOSOverride: true,
    );

    // 1) Grace timer expiry pauses client
    await ctrl.onAppPause();
    expect(client.phase, Phase.online);
    await Future<void>.delayed(const Duration(milliseconds: 100));
    expect(client.phase, Phase.offline);
    expect(calls.where((c) => c.method == 'endBackgroundTask'), isNotEmpty);

    // 2) Resume back online, then OS sends onBackgroundExpiring early
    await ctrl.onAppResume();
    for (var i = 0; i < 40 && client.phase != Phase.online; i++) {
      await Future<void>.delayed(const Duration(milliseconds: 5));
    }
    expect(client.phase, Phase.online);

    final ctrlLong = BackgroundKeepAliveController(
      client: client,
      prefs: prefs,
      liveActivity: live,
      channel: bgChannel,
      graceDuration: const Duration(seconds: 25),
      isAndroidOverride: false,
      isIOSOverride: true,
    );
    await ctrlLong.onAppPause();
    expect(client.phase, Phase.online);

    await TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .handlePlatformMessage(
          bgChannel.name,
          const StandardMethodCodec().encodeMethodCall(
            const MethodCall('onBackgroundExpiring'),
          ),
          (_) {},
        );
    await Future<void>.delayed(const Duration(milliseconds: 15));
    expect(client.phase, Phase.offline);

    ctrlLong.dispose();
    ctrl.dispose();
    live.dispose();
    await client.dispose();
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(bgChannel, null);
  });

  test('Android active session starts foreground service, posts local reminder when idle, and stops service', () async {
    final server = _server(status: 'running');
    final client = await _onlineClient(server);
    final prefs = Prefs(MemoryPrefsStore());
    await prefs.setTaskReminders(true);
    final live = LiveActivityController(
      client: client,
      prefs: prefs,
      channel: const MethodChannel('test/live_and'),
    );
    const bgChannel = MethodChannel('test/bg_and');
    final calls = <_RecordedCall>[];
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(bgChannel, (call) async {
          calls.add(_RecordedCall(call.method, call.arguments));
          return true;
        });

    final ctrl = BackgroundKeepAliveController(
      client: client,
      prefs: prefs,
      liveActivity: live,
      channel: bgChannel,
      graceDuration: const Duration(milliseconds: 50),
      androidIdleGraceDuration: const Duration(milliseconds: 50),
      isAndroidOverride: true,
      isIOSOverride: false,
    );

    await ctrl.onAppPause();
    expect(ctrl.androidForegroundActive, isTrue);
    expect(calls.map((c) => c.method), contains('startForegroundService'));

    // Exceeds graceDuration while active: stays online because foreground service is running.
    await Future<void>.delayed(const Duration(milliseconds: 90));
    expect(client.phase, Phase.online);

    // Desktop completes the turn in the background -> local notification & enters trailing grace window.
    server.push('session.update', {
      'sessionId': 'c:a',
      'id': 'c:a',
      'kind': 'conversation',
      'title': '开发任务',
      'status': 'idle',
      'backend': 'claude',
    });
    await Future<void>.delayed(const Duration(milliseconds: 15));

    final notif = calls.where((c) => c.method == 'notifyReminder').toList();
    expect(notif, hasLength(1));
    expect((notif.single.args as Map)['kind'], 'turnDone');
    // Still inside trailing grace period so FGS + connection remain alive briefly.
    expect(ctrl.androidForegroundActive, isTrue);
    expect(client.phase, Phase.online);

    // After trailing grace period with no active tasks, stops FGS and pauses client to save battery.
    await Future<void>.delayed(const Duration(milliseconds: 90));
    expect(ctrl.androidForegroundActive, isFalse);
    expect(calls.map((c) => c.method), contains('stopForegroundService'));
    expect(client.phase, Phase.offline);

    ctrl.dispose();
    live.dispose();
    await client.dispose();
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(bgChannel, null);
  });

  test('Android falls back to grace timer when foreground service start is denied or no active session', () async {
    final server = _server(status: 'running');
    final client = await _onlineClient(server);
    final prefs = Prefs(MemoryPrefsStore());
    await prefs.setTaskReminders(true);
    final live = LiveActivityController(
      client: client,
      prefs: prefs,
      channel: const MethodChannel('test/live_deny'),
    );
    const bgChannel = MethodChannel('test/bg_deny');
    final calls = <_RecordedCall>[];
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(bgChannel, (call) async {
          calls.add(_RecordedCall(call.method, call.arguments));
          if (call.method == 'startForegroundService') return false;
          return true;
        });

    final ctrl = BackgroundKeepAliveController(
      client: client,
      prefs: prefs,
      liveActivity: live,
      channel: bgChannel,
      graceDuration: const Duration(milliseconds: 50),
      isAndroidOverride: true,
      isIOSOverride: false,
    );

    await ctrl.onAppPause();
    expect(ctrl.androidForegroundActive, isFalse);
    expect(client.phase, Phase.online);
    await Future<void>.delayed(const Duration(milliseconds: 90));
    expect(
      client.phase,
      Phase.offline,
      reason: 'fallback grace timer pauses client when FGS denied',
    );

    ctrl.dispose();
    live.dispose();
    await client.dispose();
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(bgChannel, null);
  });

  test('Android idle short background pause keeps alive via FGS, cleans up on resume or grace expiry', () async {
    final server = _server(status: 'idle');
    final client = await _onlineClient(server);
    final prefs = Prefs(MemoryPrefsStore());
    const liveChannel = MethodChannel('test/live_idle_fgs');
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(liveChannel, (call) async {
          if (call.method == 'getCapabilities') {
            return {
              'notificationGranted': true,
              'canPostPromoted': false,
              'nativeLiveUpdates': false,
              'ignoringBatteryOptimizations': false,
              'oemFamily': 'google',
              'sdkInt': 34,
            };
          }
          return true;
        });
    final live = LiveActivityController(
      client: client,
      prefs: prefs,
      channel: liveChannel,
    );
    await live.refreshCapabilities();
    const bgChannel = MethodChannel('test/bg_idle_fgs');
    final calls = <_RecordedCall>[];
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(bgChannel, (call) async {
          calls.add(_RecordedCall(call.method, call.arguments));
          return true;
        });

    final ctrl = BackgroundKeepAliveController(
      client: client,
      prefs: prefs,
      liveActivity: live,
      channel: bgChannel,
      graceDuration: const Duration(milliseconds: 80),
      isAndroidOverride: true,
      isIOSOverride: false,
    );

    await Future<void>.delayed(const Duration(milliseconds: 10));
    final policyCalls = calls
        .where((c) => c.method == 'setKeepAlivePolicy')
        .toList();
    expect(policyCalls, isNotEmpty);
    expect((policyCalls.last.args as Map)['armed'], isTrue);
    expect(
      ((policyCalls.last.args as Map)['args'] as Map)['status'],
      'keepalive',
    );

    // Simulate native MainActivity.onUserLeaveHint starting FGS before Flutter onPause fires.
    await TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .handlePlatformMessage(
          bgChannel.name,
          const StandardMethodCodec().encodeMethodCall(
            const MethodCall('onForegroundServiceStarted'),
          ),
          (_) {},
        );
    expect(ctrl.androidForegroundActive, isTrue);

    await ctrl.onAppPause();
    expect(ctrl.inBackground, isTrue);
    // Should NOT issue redundant startForegroundService once native already started it.
    expect(calls.where((c) => c.method == 'startForegroundService'), isEmpty);
    expect(client.phase, Phase.online);

    // Quick resume before grace period stops FGS and stays online.
    await Future<void>.delayed(const Duration(milliseconds: 25));
    await ctrl.onAppResume();
    expect(ctrl.androidForegroundActive, isFalse);
    expect(calls.map((c) => c.method), contains('stopForegroundService'));
    await Future<void>.delayed(const Duration(milliseconds: 80));
    expect(client.phase, Phase.online);

    // Pause again without native callback -> Dart starts keepalive FGS, and expiry stops FGS + pauses client.
    calls.clear();
    await ctrl.onAppPause();
    final starts = calls
        .where((c) => c.method == 'startForegroundService')
        .toList();
    expect(starts, hasLength(1));
    expect((starts.single.args as Map)['status'], 'keepalive');
    expect(ctrl.androidForegroundActive, isTrue);

    await Future<void>.delayed(const Duration(milliseconds: 110));
    expect(ctrl.androidForegroundActive, isFalse);
    expect(calls.map((c) => c.method), contains('stopForegroundService'));
    expect(client.phase, Phase.offline);

    ctrl.dispose();
    live.dispose();
    await client.dispose();
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(bgChannel, null);
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(liveChannel, null);
  });

  test('Android keeps policy armed across transient offline reconnect while in background', () async {
    final server = _server(status: 'running');
    final store = MemorySecretStore();
    store.values[storageKey] = jsonEncode({
      'v': 1,
      'conn': {
        'host': '10.0.0.2',
        'port': 47800,
        'token': 'tok',
        'tlsPin': _pin,
        'deviceId': 'dev1',
      },
    });
    final dialer = FakeDialer(server)..directResults['10.0.0.2:47800'] = 'ok';
    final client = NomiClient(
      secrets: store,
      cache: MemoryCache(),
      dialer: dialer,
      discover: () async => [],
      random: Random(1),
    );
    await client.start();
    await Future<void>.delayed(const Duration(milliseconds: 10));

    final prefs = Prefs(MemoryPrefsStore());
    final live = LiveActivityController(
      client: client,
      prefs: prefs,
      channel: const MethodChannel('test/live_transient'),
    );
    const bgChannel = MethodChannel('test/bg_transient');
    final calls = <_RecordedCall>[];
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(bgChannel, (call) async {
          calls.add(_RecordedCall(call.method, call.arguments));
          return true;
        });

    final ctrl = BackgroundKeepAliveController(
      client: client,
      prefs: prefs,
      liveActivity: live,
      channel: bgChannel,
      graceDuration: const Duration(seconds: 25),
      isAndroidOverride: true,
      isIOSOverride: false,
    );

    await ctrl.onAppPause();
    expect(ctrl.androidForegroundActive, isTrue);

    // Simulate transient link drop in background -> client phase switches to Phase.offline while retrying.
    calls.clear();
    dialer.directResults['10.0.0.2:47800'] = 'UNREACHABLE';
    server.current?.drop();
    await Future<void>.delayed(const Duration(milliseconds: 30));

    expect(client.phase, Phase.offline);
    expect(client.isSuspended, isFalse);
    final policies = calls
        .where((c) => c.method == 'setKeepAlivePolicy')
        .toList();
    expect(policies, isNotEmpty);
    expect((policies.last.args as Map)['armed'], isTrue);
    // Must not stop FGS during transient offline reconnect.
    expect(calls.where((c) => c.method == 'stopForegroundService'), isEmpty);

    ctrl.dispose();
    live.dispose();
    await client.dispose();
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(bgChannel, null);
  });

  test(
    'Android persists idle keep-alive when battery optimizations are ignored',
    () async {
      final server = _server(status: 'idle');
      final client = await _onlineClient(server);
      final prefs = Prefs(MemoryPrefsStore());
      const liveChannel = MethodChannel('test/live_persist_idle');
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
          .setMockMethodCallHandler(liveChannel, (call) async {
            if (call.method == 'getCapabilities') {
              return {
                'notificationGranted': true,
                'canPostPromoted': false,
                'nativeLiveUpdates': false,
                'ignoringBatteryOptimizations': true,
                'oemFamily': 'oneplus',
                'sdkInt': 35,
              };
            }
            return true;
          });
      final live = LiveActivityController(
        client: client,
        prefs: prefs,
        channel: liveChannel,
      );
      await live.refreshCapabilities();
      expect(live.ignoringBatteryOptimizations, isTrue);

      const bgChannel = MethodChannel('test/bg_persist_idle');
      final calls = <_RecordedCall>[];
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
          .setMockMethodCallHandler(bgChannel, (call) async {
            calls.add(_RecordedCall(call.method, call.arguments));
            return true;
          });

      final ctrl = BackgroundKeepAliveController(
        client: client,
        prefs: prefs,
        liveActivity: live,
        channel: bgChannel,
        graceDuration: const Duration(milliseconds: 40),
        // null androidIdleGraceDuration => persist while battery opt ignored
        isAndroidOverride: true,
        isIOSOverride: false,
      );

      await ctrl.onAppPause();
      expect(ctrl.androidForegroundActive, isTrue);
      await Future<void>.delayed(const Duration(milliseconds: 120));
      expect(
        client.phase,
        Phase.online,
        reason: 'idle keep-alive must not auto-pause when battery unrestricted',
      );
      expect(ctrl.androidForegroundActive, isTrue);
      expect(calls.where((c) => c.method == 'stopForegroundService'), isEmpty);

      await ctrl.onAppResume();
      expect(ctrl.androidForegroundActive, isFalse);
      expect(calls.map((c) => c.method), contains('stopForegroundService'));

      ctrl.dispose();
      live.dispose();
      await client.dispose();
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
          .setMockMethodCallHandler(bgChannel, null);
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
          .setMockMethodCallHandler(liveChannel, null);
    },
  );

  test('Android uses optional androidIdleGraceDuration cap when ignoring battery optimizations', () async {
    Future<void> runCase({required bool ignoringBattery}) async {
      final server = _server(status: 'idle');
      final client = await _onlineClient(server);
      final prefs = Prefs(MemoryPrefsStore());
      const liveChannel = MethodChannel('test/live_ext_grace');
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
          .setMockMethodCallHandler(liveChannel, (call) async {
            if (call.method == 'getCapabilities') {
              return {
                'notificationGranted': true,
                'canPostPromoted': false,
                'nativeLiveUpdates': false,
                'ignoringBatteryOptimizations': ignoringBattery,
              };
            }
            return true;
          });
      final live = LiveActivityController(
        client: client,
        prefs: prefs,
        channel: liveChannel,
      );
      await live.refreshCapabilities();
      expect(live.ignoringBatteryOptimizations, ignoringBattery);

      const bgChannel = MethodChannel('test/bg_ext_grace');
      final calls = <_RecordedCall>[];
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
          .setMockMethodCallHandler(bgChannel, (call) async {
            calls.add(_RecordedCall(call.method, call.arguments));
            return true;
          });

      final ctrl = BackgroundKeepAliveController(
        client: client,
        prefs: prefs,
        liveActivity: live,
        channel: bgChannel,
        graceDuration: const Duration(milliseconds: 50),
        androidIdleGraceDuration: const Duration(milliseconds: 180),
        isAndroidOverride: true,
        isIOSOverride: false,
      );

      await ctrl.onAppPause();
      expect(ctrl.androidForegroundActive, isTrue);

      await Future<void>.delayed(const Duration(milliseconds: 95));
      if (ignoringBattery) {
        expect(
          client.phase,
          Phase.online,
          reason: 'explicit idle grace cap keeps relay alive longer',
        );
        await Future<void>.delayed(const Duration(milliseconds: 140));
      }
      expect(client.phase, Phase.offline);
      expect(calls.map((c) => c.method), contains('stopForegroundService'));

      ctrl.dispose();
      live.dispose();
      await client.dispose();
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
          .setMockMethodCallHandler(bgChannel, null);
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
          .setMockMethodCallHandler(liveChannel, null);
    }

    await runCase(ignoringBattery: true);
    await runCase(ignoringBattery: false);
  });

  test(
    'Android falls back to grace timer when foreground service reports failure',
    () async {
      final server = _server(status: 'running');
      final client = await _onlineClient(server);
      final prefs = Prefs(MemoryPrefsStore());
      final live = LiveActivityController(
        client: client,
        prefs: prefs,
        channel: const MethodChannel('test/live_fgs_fail'),
      );
      const bgChannel = MethodChannel('test/bg_fgs_fail');
      final calls = <_RecordedCall>[];
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
          .setMockMethodCallHandler(bgChannel, (call) async {
            calls.add(_RecordedCall(call.method, call.arguments));
            return true;
          });

      final ctrl = BackgroundKeepAliveController(
        client: client,
        prefs: prefs,
        liveActivity: live,
        channel: bgChannel,
        graceDuration: const Duration(milliseconds: 50),
        isAndroidOverride: true,
        isIOSOverride: false,
      );

      await ctrl.onAppPause();
      expect(ctrl.androidForegroundActive, isTrue);

      await TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
          .handlePlatformMessage(
            bgChannel.name,
            const StandardMethodCodec().encodeMethodCall(
              const MethodCall('onForegroundServiceFailed'),
            ),
            (_) {},
          );
      await Future<void>.delayed(const Duration(milliseconds: 10));
      expect(ctrl.androidForegroundActive, isFalse);

      await Future<void>.delayed(const Duration(milliseconds: 80));
      expect(
        client.phase,
        Phase.offline,
        reason: 'grace fallback pauses after FGS failure',
      );

      ctrl.dispose();
      live.dispose();
      await client.dispose();
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
          .setMockMethodCallHandler(bgChannel, null);
    },
  );

  test(
    'Android starts FGS before awaiting battery capability refresh',
    () async {
      final server = _server(status: 'running');
      final client = await _onlineClient(server);
      final prefs = Prefs(MemoryPrefsStore());
      const liveChannel = MethodChannel('test/live_fgs_order');
      final liveCalls = <String>[];
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
          .setMockMethodCallHandler(liveChannel, (call) async {
            liveCalls.add(call.method);
            if (call.method == 'getCapabilities') {
              await Future<void>.delayed(const Duration(milliseconds: 80));
              return {
                'notificationGranted': true,
                'canPostPromoted': false,
                'nativeLiveUpdates': false,
                'ignoringBatteryOptimizations': true,
              };
            }
            return true;
          });
      final live = LiveActivityController(
        client: client,
        prefs: prefs,
        channel: liveChannel,
      );
      const bgChannel = MethodChannel('test/bg_fgs_order');
      final bgCalls = <_RecordedCall>[];
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
          .setMockMethodCallHandler(bgChannel, (call) async {
            bgCalls.add(_RecordedCall(call.method, call.arguments));
            return true;
          });

      final ctrl = BackgroundKeepAliveController(
        client: client,
        prefs: prefs,
        liveActivity: live,
        channel: bgChannel,
        graceDuration: const Duration(seconds: 25),
        isAndroidOverride: true,
        isIOSOverride: false,
      );

      final pauseFut = ctrl.onAppPause();
      // Without awaiting pauseFut: FGS start must already have been issued.
      await Future<void>.delayed(const Duration(milliseconds: 20));
      expect(
        bgCalls.where((c) => c.method == 'startForegroundService'),
        isNotEmpty,
        reason: 'FGS must start before slow capability refresh finishes',
      );
      await pauseFut;
      expect(ctrl.androidForegroundActive, isTrue);
      expect(client.phase, Phase.online);

      ctrl.dispose();
      live.dispose();
      await client.dispose();
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
          .setMockMethodCallHandler(bgChannel, null);
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
          .setMockMethodCallHandler(liveChannel, null);
    },
  );

  test(
    'H1: requested FGS does not cancel grace until confirmed running',
    () async {
      final server = _server(status: 'running');
      final client = await _onlineClient(server);
      final prefs = Prefs(MemoryPrefsStore());
      final live = LiveActivityController(
        client: client,
        prefs: prefs,
        channel: const MethodChannel('test/live_h1'),
      );
      const bgChannel = MethodChannel('test/bg_h1');
      var fgsRunning = false;
      final calls = <_RecordedCall>[];
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
          .setMockMethodCallHandler(bgChannel, (call) async {
            calls.add(_RecordedCall(call.method, call.arguments));
            if (call.method == 'startForegroundService') {
              return true; // requested only
            }
            if (call.method == 'isForegroundServiceRunning') return fgsRunning;
            return true;
          });

      final ctrl = BackgroundKeepAliveController(
        client: client,
        prefs: prefs,
        liveActivity: live,
        channel: bgChannel,
        graceDuration: const Duration(milliseconds: 80),
        isAndroidOverride: true,
        isIOSOverride: false,
      );

      await ctrl.onAppPause();
      expect(calls.map((c) => c.method), contains('startForegroundService'));
      expect(
        ctrl.androidForegroundActive,
        isFalse,
        reason: 'request alone must not mark FGS running',
      );
      expect(client.phase, Phase.online);

      // Still within grace before promotion.
      await Future<void>.delayed(const Duration(milliseconds: 30));
      expect(client.phase, Phase.online);

      // Native confirms startForeground completed.
      fgsRunning = true;
      await TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
          .handlePlatformMessage(
            bgChannel.name,
            const StandardMethodCodec().encodeMethodCall(
              const MethodCall('onForegroundServiceStarted'),
            ),
            (_) {},
          );
      expect(ctrl.androidForegroundActive, isTrue);
      await Future<void>.delayed(const Duration(milliseconds: 100));
      expect(
        client.phase,
        Phase.online,
        reason: 'grace cancelled after real FGS start with active session',
      );

      ctrl.dispose();
      live.dispose();
      await client.dispose();
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
          .setMockMethodCallHandler(bgChannel, null);
    },
  );

  test(
    'H2: FGS start failure while active session restarts grace timer',
    () async {
      final server = _server(status: 'idle');
      final client = await _onlineClient(server);
      final prefs = Prefs(MemoryPrefsStore());
      final live = LiveActivityController(
        client: client,
        prefs: prefs,
        channel: const MethodChannel('test/live_h2'),
      );
      const bgChannel = MethodChannel('test/bg_h2');
      var allowFgs = true;
      final calls = <_RecordedCall>[];
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
          .setMockMethodCallHandler(bgChannel, (call) async {
            calls.add(_RecordedCall(call.method, call.arguments));
            if (call.method == 'startForegroundService') return allowFgs;
            if (call.method == 'isForegroundServiceRunning') return false;
            return true;
          });

      final ctrl = BackgroundKeepAliveController(
        client: client,
        prefs: prefs,
        liveActivity: live,
        channel: bgChannel,
        graceDuration: const Duration(milliseconds: 60),
        androidIdleGraceDuration: const Duration(milliseconds: 60),
        isAndroidOverride: true,
        isIOSOverride: false,
      );

      await ctrl.onAppPause();
      expect(client.phase, Phase.online);

      // Session becomes active while backgrounded; FGS request is denied.
      allowFgs = false;
      server.handlers['sessions.list'] = (_) => {
        'sessions': [
          {
            'id': 'c:a',
            'title': '开发任务',
            'status': 'running',
            'backend': 'claude',
            'updatedAt': 11,
          },
        ],
      };
      await client.refreshSessions();
      await Future<void>.delayed(const Duration(milliseconds: 20));
      expect(
        calls.where((c) => c.method == 'startForegroundService'),
        isNotEmpty,
      );
      expect(ctrl.androidForegroundActive, isFalse);

      // Grace must be armed again so we pause cleanly instead of hanging unsuspended.
      await Future<void>.delayed(const Duration(milliseconds: 90));
      expect(
        client.phase,
        Phase.offline,
        reason: 'H2 grace fallback pauses after FGS deny',
      );

      ctrl.dispose();
      live.dispose();
      await client.dispose();
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
          .setMockMethodCallHandler(bgChannel, null);
    },
  );

  test(
    'OHOS dynamically starts and stops continuous task in background',
    () async {
      final server = _server(status: 'idle');
      server.handlers['sessions.list'] = (_) => {
        'sessions': [
          {'id': 'c:1', 'title': 'Idle', 'status': 'idle', 'updatedAt': 1},
        ],
      };
      final dialer = FakeDialer(server)..directResults['10.0.0.2:47800'] = 'ok';
      final secrets = MemorySecretStore()
        ..values[storageKey] = jsonEncode({
          'v': 1,
          'conn': {
            'host': '10.0.0.2',
            'port': 47800,
            'token': 'tok',
            'tlsPin': _pin,
            'deviceId': 'dev1',
            'deviceName': 'HarmonyOS',
            'hostname': 'Mac',
          },
        });
      final client = NomiClient(
        secrets: secrets,
        cache: MemoryCache(),
        dialer: dialer,
        discover: () async => [],
        deviceName: 'HarmonyOS',
      );
      await client.start();
      final prefs = Prefs(MemoryPrefsStore());
      final live = LiveActivityController(
        client: client,
        prefs: prefs,
        channel: const MethodChannel('test/live_ohos'),
      );
      const bgChannel = MethodChannel('test/bg_ohos');
      final methods = <String>[];
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
          .setMockMethodCallHandler(bgChannel, (call) async {
            methods.add(call.method);
            return true;
          });
      addTearDown(
        () => TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
            .setMockMethodCallHandler(bgChannel, null),
      );

      final ctrl = BackgroundKeepAliveController(
        client: client,
        prefs: prefs,
        liveActivity: live,
        channel: bgChannel,
        graceDuration: const Duration(milliseconds: 80),
        isAndroidOverride: false,
        isIOSOverride: false,
        isOhosOverride: true,
      );

      await ctrl.onAppPause();
      expect(methods.contains('startForegroundService'), isFalse);

      server.handlers['sessions.list'] = (_) => {
        'sessions': [
          {'id': 'c:1', 'title': 'Busy', 'status': 'running', 'updatedAt': 2},
        ],
      };
      await client.refreshSessions();
      await Future<void>.delayed(const Duration(milliseconds: 20));
      expect(methods.contains('startForegroundService'), isTrue);
      expect(ctrl.androidForegroundActive, isTrue);

      server.handlers['sessions.list'] = (_) => {
        'sessions': [
          {'id': 'c:1', 'title': 'Idle', 'status': 'idle', 'updatedAt': 3},
        ],
      };
      await client.refreshSessions();
      await Future<void>.delayed(const Duration(milliseconds: 140));
      expect(methods.contains('stopForegroundService'), isTrue);

      ctrl.dispose();
      live.dispose();
      await client.dispose();
    },
  );
}
