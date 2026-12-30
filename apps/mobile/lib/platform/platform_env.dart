import 'dart:io';

/// Safe HarmonyOS NEXT detection using `Platform.operatingSystem` so the exact same Dart code
/// compiles cleanly on both upstream Flutter 3.50 (Android/iOS CI) and OpenHarmony Flutter SDKs.
bool get isOhosPlatform => Platform.operatingSystem == 'ohos';
