import 'dart:convert';
import 'dart:typed_data';

import 'package:nomi_mobile/core/b64.dart';
import 'package:nomi_mobile/core/discovery.dart';
import 'package:nomi_mobile/core/models.dart';
import 'package:nomi_mobile/core/spki.dart';
import 'package:test/test.dart';

// openssl-generated P-256 certificate; pin = sha256(openssl x509 -pubkey | openssl pkey -pubin -outform DER)
const _certB64 =
    'MIIBjjCCATSgAwIBAgIUQ1cReXe0kDg4oYVwtUKMP3cMNsQwCgYIKoZIzj0EAwIwFDESMBAGA1UEAwwJbm9taS10ZXN0MB4XDTI2MTEyODIzMjAyOFoXDTM2MTEyNTIzMjAyOFowFDESMBAGA1UEAwwJbm9taS10ZXN0MFkwEwYHKoZIzj0CAQYIKoZIzj0DAQcDQgAES3l//AnmeahG6pn4wooa2bnzKbsjBytstBFIGSSQOHFHEivIui2ILWDEw9dOXNNSf0C7oqUNq8yu+jE7dOCHA6NkMGIwHQYDVR0OBBYEFEzFcVKJtYSBdRsYzgM3Be7k+6G6MB8GA1UdIwQYMBaAFEzFcVKJtYSBdRsYzgM3Be7k+6G6MA8GA1UdEwEB/wQFMAMBAf8wDwYDVR0RBAgwBocEfwAAATAKBggqhkjOPQQDAgNIADBFAiEA7uLLlsEJz+WJq5KBlpG3D5AvhC1sP+arG238kktMJGYCIDSmhRIIItrB0o4x0YK8YuexXjd3+XP+0/iioCZF5p02';
const _certPin =
    'f02a739433d9c881a2c0a56d3e606afb30a11a092bd877e6286ac51b7ee6753d';
final _pin = 'ab' * 32;

String _link(Map<String, Object?> payload) =>
    'nomi-phone://pair#${b64urlEncode(utf8.encode(jsonEncode(payload)))}';

void main() {
  group('Bot mobile projections', () {
    test(
      'runtime accepts only nomi/cli and preserves the read-only fields',
      () {
        for (final kind in ['nomi', 'cli']) {
          final runtime = {
            'kind': kind,
            'modelRef': 'provider/model',
            'cli': 'codex',
            'source': 'thirdParty',
            'accountId': 'account-1',
            'model': 'model-1',
            'reasoningEffort': 'high',
          };
          final bot = BotSummary.fromJson({'id': 'b1', 'runtime': runtime})!;
          expect(bot.runtime?.kind, kind);
          expect(bot.runtime?.modelRef, 'provider/model');
          expect(bot.runtime?.cli, 'codex');
          expect(bot.runtime?.source, 'thirdParty');
          expect(bot.runtime?.accountId, 'account-1');
          expect(bot.runtime?.model, 'model-1');
          expect(bot.runtime?.reasoningEffort, 'high');
          expect(bot.toJson()['runtime'], runtime);
        }
      },
    );

    test(
      'missing and invalid runtime are omitted without inferring a default',
      () {
        for (final runtime in [
          null,
          'cli',
          [],
          {},
          {'kind': ''},
          {'kind': 'unknown'},
          {'kind': 'Nomi'},
        ]) {
          final bot = BotSummary.fromJson({'id': 'b1', 'runtime': runtime})!;
          expect(bot.runtime, isNull);
          expect(bot.toJson().containsKey('runtime'), isFalse);
        }
        final bot = BotSummary.fromJson({'id': 'b1'})!;
        expect(bot.runtime, isNull);
        final minimal = BotRuntimeSummary.fromJson({
          'kind': 'nomi',
          'model': 42,
        })!;
        expect(minimal.toJson(), {'kind': 'nomi'});
      },
    );

    test('impactDiffClipped defaults to false and survives cached JSON', () {
      for (final clipped in [null, false, 'true', true]) {
        final item = BotInboxItem.fromJson({
          'id': 'in1',
          'impactDiffClipped': clipped,
        })!;
        expect(item.impactDiffClipped, clipped == true);
        expect(
          BotInboxItem.fromJson(item.toJson())!.impactDiffClipped,
          clipped == true,
        );
      }
    });
  });

  group('pair link', () {
    test('parses host, port, secret and normalises the pin', () {
      final l = PairLink.parse(
        _link({
          'v': 1,
          'host': '192.168.1.20',
          'port': 47800,
          'secret': 's3cret',
          'hostname': 'Mac',
          'tls': {'spkiSha256': _pin.toUpperCase()},
        }),
      )!;
      expect(l.host, '192.168.1.20');
      expect(l.port, 47800);
      expect(l.secret, 's3cret');
      expect(l.hostname, 'Mac');
      expect(l.tlsPin, _pin);
    });
    test('not a link → null; broken link → FormatException that does not echo the secret', () {
      expect(PairLink.parse('https://example.com/'), isNull);
      // the old browser-page forms are not pairing links any more
      final payload = _link({'host': 'h', 'port': 1, 'secret': 'x'})
          .split('#')
          .last;
      expect(
        PairLink.parse('https://192.168.1.20:47800/#pair=$payload'),
        isNull,
      );
      expect(
        PairLink.parse('https://192.168.1.20:47800/?pair=$payload'),
        isNull,
      );
      expect(
        () => PairLink.parse('nomi-phone://pair#!!!'),
        throwsFormatException,
      );
      expect(
        () => PairLink.parse(_link({'host': 'h', 'port': 0, 'secret': 'x'})),
        throwsFormatException,
      );
      expect(
        () => PairLink.parse(_link({'host': 'h', 'port': 1, 'secret': ''})),
        throwsFormatException,
      );
      expect(
        () => PairLink.parse(
          _link({'v': 2, 'host': 'h', 'port': 1, 'secret': 'x'}),
        ),
        throwsFormatException,
      );
      try {
        PairLink.parse(_link({'host': 'h', 'port': 0, 'secret': 'topsecret'}));
      } on FormatException catch (e) {
        expect(e.toString(), isNot(contains('topsecret')));
      }
    });
    test('an invalid pin is treated as no pin', () {
      final l = PairLink.parse(
        _link({
          'host': 'h',
          'port': 1,
          'secret': 'x',
          'tls': {'spkiSha256': 'zz'},
        }),
      )!;
      expect(l.tlsPin, '');
    });
    test('parses valid relay info and ignores malformed relay info without throwing', () {
      final good = PairLink.parse(
        _link({
          'v': 1,
          'host': '192.168.1.20',
          'port': 47800,
          'secret': 's3cret',
          'relay': {'url': 'wss://relay.example.com:47910', 'access': 'sec-1'},
        }),
      )!;
      expect(good.relay, isNotNull);
      expect(good.relay!.url, 'wss://relay.example.com:47910');
      expect(good.relay!.access, 'sec-1');

      final legacy = PairLink.parse(
        _link({
          'v': 1,
          'host': '192.168.1.20',
          'port': 47800,
          'secret': 's3cret',
          'relay': {
            'url': 'wss://relay.example.com:47910',
            'key': 'A' * 43,
            'access': 'sec-1',
          },
        }),
      )!;
      expect(legacy.relay, isNotNull);
      expect(legacy.relay!.url, 'wss://relay.example.com:47910');

      for (final bad in [
        'not-a-map',
        {'url': 'http://insecure.example.com'},
        {'url': 'wss://relay.example.com', 'access': 'bad space'},
      ]) {
        final l = PairLink.parse(
          _link({'host': 'h', 'port': 1, 'secret': 'x', 'relay': bad}),
        )!;
        expect(l.relay, isNull, reason: 'bad relay $bad should be ignored');
      }
    });
  });

  group('conn info', () {
    test('round-trips and keeps only well-formed relay credentials', () {
      final c = ConnInfo.fromJson({
        'host': 'h',
        'port': 1,
        'token': 't',
        'tlsPin': _pin,
        'relay': {
          'key': 'A' * 43,
          'mailbox': 'B' * 22,
          'url': 'http://evil',
          'access': 'ok-1',
        },
      })!;
      expect(c.relay!.url, '', reason: 'http:// is not a relay url');
      expect(c.relay!.access, 'ok-1');
      final back = ConnInfo.fromJson(jsonDecode(jsonEncode(c.toJson())))!;
      expect(back.toJson(), c.toJson());
      expect(
        ConnInfo.fromJson({
          'host': 'h',
          'port': 1,
          'token': 't',
          'relay': {'key': 'short', 'mailbox': 'x'},
        })!.relay,
        isNull,
      );
      expect(ConnInfo.fromJson({'host': 'h', 'port': 1}), isNull);
    });
    test('relay url rule matches the desktop', () {
      expect(isRelayUrl('wss://relay.example'), isTrue);
      expect(isRelayUrl('ws://127.0.0.1:8080'), isTrue);
      expect(isRelayUrl('ws://relay.example'), isFalse);
      expect(isRelayUrl('wss://u:p@relay.example'), isFalse);
      expect(isRelayUrl('wss://relay.example/?x=1'), isFalse);
    });
  });

  group('spki pin', () {
    test('matches openssl for a real certificate', () {
      expect(spkiSha256Hex(base64.decode(_certB64)), _certPin);
    });
    test('garbage does not parse', () {
      expect(spkiSha256Hex(Uint8List.fromList([0x30, 0x82, 0xff, 0xff])), '');
      expect(spkiSha256Hex(Uint8List(0)), '');
      expect(pinEquals(_pin, _pin), isTrue);
      expect(pinEquals(_pin, 'cd' * 32), isFalse);
    });
  });

  test('discovery keeps only this computer (same pin), dedups, skips the saved address', () {
    final conn = ConnInfo(
      host: '10.0.0.2',
      port: 47800,
      token: 't',
      tlsPin: _pin,
    );
    final got = matchCandidates([
      DiscoveryCandidate(host: '10.0.0.9', port: 47800, pin: _pin),
      DiscoveryCandidate(
        host: '10.0.0.9',
        port: 47800,
        pin: _pin.toUpperCase(),
      ),
      DiscoveryCandidate(host: '10.0.0.2', port: 47800, pin: _pin),
      DiscoveryCandidate(host: '10.0.0.7', port: 47800, pin: 'cd' * 32),
      DiscoveryCandidate(host: '10.0.0.8', port: 0, pin: _pin),
    ], conn);
    expect(got.map((c) => c.host), ['10.0.0.9']);
    expect(
      matchCandidates([
        DiscoveryCandidate(host: 'x', port: 1, pin: ''),
      ], ConnInfo(host: 'h', port: 1, token: 't', tlsPin: '')),
      isEmpty,
    );
  });

  test('isPrivateLanHost and ConnInfo.lanEndpoints round-trip', () {
    expect(isPrivateLanHost('192.168.1.10'), isTrue);
    expect(isPrivateLanHost('10.0.0.2'), isTrue);
    expect(isPrivateLanHost('172.16.5.4'), isTrue);
    expect(isPrivateLanHost('fd7a:115c:a1e0::1'), isTrue);
    expect(isPrivateLanHost('fe80::1'), isTrue);
    expect(isPrivateLanHost('100.64.0.1'), isFalse);
    expect(isPrivateLanHost('8.8.8.8'), isFalse);
    expect(isPrivateLanHost('nomi.example.com'), isFalse);

    final c = ConnInfo.fromJson({
      'host': 'nomi.example.com',
      'port': 47800,
      'token': 'tok',
      'tlsPin': _pin,
      'lanEndpoints': [
        {'host': '192.168.1.20', 'port': 47800},
        {'host': '192.168.1.20', 'port': 47800},
        {'host': '10.0.0.5', 'port': 47800},
        {'host': '127.0.0.1', 'port': 47800},
      ],
    })!;
    expect(c.lanEndpoints.map((e) => e.toString()), [
      '192.168.1.20:47800',
      '10.0.0.5:47800',
    ]);
    final back = ConnInfo.fromJson(jsonDecode(jsonEncode(c.toJson())))!;
    expect(back.lanEndpoints.map((e) => e.toString()), [
      '192.168.1.20:47800',
      '10.0.0.5:47800',
    ]);
  });
}
