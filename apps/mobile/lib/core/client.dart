// NomiClient: the phone side of mobilecp.v1 (pure Dart; the UI only reads state and calls methods).
//
// One link at a time (one computer at a time). Direct and relay look the same above the transport:
// the desktop keeps one subscription per connection, so the open session is subscribed on the same
// link that serves the list (over the relay there is only one connection per mailbox anyway).
//
// connect(): saved address (TLS-pinned) → mDNS candidates with the same pin → the computer's advertised
// tunnel address (learned from an authenticated hello or a hello.advertised push, kept in the keychain)
// → the user's own relay.
// Every direct attempt checks the pin; a wrong pin is refused and never overwrites what is saved.
// After a drop it retries with backoff (1 s doubling to 30 s, with jitter); resume() retries now.
// pause() drops the link and stops retries (app went to the background); resume() reconnects,
// still preferring direct over relay. Mid-session upgrade from an already-open relay back to LAN
// is not done automatically — a new connect (foreground resume or a drop) tries direct first.
// UNAUTHORIZED on connect means this phone was revoked on that computer: only that computer's
// credential is wiped; other pairings stay.

import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:math';
import 'dart:typed_data';

import 'b64.dart';
import 'discovery.dart';
import 'short_code.dart';
import 'errors.dart';
import 'files.dart';
import 'log.dart';
import 'models.dart';
import 'relay_crypto.dart';
import 'rpc.dart';
import 'session_stream.dart';
import 'signal.dart';
import 'store.dart';
import 'transport.dart';

enum Phase { loading, unpaired, connecting, online, offline }

class NomiClient {
  static const int maxAutoRetries = 3;
  static const Duration _fastFirstRetryDelay = Duration(milliseconds: 300);
  static const Duration _upgradeCooldown = Duration(seconds: 10);

  NomiClient({
    required this.secrets,
    required this.cache,
    Dialer? dialer,
    DiscoverFn? discover,
    this.deviceName = 'Phone',
    Random? random,
    this.timeout = const Duration(seconds: 12),
  }) : dialer = dialer ?? const IoDialer(),
       discover = discover ?? mdnsDiscover,
       _random = random ?? Random();

  final SecretStore secrets;
  final Cache cache;
  final Dialer dialer;
  final DiscoverFn discover;
  final String deviceName;
  final Duration timeout;
  final Random _random;

  final changed = Signal();

  Phase phase = Phase.loading;
  ConnInfo? conn;

  /// 'direct' | 'relay' while online.
  String route = '';

  /// hello.reachability: lan | tunnel | loopback | relay.
  String reachability = '';
  String lastError = '';

  /// Why we are unpaired: '' | 'revoked' | 'forgotten'.
  String unpairedReason = '';
  DateTime? nextRetry;
  List<SessionSummary> sessions = [];
  List<DeviceInfo> devices = [];
  bool sessionsFromCache = false;
  SessionStream? open;

  Set<String> supportedMethods = {};
  List<BotSummary> bots = [];
  List<BotInboxItem> botInbox = [];
  int pendingBotInboxCount = 0;
  int openBotDlqCount = 0;
  bool botsFromCache = false;

  bool get supportsBots => phase == Phase.online
      ? supportedMethods.contains('bots.list')
      : (supportedMethods.contains('bots.list') || bots.isNotEmpty);
  bool get supportsBlackboards => supportedMethods.contains('blackboards.list');

  /// Real-time reminder notices pushed by the computer by default (approval / turnDone).
  final reminders = StreamController<ReminderNotice>.broadcast();

  /// Real-time Bot & Blackboard events pushed by the computer (`bots.*`, `blackboards.*`).
  final botEvents = StreamController<RpcEvent>.broadcast();

  /// Saved computers (current one is [conn]).
  List<ConnInfo> get pairedHosts => List.unmodifiable(_book.hosts);

  /// Direct-probe result for a [hostId]: 'online' | 'relay' | 'offline' | ''.
  /// The current computer uses [phase] / [route] instead when connected.
  final Map<String, String> hostReach = {};

  Rpc? _rpc;
  Rpc? _pairingRpc;
  bool _pairingCancelled = false;
  StreamSubscription<RpcEvent>? _events;
  Timer? _retry;
  Timer? _upgradeDebounce;
  Timer? _botRefreshTimer;
  int _attempt = 0;
  int _gen = 0;
  int _connectGen = 0;
  Future<void>? _connecting;
  bool _disposed = false;
  bool _suspended = false;
  bool get isSuspended => _suspended;
  bool _revoking = false;
  bool _upgrading = false;
  bool _verifying = false;
  DateTime? _lastUpgradeProbe;
  bool _pendingCacheClear = false;
  bool _loadingMore = false;
  String _lastConnectedRoute = '';
  final Map<String, Future<Uint8List?>> _imageInflight = {};
  final Map<String, Uint8List> _imageCache = {};
  int _imageCacheBytes = 0;
  static const int _maxSingleImageCacheBytes = 16 * 1024 * 1024;
  static const int _maxTotalImageCacheBytes = 24 * 1024 * 1024;
  static const int _maxImageCacheEntries = 24;

  void _clearImageCache() {
    _imageCache.clear();
    _imageCacheBytes = 0;
  }

  void _putImageCache(String assetUrl, Uint8List bytes) {
    if (bytes.length > _maxSingleImageCacheBytes) return;
    final old = _imageCache.remove(assetUrl);
    if (old != null) _imageCacheBytes -= old.length;
    while (_imageCache.isNotEmpty &&
        (_imageCache.length >= _maxImageCacheEntries ||
            _imageCacheBytes + bytes.length > _maxTotalImageCacheBytes)) {
      final evictKey = _imageCache.keys.first;
      final evictVal = _imageCache.remove(evictKey);
      if (evictVal != null) _imageCacheBytes -= evictVal.length;
    }
    _imageCache[assetUrl] = bytes;
    _imageCacheBytes += bytes.length;
  }

  String? _lastSavedSessionsJson;
  String? _lastSavedBotsJson;
  String? _lastBotsInboxJson;
  HostBook _book = HostBook();

  Duration backoff(int attempt) {
    final base = min(30, 1 << min(attempt, 5));
    final jitter = _random.nextDouble() * 0.3 * base;
    return Duration(milliseconds: ((base + jitter) * 1000).round());
  }

  // ---- lifecycle ----

  Future<void> start() async {
    _book = HostBook.decode(await secrets.read(storageKey));
    conn = _book.current;
    sessions = await cache.loadSessions();
    sessionsFromCache = sessions.isNotEmpty;
    if (sessions.isNotEmpty) {
      _lastSavedSessionsJson = jsonEncode(
        sessions.map((s) => s.toJson()).toList(),
      );
    }
    bots = await cache.loadBots();
    botsFromCache = bots.isNotEmpty;
    if (bots.isNotEmpty) {
      _lastSavedBotsJson = jsonEncode(bots.map((b) => b.toJson()).toList());
    }
    pendingBotInboxCount = bots.fold(0, (sum, b) => sum + b.pendingInboxCount);
    openBotDlqCount = bots.fold(0, (sum, b) => sum + b.openDlqCount);
    _suspended = false;
    _attempt = 0;
    lastError = '';
    phase = conn == null ? Phase.unpaired : Phase.connecting;
    changed.notify();
    if (conn != null) await connect();
  }

  /// App went to the background: drop the link and do not keep retrying.
  Future<void> pause() async {
    if (conn == null || _disposed || _suspended) return;
    coreLog('client: pause (route=$route phase=${phase.name})');
    _gen++;
    _suspended = true;
    _retry?.cancel();
    _upgradeDebounce?.cancel();
    nextRetry = null;
    await _drop();
    if (_disposed) return;
    if (!_suspended) {
      await connect();
      return;
    }
    route = '';
    reachability = '';
    phase = Phase.offline;
    lastError = '';
    changed.notify();
  }

  /// App came back to the foreground / network changed: try again right away.
  /// A new connect still prefers direct (LAN / tunnel) over the user's own relay.
  void resume() {
    if (conn == null || _disposed) return;
    final wasSuspended = _suspended;
    coreLog(
      'client: resume (wasSuspended=$wasSuspended phase=${phase.name} route=$route)',
    );
    _suspended = false;
    if (wasSuspended) _gen++;
    if (phase == Phase.online) {
      unawaited(_verifyCurrentLink());
      return;
    }
    if (_connecting != null && _connectGen == _gen) return;
    _retry?.cancel();
    _retry = null;
    nextRetry = null;
    _attempt = 0;
    connect();
  }

  Future<void> dispose() async {
    _disposed = true;
    _gen++;
    _suspended = false;
    _retry?.cancel();
    _upgradeDebounce?.cancel();
    _botRefreshTimer?.cancel();
    _resetSavedListSnapshots();
    _clearImageCache();
    await _drop();
    if (!reminders.isClosed) await reminders.close();
    if (!botEvents.isClosed) await botEvents.close();
  }

  Future<void> _save() async {
    if (_book.hosts.isEmpty) {
      conn = null;
      await secrets.delete(storageKey);
      return;
    }
    if (conn != null) _book.upsert(conn!);
    await secrets.write(storageKey, _book.encode());
  }

  // ---- pairing ----

  /// Completes pairing with a nomi-phone://pair link, then connects.
  Future<void> pair(PairLink link) async {
    if (link.tlsPin.isEmpty) {
      throw RpcError(
        'BAD_PAIR_LINK',
        'this link has no certificate fingerprint; update Nomi on the computer',
      );
    }
    final l = await _openPairLink(link);
    final rpc = Rpc(l, timeout: timeout);
    try {
      final res = await rpc.call('pair.complete', {
        'secret': link.secret,
        'name': deviceName,
      });
      await _acceptPair(
        res,
        host: link.host,
        port: link.port,
        pin: link.tlsPin,
        hostname: link.hostname,
        relayEndpoint: link.relay,
      );
    } finally {
      await rpc.close();
    }
    phase = Phase.connecting;
    changed.notify();
    await connect();
  }

  Future<Link> _openPairLink(PairLink link) async {
    final pr = link.relay;
    if (pr == null) {
      try {
        return await dialer.direct(
          host: link.host,
          port: link.port,
          pin: link.tlsPin,
        );
      } on RpcError catch (e) {
        coreLog('pair: direct failed without relay (${e.code})');
        if (e.code == 'PIN_MISMATCH') rethrow;
        throw RpcError('PAIR_NO_RELAY', e.message);
      } on Object catch (e) {
        coreLog('pair: direct failed without relay (${e.runtimeType})');
        throw RpcError('PAIR_NO_RELAY', e.toString());
      }
    }
    final directFut = dialer.direct(
      host: link.host,
      port: link.port,
      pin: link.tlsPin,
    );
    try {
      return await directFut.timeout(const Duration(seconds: 4));
    } on TimeoutException {
      coreLog('pair: direct timed out, trying relay');
      unawaited(directFut.then((l) => l.close(), onError: (Object _) {}));
    } on Object catch (e) {
      // Any direct error (including PIN_MISMATCH on another network with the same LAN IP)
      // falls back to the one-time relay included in the pairing link.
      coreLog('pair: direct failed (${_errTag(e)}), trying relay');
    }
    late final Uint8List keyBytes;
    try {
      keyBytes = await derivePairingKey(link.secret);
    } on Object {
      coreLog('pair: derive pairing key failed');
      throw RpcError(
        'PAIR_RELAY_FAILED',
        'relay pairing credentials are invalid',
      );
    }
    final keyB64 = b64urlEncode(keyBytes);
    final ids = await deriveRelayIds(keyBytes);
    try {
      return await dialer.relayPairing(
        relay: RelayCreds(
          key: keyB64,
          mailbox: ids.mailboxId,
          url: pr.url,
          access: pr.access,
        ),
      );
    } on Object catch (e) {
      coreLog('pair: relay failed (${_errTag(e)})');
      throw RpcError(
        'PAIR_RELAY_FAILED',
        'cannot reach the computer directly or via relay',
      );
    }
  }

  /// Imports a pre-shared `nomi-link://v1` connection link (e.g. from `nomi-daemon link create`),
  /// derives relay & device credentials deterministically, saves them to the keychain, and connects.
  /// The host's TLS SPKI pin and LAN addresses are learned on the first authenticated relay `hello`.
  Future<void> importStaticLink(StaticLink link) async {
    final derived = await deriveStaticLinkCreds(link.keyBytes);
    final c = ConnInfo(
      host: '',
      port: 0,
      token: derived.deviceToken,
      tlsPin: '',
      deviceId: derived.deviceId,
      deviceName: deviceName,
      hostname: link.name,
      pairedAt: DateTime.now().millisecondsSinceEpoch,
      relay: RelayCreds(
        key: derived.relayKeyB64,
        mailbox: derived.mailboxId,
        url: link.relayUrl,
        access: link.access,
      ),
    );
    _gen++;
    _retry?.cancel();
    _upgradeDebounce?.cancel();
    nextRetry = null;
    _attempt = 0;
    lastError = '';
    await _drop();
    final switching = conn != null && hostId(conn!) != hostId(c);
    conn = c;
    _book.upsert(c);
    unpairedReason = '';
    if (switching || sessions.isNotEmpty || bots.isNotEmpty) {
      await cache.clear();
      _resetSavedListSnapshots();
      _clearImageCache();
      _pendingCacheClear = false;
      sessions = [];
      bots = [];
      botInbox = [];
      pendingBotInboxCount = 0;
      openBotDlqCount = 0;
      botsFromCache = false;
      supportedMethods = {};
      devices = [];
      open = null;
    }
    await _save();
    phase = Phase.connecting;
    changed.notify();
    await connect();
  }

  /// Short-code pairing: find the computer on the LAN (or use [host]), send `pair.offer`,
  /// and wait until the computer confirms this phone. The short code itself does not
  /// authorize a token. Discovery uses the public TLS pin advertised over mDNS.
  Future<void> cancelShortCodePairing() async {
    _pairingCancelled = true;
    final r = _pairingRpc;
    _pairingRpc = null;
    if (r != null) await r.close();
  }

  Future<void> pairWithShortCode(String raw, {DiscoveryCandidate? host}) async {
    final code = normalizeShortCode(raw);
    if (code == null) throw RpcError('BAD_INPUT', 'pairing code is required');
    _pairingCancelled = false;
    final candidates = host != null
        ? [host]
        : _dedupeCandidates(await discover());
    if (_pairingCancelled) throw RpcError('CANCELLED', 'cancelled');
    if (candidates.isEmpty) {
      throw RpcError('NOT_FOUND', 'no computer found on the local network');
    }
    RpcError? last;
    for (final cand in candidates) {
      if (_pairingCancelled) throw RpcError('CANCELLED', 'cancelled');
      if (cand.pin.isEmpty || cand.port < 1) continue;
      try {
        await _offerOn(cand, code);
        return;
      } on RpcError catch (e) {
        if (_pairingCancelled || e.code == 'CANCELLED') {
          throw RpcError('CANCELLED', 'cancelled');
        }
        last = e;
        if (e.code == 'FORBIDDEN' ||
            e.code == 'BAD_INPUT' ||
            e.code == 'UNAVAILABLE') {
          rethrow;
        }
      } on Object {
        if (_pairingCancelled) throw RpcError('CANCELLED', 'cancelled');
        last = RpcError('UNREACHABLE', 'could not reach the computer');
      }
    }
    throw last ??
        RpcError('NOT_FOUND', 'no computer found on the local network');
  }

  List<DiscoveryCandidate> _dedupeCandidates(List<DiscoveryCandidate> all) {
    final seen = <String>{};
    final out = <DiscoveryCandidate>[];
    for (final c in all) {
      if (c.pin.isEmpty || c.host.isEmpty || c.port < 1 || c.port > 65535) {
        continue;
      }
      if (!seen.add('${c.pin}:${c.host}:${c.port}')) continue;
      out.add(c);
    }
    return out;
  }

  Future<void> _offerOn(DiscoveryCandidate cand, String code) async {
    final l = await dialer.direct(
      host: cand.host,
      port: cand.port,
      pin: cand.pin,
    );
    // The computer user has to confirm; wait a little longer than the 5-minute code TTL.
    final rpc = Rpc(l, timeout: const Duration(minutes: 6));
    _pairingRpc = rpc;
    if (_pairingCancelled) {
      _pairingRpc = null;
      await rpc.close();
      throw RpcError('CANCELLED', 'cancelled');
    }
    try {
      final res = await rpc.call('pair.offer', {
        'code': code,
        'name': deviceName,
      });
      await _acceptPair(
        res,
        host: cand.host,
        port: cand.port,
        pin: cand.pin,
        hostname: cand.label,
      );
    } finally {
      if (identical(_pairingRpc, rpc)) _pairingRpc = null;
      await rpc.close();
    }
    phase = Phase.connecting;
    changed.notify();
    await connect();
  }

  Future<void> _acceptPair(
    Map<String, dynamic> res, {
    required String host,
    required int port,
    required String pin,
    required String hostname,
    PairRelay? relayEndpoint,
  }) async {
    final dev = res['device'];
    final rawRelay = res['relay'];
    final mergedRelay = (rawRelay is Map && relayEndpoint != null)
        ? {
            ...Map<String, dynamic>.from(rawRelay),
            'url': relayEndpoint.url,
            'access': relayEndpoint.access,
          }
        : rawRelay;
    final c = ConnInfo.fromJson({
      'host': host,
      'port': port,
      'token': res['token'],
      'tlsPin': pin,
      'deviceId': dev is Map ? dev['id'] : '',
      'deviceName': dev is Map ? dev['name'] : '',
      'hostname': hostname,
      'pairedAt': DateTime.now().millisecondsSinceEpoch,
      'relay': mergedRelay,
    });
    if (c == null) {
      throw RpcError(
        'INTERNAL',
        'the computer did not return a device credential',
      );
    }
    _gen++;
    _retry?.cancel();
    _upgradeDebounce?.cancel();
    nextRetry = null;
    _attempt = 0;
    lastError = '';
    await _drop();
    final switching = conn != null && hostId(conn!) != hostId(c);
    conn = c;
    _book.upsert(c);
    unpairedReason = '';
    if (switching || sessions.isNotEmpty || bots.isNotEmpty) {
      await cache.clear();
      _resetSavedListSnapshots();
      _clearImageCache();
      _pendingCacheClear = false;
      sessions = [];
      bots = [];
      botInbox = [];
      pendingBotInboxCount = 0;
      openBotDlqCount = 0;
      botsFromCache = false;
      supportedMethods = {};
      devices = [];
      open = null;
    }
    await _save();
  }

  /// Forget one computer on this phone (the pairing record on that computer stays).
  /// Defaults to the current computer. Other saved computers are kept.
  Future<void> forget([String reason = 'forgotten', String? id]) async {
    final target = id ?? (conn != null ? hostId(conn!) : '');
    if (target.isEmpty) return;
    final droppingCurrent = conn != null && hostId(conn!) == target;
    if (droppingCurrent) {
      _gen++;
      _retry?.cancel();
      _upgradeDebounce?.cancel();
      nextRetry = null;
      _attempt = 0;
      lastError = '';
      await _drop();
      await cache.clear();
      _resetSavedListSnapshots();
      _clearImageCache();
      _pendingCacheClear = false;
      sessions = [];
      bots = [];
      botInbox = [];
      pendingBotInboxCount = 0;
      openBotDlqCount = 0;
      botsFromCache = false;
      supportedMethods = {};
      devices = [];
      open = null;
      route = '';
      reachability = '';
      _lastConnectedRoute = '';
    }
    _book.remove(target);
    hostReach.remove(target);
    conn = _book.current;
    await _save();
    if (conn == null) {
      phase = Phase.unpaired;
      unpairedReason = reason;
      changed.notify();
      return;
    }
    unpairedReason = '';
    if (droppingCurrent) {
      phase = Phase.connecting;
      changed.notify();
      await connect();
    } else {
      changed.notify();
    }
  }

  /// Switch the workspace to another already-paired computer. One link at a time:
  /// the current link is dropped first. If the new computer cannot be reached, this
  /// reconnects to the previous one when possible.
  Future<void> switchTo(String id) async {
    if (conn != null && hostId(conn!) == id) return;
    ConnInfo? next;
    for (final h in _book.hosts) {
      if (hostId(h) == id) next = h;
    }
    if (next == null) return;
    final prevId = conn != null ? hostId(conn!) : '';
    final prevSessions = List<SessionSummary>.of(sessions);
    final prevFromCache = sessionsFromCache;
    _gen++;
    _retry?.cancel();
    _upgradeDebounce?.cancel();
    nextRetry = null;
    _attempt = 0;
    lastError = '';
    await _drop();
    _pendingCacheClear = true;
    _resetSavedListSnapshots();
    _clearImageCache();
    sessions = [];
    sessionsFromCache = false;
    bots = [];
    botInbox = [];
    pendingBotInboxCount = 0;
    openBotDlqCount = 0;
    botsFromCache = false;
    supportedMethods = {};
    devices = [];
    open = null;
    route = '';
    reachability = '';
    _lastConnectedRoute = '';
    _book.select(id);
    conn = next;
    await _save();
    phase = Phase.connecting;
    changed.notify();
    await connect();
    if (phase == Phase.online || prevId.isEmpty || prevId == id) return;
    ConnInfo? prev;
    for (final h in _book.hosts) {
      if (hostId(h) == prevId) prev = h;
    }
    if (prev == null) return;
    _gen++;
    _retry?.cancel();
    _upgradeDebounce?.cancel();
    nextRetry = null;
    _attempt = 0;
    lastError = '';
    await _drop();
    _pendingCacheClear = false;
    _resetSavedListSnapshots();
    sessions = prevSessions;
    sessionsFromCache = prevFromCache;
    _book.select(prevId);
    conn = prev;
    await _save();
    phase = Phase.connecting;
    changed.notify();
    await connect();
  }

  /// Probe non-current computers (direct only; never over the relay, so a mailbox is not stolen).
  /// Reachability of the current computer follows [phase] / [route].
  Future<void> refreshHostReach() async {
    Future<List<DiscoveryCandidate>>? discovered;
    Future<List<DiscoveryCandidate>> getDiscovered() =>
        discovered ??= discover();
    var mutated = false;

    await Future.wait(
      List<ConnInfo>.from(_book.hosts).map((h) async {
        final id = hostId(h);
        if (conn != null && hostId(conn!) == id) {
          hostReach[id] = phase == Phase.online
              ? (route == 'relay' ? 'relay' : 'online')
              : (phase == Phase.connecting ? '' : 'offline');
          return;
        }
        final res = await _dialDirect(h, getDiscovered: getDiscovered);
        if (res.link != null) {
          await res.link!.close();
          if (res.lanUpdate != null &&
              _book.hosts.any((x) => hostId(x) == id)) {
            _book.put(
              h.copyWith(host: res.lanUpdate!.host, port: res.lanUpdate!.port),
            );
            mutated = true;
          }
        }
        if (!_book.hosts.any((x) => hostId(x) == id)) return;
        if (res.link != null) {
          hostReach[id] = 'online';
        } else {
          final r = h.relay;
          hostReach[id] = (r != null && r.url.isNotEmpty) ? 'relay' : 'offline';
        }
      }),
    );

    if (mutated && _book.hosts.isNotEmpty) {
      await _save();
    }
    changed.notify();
  }

  /// Revoke this phone on the computer (devices.revoke on itself), then forget locally.
  Future<void> revokeSelf() async {
    final id = conn?.deviceId ?? '';
    _revoking = true;
    try {
      if (id.isNotEmpty && _rpc != null) {
        await _call('devices.revoke', {'id': id});
      }
    } finally {
      _revoking = false;
      await forget('revoked');
    }
  }

  // ---- connecting ----

  Future<void> connect() {
    if (_connecting != null && _connectGen == _gen) {
      return _connecting!;
    }
    final gen = _gen;
    late final Future<void> fut;
    fut = _connect(gen).whenComplete(() {
      if (identical(_connecting, fut)) _connecting = null;
    });
    _connectGen = gen;
    _connecting = fut;
    return fut;
  }

  bool _stale(int gen) =>
      _disposed || _suspended || gen != _gen || conn == null;

  Future<List<DiscoveryCandidate>> _discoverForConn(ConnInfo c) {
    if (identical(discover, mdnsDiscover)) {
      return mdnsDiscoverFast(targetPin: c.tlsPin);
    }
    return discover();
  }

  /// Dials a list of direct candidates. Single target keeps sequential behavior; multiple LAN
  /// targets race in parallel and keep only the fastest valid connection.
  Future<({Link? link, Object? err, Endpoint? endpoint})> _raceEndpoints(
    ConnInfo h,
    List<Endpoint> targets, {
    bool Function()? isStale,
  }) async {
    if (targets.isEmpty) {
      return (link: null, err: null, endpoint: null);
    }
    if (targets.length == 1) {
      final ep = targets.first;
      try {
        final link = await dialer.direct(
          host: ep.host,
          port: ep.port,
          pin: h.tlsPin,
          token: h.token,
        );
        if (isStale?.call() ?? false) {
          unawaited(link.close());
          return (link: null, err: null, endpoint: null);
        }
        return (link: link, err: null, endpoint: ep);
      } on Object catch (e) {
        return (link: null, err: e, endpoint: null);
      }
    }

    final batch = targets.take(4).toList();
    final winner = Completer<({Link? link, Object? err, Endpoint? endpoint})>();
    var remaining = batch.length;
    Object? lastErr;
    Object? authErr;

    for (final ep in batch) {
      unawaited(() async {
        try {
          final link = await dialer.direct(
            host: ep.host,
            port: ep.port,
            pin: h.tlsPin,
            token: h.token,
          );
          if ((isStale?.call() ?? false) || winner.isCompleted) {
            unawaited(link.close());
          } else {
            winner.complete((link: link, err: null, endpoint: ep));
          }
        } on Object catch (e) {
          if (_isAuth(e)) {
            authErr ??= e;
          } else {
            lastErr = e;
          }
        } finally {
          remaining--;
          if (remaining == 0 && !winner.isCompleted) {
            winner.complete((
              link: null,
              err: authErr ?? lastErr,
              endpoint: null,
            ));
          }
        }
      }());
    }
    return winner.future;
  }

  Future<({Link? link, Object? err, Endpoint? lanUpdate})> _dialDirect(
    ConnInfo h, {
    required Future<List<DiscoveryCandidate>> Function() getDiscovered,
    bool Function()? isStale,
    bool allowTunnel = true,
  }) async {
    // Static-link entries start without a TLS pin: never attempt a direct TLS dial before
    // learning and pinning the host's SPKI fingerprint over the authenticated E2EE relay.
    if (h.tlsPin.isEmpty) {
      return (link: null, err: null, lanUpdate: null);
    }
    Object? err;
    Link? link;
    final triedKeys = <String>{};
    final hasSavedHost = h.host.isNotEmpty && h.port >= 1;
    final savedEp = Endpoint(h.host, h.port);
    final savedIsRemote =
        hasSavedHost &&
        ((h.tunnel != null && savedEp.key == h.tunnel!.key) ||
            (h.lanEndpoints.isNotEmpty &&
                !isPrivateLanHost(h.host) &&
                InternetAddress.tryParse(h.host) == null));

    // 1) Saved LAN address first when the saved host is a local address (default case).
    if (hasSavedHost && !savedIsRemote) {
      triedKeys.add(savedEp.key);
      try {
        link = await dialer.direct(
          host: h.host,
          port: h.port,
          pin: h.tlsPin,
          token: h.token,
        );
      } on Object catch (e) {
        err = e;
      }
      if (isStale?.call() ?? false) {
        if (link != null) unawaited(link.close());
        return (link: null, err: err, lanUpdate: null);
      }
      if (link != null) {
        return (link: link, err: null, lanUpdate: null);
      }
    }

    // 2) Additional LAN endpoints synced from the desktop (multi-NIC / IP change).
    if (!_isAuth(err) && h.lanEndpoints.isNotEmpty) {
      final extraLan = <Endpoint>[];
      for (final ep in h.lanEndpoints) {
        if (triedKeys.add(ep.key)) extraLan.add(ep);
      }
      if (extraLan.isNotEmpty) {
        final raced = await _raceEndpoints(h, extraLan, isStale: isStale);
        if (isStale?.call() ?? false) {
          if (raced.link != null) unawaited(raced.link!.close());
          return (link: null, err: raced.err ?? err, lanUpdate: null);
        }
        if (raced.link != null) {
          return (link: raced.link, err: null, lanUpdate: raced.endpoint);
        }
        if (raced.err != null) err = raced.err;
      }
    }

    // 3) Same computer under a new LAN address via mDNS (pin must match).
    if (!_isAuth(err)) {
      final found = await getDiscovered();
      if (isStale?.call() ?? false) {
        return (link: null, err: err, lanUpdate: null);
      }
      final mdnsTargets = <Endpoint>[];
      for (final cand in matchCandidates(found, h)) {
        final ep = Endpoint(cand.host, cand.port);
        if (triedKeys.add(ep.key)) mdnsTargets.add(ep);
      }
      if (mdnsTargets.isNotEmpty) {
        final raced = await _raceEndpoints(h, mdnsTargets, isStale: isStale);
        if (isStale?.call() ?? false) {
          if (raced.link != null) unawaited(raced.link!.close());
          return (link: null, err: raced.err ?? err, lanUpdate: null);
        }
        if (raced.link != null) {
          return (link: raced.link, err: null, lanUpdate: raced.endpoint);
        }
        if (raced.err != null) err = raced.err;
      }
    }

    if (!allowTunnel || _isAuth(err)) {
      return (link: null, err: err, lanUpdate: null);
    }

    // 4) Remote pairing host (if skipped in step 1 because LAN candidates existed) & advertised tunnel.
    if (savedIsRemote && triedKeys.add(savedEp.key)) {
      try {
        link = await dialer.direct(
          host: h.host,
          port: h.port,
          pin: h.tlsPin,
          token: h.token,
        );
      } on Object catch (e) {
        err = e;
      }
      if (isStale?.call() ?? false) {
        if (link != null) unawaited(link.close());
        return (link: null, err: err, lanUpdate: null);
      }
      if (link != null) {
        return (link: link, err: null, lanUpdate: null);
      }
    }

    final tunnel = h.tunnel;
    if (!_isAuth(err) && tunnel != null && triedKeys.add(tunnel.key)) {
      try {
        link = await dialer.direct(
          host: tunnel.host,
          port: tunnel.port,
          pin: h.tlsPin,
          token: h.token,
        );
      } on Object catch (e) {
        err = e;
      }
      if (isStale?.call() ?? false) {
        if (link != null) unawaited(link.close());
        return (link: null, err: err, lanUpdate: null);
      }
      if (link != null) {
        return (link: link, err: null, lanUpdate: null);
      }
    }

    return (link: null, err: err, lanUpdate: null);
  }

  Future<({Link? link, Object? err, Endpoint? lanUpdate})> _raceDirectAndRelay(
    ConnInfo c,
    RelayCreds relay,
    int gen,
  ) {
    final winner =
        Completer<({Link? link, Object? err, Endpoint? lanUpdate})>();
    var directDone = false;
    var relayStarted = false;
    var relayDone = false;
    Object? directErr;
    Object? relayErr;
    Timer? relayTimer;

    void maybeFailAll() {
      if (directDone && relayStarted && relayDone && !winner.isCompleted) {
        final err = _isAuth(directErr)
            ? directErr
            : (_isAuth(relayErr) ? relayErr : (relayErr ?? directErr));
        winner.complete((link: null, err: err, lanUpdate: null));
      }
    }

    void startRelay() {
      if (relayStarted ||
          winner.isCompleted ||
          _stale(gen) ||
          _isAuth(directErr)) {
        return;
      }
      relayStarted = true;
      unawaited(
        dialer
            .relay(relay: relay, token: c.token)
            .then(
              (rLink) {
                if (!winner.isCompleted && !_stale(gen)) {
                  winner.complete((link: rLink, err: null, lanUpdate: null));
                } else {
                  unawaited(rLink.close());
                }
              },
              onError: (Object e) {
                relayErr = e;
                coreLog('connect: relay failed (${_errTag(e)})');
              },
            )
            .whenComplete(() {
              relayDone = true;
              maybeFailAll();
            }),
      );
    }

    relayTimer = Timer(const Duration(milliseconds: 250), startRelay);

    void onDirectFail(Object? e) {
      directErr = e;
      directDone = true;
      relayTimer?.cancel();
      if (_isAuth(e)) {
        if (!relayStarted && !winner.isCompleted) {
          winner.complete((link: null, err: e, lanUpdate: null));
        }
      } else if (!relayStarted) {
        startRelay();
      }
      maybeFailAll();
    }

    unawaited(
      _dialDirect(
        c,
        getDiscovered: () => _discoverForConn(c),
        isStale: () => _stale(gen) || winner.isCompleted,
      ).then((res) {
        if (res.link != null) {
          relayTimer?.cancel();
          if (!winner.isCompleted && !_stale(gen)) {
            winner.complete((
              link: res.link,
              err: null,
              lanUpdate: res.lanUpdate,
            ));
          } else {
            unawaited(res.link!.close());
          }
        } else {
          onDirectFail(res.err);
        }
      }, onError: onDirectFail),
    );

    return winner.future.whenComplete(() {
      relayTimer?.cancel();
      relayTimer = null;
    });
  }

  Future<void> _connect(int gen) async {
    final c = conn;
    if (_stale(gen) || c == null) return;
    _retry?.cancel();
    _upgradeDebounce?.cancel();
    nextRetry = null;
    phase = Phase.connecting;
    changed.notify();
    final relay = conn?.relay;
    final Link? link;
    final Object? err;
    if (_lastConnectedRoute == 'relay' &&
        relay != null &&
        relay.url.isNotEmpty) {
      final raced = await _raceDirectAndRelay(c, relay, gen);
      if (_stale(gen)) {
        if (raced.link != null) unawaited(raced.link!.close());
        return;
      }
      link = raced.link;
      err = raced.err;
      if (link != null && raced.lanUpdate != null) {
        conn = c.copyWith(
          host: raced.lanUpdate!.host,
          port: raced.lanUpdate!.port,
        );
        await _save();
      }
    } else {
      final direct = await _dialDirect(
        c,
        getDiscovered: () => _discoverForConn(c),
        isStale: () => _stale(gen),
      );
      if (_stale(gen)) {
        if (direct.link != null) unawaited(direct.link!.close());
        return;
      }
      var pickedLink = direct.link;
      var pickedErr = direct.err;
      if (pickedLink != null && direct.lanUpdate != null) {
        conn = c.copyWith(
          host: direct.lanUpdate!.host,
          port: direct.lanUpdate!.port,
        );
        await _save();
      }
      // 4) the user's own relay
      if (pickedLink == null &&
          !_isAuth(pickedErr) &&
          relay != null &&
          relay.url.isNotEmpty) {
        try {
          pickedLink = await dialer.relay(relay: relay, token: c.token);
        } on Object catch (e) {
          pickedErr = e;
          coreLog('connect: relay failed (${_errTag(e)})');
        }
      } else if (pickedLink == null && !_isAuth(pickedErr)) {
        coreLog('connect: no relay url saved, skipping relay');
      }
      link = pickedLink;
      err = pickedErr;
    }
    if (_stale(gen)) {
      if (link != null) unawaited(link.close());
      return;
    }
    if (link == null) {
      if (_isAuth(err)) {
        await forget('revoked');
        return;
      }
      _offline(err);
      return;
    }
    await _adopt(link, gen);
  }

  bool _isAuth(Object? e) => e is RpcError && e.code == 'UNAUTHORIZED';

  String _errTag(Object? e) => e is RpcError ? e.code : '${e.runtimeType}';

  /// hello.advertisedHost / hello.port from an authenticated link (hello itself, or a later
  /// hello.advertised push): remember the computer's tunnel address (next to the LAN address, never
  /// in place of it), or drop it when the computer cleared it. Values that are not an obvious
  /// hostname / IP or port are ignored; older computers send neither.
  Future<void> _syncTunnel(Map<String, dynamic> hello) async {
    if (_disposed) return;
    final c = conn;
    if (c == null) return;
    var next = c;
    final port = hello['port'];
    final host = hello['advertisedHost'];
    if (host is String && host.trim().isNotEmpty && port is int) {
      final ep = Endpoint.normalize(host, port);
      if (ep != null && ep.key != c.tunnel?.key) {
        next = next.copyWith(tunnel: ep);
      }
    } else if (c.tunnel != null) {
      next = next.copyWith(clearTunnel: true);
    }
    if (identical(next, c)) return;
    conn = next;
    if (_book.hosts.any((h) => hostId(h) == hostId(next))) _book.put(next);
    // Not routed through _save(): that re-upserts `conn`, which may already be another computer.
    await secrets.write(storageKey, _book.encode());
    if (!_disposed) changed.notify();
  }

  /// Records the desktop's LAN IPv4 endpoints from an authenticated `hello` or `hello.lan` push
  /// so the phone can fall back across NICs or upgrade back from relay without waiting on mDNS.
  Future<void> _syncLan(Map<String, dynamic> data) async {
    if (_disposed) return;
    final c = conn;
    if (c == null) return;
    final hasField = data.containsKey('lanAddresses');
    final rawAddrs = data['lanAddresses'];
    final lanPort = data['lanPort'];
    final nextEps = <Endpoint>[];
    final seen = <String>{};
    if (rawAddrs is List &&
        lanPort is int &&
        lanPort >= 1 &&
        lanPort <= 65535) {
      for (final a in rawAddrs) {
        if (a is! String) continue;
        final ep = Endpoint.normalize(a, lanPort);
        if (ep != null && seen.add(ep.key)) nextEps.add(ep);
      }
    } else if (!hasField && data['type'] != 'hello.lan') {
      // Legacy hello without lanAddresses: keep whatever LAN endpoints were already recorded.
      return;
    }
    final sameLength = nextEps.length == c.lanEndpoints.length;
    var same = sameLength;
    if (sameLength) {
      for (var i = 0; i < nextEps.length; i++) {
        if (nextEps[i].key != c.lanEndpoints[i].key) {
          same = false;
          break;
        }
      }
    }
    if (same) return;
    final next = c.copyWith(lanEndpoints: List.unmodifiable(nextEps));
    conn = next;
    if (_book.hosts.any((h) => hostId(h) == hostId(next))) _book.put(next);
    await secrets.write(storageKey, _book.encode());
    if (!_disposed) changed.notify();
  }

  Future<void> _syncRelayUpdated(Map<String, dynamic> data) async {
    if (_disposed) return;
    final c = conn;
    if (c == null || c.relay == null) return;
    final mailbox = '${data['mailbox'] ?? ''}';
    if (mailbox.isNotEmpty && mailbox != c.relay!.mailbox) return;
    final nextRelay = data['enabled'] == true
        ? c.relay!.withEndpoint(
            '${data['url'] ?? ''}',
            '${data['accessSecret'] ?? ''}',
          )
        : c.relay!.withEndpoint('', '');
    if (nextRelay.url == c.relay!.url && nextRelay.access == c.relay!.access) {
      return;
    }
    final next = c.copyWith(relay: nextRelay);
    conn = next;
    if (_book.hosts.any((h) => hostId(h) == hostId(next))) _book.put(next);
    await secrets.write(storageKey, _book.encode());
    if (!_disposed) changed.notify();
  }

  /// On an authenticated relay link (e.g. a `nomi-link://v1` static link), pin the host's
  /// TLS SPKI fingerprint and hostname once learned from `hello`, migrating `hostId` cleanly.
  Future<void> _learnHelloIdentity(Map<String, dynamic> hello, String pin) async {
    if (_disposed) return;
    final c = conn;
    if (c == null) return;
    final nextPin = c.tlsPin.isEmpty && pin.isNotEmpty ? pin : null;
    final remoteHost = '${hello['hostname'] ?? ''}'.trim();
    final nextHostname = c.hostname.isEmpty && remoteHost.isNotEmpty ? remoteHost : null;
    if (nextPin == null && nextHostname == null) return;
    final oldId = hostId(c);
    final next = c.copyWith(tlsPin: nextPin, hostname: nextHostname);
    final newId = hostId(next);
    conn = next;
    _book.replace(oldId, next);
    if (oldId != newId) {
      final reach = hostReach.remove(oldId);
      if (reach != null) hostReach[newId] = reach;
    }
    await secrets.write(storageKey, _book.encode());
    if (!_disposed) changed.notify();
  }

  Future<void> _syncHelloEndpoints(Map<String, dynamic> hello) async {
    await _syncTunnel(hello);
    await _syncLan(hello);
  }

  Future<void> _adopt(Link link, int gen) async {
    if (_stale(gen)) {
      unawaited(link.close());
      return;
    }
    await _drop();
    if (_stale(gen)) {
      unawaited(link.close());
      return;
    }
    final rpc = Rpc(link, timeout: timeout);
    _rpc = rpc;
    _events = rpc.events.listen(_onEvent);
    rpc.done.then((_) {
      if (identical(_rpc, rpc)) _onLinkLost();
    });
    try {
      final hello = await rpc.call('hello');
      if (_stale(gen) || !identical(_rpc, rpc) || conn == null) {
        await _drop();
        return;
      }
      final tls = hello['tls'];
      final pin = cleanPin(tls is Map ? tls['spkiSha256'] : null);
      if (link.route == 'direct' && pin.isNotEmpty && pin != conn!.tlsPin) {
        throw RpcError('PIN_MISMATCH');
      }
      if (_pendingCacheClear) {
        _pendingCacheClear = false;
        _resetSavedListSnapshots();
        _clearImageCache();
        await cache.clear();
        if (_stale(gen) || !identical(_rpc, rpc)) {
          await _drop();
          return;
        }
      }
      reachability = '${hello['reachability'] ?? ''}';
      supportedMethods = _parseSupportedMethods(hello['methods']);
      route = link.route;
      _lastConnectedRoute = link.route;
      _attempt = 0;
      lastError = '';
      phase = Phase.online;
      coreLog(
        'client: online via ${link.route} (${reachability.isEmpty ? "unknown" : reachability})',
      );
      changed.notify();
      // Both links are authenticated here (hello is only served to a device with its token): record the
      // computer's TLS pin (for static links), advertised tunnel address, and LAN endpoints.
      if (link.route == 'relay') {
        await _learnHelloIdentity(hello, pin);
      }
      unawaited(_syncHelloEndpoints(hello));
      if (link.route == 'direct') unawaited(_refreshRelayInfo());
      if (supportsBots) {
        unawaited(refreshBots());
      } else {
        bots = [];
        botInbox = [];
        pendingBotInboxCount = 0;
        openBotDlqCount = 0;
        botsFromCache = false;
      }
      await Future.wait([refreshSessions(), refreshDevices()]);
      if (_stale(gen) || !identical(_rpc, rpc)) return;
      final s = open;
      if (s != null) await _resubscribe(s);
    } on Object catch (e) {
      if (identical(_rpc, rpc)) {
        await _drop();
        if (_stale(gen)) return;
        if (_isAuth(e)) {
          await forget('revoked');
        } else {
          _offline(e);
        }
      }
    }
  }

  void _onLinkLost() {
    coreLog('client: link lost (suspended=$_suspended route=$route)');
    _rpc = null;
    _events?.cancel();
    _events = null;
    open?.endLive();
    if (conn == null || _disposed || _revoking) return;
    if (_suspended) {
      route = '';
      reachability = '';
      phase = Phase.offline;
      lastError = '';
      nextRetry = null;
      changed.notify();
      return;
    }
    _offline(RpcError('DISCONNECTED'), fastFirstRetry: true);
  }

  void _offline(Object? err, {bool fastFirstRetry = false}) {
    route = '';
    reachability = '';
    phase = Phase.offline;
    lastError = err is RpcError ? err.code : 'UNREACHABLE';
    _retry?.cancel();
    _retry = null;
    if (_disposed || _suspended || _attempt >= maxAutoRetries) {
      nextRetry = null;
      changed.notify();
      return;
    }
    final wait = (fastFirstRetry && _attempt == 0)
        ? _fastFirstRetryDelay
        : backoff(_attempt);
    _attempt++;
    nextRetry = DateTime.now().add(wait);
    _retry = Timer(wait, connect);
    changed.notify();
  }

  /// Called by platform network monitors when OS network availability or active transport changes.
  /// Keeps healthy direct connections alive, detects stale direct links early, wakes exhausted
  /// offline retries, and triggers background LAN upgrade while on relay/tunnel.
  void onNetworkChanged({
    required bool hasNetwork,
    bool isLocalTransport = false,
  }) {
    if (_disposed || _suspended || conn == null) return;
    if (!hasNetwork) {
      if (phase == Phase.online && route == 'direct') {
        unawaited(_verifyCurrentLink());
      }
      return;
    }
    if (phase == Phase.offline) {
      _retry?.cancel();
      _retry = null;
      nextRetry = null;
      _attempt = 0;
      unawaited(connect());
      return;
    }
    if (phase == Phase.online && route == 'direct') {
      unawaited(_verifyCurrentLink());
      if (reachability == 'tunnel' && isLocalTransport) {
        _scheduleLanUpgrade(force: true);
      }
      return;
    }
    if (phase == Phase.online &&
        (route == 'relay' || reachability == 'tunnel')) {
      if (isLocalTransport) {
        _scheduleLanUpgrade(force: true);
      } else {
        unawaited(_verifyCurrentLink());
      }
    }
  }

  void _scheduleLanUpgrade({bool force = false}) {
    _upgradeDebounce?.cancel();
    _upgradeDebounce = Timer(const Duration(milliseconds: 500), () {
      unawaited(_probeLanUpgrade(force: force));
    });
  }

  Future<void> _verifyCurrentLink() async {
    final rpc = _rpc;
    if (_verifying ||
        _disposed ||
        _suspended ||
        rpc == null ||
        phase != Phase.online) {
      return;
    }
    _verifying = true;
    final gen = _gen;
    const probeTimeout = Duration(seconds: 2);
    try {
      await rpc.call('hello').timeout(probeTimeout);
    } on Object catch (e) {
      coreLog(
        'client: verify link failed (${_errTag(e)}), reconnecting immediately',
      );
      if (!_stale(gen) && identical(_rpc, rpc) && phase == Phase.online) {
        await _drop();
        if (!_stale(gen)) {
          _retry?.cancel();
          _retry = null;
          nextRetry = null;
          _attempt = 0;
          unawaited(connect());
        }
      }
    } finally {
      _verifying = false;
    }
  }

  /// Probes the LAN in the background while staying online over relay/tunnel, and performs a
  /// make-before-break hot swap onto direct LAN if reachable. Returns true when switched.
  Future<bool> tryDirectUpgrade() => _probeLanUpgrade(force: true);

  Future<bool> _probeLanUpgrade({bool force = false}) async {
    if (_disposed ||
        _suspended ||
        _upgrading ||
        conn == null ||
        phase != Phase.online) {
      return false;
    }
    if (route != 'relay' && reachability != 'tunnel') return false;
    final now = DateTime.now();
    if (!force &&
        _lastUpgradeProbe != null &&
        now.difference(_lastUpgradeProbe!) < _upgradeCooldown) {
      return false;
    }
    _upgrading = true;
    _lastUpgradeProbe = now;
    final startGen = _gen;
    final c = conn!;
    try {
      final res = await _dialDirect(
        c,
        getDiscovered: () => _discoverForConn(c),
        isStale: () => _stale(startGen) || phase != Phase.online,
        allowTunnel: false,
      );
      final newLink = res.link;
      if (newLink == null) return false;
      final newRpc = Rpc(newLink, timeout: timeout);
      try {
        final hello = await newRpc.call('hello');
        if (_stale(startGen) ||
            phase != Phase.online ||
            (route != 'relay' && reachability != 'tunnel')) {
          await newRpc.close();
          return false;
        }
        final tls = hello['tls'];
        final pin = cleanPin(tls is Map ? tls['spkiSha256'] : null);
        if (pin.isNotEmpty && pin != c.tlsPin) {
          await newRpc.close();
          return false;
        }
        final newReach = '${hello['reachability'] ?? ''}';
        if (newReach == 'relay' ||
            (route == 'direct' &&
                reachability == 'tunnel' &&
                newReach == 'tunnel')) {
          await newRpc.close();
          return false;
        }

        if (res.lanUpdate != null) {
          conn = c.copyWith(
            host: res.lanUpdate!.host,
            port: res.lanUpdate!.port,
          );
          await _save();
          if (_stale(startGen) || phase != Phase.online) {
            await newRpc.close();
            return false;
          }
        }
        unawaited(_syncHelloEndpoints(hello));

        final oldRpc = _rpc;
        final oldEvents = _events;
        _rpc = newRpc;
        _events = newRpc.events.listen(_onEvent);
        newRpc.done.then((_) {
          if (identical(_rpc, newRpc)) _onLinkLost();
        });
        reachability = newReach;
        supportedMethods = _parseSupportedMethods(hello['methods']);
        route = newLink.route;
        _attempt = 0;
        lastError = '';
        changed.notify();

        unawaited(oldEvents?.cancel());
        if (oldRpc != null) unawaited(oldRpc.close());
        unawaited(_refreshRelayInfo());
        if (supportsBots) unawaited(refreshBots());
        await Future.wait([refreshSessions(), refreshDevices()]);
        if (!_stale(startGen) && identical(_rpc, newRpc)) {
          final s = open;
          if (s != null) await _resubscribe(s);
        }
        return true;
      } on Object {
        await newRpc.close();
        return false;
      }
    } finally {
      _upgrading = false;
    }
  }

  Future<void> _drop() async {
    _botRefreshTimer?.cancel();
    _botRefreshTimer = null;
    final rpc = _rpc;
    _rpc = null;
    unawaited(_events?.cancel()); // stops at once; see Rpc.close
    _events = null;
    open?.endLive();
    if (rpc != null) await rpc.close();
  }

  Future<Map<String, dynamic>> _call(
    String method, [
    Map<String, Object?>? params,
  ]) {
    final rpc = _rpc;
    if (rpc == null) return Future.error(RpcError('DISCONNECTED'));
    return rpc.call(method, params);
  }

  Future<void> _refreshRelayInfo() async {
    try {
      final r = await _call('relay.info');
      final c = conn;
      if (c == null || c.relay == null) return;
      if (r['enabled'] == true && r['mailbox'] == c.relay!.mailbox) {
        conn = c.copyWith(
          relay: c.relay!.withEndpoint(
            '${r['url'] ?? ''}',
            '${r['accessSecret'] ?? ''}',
          ),
        );
      } else {
        conn = c.copyWith(relay: c.relay!.withEndpoint('', ''));
      }
      await _save();
    } on Object {
      // older computer / relay off: keep what we had
    }
  }

  // ---- lists ----

  void _resetSavedListSnapshots() {
    _lastSavedSessionsJson = null;
    _lastSavedBotsJson = null;
    _lastBotsInboxJson = null;
  }

  void _saveSessionsIfChanged() {
    final encoded = jsonEncode(sessions.map((s) => s.toJson()).toList());
    if (encoded == _lastSavedSessionsJson) return;
    _lastSavedSessionsJson = encoded;
    unawaited(cache.saveSessions(sessions));
  }

  void _saveBotsIfChanged() {
    final encoded = jsonEncode(bots.map((b) => b.toJson()).toList());
    if (encoded == _lastSavedBotsJson) return;
    _lastSavedBotsJson = encoded;
    unawaited(cache.saveBots(bots));
  }

  Future<void> refreshSessions() async {
    final gen = _gen;
    try {
      final r = await _call('sessions.list');
      if (gen != _gen) return;
      final prevEncoded = jsonEncode(sessions.map((s) => s.toJson()).toList());
      final wasFromCache = sessionsFromCache;
      sessions = sortSessions(
        (r['sessions'] as List? ?? const [])
            .map(SessionSummary.fromJson)
            .whereType<SessionSummary>()
            .toList(),
      );
      sessionsFromCache = false;
      final nextEncoded = jsonEncode(sessions.map((s) => s.toJson()).toList());
      if (nextEncoded != _lastSavedSessionsJson) {
        _lastSavedSessionsJson = nextEncoded;
        unawaited(cache.saveSessions(sessions));
      }
      if (nextEncoded != prevEncoded || wasFromCache) {
        changed.notify();
      }
    } on RpcError catch (e) {
      if (e.code == 'UNAVAILABLE') {
        if (gen != _gen) return;
        sessions = [];
        sessionsFromCache = false;
        changed.notify();
        return;
      }
      rethrow;
    }
  }

  Future<void> refreshDevices() async {
    try {
      final r = await _call('devices.list');
      devices = (r['devices'] as List? ?? const [])
          .map(DeviceInfo.fromJson)
          .whereType<DeviceInfo>()
          .toList();
      changed.notify();
    } on RpcError {
      // not essential
    }
  }

  static List<SessionSummary> sortSessions(List<SessionSummary> list) {
    int rank(SessionSummary s) =>
        s.needsYou ? 0 : (s.status == SessionStatus.running ? 1 : 2);
    return list..sort((a, b) {
      final r = rank(a).compareTo(rank(b));
      return r != 0 ? r : b.updatedAt.compareTo(a.updatedAt);
    });
  }

  // ---- one session ----

  /// Open a session: cached transcript first, then history + live subscription when online.
  Future<SessionStream> openSession(String id) async {
    final gen = _gen;
    final s = SessionStream(id);
    s.summary = sessions.where((x) => x.id == id).firstOrNull;
    final cached = await cache.loadTranscript(id);
    if (gen != _gen) return s;
    if (cached.isNotEmpty) {
      s.applyHistory({
        'events': cached.map((m) => m.toJson()).toList(),
        'session': s.summary?.toJson(),
        'approvals': const [],
        'watermark': 0,
      });
      _fillSessionPreviewFromMessages(s.id, s.messages);
    }
    open = s;
    if (_rpc != null) await _resubscribe(s);
    return s;
  }

  void closeSession(SessionStream s) {
    if (!identical(open, s)) return;
    unawaited(
      cache.saveTranscript(s.id, s.messages.where((m) => !m.pending).toList()),
    );
    open = null;
  }

  Future<void> reloadSession(SessionStream s) async {
    if (_rpc != null) await _resubscribe(s);
  }

  Future<void> _resubscribe(SessionStream s) async {
    final gen = _gen;
    try {
      final h = await _call('sessions.history', {'sessionId': s.id});
      if (!identical(open, s) || gen != _gen) return;
      s.applyHistory(h);
      s.beginSubscribe();
      final r = await _call('sessions.subscribe', {
        'sessionId': s.id,
        'after': s.watermark,
      });
      if (!identical(open, s) || gen != _gen) return;
      s.applySubscribe(r);
      _fillSessionPreviewFromMessages(s.id, s.messages);
      unawaited(
        cache.saveTranscript(
          s.id,
          s.messages.where((m) => !m.pending).toList(),
        ),
      );
    } on RpcError catch (e) {
      s.endLive();
      s.lastError = e.code;
      s.changed.notify();
    }
  }

  static String _formatPreviewText(String raw) {
    final collapsed = raw.trim().replaceAll(RegExp(r'\s+'), ' ');
    if (collapsed.length <= 160) return collapsed;
    return collapsed.substring(0, 160);
  }

  void _fillSessionPreviewFromMessages(String sid, List<HistoryMessage> list) {
    final idx = sessions.indexWhere((x) => x.id == sid);
    if (idx < 0) return;
    for (var i = list.length - 1; i >= 0; i--) {
      final m = list[i];
      if (m.pending) continue;
      final preview = m.text.trim().isNotEmpty
          ? _formatPreviewText(m.text)
          : (m.images > 0 ? '[${m.images} image]' : '');
      if (preview.isEmpty) continue;
      final cur = sessions[idx];
      if (cur.lastMessage == preview && cur.lastMessageRole == m.role) return;
      if (cur.lastMessage.isNotEmpty && m.partial) return;
      sessions[idx] = cur.copyWith(
        lastMessage: preview,
        lastMessageRole: m.role,
        updatedAt: m.timestamp > cur.updatedAt ? m.timestamp : cur.updatedAt,
      );
      sortSessions(sessions);
      _saveSessionsIfChanged();
      changed.notify();
      return;
    }
  }

  void _onEvent(RpcEvent e) {
    final sid = e.data['sessionId'];
    final s = open;
    if (s != null && sid == s.id) s.onEvent(e);
    if (e.name == 'session.update') {
      final parsed = SessionSummary.fromJson({...e.data, 'id': sid});
      if (parsed != null) {
        final i = sessions.indexWhere((x) => x.id == parsed.id);
        final sum =
            (i >= 0 &&
                parsed.lastMessage.isEmpty &&
                sessions[i].lastMessage.isNotEmpty)
            ? parsed.copyWith(
                lastMessage: sessions[i].lastMessage,
                lastMessageRole: sessions[i].lastMessageRole,
              )
            : parsed;
        if (i >= 0) {
          sessions[i] = sum;
        } else {
          sessions.add(sum);
        }
        sortSessions(sessions);
        _saveSessionsIfChanged();
        changed.notify();
      }
    } else if (e.name == 'session.message' && sid is String) {
      final m = HistoryMessage.fromJson(e.data['message']);
      if (m != null && !m.partial) {
        final preview = m.text.trim().isNotEmpty
            ? _formatPreviewText(m.text)
            : (m.images > 0 ? '[${m.images} image]' : '');
        if (preview.isNotEmpty) {
          final i = sessions.indexWhere((x) => x.id == sid);
          if (i >= 0) {
            final cur = sessions[i];
            sessions[i] = cur.copyWith(
              lastMessage: preview,
              lastMessageRole: m.role,
              updatedAt: m.timestamp > cur.updatedAt
                  ? m.timestamp
                  : cur.updatedAt,
            );
            sortSessions(sessions);
            _saveSessionsIfChanged();
            changed.notify();
          }
        }
      }
    } else if (e.name == 'hello.advertised') {
      unawaited(_syncTunnel(e.data));
    } else if (e.name == 'hello.lan') {
      unawaited(
        _syncLan(e.data).then((_) {
          if (!_disposed &&
              !_suspended &&
              phase == Phase.online &&
              (route == 'relay' || reachability == 'tunnel')) {
            _scheduleLanUpgrade();
          }
        }),
      );
    } else if (e.name == 'relay.updated') {
      unawaited(_syncRelayUpdated(e.data));
    } else if (e.name == 'session.reminder') {
      final noticeId = '${sid ?? ''}';
      final botId = '${e.data['botId'] ?? ''}';
      final itemId = '${e.data['itemId'] ?? ''}';
      final kind = '${e.data['kind'] ?? ''}';
      if ((noticeId.isNotEmpty || botId.isNotEmpty) &&
          (kind == 'approval' || kind == 'turnDone' || kind == 'botFailure') &&
          !_disposed &&
          !reminders.isClosed) {
        reminders.add(
          ReminderNotice(
            sessionId: noticeId,
            kind: kind,
            botId: botId,
            itemId: itemId,
          ),
        );
      }
    } else if (e.name.startsWith('bots.') || e.name == 'blackboards.changed') {
      if (!_disposed && !botEvents.isClosed) {
        botEvents.add(e);
      }
      _scheduleBotsRefresh();
    }
  }

  static Set<String> _parseSupportedMethods(Object? raw) {
    if (raw is! Map) return {};
    final out = <String>{};
    for (final entry in raw.entries) {
      final v = entry.value;
      if (v is Map && v['status'] != null && v['status'] != 'ready') continue;
      out.add('${entry.key}');
    }
    return out;
  }

  void _scheduleBotsRefresh() {
    if (_disposed || _suspended || phase != Phase.online || !supportsBots) {
      return;
    }
    _botRefreshTimer?.cancel();
    _botRefreshTimer = Timer(const Duration(milliseconds: 250), () {
      unawaited(refreshBots());
    });
  }

  // ---- background push config (hosted on computer, managed on phone) ----

  Future<PushConfig> getPushConfig() async =>
      PushConfig.fromJson(await _call('push.get'));

  Future<PushConfig> setPushConfig({
    required bool enabled,
    required String url,
    String? token,
  }) async {
    final params = <String, Object?>{'enabled': enabled, 'url': url};
    if (token != null) params['token'] = token;
    return PushConfig.fromJson(await _call('push.set', params));
  }

  Future<PushConfig> testPush() async =>
      PushConfig.fromJson(await _call('push.test'));

  Future<void> send(
    SessionStream s,
    String text, {
    List<PendingImageAttachment> images = const [],
    List<String> fileRefs = const [],
    List<SendTextAttachment> textAttachments = const [],
    bool swarm = false,
    List<String> linkedPeerIds = const [],
  }) async {
    final t = text.trim();
    if (t.isEmpty &&
        images.isEmpty &&
        fileRefs.isEmpty &&
        textAttachments.isEmpty) {
      return;
    }
    final echoText = t.isNotEmpty
        ? t
        : [
            for (final r in fileRefs) '@$r',
            for (final a in textAttachments) a.name,
          ].join(' ');
    final previewItems = images
        .map((im) => MessageImage(mime: im.mime, localBytes: im.bytes))
        .toList();
    final echo = s.addPending(echoText, imageItems: previewItems);
    try {
      final payloads = <Map<String, Object?>>[];
      for (final img in images) {
        if (img.bytes.length > 72 * 1024) {
          final url = await _uploadChatImage(s.id, img);
          payloads.add({'url': url, 'mime': img.mime, 'name': img.name});
        } else {
          payloads.add({
            'mime': img.mime,
            'data': base64Encode(img.bytes),
            'name': img.name,
          });
        }
      }
      await _call('sessions.send', {
        'sessionId': s.id,
        'text': t,
        if (payloads.isNotEmpty) 'images': payloads,
        if (fileRefs.isNotEmpty) 'fileRefs': fileRefs,
        if (textAttachments.isNotEmpty)
          'attachments': textAttachments.map((a) => a.toJson()).toList(),
        if (swarm) 'swarm': true,
        if (swarm && linkedPeerIds.isNotEmpty) 'linkedPeerIds': linkedPeerIds,
      });
    } on Object {
      s.dropPending(echo);
      rethrow;
    }
  }

  Future<String> _uploadChatImage(
    String sessionId,
    PendingImageAttachment img,
  ) async {
    final start = await _call('sessions.image.start', {
      'sessionId': sessionId,
      'mime': img.mime,
      'size': img.bytes.length,
    });
    final id = '${start['id'] ?? ''}';
    final maxChunk = (start['maxChunk'] as num?)?.toInt() ?? 48 * 1024;
    final chunkLen = maxChunk.clamp(4096, 48 * 1024);
    var offset = 0;
    while (offset < img.bytes.length) {
      final end = min(offset + chunkLen, img.bytes.length);
      final slice = img.bytes.sublist(offset, end);
      await _call('sessions.image.chunk', {
        'id': id,
        'offset': offset,
        'data': base64Encode(slice),
      });
      offset = end;
    }
    final fin = await _call('sessions.image.finish', {'id': id});
    final url = '${fin['url'] ?? ''}';
    if (url.isEmpty) throw RpcError('INTERNAL', 'missing uploaded image url');
    return url;
  }

  Future<Uint8List?> fetchChatImage(String assetUrl) {
    final cached = _imageCache.remove(assetUrl);
    if (cached != null) {
      _imageCache[assetUrl] = cached;
      return Future.value(cached);
    }
    return _imageInflight.putIfAbsent(assetUrl, () async {
      try {
        final out = BytesBuilder(copy: false);
        var offset = 0;
        while (true) {
          final r = await _call('sessions.image.get', {
            'url': assetUrl,
            'offset': offset,
            'length': 64 * 1024,
          });
          final b64 = '${r['data'] ?? ''}';
          if (b64.isNotEmpty) {
            final chunk = base64Decode(b64);
            out.add(chunk);
            offset += chunk.length;
          }
          if (r['done'] == true || b64.isEmpty) break;
        }
        final bytes = out.takeBytes();
        _putImageCache(assetUrl, bytes);
        return bytes;
      } on Object {
        return null;
      } finally {
        _imageInflight.remove(assetUrl);
      }
    });
  }

  Future<void> cancel(SessionStream s) =>
      _call('sessions.cancel', {'sessionId': s.id});

  Future<void> answer(
    SessionStream s,
    PendingApproval a, {
    required bool approve,
    String? optionId,
    String? choice,
    String? feedback,
  }) async {
    final params = <String, Object?>{'sessionId': s.id, 'approvalId': a.id};
    if (optionId != null && optionId.isNotEmpty) params['optionId'] = optionId;
    if (choice != null && choice.isNotEmpty) params['choice'] = choice;
    if (feedback != null && feedback.trim().isNotEmpty) {
      params['feedback'] = feedback.trim();
    }
    await _call(approve ? 'sessions.approve' : 'sessions.reject', params);
    s.removeApproval(a.id);
  }

  Future<void> answerQuestion(
    SessionStream s,
    PendingQuestion q, {
    required String action,
    List<QuestionAnswerPick> answers = const [],
    String? details,
  }) async {
    final params = <String, Object?>{
      'sessionId': s.id,
      'questionId': q.id,
      'action': action,
      if (action == 'answer')
        'answers': answers.map((a) => a.toJson()).toList(),
      if (details != null && details.trim().isNotEmpty)
        'details': details.trim(),
    };
    await _call('sessions.answerQuestion', params);
    s.removeQuestion(q.id);
  }

  /// Approve or reject the first pending approval in [sessionId] even if no [SessionStream] is open.
  Future<bool> quickAnswerSession(
    String sessionId, {
    required bool approve,
    String? feedback,
  }) async {
    PendingApproval? target;
    final opened = open;
    if (opened != null &&
        opened.id == sessionId &&
        opened.approvals.isNotEmpty) {
      target = opened.approvals.first;
    } else {
      final h = await _call('sessions.history', {
        'sessionId': sessionId,
        'limit': 20,
      });
      final list = (h['approvals'] as List? ?? const [])
          .map(PendingApproval.fromJson)
          .whereType<PendingApproval>()
          .toList();
      if (list.isNotEmpty) target = list.first;
    }
    if (target == null) return false;
    if (target.id == 'pending-plan') return false;
    if (approve && target.isPlan && !target.canApprovePlan) return false;
    final params = <String, Object?>{
      'sessionId': sessionId,
      'approvalId': target.id,
    };
    if (approve && target.isPlan) params['choice'] = 'manual';
    if (!approve && feedback != null && feedback.trim().isNotEmpty) {
      params['feedback'] = feedback.trim();
    }
    await _call(approve ? 'sessions.approve' : 'sessions.reject', params);
    if (opened != null && opened.id == sessionId) {
      opened.removeApproval(target.id);
    }
    unawaited(refreshSessions());
    return true;
  }

  Future<bool> loadOlderHistory(SessionStream s, {int limit = 50}) async {
    if (!s.more || _loadingMore || _rpc == null) return false;
    _loadingMore = true;
    try {
      final params = <String, Object?>{'sessionId': s.id, 'limit': limit};
      if (s.oldestSeq != null) {
        params['beforeSeq'] = s.oldestSeq;
      }
      if (s.oldestId != null) {
        params['beforeId'] = s.oldestId;
      }
      final h = await _call('sessions.history', params);
      if (identical(open, s)) {
        s.prependOlderHistory(h);
      }
      return true;
    } finally {
      _loadingMore = false;
    }
  }

  Future<SessionChanges> getSessionChanges(String sessionId) async {
    final r = await _call('sessions.changes', {'sessionId': sessionId});
    return SessionChanges.fromJson(r);
  }

  Future<SessionContext> getSessionContext(String sessionId) async {
    final r = await _call('sessions.context', {'sessionId': sessionId});
    return SessionContext.fromJson(r);
  }

  Future<SessionRuntimes> getSessionRuntimes([String? sessionId]) async {
    final params = <String, Object?>{};
    if (sessionId != null && sessionId.isNotEmpty) {
      params['sessionId'] = sessionId;
    }
    return SessionRuntimes.fromJson(await _call('sessions.runtimes', params));
  }

  Future<SessionModelCatalog> getSessionModelCatalog({
    String? sessionId,
    String? backend,
    String? source,
    bool refresh = false,
  }) async {
    final params = <String, Object?>{};
    if (sessionId != null && sessionId.isNotEmpty) {
      params['sessionId'] = sessionId;
    }
    if (backend != null && backend.isNotEmpty) params['backend'] = backend;
    if (source != null && source.isNotEmpty) params['source'] = source;
    if (refresh) params['refresh'] = true;
    return SessionModelCatalog.fromJson(
      await _call('sessions.modelCatalog', params),
    );
  }

  Future<SessionModelState> setSessionModel({
    required String sessionId,
    String? backend,
    String? source,
    String? model,
    String? effort,
    String? accountId,
    String? projectId,
  }) async {
    final params = <String, Object?>{'sessionId': sessionId};
    if (backend != null && backend.isNotEmpty) params['backend'] = backend;
    if (source != null && source.isNotEmpty) params['source'] = source;
    if (model != null && model.isNotEmpty) params['model'] = model;
    if (effort != null && effort.isNotEmpty) params['effort'] = effort;
    if (accountId != null && accountId.isNotEmpty) {
      params['accountId'] = accountId;
    }
    if (projectId != null && projectId.isNotEmpty) {
      params['projectId'] = projectId;
    }
    final res = await _call('sessions.setModel', params);
    final st = SessionModelState.fromJson(res['state']);
    final idx = sessions.indexWhere((x) => x.id == sessionId);
    if (idx >= 0) {
      sessions[idx] = sessions[idx].copyWith(
        backend: st.backend.isNotEmpty ? st.backend : null,
        model: st.model,
        modelLabel: st.displayModel,
        effort: st.effort,
        projectId: projectId != null && projectId.isNotEmpty ? projectId : null,
      );
      if (open != null && open!.id == sessionId) {
        open!.summary = sessions[idx];
        open!.changed.notify();
      }
      changed.notify();
    }
    return st;
  }

  Future<WorkspaceDirsResult> listWorkspaceDirs({String path = ''}) async {
    final params = <String, Object?>{};
    if (path.isNotEmpty) params['path'] = path;
    return WorkspaceDirsResult.fromJson(await _call('workspace.dirs', params));
  }

  Future<ProjectOption> pickWorkspaceDir({
    required String path,
    String? name,
  }) async {
    final params = <String, Object?>{'path': path};
    if (name != null && name.trim().isNotEmpty) params['name'] = name.trim();
    final res = await _call('workspace.pickDir', params);
    final proj = ProjectOption.fromJson(res['project']);
    if (proj == null) {
      throw RpcError(
        'INTERNAL',
        'missing project in workspace.pickDir response',
      );
    }
    return proj;
  }

  Future<SessionSummary> setSessionProject({
    required String sessionId,
    required String projectId,
  }) async {
    final res = await _call('sessions.setProject', {
      'sessionId': sessionId,
      'projectId': projectId,
    });
    final sum = SessionSummary.fromJson(res['session']);
    if (sum == null) {
      throw RpcError(
        'INTERNAL',
        'missing session in sessions.setProject response',
      );
    }
    _upsertSessionSummary(sum);
    return sum;
  }

  Future<List<QuotaEntry>> listQuotas() async {
    final res = await _call('quota.list', const {});
    return parseQuotaEntries(res['entries']);
  }

  Future<QuotaRefreshResult> refreshQuota({String? tool}) async {
    final params = <String, Object?>{};
    if (tool != null && tool.isNotEmpty) params['tool'] = tool;
    return QuotaRefreshResult.fromJson(await _call('quota.refresh', params));
  }

  Future<SessionSummary> switchRuntime(
    String sessionId, {
    required String backend,
    String? projectId,
  }) async {
    final params = <String, Object?>{
      'sessionId': sessionId,
      'backend': backend,
    };
    if (projectId != null && projectId.isNotEmpty) {
      params['projectId'] = projectId;
    }
    final res = await _call('sessions.switchRuntime', params);
    final sum = SessionSummary.fromJson(res['session']);
    if (sum == null) {
      throw RpcError('INTERNAL', 'missing session in switchRuntime response');
    }
    _upsertSessionSummary(sum);
    return sum;
  }

  Future<SessionSummary> createSession({
    required String backend,
    String? projectId,
    String? title,
  }) async {
    final params = <String, Object?>{'backend': backend};
    if (projectId != null && projectId.isNotEmpty) {
      params['projectId'] = projectId;
    }
    if (title != null && title.trim().isNotEmpty) {
      params['title'] = title.trim();
    }
    final res = await _call('sessions.create', params);
    final sum = SessionSummary.fromJson(res['session']);
    if (sum == null) {
      throw RpcError('INTERNAL', 'missing session in createSession response');
    }
    _upsertSessionSummary(sum);
    return sum;
  }

  void _upsertSessionSummary(SessionSummary sum) {
    final i = sessions.indexWhere((x) => x.id == sum.id);
    if (i >= 0) {
      sessions[i] = sum;
    } else {
      sessions.add(sum);
    }
    sortSessions(sessions);
    _saveSessionsIfChanged();
    final cur = open;
    if (cur != null && cur.id == sum.id) {
      cur.summary = sum;
      cur.changed.notify();
    }
    changed.notify();
  }

  // ---- agents board, swarm & continuous tasks ----

  Future<MobileFleetState> getFleetState() async =>
      MobileFleetState.fromJson(await _call('fleet.state', const {}));

  Future<MobileFleetState> controlFleet({
    required String action,
    String? id,
    bool? enabled,
    String? mode,
  }) async {
    final res = await _call('fleet.control', {
      'action': action,
      if (id != null && id.isNotEmpty) 'id': id,
      'enabled': ?enabled,
      if (mode != null && mode.isNotEmpty) 'mode': mode,
    });
    return MobileFleetState.fromJson(res);
  }

  Future<MobileSwarmOverview> getSwarmOverview() async =>
      MobileSwarmOverview.fromJson(await _call('swarm.overview', const {}));

  Future<MobileSwarmSessionState> getSwarmSession(String sessionId) async =>
      MobileSwarmSessionState.fromJson(
        await _call('swarm.session', {'sessionId': sessionId}),
        fallbackSessionId: sessionId,
      );

  Future<MobileSwarmJoinable?> setSessionJoinable(
    String sessionId,
    bool joinable, {
    String? rolePrompt,
  }) async {
    final res = await _call('swarm.setJoinable', {
      'sessionId': sessionId,
      'joinable': joinable,
      'rolePrompt': ?rolePrompt,
    });
    final idx = sessions.indexWhere((x) => x.id == sessionId);
    if (idx >= 0) {
      sessions[idx] = sessions[idx].copyWith(joinable: joinable);
      _saveSessionsIfChanged();
      if (open != null && open!.id == sessionId) {
        open!.summary = sessions[idx];
        open!.changed.notify();
      }
      changed.notify();
    }
    return MobileSwarmJoinable.fromJson(res);
  }

  Future<MobileSwarmControlResult> controlSwarm({
    required String swarmId,
    required String action,
    String? workerName,
  }) async {
    final res = await _call('swarm.control', {
      'swarmId': swarmId,
      'action': action,
      if (workerName != null && workerName.isNotEmpty) 'workerName': workerName,
    });
    return MobileSwarmControlResult.fromJson(res);
  }

  Future<MobileSwarmBoardPost?> postSwarmBoard({
    required String swarmId,
    required String content,
  }) async => MobileSwarmBoardPost.fromJson(
    await _call('swarm.post', {'swarmId': swarmId, 'content': content}),
  );

  Future<MobileSwarmSessionSnapshot?> linkSwarmPeer({
    required String sessionId,
    required String peerSessionId,
    bool unlink = false,
  }) async {
    final res = await _call('swarm.linkPeer', {
      'sessionId': sessionId,
      'peerSessionId': peerSessionId,
      if (unlink) 'unlink': true,
    });
    return MobileSwarmSessionSnapshot.fromJson(res['swarm']);
  }

  Future<MobileSwarmNotification?> notifySwarmPeer({
    required String fromSessionId,
    required String toSessionId,
    required String content,
    bool autoWake = false,
  }) async {
    final res = await _call('swarm.notifyPeer', {
      'fromSessionId': fromSessionId,
      'toSessionId': toSessionId,
      'content': content,
      'kind': 'handoff',
      if (autoWake) 'autoWake': true,
    });
    return MobileSwarmNotification.fromJson(res);
  }

  Future<MobileSwarmNotification?> ackSwarmNotification({
    required String notificationId,
    required String status,
    bool wake = false,
  }) async {
    final res = await _call('swarm.ackNotification', {
      'notificationId': notificationId,
      'status': status,
      if (wake) 'wake': true,
    });
    return MobileSwarmNotification.fromJson(res);
  }

  Future<List<MobileTaskItem>> listTasks() async {
    final res = await _call('tasks.list', const {});
    return (res['tasks'] as List? ?? const [])
        .map(MobileTaskItem.fromJson)
        .whereType<MobileTaskItem>()
        .toList();
  }

  Future<MobileTaskDetail?> getTaskDetail(String id) async =>
      MobileTaskDetail.fromJson(await _call('tasks.detail', {'id': id}));

  Future<MobileTaskItem?> createTask({
    required String title,
    required String goal,
    String? projectId,
    int? everyMinutes,
  }) async {
    final res = await _call('tasks.create', {
      'title': title,
      'goal': goal,
      if (projectId != null && projectId.isNotEmpty) 'projectId': projectId,
      if (everyMinutes != null && everyMinutes > 0)
        'everyMinutes': everyMinutes,
    });
    return MobileTaskItem.fromJson(res['task']);
  }

  Future<MobileTaskItem?> runTaskCommand({
    required String id,
    required String action,
    String? requestId,
    bool? approve,
    String? input,
  }) async {
    final res = await _call('tasks.command', {
      'id': id,
      'action': action,
      if (requestId != null && requestId.isNotEmpty) 'requestId': requestId,
      'approve': ?approve,
      if (input != null && input.isNotEmpty) 'input': input,
    });
    return MobileTaskItem.fromJson(res['task']);
  }

  /// Transcribe recorded WAV audio via desktop `voice.transcribe` RPC (chunked to fit maxFrameBytes).
  Future<String> transcribeVoice(Uint8List wav) async {
    if (wav.isEmpty) return '';
    const maxChunk = 128 * 1024;
    if (wav.length <= maxChunk) {
      final res = await _call('voice.transcribe', {
        'chunkIndex': 0,
        'totalChunks': 1,
        'audioBase64': base64Encode(wav),
      });
      return '${res['text'] ?? ''}';
    }
    final uploadId = '${DateTime.now().microsecondsSinceEpoch}';
    final total = (wav.length + maxChunk - 1) ~/ maxChunk;
    Map<String, dynamic> lastRes = const {};
    for (var i = 0; i < total; i++) {
      final start = i * maxChunk;
      final end = min(start + maxChunk, wav.length);
      final slice = Uint8List.sublistView(wav, start, end);
      lastRes = await _call('voice.transcribe', {
        'uploadId': uploadId,
        'chunkIndex': i,
        'totalChunks': total,
        'audioBase64': base64Encode(slice),
      });
    }
    return '${lastRes['text'] ?? ''}';
  }

  /// File transfer over this authenticated link. Offline calls fail with DISCONNECTED.
  FileTransferClient get files => FileTransferClient(_call);

  /// Pull a session's recent history (up to 200 messages) and optionally store it in the local cache.
  /// Does not subscribe or replace the open live session.
  Future<FetchedHistory> fetchHistory(String id, {bool persist = true}) async {
    final gen = _gen;
    final h = await _call('sessions.history', {'sessionId': id});
    final messages = (h['events'] as List? ?? const [])
        .map(HistoryMessage.fromJson)
        .whereType<HistoryMessage>()
        .toList();
    if (persist && gen == _gen) {
      unawaited(
        cache.saveTranscript(id, messages.where((m) => !m.pending).toList()),
      );
    }
    return FetchedHistory(
      summary: SessionSummary.fromJson(h['session']),
      messages: messages,
      more: h['more'] == true,
    );
  }

  // ---- Bots & Blackboards (mobilecp.v1) ----

  Future<void> refreshBots() async {
    final gen = _gen;
    if (phase != Phase.online || !supportsBots) return;
    try {
      final res = await Future.wait<Object?>([
        _call('bots.list', const {}),
        _call(
          'bots.inboxList',
          const {},
        ).catchError((_) => <String, dynamic>{'items': const []}),
      ]);
      if (gen != _gen) return;
      final listData = BotsListData.fromJson(res[0]);
      final inboxMap = res[1] as Map?;
      final inboxItems = (inboxMap?['items'] as List? ?? const [])
          .map(BotInboxItem.fromJson)
          .whereType<BotInboxItem>()
          .toList();
      final prevBotsJson = jsonEncode(bots.map((b) => b.toJson()).toList());
      final prevPending = pendingBotInboxCount;
      final prevDlq = openBotDlqCount;
      final wasFromCache = botsFromCache;
      bots = listData.bots;
      botInbox = inboxItems;
      pendingBotInboxCount = inboxItems.isNotEmpty
          ? inboxItems.length
          : listData.pendingInboxCount;
      openBotDlqCount = listData.openDlqCount;
      botsFromCache = false;
      final nextBotsJson = jsonEncode(bots.map((b) => b.toJson()).toList());
      final nextInboxJson = jsonEncode(inboxMap?['items'] ?? const []);
      if (nextBotsJson != _lastSavedBotsJson) {
        _lastSavedBotsJson = nextBotsJson;
        unawaited(cache.saveBots(bots));
      }
      final changedAny =
          nextBotsJson != prevBotsJson ||
          nextInboxJson != _lastBotsInboxJson ||
          pendingBotInboxCount != prevPending ||
          openBotDlqCount != prevDlq ||
          wasFromCache;
      _lastBotsInboxJson = nextInboxJson;
      if (changedAny) {
        changed.notify();
      }
    } on Object {
      // keep cached or previous state on transient failure
    }
  }

  Future<BotTimeline?> getBotTimeline(String botId, {int limit = 50}) async {
    final gen = _gen;
    if (phase != Phase.online) {
      return cache.loadBotTimeline(botId);
    }
    final res = await _call('bots.timeline', {'botId': botId, 'limit': limit});
    final tl = BotTimeline.fromJson(res);
    if (tl != null && gen == _gen) {
      unawaited(cache.saveBotTimeline(botId, tl));
    }
    return tl;
  }

  Future<BotTimeline?> loadCachedBotTimeline(String botId) =>
      cache.loadBotTimeline(botId);

  Future<BotDialogueTurn?> chatBot({
    required String botId,
    required String message,
    bool chatOnly = false,
  }) async {
    final res = await _call('bots.chat', {
      'botId': botId,
      'message': message,
      if (chatOnly) 'chatOnly': true,
    });
    return BotDialogueTurn.fromJson(res['turn']);
  }

  Future<BotTriggerResult> triggerBot({
    required String botId,
    String message = '',
    String workflowId = '',
  }) async {
    final res = await _call('bots.trigger', {
      'botId': botId,
      if (message.isNotEmpty) 'message': message,
      if (workflowId.isNotEmpty && workflowId != 'primary')
        'workflowId': workflowId,
    });
    return BotTriggerResult.fromJson(res);
  }

  Future<bool> cancelBotRun(String runId) async {
    final res = await _call('bots.cancelRun', {'runId': runId});
    return res['cancelled'] == true;
  }

  Future<BotRunDetail?> getBotRunDetail(String runId) async {
    final res = await _call('bots.runDetail', {'runId': runId});
    return BotRunDetail.fromJson(res);
  }

  Future<List<BotInboxItem>> listBotInbox({String botId = ''}) async {
    final res = await _call('bots.inboxList', {
      if (botId.isNotEmpty) 'botId': botId,
    });
    final list = (res['items'] as List? ?? const [])
        .map(BotInboxItem.fromJson)
        .whereType<BotInboxItem>()
        .toList();
    if (botId.isEmpty) {
      botInbox = list;
      pendingBotInboxCount = list.length;
      changed.notify();
    }
    return list;
  }

  Future<BotInboxItem?> resolveBotInbox({
    required String id,
    required String action,
    String? feedback,
    Map<String, dynamic>? payload,
  }) async {
    final res = await _call('bots.resolveInbox', {
      'id': id,
      'action': action,
      if (feedback != null && feedback.isNotEmpty) 'feedback': feedback,
      'payload': ?payload,
    });
    unawaited(refreshBots());
    return BotInboxItem.fromJson(res['item']);
  }

  Future<bool> setBotEnabled(String botId, bool enabled) async {
    final res = await _call('bots.setEnabled', {
      'botId': botId,
      'enabled': enabled,
    });
    unawaited(refreshBots());
    return res['enabled'] == true;
  }

  Future<BotDraftChatResult> draftBotFromChat({
    required List<Map<String, String>> messages,
    String language = 'zh',
  }) async {
    final res = await _call('bots.draftFromChat', {
      'messages': messages,
      'language': language,
    });
    return BotDraftChatResult.fromJson(res);
  }

  Future<BotSummary?> createSimpleBot({
    required String name,
    String description = '',
    required String systemPrompt,
    String icon = 'nomi:0',
    String modelRef = '',
  }) async {
    final res = await _call('bots.createSimple', {
      'name': name,
      if (description.isNotEmpty) 'description': description,
      'systemPrompt': systemPrompt,
      if (icon.isNotEmpty) 'icon': icon,
      if (modelRef.isNotEmpty) 'modelRef': modelRef,
    });
    final created = BotSummary.fromJson(res['bot']);
    if (created != null) {
      bots = [created, ...bots.where((b) => b.id != created.id)];
      _saveBotsIfChanged();
      changed.notify();
    }
    return created;
  }

  Future<BotRunSummary?> replayBotStep({
    required String runId,
    required String nodeId,
  }) async {
    final res = await _call('bots.replayStep', {
      'runId': runId,
      'nodeId': nodeId,
    });
    unawaited(refreshBots());
    return BotRunSummary.fromJson(res['run']);
  }

  Future<List<BotDlqItem>> listBotDlq({String botId = ''}) async {
    final res = await _call('bots.dlqList', {
      if (botId.isNotEmpty) 'botId': botId,
    });
    return (res['items'] as List? ?? const [])
        .map(BotDlqItem.fromJson)
        .whereType<BotDlqItem>()
        .toList();
  }

  Future<BotRunSummary?> replayBotDlq({
    required String id,
    Map<String, dynamic>? payload,
  }) async {
    final res = await _call('bots.replayDlq', {'id': id, 'payload': ?payload});
    unawaited(refreshBots());
    return BotRunSummary.fromJson(res['run']);
  }

  Future<bool> dismissBotDlq(String id) async {
    final res = await _call('bots.dismissDlq', {'id': id});
    unawaited(refreshBots());
    return res['dismissed'] == true;
  }

  Future<List<BotLedgerRecord>> listBotLedger({
    required String botId,
    String query = '',
    int limit = 100,
  }) async {
    final res = await _call('bots.ledgerList', {
      'botId': botId,
      if (query.isNotEmpty) 'query': query,
      'limit': limit,
    });
    return (res['records'] as List? ?? const [])
        .map(BotLedgerRecord.fromJson)
        .whereType<BotLedgerRecord>()
        .toList();
  }

  Future<BotExample?> getBotExample({
    required String botId,
    String workflowId = '',
    String language = 'zh',
  }) async {
    final res = await _call('bots.example', {
      'botId': botId,
      if (workflowId.isNotEmpty && workflowId != 'primary')
        'workflowId': workflowId,
      'language': language,
    });
    return BotExample.fromJson(res);
  }

  Future<List<BlackboardSummary>> listBlackboards() async {
    final res = await _call('blackboards.list', const {});
    return (res['boards'] as List? ?? const [])
        .map(BlackboardSummary.fromJson)
        .whereType<BlackboardSummary>()
        .toList();
  }

  Future<BlackboardEntriesData> getBlackboardEntries(String boardId) async {
    final res = await _call('blackboards.entries', {'boardId': boardId});
    return BlackboardEntriesData.fromJson(res);
  }

  Future<bool> releaseBlackboardLease({
    required String boardId,
    required String key,
  }) async {
    final res = await _call('blackboards.releaseLease', {
      'boardId': boardId,
      'key': key,
    });
    return res['released'] == true;
  }

  // ---- session lifecycle, recovery, rewind & rich send ----

  Future<List<SessionSummary>> listSessionsWithOptions({
    bool includeArchived = false,
  }) async {
    final res = await _call('sessions.list', {
      if (includeArchived) 'includeArchived': true,
    });
    final list = (res['sessions'] as List? ?? const [])
        .map(SessionSummary.fromJson)
        .whereType<SessionSummary>()
        .toList();
    if (!includeArchived) {
      sessions = list;
      sessionsFromCache = false;
      changed.notify();
    }
    return list;
  }

  Future<void> sendRichMessage(
    String sessionId,
    String text, {
    List<String> fileRefs = const [],
    List<SendTextAttachment> attachments = const [],
  }) async {
    await _call('sessions.send', {
      'sessionId': sessionId,
      'text': text,
      if (fileRefs.isNotEmpty) 'fileRefs': fileRefs,
      if (attachments.isNotEmpty)
        'attachments': attachments.map((a) => a.toJson()).toList(),
    });
  }

  Future<SessionSummary?> renameSession(String sessionId, String title) async {
    final res = await _call('sessions.rename', {
      'sessionId': sessionId,
      'title': title,
    });
    final sum = SessionSummary.fromJson(res['session']);
    if (sum != null) {
      _upsertSessionLocal(sum);
    }
    return sum;
  }

  Future<SessionSummary?> pinSession(String sessionId, bool pinned) async {
    final res = await _call('sessions.pin', {
      'sessionId': sessionId,
      'pinned': pinned,
    });
    final sum = SessionSummary.fromJson(res['session']);
    if (sum != null) {
      _upsertSessionLocal(sum);
    }
    return sum;
  }

  Future<SessionSummary?> archiveSession(
    String sessionId,
    bool archived,
  ) async {
    final res = await _call('sessions.archive', {
      'sessionId': sessionId,
      'archived': archived,
    });
    final sum = SessionSummary.fromJson(res['session']);
    if (sum != null) {
      if (archived) {
        sessions = sessions.where((s) => s.id != sessionId).toList();
      } else {
        _upsertSessionLocal(sum);
      }
      changed.notify();
    }
    return sum;
  }

  Future<bool> deleteSession(String sessionId) async {
    final res = await _call('sessions.delete', {'sessionId': sessionId});
    if (res['deleted'] == true) {
      sessions = sessions.where((s) => s.id != sessionId).toList();
      changed.notify();
      return true;
    }
    return false;
  }

  void _upsertSessionLocal(SessionSummary sum) {
    final idx = sessions.indexWhere((s) => s.id == sum.id);
    if (idx >= 0) {
      final copy = List<SessionSummary>.from(sessions);
      copy[idx] = sum;
      sessions = copy;
    } else {
      sessions = [sum, ...sessions];
    }
    changed.notify();
  }

  Future<SessionSummary?> resolveSessionRecovery(
    String sessionId,
    String decision,
  ) async {
    final res = await _call('sessions.resolveRecovery', {
      'sessionId': sessionId,
      'decision': decision,
    });
    final sum = SessionSummary.fromJson(res['session']);
    if (sum != null) _upsertSessionLocal(sum);
    return sum;
  }

  Future<RewindResult> rewindSession({
    required String sessionId,
    String messageId = '',
    String editText = '',
    bool regenerate = false,
  }) async {
    final res = await _call('sessions.rewind', {
      'sessionId': sessionId,
      if (messageId.isNotEmpty) 'messageId': messageId,
      if (editText.isNotEmpty) 'editText': editText,
      if (regenerate) 'regenerate': true,
    });
    return RewindResult.fromJson(res);
  }

  // ---- workspace files ----

  Future<WorkspaceFilesResult> listWorkspaceFiles({
    String sessionId = '',
    String projectId = '',
    String subPath = '',
    String query = '',
  }) async {
    final res = await _call('workspace.files', {
      if (sessionId.isNotEmpty) 'sessionId': sessionId,
      if (projectId.isNotEmpty) 'projectId': projectId,
      if (subPath.isNotEmpty) 'subPath': subPath,
      if (query.isNotEmpty) 'query': query,
    });
    return WorkspaceFilesResult.fromJson(res);
  }

  Future<WorkspaceFileContent> readWorkspaceFile({
    String sessionId = '',
    String projectId = '',
    required String relPath,
  }) async {
    final res = await _call('workspace.readFile', {
      if (sessionId.isNotEmpty) 'sessionId': sessionId,
      if (projectId.isNotEmpty) 'projectId': projectId,
      'relPath': relPath,
    });
    return WorkspaceFileContent.fromJson(res);
  }

  // ---- gateway balances, host metrics, memory, kb & bot meta ----

  Future<GatewayBalancesReport> getGatewayBalances({
    String providerId = '',
    bool refresh = false,
  }) async {
    final res = await _call('gateway.balances', {
      if (providerId.isNotEmpty) 'providerId': providerId,
      if (refresh) 'refresh': true,
    });
    return GatewayBalancesReport.fromJson(res);
  }

  Future<HostMetrics> getHostMetrics() async {
    final res = await _call('host.metrics', const {});
    return HostMetrics.fromJson(res);
  }

  Future<MemoryListReport> listMemories({String filter = ''}) async {
    final res = await _call('memory.list', {
      if (filter.isNotEmpty) 'filter': filter,
    });
    return MemoryListReport.fromJson(res);
  }

  Future<MemoryFactItem?> upsertMemoryFact({
    String id = '',
    String kind = 'preference',
    required String text,
  }) async {
    final res = await _call('memory.upsertFact', {
      if (id.isNotEmpty) 'id': id,
      if (kind.isNotEmpty) 'kind': kind,
      'text': text,
    });
    return MemoryFactItem.fromJson(res['fact']);
  }

  Future<bool> removeMemory({required String kind, required String id}) async {
    final res = await _call('memory.remove', {'kind': kind, 'id': id});
    return res['removed'] == true;
  }

  Future<MemorySettings> setMemoryEnabled({
    required bool enabled,
    bool? recall,
  }) async {
    final res = await _call('memory.setEnabled', {
      'enabled': enabled,
      'recall': ?recall,
    });
    return MemorySettings.fromJson(res['settings']);
  }

  Future<KbStateReport> getKbState() async {
    final res = await _call('kb.state', const {});
    return KbStateReport.fromJson(res);
  }

  Future<KbSearchReport> searchKb(String query, {int topK = 8}) async {
    final res = await _call('kb.search', {'query': query, 'topK': topK});
    return KbSearchReport.fromJson(res);
  }

  Future<bool> toggleKbSource(String id, bool enabled) async {
    final res = await _call('kb.toggleSource', {'id': id, 'enabled': enabled});
    return res['ok'] == true;
  }

  Future<KbProgressInfo> reindexKb({bool force = false}) async {
    final res = await _call('kb.reindex', {'force': force});
    return KbProgressInfo.fromJson(res);
  }

  Future<BotSummary?> updateBotMeta({
    required String botId,
    String? name,
    String? description,
    String? systemPrompt,
    String? modelRef,
  }) async {
    final res = await _call('bots.updateMeta', {
      'botId': botId,
      'name': ?name,
      'description': ?description,
      'systemPrompt': ?systemPrompt,
      'modelRef': ?modelRef,
    });
    final updated = BotSummary.fromJson(res['bot']);
    if (updated != null) {
      unawaited(refreshBots());
    }
    return updated;
  }

  Future<bool> deleteBot(String botId) async {
    final res = await _call('bots.delete', {'botId': botId});
    if (res['deleted'] == true) {
      bots = bots.where((b) => b.id != botId).toList();
      _saveBotsIfChanged();
      changed.notify();
      return true;
    }
    return false;
  }
}

class FetchedHistory {
  const FetchedHistory({
    this.summary,
    this.messages = const [],
    this.more = false,
  });
  final SessionSummary? summary;
  final List<HistoryMessage> messages;
  final bool more;
}
