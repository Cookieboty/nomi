import 'dart:async';
import 'dart:io';

import 'package:flutter/services.dart';

import '../core/client.dart';
import '../core/models.dart';
import '../core/session_stream.dart';
import '../core/signal.dart';
import '../ui/prefs.dart';
import 'island_policy.dart';
import 'platform_env.dart';

typedef LiveNotificationActionCallback = FutureOr<void> Function(String action, String sessionId);

/// Immutable snapshot mirrored to iOS Dynamic Island (ActivityKit), Android Live Updates,
/// and the in-app floating [LiveIslandBar].
class LiveIslandState {
  const LiveIslandState({
    this.active = false,
    this.status = 'idle',
    this.sessionId = '',
    this.sessionTitle = '',
    this.backend = '',
    this.hostName = '',
    this.stepSummary = '',
    this.runningCount = 0,
    this.approvalCount = 0,
    this.canQuickApprove = false,
    this.badgeText = '',
    this.updatedAtMs = 0,
  });

  final bool active;
  final String status; // waitingApproval | done | error | failed | …
  final String sessionId;
  final String sessionTitle;
  final String backend;
  final String hostName;
  final String stepSummary;
  final int runningCount;
  final int approvalCount;
  final bool canQuickApprove;
  final String badgeText;
  final int updatedAtMs;

  static const empty = LiveIslandState();

  Map<String, Object?> toChannelMap() => {
    'status': status,
    'sessionId': sessionId,
    'sessionTitle': sessionTitle,
    'backend': backend,
    'hostName': hostName,
    'stepSummary': stepSummary,
    'runningCount': runningCount,
    'approvalCount': approvalCount,
    'canQuickApprove': canQuickApprove,
    'badgeText': badgeText,
    'updatedAtMs': updatedAtMs,
  };

  @override
  bool operator ==(Object other) =>
      identical(this, other) ||
      other is LiveIslandState &&
          active == other.active &&
          status == other.status &&
          sessionId == other.sessionId &&
          sessionTitle == other.sessionTitle &&
          backend == other.backend &&
          hostName == other.hostName &&
          stepSummary == other.stepSummary &&
          runningCount == other.runningCount &&
          approvalCount == other.approvalCount &&
          canQuickApprove == other.canQuickApprove &&
          badgeText == other.badgeText;

  @override
  int get hashCode => Object.hash(
    active,
    status,
    sessionId,
    sessionTitle,
    backend,
    hostName,
    stepSummary,
    runningCount,
    approvalCount,
    canQuickApprove,
    badgeText,
  );
}

/// Synchronises live session progress & pending approvals with Dynamic Island / Android Live Updates.
class LiveActivityController {
  LiveActivityController({
    required this.client,
    required this.prefs,
    this.onQuickAction,
    this.onOpenSession,
    MethodChannel? channel,
  }) : _channel = channel ?? const MethodChannel('nomi/live_activity') {
    _channel.setMethodCallHandler(_handleCall);
    _snapshotStatuses();
    client.changed.listen(_onClientChanged);
    prefs.changed.listen(_recompute);
    _recompute();
    unawaited(refreshCapabilities());
  }

  final NomiClient client;
  final Prefs prefs;
  final LiveNotificationActionCallback? onQuickAction;
  final FutureOr<void> Function(String sessionId)? onOpenSession;
  final MethodChannel _channel;
  final Signal changed = Signal();

  LiveIslandState _state = LiveIslandState.empty;
  LiveIslandState get state => _state;

  String? _activeSessionId;
  String? get activeSessionId => _activeSessionId;

  /// Mirrors desktop `Screen.WorkbenchVisible`: app UI is on-screen (not backgrounded).
  bool _workbenchVisible = true;
  bool get workbenchVisible => _workbenchVisible;

  bool notificationGranted = true;
  bool canPostPromoted = false;
  bool nativeLiveUpdatesSupported = false;
  bool ignoringBatteryOptimizations = false;
  String oemFamily = '';
  String manufacturer = '';
  String brand = '';
  int sdkInt = 0;
  bool _autoRequestedPermission = false;

  String? _observedStreamId;
  SessionStream? _observedStream;
  bool _wasActiveOnPlatform = false;
  bool _disposed = false;

  /// Turn-finished events have no lasting session status on mobile (idle ≠ done).
  /// Keep a short-lived completion candidate so the island can mirror desktop
  /// ClassCompletion while the workbench is hidden / unfocused.
  static const _completionTtl = Duration(seconds: 60);
  final Map<String, _TransientIsland> _transients = {};
  final Map<String, String> _lastStatuses = {};
  Timer? _transientTimer;

  void setActiveSession(String? sessionId) {
    final normalized = (sessionId ?? '').isEmpty ? null : sessionId;
    if (_activeSessionId == normalized) return;
    _activeSessionId = normalized;
    scheduleMicrotask(() {
      if (_disposed) return;
      changed.notify();
      _recompute();
    });
  }

  /// App entered foreground/background. Drives the same gate as desktop `islandScreenOf`.
  void setWorkbenchVisible(bool visible) {
    if (_workbenchVisible == visible) return;
    _workbenchVisible = visible;
    scheduleMicrotask(() {
      if (_disposed) return;
      changed.notify();
      _recompute(forcePlatform: true);
    });
  }

  IslandScreen get _screen => IslandScreen(
        workbenchVisible: _workbenchVisible,
        foregroundSession: _activeSessionId ?? '',
      );

  Future<bool> isSupported() async {
    if (_disposed) return false;
    try {
      return (await _channel.invokeMethod<Object?>('isSupported')) == true;
    } on Object {
      return false;
    }
  }

  Future<bool> requestPermission() async {
    if (_disposed) return false;
    try {
      final granted = (await _channel.invokeMethod<Object?>('requestPermission')) == true;
      await refreshCapabilities();
      return granted;
    } on Object {
      return false;
    }
  }

  Future<void> refreshCapabilities() async {
    if (_disposed) return;
    try {
      final raw = await _channel.invokeMethod<Object?>('getCapabilities');
      if (raw is Map) {
        _applyCapabilities(raw);
      }
    } on Object {
      // Headless widget tests / unsupported platforms: keep defaults.
    }
  }

  void _applyCapabilities(Map<Object?, Object?> raw) {
    final prevGranted = notificationGranted;
    final nextNotif = raw['notificationGranted'] is bool ? raw['notificationGranted'] as bool : notificationGranted;
    final nextPromoted = raw['canPostPromoted'] is bool ? raw['canPostPromoted'] as bool : canPostPromoted;
    final nextNative = raw['nativeLiveUpdates'] is bool ? raw['nativeLiveUpdates'] as bool : nativeLiveUpdatesSupported;
    final nextBattery = raw['ignoringBatteryOptimizations'] is bool
        ? raw['ignoringBatteryOptimizations'] as bool
        : ignoringBatteryOptimizations;
    final nextOem = raw['oemFamily'] is String ? raw['oemFamily'] as String : oemFamily;
    final nextManufacturer = raw['manufacturer'] is String ? raw['manufacturer'] as String : manufacturer;
    final nextBrand = raw['brand'] is String ? raw['brand'] as String : brand;
    final nextSdk = raw['sdkInt'] is int
        ? raw['sdkInt'] as int
        : (raw['sdkInt'] is num ? (raw['sdkInt'] as num).toInt() : sdkInt);

    final diff =
        nextNotif != notificationGranted ||
        nextPromoted != canPostPromoted ||
        nextNative != nativeLiveUpdatesSupported ||
        nextBattery != ignoringBatteryOptimizations ||
        nextOem != oemFamily ||
        nextManufacturer != manufacturer ||
        nextBrand != brand ||
        nextSdk != sdkInt;
    notificationGranted = nextNotif;
    canPostPromoted = nextPromoted;
    nativeLiveUpdatesSupported = nextNative;
    ignoringBatteryOptimizations = nextBattery;
    oemFamily = nextOem;
    manufacturer = nextManufacturer;
    brand = nextBrand;
    sdkInt = nextSdk;
    if (diff && !_disposed) {
      changed.notify();
    }
    if (!prevGranted && notificationGranted && _state.active) {
      syncNow();
    }
  }

  Future<void> ensurePermissionIfNeeded() async {
    if (_disposed ||
        (!Platform.isAndroid && !Platform.isIOS && !isOhosPlatform) ||
        (!prefs.liveIsland && !prefs.taskReminders) ||
        _autoRequestedPermission) {
      return;
    }
    await refreshCapabilities();
    if (_disposed || notificationGranted) return;
    _autoRequestedPermission = true;
    await requestPermission();
  }

  Future<bool> openPromotedSettings() async {
    if (_disposed) return false;
    try {
      return (await _channel.invokeMethod<Object?>('openPromotedSettings')) == true;
    } on Object {
      return false;
    }
  }

  Future<bool> requestIgnoreBatteryOptimizations() async {
    if (_disposed) return false;
    try {
      return (await _channel.invokeMethod<Object?>('requestIgnoreBatteryOptimizations')) == true;
    } on Object {
      return false;
    }
  }

  Future<bool> openAppDetailsSettings() async {
    if (_disposed) return false;
    try {
      return (await _channel.invokeMethod<Object?>('openAppDetailsSettings')) == true;
    } on Object {
      return false;
    }
  }

  /// Opens OEM auto-start / background activity screens when available, else app details.
  Future<bool> openOemBackgroundSettings() async {
    if (_disposed) return false;
    try {
      return (await _channel.invokeMethod<Object?>('openOemBackgroundSettings')) == true;
    } on Object {
      return openAppDetailsSettings();
    }
  }

  void syncNow() {
    _recompute(forcePlatform: true);
  }

  void _onObservedStreamChanged() {
    _recompute();
  }

  void _attachOpenStreamListener() {
    final current = client.open;
    final id = current?.id;
    if (identical(current, _observedStream) && id == _observedStreamId) return;
    _observedStream?.changed.unlisten(_onObservedStreamChanged);
    _observedStream = current;
    _observedStreamId = id;
    current?.changed.listen(_onObservedStreamChanged);
  }

  void _recompute({bool forcePlatform = false}) {
    if (_disposed) return;
    _attachOpenStreamListener();
    final next = _computeState();
    final stateChanged = next != _state;
    _state = next;
    if (stateChanged) {
      changed.notify();
    }
    if (stateChanged || forcePlatform) {
      if (next.active) {
        _wasActiveOnPlatform = true;
        unawaited(_pushSync(next));
      } else if (_wasActiveOnPlatform) {
        _wasActiveOnPlatform = false;
        unawaited(_pushEnd());
      }
    }
  }

  void _snapshotStatuses() {
    _lastStatuses
      ..clear()
      ..addEntries(client.sessions.map((s) => MapEntry(s.id, s.status)));
  }

  void _onClientChanged() {
    if (_disposed) return;
    final prev = Map<String, String>.from(_lastStatuses);
    _snapshotStatuses();
    final now = DateTime.now();
    for (final s in client.sessions) {
      final was = prev[s.id];
      if (was == SessionStatus.running &&
          s.status == SessionStatus.idle &&
          !s.needsYou) {
        // Desktop ClassCompletion (turn finished). Session status itself is idle;
        // surface as status=done for the island TTL window.
        _transients[s.id] = _TransientIsland(
          classification: IslandClass.completion,
          status: 'done',
          title: s.title,
          backend: s.backend,
          expiresAt: now.add(_completionTtl),
        );
      }
      if (s.status == SessionStatus.error || s.status == 'failed') {
        _transients[s.id] = _TransientIsland(
          classification: IslandClass.alert,
          status: s.status == SessionStatus.error ? 'error' : 'failed',
          title: s.title,
          backend: s.backend,
          expiresAt: now.add(_completionTtl),
        );
      }
    }
    _purgeTransients(now);
    _scheduleTransientExpiry();
    _recompute();
  }

  void _purgeTransients(DateTime now) {
    _transients.removeWhere((_, t) => !t.expiresAt.isAfter(now));
  }

  void _scheduleTransientExpiry() {
    _transientTimer?.cancel();
    _transientTimer = null;
    if (_transients.isEmpty) return;
    final next = _transients.values.map((t) => t.expiresAt).reduce((a, b) => a.isBefore(b) ? a : b);
    final wait = next.difference(DateTime.now());
    _transientTimer = Timer(wait.isNegative ? Duration.zero : wait, () {
      if (_disposed) return;
      _purgeTransients(DateTime.now());
      _scheduleTransientExpiry();
      _recompute(forcePlatform: true);
    });
  }

  LiveIslandState _computeState() {
    if (!prefs.liveIsland || client.phase == Phase.loading || client.phase == Phase.unpaired) {
      return LiveIslandState.empty;
    }
    final list = client.sessions;
    final running = list.where((x) => x.status == SessionStatus.running && !x.needsYou).toList();
    final approvals = list.where((x) => x.needsYou).toList();
    final now = DateTime.now();
    _purgeTransients(now);

    // Priority mirrors urgency: actionable → alert → completion. Never progress.
    // Gate each candidate with desktop ShouldShow.
    ({
      IslandClass classification,
      String status,
      String sessionId,
      SessionSummary? session,
      _TransientIsland? transient,
    })? picked;

    for (final s in approvals) {
      if (shouldShowIsland(
        classification: IslandClass.actionable,
        sessionId: s.id,
        screen: _screen,
      )) {
        picked = (
          classification: IslandClass.actionable,
          status: SessionStatus.waitingApproval,
          sessionId: s.id,
          session: s,
          transient: null,
        );
        break;
      }
    }

    if (picked == null) {
      for (final s in list.where((x) => x.status == SessionStatus.error || x.status == 'failed')) {
        final c = classifyIsland(status: s.status);
        if (shouldShowIsland(classification: c, sessionId: s.id, screen: _screen)) {
          picked = (
            classification: c,
            status: s.status,
            sessionId: s.id,
            session: s,
            transient: null,
          );
          break;
        }
      }
    }

    if (picked == null) {
      final entries = _transients.entries.toList()
        ..sort((a, b) => b.value.expiresAt.compareTo(a.value.expiresAt));
      for (final e in entries) {
        if (e.value.classification == IslandClass.actionable) continue;
        if (!shouldShowIsland(
          classification: e.value.classification,
          sessionId: e.key,
          screen: _screen,
        )) {
          continue;
        }
        SessionSummary? session;
        for (final s in list) {
          if (s.id == e.key) {
            session = s;
            break;
          }
        }
        picked = (
          classification: e.value.classification,
          status: e.value.status,
          sessionId: e.key,
          session: session,
          transient: e.value,
        );
        break;
      }
    }

    if (picked == null) {
      if (client.supportsBots && client.pendingBotInboxCount > 0 && !_screen.workbenchVisible) {
        final first = client.botInbox.firstOrNull;
        final isEn = prefs.language == 'en';
        final botRunning = client.bots.fold(0, (sum, b) => sum + b.runningCount);
        final count = client.pendingBotInboxCount;
        return LiveIslandState(
          active: true,
          status: SessionStatus.waitingApproval,
          sessionId: first != null ? 'bot:${first.botId}' : '',
          sessionTitle: first != null && first.botName.isNotEmpty
              ? first.botName
              : (isEn ? 'Bot Approval' : 'Bot 审批'),
          backend: 'nomi',
          hostName: client.conn?.hostname ?? '',
          stepSummary: first?.summary ?? '',
          runningCount: running.length + botRunning,
          approvalCount: count,
          canQuickApprove: false,
          badgeText: count > 1
              ? (isEn ? 'Approve · $count' : '待审批 · $count')
              : (isEn ? 'Approve' : '待审批'),
          updatedAtMs: first?.createdAt ?? DateTime.now().millisecondsSinceEpoch,
        );
      }
      return LiveIslandState.empty;
    }

    final target = picked.session;
    final sessionId = picked.sessionId;
    final title = (target?.title.isNotEmpty ?? false)
        ? target!.title
        : (picked.transient?.title ?? '');
    final backend = (target?.backend.isNotEmpty ?? false)
        ? target!.backend
        : (picked.transient?.backend ?? '');

    var step = '';
    var canQuick = false;
    if (picked.classification == IslandClass.actionable && target != null) {
      canQuick = true;
      final open = client.open;
      if (open != null && open.id == target.id) {
        if (open.approvals.isNotEmpty) {
          final ap = open.approvals.first;
          canQuick = ap.id != 'pending-plan' && (!ap.isPlan || ap.canApprovePlan);
          step = ap.toolName.isNotEmpty ? ap.toolName : ap.summary;
        } else if (open.messages.isNotEmpty) {
          for (var i = open.messages.length - 1; i >= 0; i--) {
            final m = open.messages[i];
            if (m.trace.isNotEmpty) {
              final lastTrace = m.trace.last;
              step = lastTrace.title.isNotEmpty ? lastTrace.title : lastTrace.name;
              if (step.isNotEmpty) break;
            }
            if (m.role == 'tool' && m.text.isNotEmpty) {
              step = m.text.split('\n').first.trim();
              break;
            }
            if (m.role == 'assistant' && m.text.trim().isNotEmpty) {
              step = m.text.trim().split('\n').first.trim();
              break;
            }
          }
        }
      }
    }

    final isEn = prefs.language == 'en';
    final badge = switch (picked.classification) {
      IslandClass.actionable => approvals.length > 1
          ? (isEn ? 'Approve · ${approvals.length}' : '待确认 · ${approvals.length}')
          : (isEn ? 'Approve' : '待确认'),
      IslandClass.alert => isEn ? 'Failed' : '失败',
      IslandClass.completion => isEn ? 'Done' : '完成',
      IslandClass.progress || IslandClass.other => '',
    };

    final host = client.conn?.hostname ?? '';
    final updatedAt = target != null && target.updatedAt > 0
        ? target.updatedAt
        : DateTime.now().millisecondsSinceEpoch;
    return LiveIslandState(
      active: true,
      status: picked.status,
      sessionId: sessionId,
      sessionTitle: title,
      backend: backend,
      hostName: host,
      stepSummary: step.length > 80 ? '${step.substring(0, 77)}…' : step,
      runningCount: running.length,
      approvalCount: approvals.length,
      canQuickApprove: canQuick,
      badgeText: badge,
      updatedAtMs: updatedAt,
    );
  }

  Future<void> _pushSync(LiveIslandState st) async {
    try {
      await _channel.invokeMethod<void>('sync', st.toChannelMap());
    } on Object {
      // Headless widget tests / unsupported OS: ignore.
    }
  }

  Future<void> _pushEnd() async {
    try {
      await _channel.invokeMethod<void>('end');
    } on Object {
      // Headless widget tests / unsupported OS: ignore.
    }
  }

  Future<Object?> _handleCall(MethodCall call) async {
    if (_disposed) return null;
    if (call.method == 'onCapabilitiesChanged') {
      final args = call.arguments;
      if (args is Map) {
        _applyCapabilities(args);
      }
      return null;
    }
    if (call.method == 'onOpenSession') {
      final args = call.arguments;
      if (args is Map) {
        final sessionId = '${args['sessionId'] ?? ''}';
        if (sessionId.isNotEmpty) {
          await onOpenSession?.call(sessionId);
        }
      }
      return null;
    }
    if (call.method == 'onNotificationAction') {
      final args = call.arguments;
      if (args is Map) {
        final action = '${args['action'] ?? ''}';
        final sessionId = '${args['sessionId'] ?? ''}';
        if ((action == 'approve' || action == 'reject') && sessionId.isNotEmpty) {
          await onQuickAction?.call(action, sessionId);
        }
      }
    }
    return null;
  }

  void dispose() {
    if (_disposed) return;
    _disposed = true;
    _transientTimer?.cancel();
    _transientTimer = null;
    _observedStream?.changed.unlisten(_onObservedStreamChanged);
    _observedStream = null;
    _observedStreamId = null;
    client.changed.unlisten(_onClientChanged);
    prefs.changed.unlisten(_recompute);
    try {
      _channel.setMethodCallHandler(null);
    } on Object {
      // Ignore cleanup errors.
    }
  }
}

class _TransientIsland {
  const _TransientIsland({
    required this.classification,
    required this.status,
    required this.title,
    required this.backend,
    required this.expiresAt,
  });

  final IslandClass classification;
  final String status;
  final String title;
  final String backend;
  final DateTime expiresAt;
}
