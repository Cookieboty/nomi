import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/services.dart';

import '../core/client.dart';
import '../core/models.dart';
import 'live_activity.dart';
import 'platform_env.dart';
import '../ui/prefs.dart';

/// Coordinates short background grace keep-alive (iOS + Android) and Android
/// foreground service keep-alive while desktop sessions are actively running.
class BackgroundKeepAliveController {
  BackgroundKeepAliveController({
    required this.client,
    required this.prefs,
    required this.liveActivity,
    MethodChannel? channel,
    this.graceDuration = const Duration(seconds: 25),
    this.androidIdleGraceDuration,
    bool? isAndroidOverride,
    bool? isIOSOverride,
    bool? isOhosOverride,
  }) : _channel = channel ?? const MethodChannel('nomi/background'),
       _isAndroid = isAndroidOverride ?? Platform.isAndroid,
       _isIOS = isIOSOverride ?? Platform.isIOS,
       _isOhos = isOhosOverride ?? isOhosPlatform {
    _channel.setMethodCallHandler(_handlePlatformCall);
    _snapshotSessionStates();
    client.changed.listen(_onClientChanged);
    prefs.changed.listen(_onPrefsChanged);
    _reminderSub = client.reminders.stream.listen(_onReminder);
    unawaited(_syncAndroidPolicy());
  }

  final NomiClient client;
  final Prefs prefs;
  final LiveActivityController liveActivity;
  final MethodChannel _channel;
  final Duration graceDuration;
  final Duration? androidIdleGraceDuration;
  final bool _isAndroid;
  final bool _isIOS;
  final bool _isOhos;

  StreamSubscription<ReminderNotice>? _reminderSub;
  Timer? _graceTimer;
  bool _inBackground = false;
  bool _androidFgRunning = false;
  bool _androidFgRequested = false;
  bool _abortedByResume = false;
  bool _iosBgTaskActive = false;
  bool _disposed = false;
  bool? _lastPolicyArmed;
  bool? _lastPolicyHasActive;
  Phase? _lastPolicyPhase;
  Map<String, Object?>? _lastPolicyArgs;

  final Map<String, String> _lastStatuses = {};
  final Set<String> _lastNeedsYou = {};
  final Map<String, DateTime> _recentNotified = {};

  bool get inBackground => _inBackground;
  bool get androidForegroundActive => _androidFgRunning;

  bool get _hasActiveSession => client.sessions.any(
    (s) =>
        s.status == SessionStatus.running ||
        s.status == SessionStatus.waitingApproval ||
        s.needsYou,
  );

  bool get _canKeepAlive =>
      client.conn != null &&
      client.phase != Phase.unpaired &&
      !client.isSuspended;

  Map<String, Object?> _currentForegroundArgs() {
    if (_hasActiveSession) {
      final live = liveActivity.state;
      if (live.active) {
        return live.toChannelMap();
      }
      SessionSummary? target;
      for (final s in client.sessions) {
        if (s.needsYou) {
          target = s;
          break;
        }
        target ??= (s.status == SessionStatus.running ? s : null);
      }
      final isApproval = target?.needsYou ?? false;
      return {
        'status': isApproval ? 'waitingApproval' : 'running',
        'sessionId': target?.id ?? '',
        'sessionTitle': target?.title ?? 'Nomi Agent',
        'hostName': client.conn?.hostname ?? '',
        'backend': target?.backend ?? '',
        'stepSummary': '',
        'badgeText': '',
        'canQuickApprove': false,
      };
    }
    final isEn = prefs.language == 'en';
    return {
      'status': 'keepalive',
      'sessionId': '',
      'sessionTitle': 'Nomi',
      'hostName': client.conn?.hostname ?? '',
      'backend': '',
      'stepSummary': isEn ? 'Keeping connection alive' : '后台保持连接',
      'badgeText': '',
      'canQuickApprove': false,
    };
  }

  static bool _shallowMapEquals(
    Map<String, Object?>? a,
    Map<String, Object?> b,
  ) {
    if (a == null || a.length != b.length) return false;
    for (final e in b.entries) {
      if (!a.containsKey(e.key) || a[e.key] != e.value) return false;
    }
    return true;
  }

  Future<void> _syncAndroidPolicy() async {
    if (_disposed || !_isAndroid) return;
    final armed = _canKeepAlive;
    final hasActive = _hasActiveSession;
    final phase = client.phase;
    final args = _currentForegroundArgs();
    if (_lastPolicyArmed == armed &&
        _lastPolicyHasActive == hasActive &&
        _lastPolicyPhase == phase &&
        _shallowMapEquals(_lastPolicyArgs, args)) {
      return;
    }
    _lastPolicyArmed = armed;
    _lastPolicyHasActive = hasActive;
    _lastPolicyPhase = phase;
    _lastPolicyArgs = Map<String, Object?>.unmodifiable(args);
    final ok = await _invokeBool('setKeepAlivePolicy', {
      'armed': armed,
      'hasActiveSession': hasActive,
      'args': args,
    });
    if (!ok) {
      _lastPolicyArmed = null;
      _lastPolicyHasActive = null;
      _lastPolicyPhase = null;
      _lastPolicyArgs = null;
    }
  }

  Future<void> onAppPause() async {
    if (_disposed || _inBackground) return;
    _inBackground = true;
    _abortedByResume = false;
    _snapshotSessionStates();
    // Mark workbench hidden BEFORE syncing island so approvals can surface on
    // Dynamic Island / 流体云 while backgrounded (desktop ShouldShow).
    liveActivity.setWorkbenchVisible(false);
    liveActivity.syncNow();
    if (!_canKeepAlive) {
      return;
    }

    if (_isAndroid) {
      // Start FGS immediately — do NOT await capability refresh first.
      // ColorOS/MIUI can freeze the process within ~5s; delaying start was a regression.
      // H1: never cancel grace / mark running solely because startForegroundService was
      // requested — only a real start (STARTED callback or isForegroundServiceRunning).
      if (!_androidFgRunning) {
        final requested = await _startAndroidForegroundService();
        if (_disposed || !_inBackground) {
          if (requested || _androidFgRunning) {
            unawaited(_stopAndroidForegroundService());
          }
          return;
        }
        if (requested) {
          await _confirmAndroidForegroundRunning();
        }
      }
      // Refresh battery bit in the background; re-evaluate grace when it arrives.
      unawaited(_refreshBatteryAndReconcileGrace());
      if (_androidFgRunning &&
          (_hasActiveSession || _shouldPersistAndroidIdleKeepAlive)) {
        _graceTimer?.cancel();
        _graceTimer = null;
        return;
      }
      // Keep grace as fallback while FGS is still promoting (or if start was denied).
      _startGraceTimer();
      return;
    }

    if (_isIOS || _isOhos) {
      if (_isOhos && _hasActiveSession) {
        final started = await _startAndroidForegroundService();
        if (_disposed || !_inBackground) {
          if (started) unawaited(_stopAndroidForegroundService());
          return;
        }
        if (started) {
          _androidFgRunning = true;
          return;
        }
      }
      _iosBgTaskActive = await _beginIosBackgroundTask();
      if (_disposed || !_inBackground) {
        if (_iosBgTaskActive) unawaited(_endIosBackgroundTask());
        return;
      }
      _startGraceTimer();
      return;
    }

    _startGraceTimer();
  }

  Future<void> _refreshBatteryAndReconcileGrace() async {
    await liveActivity.refreshCapabilities();
    if (_disposed || !_inBackground || !_isAndroid) return;
    // Only cancel grace when an actual FGS is holding the process.
    // Active sessions without FGS still need the short grace → pause fallback.
    if (_androidFgRunning &&
        (_hasActiveSession || _shouldPersistAndroidIdleKeepAlive)) {
      _graceTimer?.cancel();
      _graceTimer = null;
      return;
    }
    if (!_androidFgRunning && _graceTimer == null && _canKeepAlive) {
      _startGraceTimer();
    }
  }

  Future<void> onAppResume() async {
    if (_disposed) return;
    _inBackground = false;
    _graceTimer?.cancel();
    _graceTimer = null;
    liveActivity.setWorkbenchVisible(true);

    if (_iosBgTaskActive) {
      await _endIosBackgroundTask();
    }
    if (_androidFgRunning || _androidFgRequested) {
      if (!_androidFgRunning) _abortedByResume = true;
      await _stopAndroidForegroundService();
    }
    // Always re-apply island policy on resume (quiet while viewing current session).
    liveActivity.syncNow();
    if (_disposed || _inBackground) return;
    client.resume();
    unawaited(_syncAndroidPolicy());
  }

  /// When battery optimization is ignored, keep the Android FGS up while idle
  /// (unless an explicit [androidIdleGraceDuration] cap was provided).
  bool get _shouldPersistAndroidIdleKeepAlive =>
      _isAndroid &&
      liveActivity.ignoringBatteryOptimizations &&
      androidIdleGraceDuration == null;

  Duration _effectiveGraceDuration() {
    if (_isAndroid &&
        _androidFgRunning &&
        liveActivity.ignoringBatteryOptimizations &&
        androidIdleGraceDuration != null) {
      return androidIdleGraceDuration!;
    }
    return graceDuration;
  }

  void _startGraceTimer() {
    _graceTimer?.cancel();
    _graceTimer = Timer(_effectiveGraceDuration(), () {
      unawaited(_pauseAndCleanup());
    });
  }

  Future<void> _pauseAndCleanup() async {
    _graceTimer?.cancel();
    _graceTimer = null;
    if (_disposed || !_inBackground) return;
    liveActivity.syncNow();
    if (_androidFgRunning) {
      await _stopAndroidForegroundService();
    }
    await client.pause();
    if (_iosBgTaskActive) {
      await _endIosBackgroundTask();
    }
  }

  void _snapshotSessionStates() {
    _lastStatuses.clear();
    _lastNeedsYou.clear();
    for (final s in client.sessions) {
      _lastStatuses[s.id] = s.status;
      if (s.needsYou) _lastNeedsYou.add(s.id);
    }
  }

  void _onPrefsChanged() {
    unawaited(_syncAndroidPolicy());
  }

  void _onClientChanged() {
    if (_disposed) return;
    final prevStatuses = Map<String, String>.from(_lastStatuses);
    final prevNeeds = Set<String>.from(_lastNeedsYou);
    _snapshotSessionStates();
    unawaited(_syncAndroidPolicy());

    if (!_inBackground) return;

    if (prefs.taskReminders) {
      for (final s in client.sessions) {
        final wasNeeds = prevNeeds.contains(s.id);
        final prevStatus = prevStatuses[s.id];
        if (s.needsYou && !wasNeeds) {
          _notifyReminder(
            sessionId: s.id,
            kind: 'approval',
            sessionTitle: s.title,
          );
        } else if (prevStatus == SessionStatus.running &&
            s.status == SessionStatus.idle &&
            !s.needsYou) {
          _notifyReminder(
            sessionId: s.id,
            kind: 'turnDone',
            sessionTitle: s.title,
          );
        }
      }
    }

    if (_isAndroid || _isOhos) {
      if (!_canKeepAlive) {
        _graceTimer?.cancel();
        _graceTimer = null;
        if (_androidFgRunning || _androidFgRequested) {
          unawaited(_stopAndroidForegroundService());
        }
        return;
      }
      if (_hasActiveSession) {
        if (_androidFgRunning) {
          _graceTimer?.cancel();
          _graceTimer = null;
        } else {
          // Request FGS / OHOS continuous task while keeping grace armed until confirmed.
          unawaited(_requestAndroidForegroundOrGrace());
        }
      } else if (!_hasActiveSession && _graceTimer == null && _canKeepAlive) {
        if (_isAndroid && _shouldPersistAndroidIdleKeepAlive) {
          // Stay connected: user opted out of battery optimization.
          if (!_androidFgRunning) {
            unawaited(_requestAndroidForegroundOrGrace(persistIdle: true));
          }
          return;
        }
        _startGraceTimer();
      }
    }
  }

  void _onReminder(ReminderNotice notice) {
    if (_disposed || !_inBackground || !prefs.taskReminders) return;
    String title = '';
    for (final s in client.sessions) {
      if (s.id == notice.sessionId) {
        title = s.title;
        break;
      }
    }
    if (notice.botId.isNotEmpty) {
      for (final bot in client.bots) {
        if (bot.id == notice.botId) {
          title = bot.name;
          break;
        }
      }
    }
    _notifyReminder(
      sessionId: notice.sessionId,
      kind: notice.kind,
      botId: notice.botId,
      itemId: notice.itemId,
      sessionTitle: title,
    );
  }

  void _notifyReminder({
    required String sessionId,
    required String kind,
    String botId = '',
    String itemId = '',
    String sessionTitle = '',
  }) {
    if ((sessionId.isEmpty && botId.isEmpty) ||
        (kind != 'approval' && kind != 'turnDone' && kind != 'botFailure')) {
      return;
    }
    final key = jsonEncode([sessionId, kind, botId, itemId]);
    final now = DateTime.now();
    final last = _recentNotified[key];
    if (last != null && now.difference(last) < const Duration(seconds: 5)) {
      return;
    }
    _recentNotified[key] = now;
    if (_recentNotified.length > 128) {
      _recentNotified.removeWhere(
        (_, ts) => now.difference(ts) > const Duration(minutes: 5),
      );
    }

    final isEn = prefs.language == 'en';
    final cleanTitle = sessionTitle.trim();
    final String body;
    if (kind == 'approval') {
      if (cleanTitle.isNotEmpty) {
        body = isEn
            ? '$cleanTitle · Action waiting for your approval'
            : '$cleanTitle · 有一个操作等你批准';
      } else {
        body = isEn ? 'Action waiting for your approval' : '有一个操作在等你批准';
      }
    } else if (kind == 'botFailure') {
      final alert = isEn ? 'Bot run failed. View details.' : 'Bot 执行失败，请查看详情';
      body = cleanTitle.isEmpty ? alert : '$cleanTitle · $alert';
    } else {
      if (cleanTitle.isNotEmpty) {
        body = isEn ? '$cleanTitle · Turn finished' : '$cleanTitle · 本轮已完成';
      } else {
        body = isEn ? 'Turn finished' : '本轮已完成';
      }
    }
    // Native notifications use sessionId for both identity and click routing.
    // Include the item and kind so parallel Bot reminders remain distinct there too.
    final route = botId.isEmpty
        ? sessionId
        : Uri(
            scheme: 'bot',
            path: botId,
            queryParameters: {
              'kind': kind,
              if (itemId.isNotEmpty) 'itemId': itemId,
            },
          ).toString();
    unawaited(
      _invokeBool('notifyReminder', {
        'sessionId': route,
        'kind': kind,
        if (botId.isNotEmpty) 'botId': botId,
        if (itemId.isNotEmpty) 'itemId': itemId,
        'title': 'Nomi',
        'body': body,
      }),
    );
  }

  Future<bool> _startAndroidForegroundService() async {
    _androidFgRequested = true;
    final ok = await _invokeBool(
      'startForegroundService',
      _currentForegroundArgs(),
    );
    if (!ok) _androidFgRequested = false;
    return ok;
  }

  /// True only when the native service has already called startForeground.
  Future<bool> _confirmAndroidForegroundRunning() async {
    final running = await _invokeBool('isForegroundServiceRunning');
    if (running) _androidFgRunning = true;
    return running;
  }

  /// Request FGS; on hard failure immediately (re)start grace. Do not mark running
  /// until confirmed — STARTED callback may arrive later.
  Future<void> _requestAndroidForegroundOrGrace({
    bool persistIdle = false,
  }) async {
    if (_disposed || !_inBackground) return;
    if (_graceTimer == null) _startGraceTimer();
    final requested = await _startAndroidForegroundService();
    if (_disposed || !_inBackground) return;
    if (!requested) {
      // H2: start denied — ensure grace is armed.
      if (_graceTimer == null) _startGraceTimer();
      return;
    }
    if (await _confirmAndroidForegroundRunning()) {
      if (_hasActiveSession ||
          persistIdle ||
          _shouldPersistAndroidIdleKeepAlive) {
        _graceTimer?.cancel();
        _graceTimer = null;
      }
    }
    // else: leave grace running until onForegroundServiceStarted / Failed
  }

  Future<void> _stopAndroidForegroundService() async {
    _androidFgRunning = false;
    _androidFgRequested = false;
    await _invokeBool('stopForegroundService');
  }

  Future<bool> _beginIosBackgroundTask() => _invokeBool('beginBackgroundTask');

  Future<void> _endIosBackgroundTask() async {
    _iosBgTaskActive = false;
    await _invokeBool('endBackgroundTask');
  }

  Future<bool> _invokeBool(String method, [Object? arguments]) async {
    if (_disposed) return false;
    try {
      return (await _channel.invokeMethod<Object?>(method, arguments)) == true;
    } on Object {
      return false;
    }
  }

  Future<Object?> _handlePlatformCall(MethodCall call) async {
    if (_disposed) return null;
    if (call.method == 'onForegroundServiceStarted') {
      if (!_inBackground && _abortedByResume) {
        _abortedByResume = false;
        unawaited(_stopAndroidForegroundService());
        return null;
      }
      _androidFgRunning = true;
      _androidFgRequested = false;
      if (_inBackground &&
          _canKeepAlive &&
          (_hasActiveSession || _shouldPersistAndroidIdleKeepAlive)) {
        _graceTimer?.cancel();
        _graceTimer = null;
      }
      return null;
    }
    if (call.method == 'onForegroundServiceStopped') {
      _androidFgRunning = false;
      _androidFgRequested = false;
      return null;
    }
    if (call.method == 'onForegroundServiceFailed') {
      _androidFgRunning = false;
      _androidFgRequested = false;
      if (_inBackground && _canKeepAlive && _graceTimer == null) {
        // FGS failed to promote; fall back to the short grace window then pause cleanly.
        _startGraceTimer();
      }
      return null;
    }
    if (call.method == 'onBackgroundExpiring') {
      _graceTimer?.cancel();
      _graceTimer = null;
      if (_inBackground) {
        liveActivity.syncNow();
        await client.pause();
      }
      if (_iosBgTaskActive) {
        await _endIosBackgroundTask();
      }
    }
    return null;
  }

  void dispose() {
    if (_disposed) return;
    _disposed = true;
    _graceTimer?.cancel();
    _graceTimer = null;
    client.changed.unlisten(_onClientChanged);
    prefs.changed.unlisten(_onPrefsChanged);
    unawaited(_reminderSub?.cancel());
    try {
      _channel.setMethodCallHandler(null);
    } on Object {
      // Ignore cleanup errors in headless tests.
    }
  }
}
