// Minimal debug-only log sink wired from main.dart when kDebugMode is true.
// Callers must never pass secrets, tokens, keys, pairing secrets, or access codes.
void Function(String) coreLog = (_) {};
