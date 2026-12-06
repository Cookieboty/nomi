import 'package:flutter/services.dart';

class NetworkSnapshot {
  const NetworkSnapshot({required this.hasNetwork, required this.transport});

  final bool hasNetwork;

  /// 'wifi' | 'ethernet' | 'cellular' | 'other' | 'none'
  final String transport;

  bool get isLocalTransport => transport == 'wifi' || transport == 'ethernet';

  factory NetworkSnapshot.fromMap(Object? raw) {
    if (raw is! Map) {
      return const NetworkSnapshot(hasNetwork: true, transport: 'other');
    }
    final has = raw['hasNetwork'] == true;
    final tr = '${raw['transport'] ?? (has ? 'other' : 'none')}';
    return NetworkSnapshot(hasNetwork: has, transport: tr);
  }
}

/// Listens to OS network transitions via `nomi/network` and notifies [NomiClient].
/// MissingPluginException is ignored so pure widget / headless tests stay clean.
class NetworkMonitor {
  NetworkMonitor({MethodChannel? channel}) : _channel = channel ?? const MethodChannel('nomi/network');

  final MethodChannel _channel;
  void Function(NetworkSnapshot)? _onChanged;
  bool _started = false;

  void start(void Function(NetworkSnapshot) onChanged) {
    _onChanged = onChanged;
    if (_started) return;
    _started = true;
    _channel.setMethodCallHandler((call) async {
      if (call.method == 'onNetworkChanged') {
        _onChanged?.call(NetworkSnapshot.fromMap(call.arguments));
      }
    });
  }

  void dispose() {
    if (!_started) return;
    _started = false;
    _onChanged = null;
    _channel.setMethodCallHandler(null);
  }
}
