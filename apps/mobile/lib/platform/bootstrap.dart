// Composition root for the real app: wires the pure-Dart client to the OS keychain, the on-disk
// cache, mDNS (with Android's multicast lock) and a readable device name. No UI here.
import 'dart:io';

import 'package:path_provider/path_provider.dart';

import '../core/client.dart';
import '../core/discovery.dart';
import 'file_cache.dart';
import 'multicast.dart';
import 'ohos_bridges.dart';
import 'platform_env.dart';
import 'secure_store.dart';

/// The name the desktop's device list shows for this phone (the user can revoke it there).
String defaultDeviceName() {
  if (Platform.isIOS) return 'iPhone';
  if (Platform.isAndroid) return 'Android';
  if (isOhosPlatform) return 'HarmonyOS';
  return 'Phone';
}

Future<NomiClient> createClient() async {
  final secrets = isOhosPlatform ? OhosAssetSecretStore() : KeychainSecretStore();
  final supportDir = isOhosPlatform
      ? await ohosSupportDirectory()
      : await getApplicationSupportDirectory();
  await wipeIfFreshInstall(secrets, supportDir);
  return NomiClient(
    secrets: secrets,
    cache: await FileCache.open(),
    discover: isOhosPlatform
        ? () async {
            final found = await mdnsDiscoverFast();
            if (found.isNotEmpty) return found;
            return discoverWithOhosMdns();
          }
        : () => withMulticastLock(() => mdnsDiscoverFast()),
    deviceName: defaultDeviceName(),
  );
}
