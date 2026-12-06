// Finding an already-paired computer again on the LAN via mDNS (_nomimobilecp._tcp, see the
// desktop's discovery.go). Only candidates whose advertised pin equals the saved pin are used, and
// the connection is still TLS-pinned and token-authenticated: discovery can never replace pairing.

import 'dart:async';
import 'dart:io';

import 'package:multicast_dns/multicast_dns.dart';

import 'models.dart';

/// Optional platform hooks set by the Flutter app layer (e.g. Android WifiManager.MulticastLock)
/// so that this package stays pure Dart for standalone VM tests.
Future<bool> Function()? multicastLockAcquire;
Future<void> Function()? multicastLockRelease;

class DiscoveryCandidate {
  const DiscoveryCandidate({required this.host, required this.port, required this.pin, this.instance = '', this.hostname = ''});
  final String host;
  final int port;
  final String pin;
  final String instance;
  final String hostname;
  String get label => hostname.isNotEmpty ? hostname : (instance.isNotEmpty ? instance : host);
}

typedef DiscoverFn = Future<List<DiscoveryCandidate>> Function();

/// Keeps only candidates for this computer (same pin), deduplicated, saved address last.
List<DiscoveryCandidate> matchCandidates(List<DiscoveryCandidate> all, ConnInfo conn) {
  final seen = <String>{};
  final out = <DiscoveryCandidate>[];
  for (final c in all) {
    if (conn.tlsPin.isEmpty || cleanPin(c.pin) != conn.tlsPin) continue;
    if (c.port < 1 || c.port > 65535 || c.host.isEmpty) continue;
    final key = '${c.host}:${c.port}';
    if (key == '${conn.host}:${conn.port}' || !seen.add(key)) continue;
    out.add(c);
  }
  return out;
}

const serviceName = '_nomimobilecp._tcp.local';

/// Real mDNS browse with concurrent PTR/TXT/SRV/A resolution and early return.
/// Returns [] on any error (e.g. multicast blocked).
Future<List<DiscoveryCandidate>> mdnsDiscover({Duration window = const Duration(seconds: 3)}) =>
    mdnsDiscoverFast(window: window);

/// Streams PTR, TXT, SRV and A lookups concurrently and completes early once [targetPin]
/// is found (after a brief grace window to gather sibling interface IPs).
Future<List<DiscoveryCandidate>> mdnsDiscoverFast({
  Duration window = const Duration(milliseconds: 1800),
  String targetPin = '',
}) {
  final out = <DiscoveryCandidate>[];
  final seenCand = <String>{};
  final seenPtr = <String>{};
  final completer = Completer<List<DiscoveryCandidate>>();
  final cleanTarget = cleanPin(targetPin);

  runZonedGuarded(
    () async {
      final client = MDnsClient(rawDatagramSocketFactory: (dynamic host, int port,
              {bool reuseAddress = true, bool reusePort = false, int ttl = 255}) =>
          RawDatagramSocket.bind(host, port, reuseAddress: true, reusePort: false, ttl: ttl));
      var lockAcquired = false;
      if (multicastLockAcquire != null) {
        try {
          lockAcquired = await multicastLockAcquire!();
        } on Object {
          // Widget / headless unit tests do not register platform channels.
        }
      }

      var finished = false;
      Timer? totalTimer;
      Timer? targetGraceTimer;
      final subs = <StreamSubscription<dynamic>>[];
      final timers = <Timer>[];

      Future<void> finishNow() async {
        if (finished) return;
        finished = true;
        totalTimer?.cancel();
        targetGraceTimer?.cancel();
        for (final t in timers) {
          t.cancel();
        }
        for (final s in subs) {
          unawaited(s.cancel());
        }
        client.stop();
        if (lockAcquired && multicastLockRelease != null) {
          try {
            await multicastLockRelease!();
          } on Object {
            // Ignore platform channel teardown errors.
          }
        }
        if (!completer.isCompleted) {
          completer.complete(List<DiscoveryCandidate>.of(out));
        }
      }

      void addCandidate(DiscoveryCandidate c) {
        final key = '${cleanPin(c.pin)}:${c.host}:${c.port}';
        if (!seenCand.add(key)) return;
        out.add(c);
        if (cleanTarget.isNotEmpty && cleanPin(c.pin) == cleanTarget && targetGraceTimer == null) {
          targetGraceTimer = Timer(const Duration(milliseconds: 150), () {
            unawaited(finishNow());
          });
        }
      }

      Future<void> resolvePtr(PtrResourceRecord ptr) async {
        if (finished) return;
        final txt = <String, String>{};
        var txtReady = false;
        var txtDone = false;
        var srvDone = false;
        final srvs = <SrvResourceRecord>[];
        final startedTargets = <String>{};
        final ptrSubs = <StreamSubscription<dynamic>>[];
        final done = Completer<void>();
        Timer? ptrGrace;
        var activeAddressLookups = 0;

        void maybeCompletePtr() {
          if (done.isCompleted) return;
          if (txtDone && srvDone && activeAddressLookups == 0) {
            done.complete();
            return;
          }
          if (txtReady && srvs.isNotEmpty && activeAddressLookups == 0 && ptrGrace != null && !ptrGrace!.isActive) {
            done.complete();
          }
        }

        void emitHost(SrvResourceRecord srv, String host) {
          if (finished || host.isEmpty || srv.port < 1 || srv.port > 65535) return;
          if (txt['role'] != 'nomi-phone-control' || txt['proto'] != '1') return;
          addCandidate(DiscoveryCandidate(
            host: host,
            port: srv.port,
            pin: txt['pin'] ?? '',
            instance: txt['instance'] ?? '',
            hostname: txt['hostname'] ?? '',
          ));
          ptrGrace ??= Timer(const Duration(milliseconds: 150), () {
            if (!done.isCompleted) done.complete();
          });
          timers.add(ptrGrace!);
        }

        void startAddressLookup(SrvResourceRecord srv) {
          if (finished || !txtReady) return;
          if (txt['role'] != 'nomi-phone-control' || txt['proto'] != '1') return;
          final targetKey = '${srv.target}:${srv.port}';
          if (!startedTargets.add(targetKey)) return;
          if (txt['host'] != null && txt['host']!.isNotEmpty) {
            emitHost(srv, txt['host']!);
          }
          activeAddressLookups++;
          final aSub = client
              .lookup<IPAddressResourceRecord>(ResourceRecordQuery.addressIPv4(srv.target), timeout: window)
              .listen(
                (a) => emitHost(srv, a.address.address),
                onError: (Object _) {},
                onDone: () {
                  activeAddressLookups--;
                  maybeCompletePtr();
                },
              );
          subs.add(aSub);
          ptrSubs.add(aSub);
        }

        final txtSub = client
            .lookup<TxtResourceRecord>(ResourceRecordQuery.text(ptr.domainName), timeout: window)
            .listen(
              (t) {
                for (final line in t.text.split('\n')) {
                  final i = line.indexOf('=');
                  if (i > 0) txt[line.substring(0, i)] = line.substring(i + 1);
                }
                txtReady = true;
                if (txt['role'] != 'nomi-phone-control' || txt['proto'] != '1') {
                  if (!done.isCompleted) done.complete();
                  return;
                }
                for (final srv in srvs) {
                  startAddressLookup(srv);
                }
              },
              onError: (Object _) {},
              onDone: () {
                txtDone = true;
                if (!txtReady && !done.isCompleted) done.complete();
                maybeCompletePtr();
              },
            );
        subs.add(txtSub);
        ptrSubs.add(txtSub);

        final srvSub = client
            .lookup<SrvResourceRecord>(ResourceRecordQuery.service(ptr.domainName), timeout: window)
            .listen(
              (s) {
                srvs.add(s);
                if (txtReady) startAddressLookup(s);
              },
              onError: (Object _) {},
              onDone: () {
                srvDone = true;
                if (srvs.isEmpty && !done.isCompleted) done.complete();
                maybeCompletePtr();
              },
            );
        subs.add(srvSub);
        ptrSubs.add(srvSub);

        final fallback = Timer(window, () {
          if (!done.isCompleted) done.complete();
        });
        timers.add(fallback);
        await done.future;
        fallback.cancel();
        ptrGrace?.cancel();
        for (final s in ptrSubs) {
          await s.cancel();
        }
      }

      try {
        await client.start();
        totalTimer = Timer(window, () {
          unawaited(finishNow());
        });
        final ptrDone = Completer<void>();
        final tasks = <Future<void>>[];
        final ptrSub = client
            .lookup<PtrResourceRecord>(ResourceRecordQuery.serverPointer(serviceName), timeout: window)
            .listen(
              (ptr) {
                if (finished || !seenPtr.add(ptr.domainName)) return;
                tasks.add(resolvePtr(ptr));
              },
              onError: (Object _) {},
              onDone: () {
                if (!ptrDone.isCompleted) ptrDone.complete();
              },
            );
        subs.add(ptrSub);
        await ptrDone.future;
        if (!finished && tasks.isNotEmpty) {
          await Future.wait(tasks);
        }
      } on Object {
        // multicast blocked / no network: nothing found
      } finally {
        await finishNow();
      }
    },
    (err, st) {
      // Suppress async RawDatagramSocket multicast send errors (e.g. errno = 1 on restricted Android networks).
      if (!completer.isCompleted) {
        completer.complete(List<DiscoveryCandidate>.of(out));
      }
    },
  );
  return completer.future;
}
