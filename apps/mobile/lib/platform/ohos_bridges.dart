// HarmonyOS NEXT (API 12+) native MethodChannel bridges.
// Every bridge degrades gracefully when the native ArkTS plugin is not registered (e.g. unit tests).
import 'dart:async';
import 'dart:io';

import 'package:flutter/services.dart';

import '../core/discovery.dart';
import '../core/errors.dart';
import '../core/files.dart';
import '../core/models.dart';
import '../core/store.dart';
import 'secure_store.dart';
import 'transfer_picker.dart';

/// System directories & external URL launcher backed by `nomi/ohos_system` on HarmonyOS NEXT.
const _ohosSystemChannel = MethodChannel('nomi/ohos_system');

Future<Map<String, String>> _readOhosDirs() async {
  try {
    final raw = await _ohosSystemChannel.invokeMethod<Object>('getDirs');
    if (raw is Map) {
      return {
        for (final entry in raw.entries)
          if (entry.value != null) '${entry.key}': '${entry.value}',
      };
    }
  } on Object {
    // Fallback to temp directory when native channel is absent (e.g. unit tests).
  }
  return const {};
}

Future<Directory> ohosSupportDirectory() async {
  final dirs = await _readOhosDirs();
  final base = dirs['filesDir'];
  final dir = (base != null && base.isNotEmpty)
      ? Directory('$base/support')
      : Directory('${Directory.systemTemp.path}/nomi_ohos_support');
  await dir.create(recursive: true);
  return dir;
}

Future<Directory> ohosCacheDirectory() async {
  final dirs = await _readOhosDirs();
  final base = dirs['cacheDir'];
  final dir = (base != null && base.isNotEmpty)
      ? Directory(base)
      : Directory('${Directory.systemTemp.path}/nomi_ohos_cache');
  await dir.create(recursive: true);
  return dir;
}

Future<Directory> ohosDocumentsDirectory() async {
  final dirs = await _readOhosDirs();
  final base = dirs['filesDir'];
  final dir = (base != null && base.isNotEmpty)
      ? Directory('$base/documents')
      : Directory('${Directory.systemTemp.path}/nomi_ohos_documents');
  await dir.create(recursive: true);
  return dir;
}

Future<bool> ohosLaunchExternalUrl(Uri uri) async {
  try {
    return (await _ohosSystemChannel.invokeMethod<bool>('openUrl', {
          'url': uri.toString(),
        })) ??
        false;
  } on Object {
    return false;
  }
}

/// SecretStore backed by HarmonyOS `@kit.AssetStoreKit` (local-only, first unlock, no cloud sync).
class OhosAssetSecretStore implements SecretStore {
  OhosAssetSecretStore({
    MethodChannel? channel,
    SecretStore? fallback,
  }) : _ch = channel ?? const MethodChannel('nomi/secure_store'),
       _fallback = fallback ?? KeychainSecretStore();

  final MethodChannel _ch;
  final SecretStore _fallback;

  @override
  Future<String?> read(String key) async {
    try {
      return await _ch.invokeMethod<String>('read', {'key': key, 'service': secretService});
    } on MissingPluginException {
      return _fallback.read(key);
    }
  }

  @override
  Future<void> write(String key, String value) async {
    try {
      await _ch.invokeMethod<void>('write', {
        'key': key,
        'value': value,
        'service': secretService,
      });
    } on MissingPluginException {
      await _fallback.write(key, value);
    }
  }

  @override
  Future<void> delete(String key) async {
    try {
      await _ch.invokeMethod<void>('delete', {'key': key, 'service': secretService});
    } on MissingPluginException {
      await _fallback.delete(key);
    }
  }
}

/// TransferPicker backed by HarmonyOS `@kit.CoreFileKit` / `@kit.MediaLibraryKit` zero-permission pickers.
class OhosTransferPicker implements TransferPicker {
  OhosTransferPicker({
    MethodChannel? channel,
    TransferPicker? fallback,
  }) : _ch = channel ?? const MethodChannel('nomi/picker'),
       _fallback = fallback ?? FilePickerTransferPicker();

  final MethodChannel _ch;
  final TransferPicker _fallback;

  @override
  Future<List<PickedLocalFile>> pick({required bool photos}) async {
    try {
      final raw = await _ch.invokeMethod<List<Object?>>(
        photos ? 'pickImages' : 'pickFiles',
        const {'maxBytes': fileMaxBytes},
      );
      if (raw == null || raw.isEmpty) return const [];
      final out = <PickedLocalFile>[];
      for (final item in raw) {
        if (item is! Map) continue;
        final name = '${item['name'] ?? ''}'.trim();
        if (name.isEmpty) continue;
        final size = item['size'] is num ? (item['size'] as num).toInt() : 0;
        final uri = '${item['uri'] ?? ''}';
        final mime = item['mime'] is String ? item['mime'] as String : null;
        if (size > fileMaxBytes) {
          throw RpcError('BAD_INPUT', 'file is larger than 25 MiB');
        }
        out.add(
          PickedLocalFile(
            name: name,
            size: size,
            mime: mime,
            path: uri,
            read: () async {
              final bytes = await _ch.invokeMethod<Uint8List>('readBytes', {
                'uri': uri,
                'maxBytes': fileMaxBytes,
              });
              if (bytes == null) {
                throw RpcError('INTERNAL', 'could not read selected file');
              }
              if (bytes.length > fileMaxBytes) {
                throw RpcError('BAD_INPUT', 'file is larger than 25 MiB');
              }
              return bytes;
            },
          ),
        );
      }
      return out;
    } on MissingPluginException {
      return _fallback.pick(photos: photos);
    }
  }

  @override
  Future<bool> saveFile({
    required String name,
    required String sourcePath,
    required Uint8List bytes,
  }) async {
    try {
      return (await _ch.invokeMethod<bool>('saveFile', {
            'name': name,
            'path': sourcePath,
            'bytes': bytes,
          })) ??
          false;
    } on MissingPluginException {
      return false;
    } on PlatformException {
      return false;
    }
  }
}

/// Deep-link receiver backed by HarmonyOS `EntryAbility` (`want.uri` forwarded over `nomi/deeplink`).
class OhosDeepLinkSource {
  OhosDeepLinkSource({MethodChannel? channel})
      : _ch = channel ?? const MethodChannel('nomi/deeplink') {
    _ch.setMethodCallHandler((call) async {
      if (call.method == 'onLink') {
        final raw = '${call.arguments ?? ''}'.trim();
        final uri = Uri.tryParse(raw);
        if (uri != null && !_ctrl.isClosed) {
          _ctrl.add(uri);
        }
      }
    });
  }

  final MethodChannel _ch;
  final _ctrl = StreamController<Uri>.broadcast();

  Stream<Uri> get uriLinkStream => _ctrl.stream;

  Future<Uri?> getInitialLink() async {
    try {
      final raw = await _ch.invokeMethod<String>('getInitialLink');
      if (raw == null || raw.trim().isEmpty) return null;
      return Uri.tryParse(raw.trim());
    } on Object {
      return null;
    }
  }

  void dispose() {
    _ch.setMethodCallHandler(null);
    unawaited(_ctrl.close());
  }
}

/// Launches HarmonyOS `@kit.ScanKit` native barcode scanner and returns the raw scanned string.
Future<String?> scanQrWithOhosScanKit({MethodChannel? channel}) async {
  final ch = channel ?? const MethodChannel('nomi/scanner');
  try {
    final val = await ch.invokeMethod<String>('scanQr');
    if (val == null || val.trim().isEmpty) return null;
    return val.trim();
  } on Object {
    return null;
  }
}

/// Discovers `_nomimobilecp._tcp` via HarmonyOS `@kit.NetworkKit` native mDNS when UDP multicast is blocked.
Future<List<DiscoveryCandidate>> discoverWithOhosMdns({MethodChannel? channel}) async {
  final ch = channel ?? const MethodChannel('nomi/mdns');
  try {
    final raw = await ch.invokeMethod<List<Object?>>('discover', const {
      'serviceType': '_nomimobilecp._tcp',
    });
    if (raw == null || raw.isEmpty) return const [];
    final out = <DiscoveryCandidate>[];
    for (final item in raw) {
      if (item is! Map) continue;
      final host = '${item['host'] ?? ''}'.trim();
      final port = item['port'] is num ? (item['port'] as num).toInt() : 0;
      if (host.isEmpty || port <= 0 || port > 65535) continue;
      final txt = <String, String>{};
      final rawTxt = item['txt'];
      if (rawTxt is Map) {
        for (final e in rawTxt.entries) {
          txt['${e.key}'] = '${e.value}';
        }
      }
      final pin = cleanPin(txt['pin']);
      if (pin.isEmpty) continue;
      if (txt['role'] != null && txt['role'] != 'nomi-mobilecp') continue;
      out.add(
        DiscoveryCandidate(
          host: host,
          port: port,
          pin: pin,
          instance: txt['id'] ?? '',
          hostname: txt['hostname'] ?? txt['host'] ?? '',
        ),
      );
    }
    return out;
  } on Object {
    return const [];
  }
}
