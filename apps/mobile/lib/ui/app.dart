import 'dart:async';

import 'package:material_ui/material_ui.dart';

import '../core/client.dart';
import '../core/errors.dart';
import '../core/models.dart';
import '../platform/background_keep_alive.dart';
import '../platform/live_activity.dart';
import '../platform/network_monitor.dart';
import '../platform/speech.dart';
import 'bot_approval_card.dart';
import 'bot_chat_screen.dart';
import 'format.dart';
import 'haptics.dart';
import 'home_screen.dart';
import 'live_island.dart';
import 'pair_screen.dart';
import 'prefs.dart';
import 'scan_screen.dart';
import 'scope.dart';
import 'session_screen.dart';
import 'splash.dart';
import 'strings.dart';
import 'theme.dart';
import 'widgets.dart';

/// The whole app: welcome + pairing when there is no credential, the four-tab home otherwise. Deep links arrive on [links].
class NomiApp extends StatefulWidget {
  const NomiApp({
    super.key,
    required this.client,
    required this.prefs,
    this.links,
    this.scanner,
    this.liveActivity,
    this.keepAlive,
    this.speech,
    this.networkMonitor,
    this.splash = true,
    this.initialLink,
  });
  final NomiClient client;
  final Prefs prefs;
  final Stream<Uri>? links;
  final WidgetBuilder? scanner;
  final LiveActivityController? liveActivity;
  final BackgroundKeepAliveController? keepAlive;
  final SpeechInputController? speech;
  final NetworkMonitor? networkMonitor;

  /// Cold-start official splash. Tests pass false so existing flows stay instant.
  final bool splash;

  /// Link that opened the app. A pairing or reminder link skips the splash.
  final Uri? initialLink;
  @override
  State<NomiApp> createState() => _NomiAppState();
}

class _NomiAppState extends State<NomiApp> {
  final _nav = GlobalKey<NavigatorState>();
  final _messenger = GlobalKey<ScaffoldMessengerState>();
  final _pair = GlobalKey<PairScreenState>();
  late final LiveActivityController _liveActivity;
  late final bool _ownsLiveActivity;
  late final BackgroundKeepAliveController _keepAlive;
  late final bool _ownsKeepAlive;
  late final SpeechInputController _speech;
  late final bool _ownsSpeech;
  late final NetworkMonitor _networkMonitor;
  late final bool _ownsNetworkMonitor;
  StreamSubscription<Uri>? _links;
  StreamSubscription<ReminderNotice>? _reminders;
  AppLifecycleListener? _life;
  String? _pendingLink;
  String? _pendingAction;
  Uri? _pendingSessionLink;
  late bool _showSplash;
  String? _handledInitial;

  @override
  void initState() {
    super.initState();
    if (widget.liveActivity != null) {
      _liveActivity = widget.liveActivity!;
      _ownsLiveActivity = false;
    } else {
      _liveActivity = LiveActivityController(
        client: widget.client,
        prefs: widget.prefs,
        onQuickAction: (action, sid) =>
            _handleNotificationQuickAction(action, sid),
        onOpenSession: (sid) {
          if (widget.client.phase == Phase.online) {
            return _openSessionById(sid);
          }
          _pendingSessionLink = Uri(
            scheme: 'nomi-phone',
            host: 'session',
            queryParameters: {'sessionId': sid},
          );
          widget.client.resume();
          return null;
        },
      );
      _ownsLiveActivity = true;
    }
    if (widget.keepAlive != null) {
      _keepAlive = widget.keepAlive!;
      _ownsKeepAlive = false;
    } else {
      _keepAlive = BackgroundKeepAliveController(
        client: widget.client,
        prefs: widget.prefs,
        liveActivity: _liveActivity,
        // null androidIdleGraceDuration => persist FGS while battery opt is ignored
      );
      _ownsKeepAlive = true;
    }
    if (widget.speech != null) {
      _speech = widget.speech!;
      _ownsSpeech = false;
    } else {
      _speech = SpeechInputController();
      _ownsSpeech = true;
    }
    if (widget.networkMonitor != null) {
      _networkMonitor = widget.networkMonitor!;
      _ownsNetworkMonitor = false;
    } else {
      _networkMonitor = NetworkMonitor();
      _ownsNetworkMonitor = true;
    }
    _networkMonitor.start((snap) {
      widget.client.onNetworkChanged(
        hasNetwork: snap.hasNetwork,
        isLocalTransport: snap.isLocalTransport,
      );
    });

    widget.prefs.changed.listen(_rebuild);
    widget.client.changed.listen(_onClient);
    _reminders = widget.client.reminders.stream.listen(_onLiveReminder);
    final initial = widget.initialLink;
    _showSplash = widget.splash && !_isLaunchLink(initial);
    _links = widget.links?.listen((u) {
      final raw = u.toString();
      if (raw == _handledInitial) return;
      _onLink(raw);
    });
    if (initial != null) {
      _handledInitial = initial.toString();
      WidgetsBinding.instance.addPostFrameCallback(
        (_) => _onLink(_handledInitial!),
      );
    }
    // Keep-alive is driven only by pause/resume (M1). Hide/show only gates the island
    // workbench-visible bit so control-center peeks do not start/stop the FGS.
    _life = AppLifecycleListener(
      onHide: () => _liveActivity.setWorkbenchVisible(false),
      onShow: () => _liveActivity.setWorkbenchVisible(true),
      onPause: () => unawaited(_keepAlive.onAppPause()),
      onResume: () => unawaited(_keepAlive.onAppResume()),
    );
  }

  @override
  void dispose() {
    widget.prefs.changed.unlisten(_rebuild);
    widget.client.changed.unlisten(_onClient);
    if (_ownsKeepAlive) _keepAlive.dispose();
    if (_ownsLiveActivity) _liveActivity.dispose();
    if (_ownsSpeech) _speech.dispose();
    if (_ownsNetworkMonitor) _networkMonitor.dispose();
    _reminders?.cancel();
    _links?.cancel();
    _life?.dispose();
    super.dispose();
  }

  static bool _isLaunchLink(Uri? u) {
    if (u == null) return false;
    if (u.scheme == 'nomi-link' && u.host == 'v1') {
      return tryStaticLink(u.toString()) != null;
    }
    if (u.scheme != 'nomi-phone') return false;
    if (u.host == 'needs-you' ||
        u.host == 'open' ||
        u.host == 'pair' ||
        u.host == 'session' ||
        u.host == 'bot' ||
        u.host == 'bot-inbox' ||
        u.host == 'quick-approve' ||
        u.host == 'quick-reject') {
      return true;
    }
    return isConnectLink(u.toString());
  }

  void _dismissSplash() {
    if (!_showSplash) return;
    setState(() => _showSplash = false);
  }

  void _rebuild() {
    if (mounted) setState(() {});
  }

  int _kind = -1;
  static int _kindOf(Phase p) => switch (p) {
    Phase.loading => 0,
    Phase.unpaired => 1,
    _ => 2,
  };

  void _onClient() {
    final k = _kindOf(widget.client.phase);
    if (k != _kind) {
      _kind = k;
      _rebuild();
    }
    if (k != 0 && _pendingLink != null) {
      final l = _pendingLink!;
      _pendingLink = null;
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (k == 1) {
          _pair.currentState?.pairWith(l);
        } else {
          unawaited(_onLink(l));
        }
      });
    }
    if (widget.client.phase == Phase.online) {
      unawaited(_liveActivity.ensurePermissionIfNeeded());
    }
    if (widget.client.phase == Phase.online && _pendingAction != null) {
      final a = _pendingAction!;
      _pendingAction = null;
      WidgetsBinding.instance.addPostFrameCallback((_) => _runAction(a));
    }
    if (widget.client.phase == Phase.online && _pendingSessionLink != null) {
      final u = _pendingSessionLink!;
      _pendingSessionLink = null;
      WidgetsBinding.instance.addPostFrameCallback(
        (_) => unawaited(_runSessionUri(u)),
      );
    }
  }

  Future<void> _runAction(String action) async {
    final nav = _nav.currentState;
    if (nav == null) return;
    nav.popUntil((r) => r.isFirst);
    if (action != 'needs-you' || !widget.prefs.taskReminders) return;
    var needs = widget.client.sessions.where((s) => s.needsYou).toList();
    if (needs.isEmpty) {
      await widget.client.refreshSessions();
      if (!mounted) return;
      needs = widget.client.sessions.where((s) => s.needsYou).toList();
    }
    if (needs.isEmpty) {
      if (widget.client.supportsBots) {
        if (widget.client.botInbox.isEmpty) {
          await widget.client.refreshBots();
          if (!mounted) return;
        }
        final botInbox = widget.client.botInbox;
        if (botInbox.isNotEmpty) {
          if (botInbox.length == 1) {
            await _openBotById(botInbox.first.botId);
          } else {
            await nav.push(
              MaterialPageRoute<void>(
                builder: (_) => BotInboxScreen(
                  onOpenBot: (id) => unawaited(_openBotById(id)),
                ),
              ),
            );
          }
          return;
        }
      }
      return;
    }
    final ctx = _nav.currentContext;
    if (ctx == null) return;
    await nav.push(
      MaterialPageRoute<void>(
        builder: (_) => SessionScreen(summary: needs.first),
      ),
    );
  }

  void _onLiveReminder(ReminderNotice notice) {
    if (!widget.prefs.taskReminders || _keepAlive.inBackground) return;
    final messenger = _messenger.currentState;
    final ctx = _nav.currentContext;
    if (messenger == null || ctx == null) return;
    final s = S.of(ctx);
    final label = switch (notice.kind) {
      'approval' => s.liveApprovalAlert,
      'botFailure' => s.liveBotFailureAlert,
      _ => s.liveTurnDoneAlert,
    };
    messenger.hideCurrentSnackBar();
    messenger.showSnackBar(
      SnackBar(
        key: const Key('live-reminder-bar'),
        content: Text(label),
        action: SnackBarAction(
          key: const Key('live-reminder-view'),
          label: s.viewAction,
          onPressed: () {
            if (notice.botId.isNotEmpty) {
              unawaited(
                _openBotById(
                  notice.botId,
                  initialInboxItemId: notice.kind == 'approval'
                      ? notice.itemId
                      : null,
                  initialDlqItemId: notice.kind == 'botFailure'
                      ? notice.itemId
                      : null,
                ),
              );
            } else if (notice.sessionId.isNotEmpty) {
              unawaited(_openSessionById(notice.sessionId));
            }
          },
        ),
      ),
    );
  }

  Future<void> _openBotById(
    String botId, {
    String? initialInboxItemId,
    String? initialDlqItemId,
  }) async {
    final nav = _nav.currentState;
    if (nav == null || botId.isEmpty) return;
    final match = widget.client.bots.where((b) => b.id == botId).firstOrNull;
    nav.popUntil((r) => r.isFirst);
    await nav.push(
      MaterialPageRoute<void>(
        builder: (_) => BotChatScreen(
          botId: botId,
          initialBot: match,
          initialInboxItemId: initialInboxItemId,
          initialDlqItemId: initialDlqItemId,
        ),
      ),
    );
  }

  Future<void> _openSessionById(String sessionId) async {
    if (sessionId.startsWith('bot:')) {
      final route = Uri.tryParse(sessionId);
      final kind = route?.queryParameters['kind'];
      final itemId = route?.queryParameters['itemId'];
      await _openBotById(
        route?.pathSegments.join('/') ?? sessionId.substring(4),
        initialInboxItemId: kind == 'approval' ? itemId : null,
        initialDlqItemId: kind == 'botFailure' ? itemId : null,
      );
      return;
    }
    final nav = _nav.currentState;
    if (nav == null) return;
    var match = widget.client.sessions
        .where((s) => s.id == sessionId)
        .firstOrNull;
    if (match == null && widget.client.phase == Phase.online) {
      await widget.client.refreshSessions();
      if (!mounted) return;
      match = widget.client.sessions
          .where((s) => s.id == sessionId)
          .firstOrNull;
    }
    if (match == null) return;
    nav.popUntil((r) => r.isFirst);
    await nav.push(
      MaterialPageRoute<void>(builder: (_) => SessionScreen(summary: match!)),
    );
  }

  Future<void> _handleNotificationQuickAction(
    String action,
    String sessionId, {
    String? feedback,
  }) async {
    if (sessionId.isEmpty) return;
    if (widget.client.phase != Phase.online) {
      widget.client.resume();
      _pendingSessionLink = Uri(
        scheme: 'nomi-phone',
        host: action == 'approve' ? 'quick-approve' : 'quick-reject',
        queryParameters: {
          'sessionId': sessionId,
          if (feedback != null && feedback.isNotEmpty) 'feedback': feedback,
        },
      );
      return;
    }
    unawaited(NomiHaptics.medium());
    final ctx = _nav.currentContext;
    final messenger = _messenger.currentState;
    final s = ctx != null ? S.of(ctx) : null;
    final approve = action == 'approve';
    try {
      final handled = await widget.client.quickAnswerSession(
        sessionId,
        approve: approve,
        feedback: feedback,
      );
      if (!mounted) return;
      if (handled) {
        if (s != null && messenger != null) {
          messenger.hideCurrentSnackBar();
          messenger.showSnackBar(
            SnackBar(
              content: Text(approve ? s.quickApproveDone : s.quickRejectDone),
            ),
          );
        }
      } else {
        if (s != null && messenger != null) {
          messenger.hideCurrentSnackBar();
          messenger.showSnackBar(SnackBar(content: Text(s.quickActionSkipped)));
        }
        await _openSessionById(sessionId);
      }
    } on Object catch (e) {
      if (s != null && messenger != null) {
        messenger.hideCurrentSnackBar();
        messenger.showSnackBar(SnackBar(content: Text(s.sendError(e))));
      }
    }
  }

  Future<void> _runSessionUri(Uri uri) async {
    final sessionId = uri.queryParameters['sessionId'] ?? '';
    if (sessionId.isEmpty) return;
    switch (uri.host) {
      case 'session':
        await _openSessionById(sessionId);
      case 'quick-approve':
        await _handleNotificationQuickAction('approve', sessionId);
      case 'quick-reject':
        await _handleNotificationQuickAction(
          'reject',
          sessionId,
          feedback: uri.queryParameters['feedback'],
        );
    }
  }

  Future<void> _onReminder(String action) async {
    widget.client.resume();
    if (widget.client.phase == Phase.online) {
      await _runAction(action);
    } else {
      _pendingAction = action;
    }
  }

  Future<void> _onLink(String raw) async {
    _dismissSplash();
    final uri = Uri.tryParse(raw);
    if (uri != null &&
        uri.scheme == 'nomi-phone' &&
        (uri.host == 'needs-you' || uri.host == 'open')) {
      await _onReminder(uri.host);
      return;
    }
    if (uri != null &&
        uri.scheme == 'nomi-phone' &&
        (uri.host == 'bot' || uri.host == 'bot-inbox')) {
      widget.client.resume();
      final nav = _nav.currentState;
      if (nav != null) {
        if (uri.host == 'bot-inbox') {
          nav.popUntil((r) => r.isFirst);
          await nav.push(
            MaterialPageRoute<void>(
              builder: (_) => BotInboxScreen(
                onOpenBot: (id) => unawaited(_openBotById(id)),
              ),
            ),
          );
        } else {
          final id = uri.pathSegments.isNotEmpty
              ? uri.pathSegments.first
              : (uri.queryParameters['botId'] ?? '');
          await _openBotById(id);
        }
      }
      return;
    }
    if (uri != null &&
        uri.scheme == 'nomi-phone' &&
        (uri.host == 'session' ||
            uri.host == 'quick-approve' ||
            uri.host == 'quick-reject')) {
      widget.client.resume();
      if (widget.client.phase == Phase.online) {
        await _runSessionUri(uri);
      } else {
        _pendingSessionLink = uri;
      }
      return;
    }
    if (!isConnectLink(raw)) return;
    final c = widget.client;
    if (c.phase == Phase.loading) {
      _pendingLink = raw;
      return;
    }
    if (c.phase == Phase.unpaired) {
      _nav.currentState?.popUntil((r) => r.isFirst);
      final st = _pair.currentState;
      if (st != null) {
        await st.pairWith(raw);
      } else {
        _pendingLink = raw;
      }
      return;
    }
    final ctx = _nav.currentContext;
    if (ctx == null) return;
    final s = S.of(ctx);
    final messenger = _messenger.currentState;
    final ok = await showDialog<bool>(
      context: ctx,
      builder: (context) => AlertDialog(
        title: Text(s.replaceTitle),
        content: Text(s.replaceBody),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(context, false),
            child: Text(s.cancel),
          ),
          TextButton(
            key: const Key('confirm-replace'),
            onPressed: () => Navigator.pop(context, true),
            child: Text(s.confirm),
          ),
        ],
      ),
    );
    if (ok != true) return;
    _nav.currentState?.popUntil((r) => r.isFirst);
    final staticLink = tryStaticLink(raw);
    final pairLink = staticLink == null ? tryPairLink(raw) : null;
    if (staticLink == null && pairLink == null) return;
    messenger?.hideCurrentSnackBar();
    messenger?.showSnackBar(
      SnackBar(
        key: const Key('pairing-progress-bar'),
        content: Text(s.pairing),
        duration: const Duration(seconds: 30),
      ),
    );
    try {
      if (staticLink != null) {
        await c.importStaticLink(staticLink);
      } else {
        await c.pair(pairLink!);
      }
      if (!mounted) return;
      messenger?.hideCurrentSnackBar();
    } on RpcError catch (e) {
      if (!mounted) return;
      messenger?.hideCurrentSnackBar();
      messenger?.showSnackBar(
        SnackBar(
          key: const Key('pairing-error-bar'),
          content: Text(s.error(e.code)),
          duration: const Duration(seconds: 8),
        ),
      );
    } on Object {
      if (!mounted) return;
      messenger?.hideCurrentSnackBar();
      messenger?.showSnackBar(
        SnackBar(
          key: const Key('pairing-error-bar'),
          content: Text(s.error('UNREACHABLE')),
          duration: const Duration(seconds: 8),
        ),
      );
    }
  }

  @override
  Widget build(BuildContext context) {
    final c = widget.client;
    final Widget home = switch (c.phase) {
      Phase.loading => const WarmBackground(child: SizedBox.expand()),
      Phase.unpaired => PairScreen(key: _pair),
      _ => const HomeShell(key: Key('sessions-home')),
    };
    return AppScope(
      client: c,
      prefs: widget.prefs,
      scanner: widget.scanner ?? (_) => const ScanScreen(),
      onLink: _onLink,
      liveActivity: _liveActivity,
      speech: _speech,
      showMascot: widget.prefs.showMascot,
      child: MaterialApp(
        navigatorKey: _nav,
        scaffoldMessengerKey: _messenger,
        title: 'Nomi',
        debugShowCheckedModeBanner: false,
        theme: buildTheme(Brightness.light),
        darkTheme: buildTheme(Brightness.dark),
        themeMode: widget.prefs.materialThemeMode,
        locale: widget.prefs.locale,
        supportedLocales: S.supported,
        localizationsDelegates: GlobalMaterialLocalizations.delegates,
        localeResolutionCallback: (l, supported) =>
            l != null && l.languageCode == 'zh'
            ? const Locale('zh')
            : const Locale('en'),
        builder: (context, child) {
          final clampedScaler = MediaQuery.textScalerOf(context)
              .clamp(minScaleFactor: 0.9, maxScaleFactor: 1.2);
          final Widget content;
          if (_showSplash ||
              c.phase == Phase.loading ||
              c.phase == Phase.unpaired) {
            content = child ?? const SizedBox.shrink();
          } else {
            content = SignalBuilder(
              signal: _liveActivity.changed,
              builder: (context) {
                final st = _liveActivity.state;
                // state.active already applies desktop ShouldShow (quiet while viewing
                // that session; progress never surfaces). Native Live Updates hide the in-app pill.
                final showIsland =
                    st.active &&
                    st.sessionId.isNotEmpty &&
                    !_liveActivity.nativeLiveUpdatesSupported;
                return Column(
                  children: [
                    if (showIsland)
                      LiveIslandBar(
                        controller: _liveActivity,
                        onOpenSession: (sid) =>
                            unawaited(_openSessionById(sid)),
                        onQuickApprove: (sid) => unawaited(
                          _handleNotificationQuickAction('approve', sid),
                        ),
                      ),
                    Expanded(
                      child: MediaQuery.removePadding(
                        context: context,
                        removeTop: showIsland,
                        child: child ?? const SizedBox.shrink(),
                      ),
                    ),
                  ],
                );
              },
            );
          }
          return MediaQuery(
            data: MediaQuery.of(context).copyWith(textScaler: clampedScaler),
            child: content,
          );
        },
        home: _showSplash
            ? Stack(
                fit: StackFit.expand,
                children: [
                  home,
                  LaunchSplash(onFinished: _dismissSplash),
                ],
              )
            : home,
      ),
    );
  }
}
