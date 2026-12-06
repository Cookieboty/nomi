import 'dart:async';
import 'dart:io';

import 'package:flutter/services.dart';

import '../core/client.dart';
import '../core/models.dart';
import '../core/signal.dart';
import '../ui/prefs.dart';
import 'island_policy.dart';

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
  final String status; // 'waitingApproval' | 'running' | 'idle'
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
    MethodChannel? channel,
  }) : _channel = channel ?? const MethodChannel('nomi/live_activity') {
    _channel.setMethodCallHandler(_handleCall);
    client.changed.listen(_recompute);
    prefs.changed.listen(_recompute);
    _recompute();
    unawaited(refreshCapabilities());
  }

  final NomiClient client;
  final Prefs prefs;
  final LiveNotificationActionCallback? onQuickAction;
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
  bool _wasActiveOnPlatform = false;
  bool _disposed = false;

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
    if (_disposed || !Platform.isAndroid || !prefs.liveIsland || _autoRequestedPermission) return;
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

  void _attachOpenStreamListener() {
    final current = client.open;
    final id = current?.id;
    if (id == _observedStreamId) return;
    _observedStreamId = id;
    current?.changed.listen(_recompute);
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

  LiveIslandState _computeState() {
    if (!prefs.liveIsland || client.phase == Phase.loading || client.phase == Phase.unpaired) {
      return LiveIslandState.empty;
    }
    final list = client.sessions;
    if (list.isEmpty) return LiveIslandState.empty;

    final approvals = list.where((x) => x.needsYou).toList();
    final running = list.where((x) => x.status == SessionStatus.running && !x.needsYou).toList();
    // Desktop ClassProgress never surfaces on the island; only actionable (and alerts) do
    // while the workbench is visible, and non-progress classes when it is hidden.
    // Running-only therefore never becomes Live Updates / Dynamic Island / 流体云 content.
    if (approvals.isEmpty) {
      return LiveIslandState.empty;
    }

    // Pick the first approval that ShouldShow allows under the current screen.
    SessionSummary? target;
    for (final s in approvals) {
      final ok = shouldShowIsland(
        classification: IslandClass.actionable,
        sessionId: s.id,
        screen: _screen,
      );
      if (ok) {
        target = s;
        break;
      }
    }
    if (target == null) {
      return LiveIslandState.empty;
    }

    var step = '';
    var canQuick = true;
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

    final isEn = prefs.language == 'en';
    final badge = approvals.length > 1
        ? (isEn ? 'Approve · ${approvals.length}' : '待确认 · ${approvals.length}')
        : (isEn ? 'Approve' : '待确认');
    final host = client.conn?.hostname ?? '';
    return LiveIslandState(
      active: true,
      status: SessionStatus.waitingApproval,
      sessionId: target.id,
      sessionTitle: target.title,
      backend: target.backend,
      hostName: host,
      stepSummary: step.length > 80 ? '${step.substring(0, 77)}…' : step,
      runningCount: running.length,
      approvalCount: approvals.length,
      canQuickApprove: canQuick,
      badgeText: badge,
      updatedAtMs: target.updatedAt > 0 ? target.updatedAt : DateTime.now().millisecondsSinceEpoch,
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
    client.changed.unlisten(_recompute);
    prefs.changed.unlisten(_recompute);
    try {
      _channel.setMethodCallHandler(null);
    } on Object {
      // Ignore cleanup errors.
    }
  }
}
