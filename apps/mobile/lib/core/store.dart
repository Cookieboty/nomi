// Storage seams. Credentials (one ConnInfo per paired computer) go to a SecretStore that the app
// backs with the OS keychain (flutter_secure_storage). v1 was a single `conn`; v2 is `hosts` plus
// `current`. The UI cache (session list, transcripts) is plain app data — the computer is the
// source of truth and the cache is only "what it looked like last time".

import 'dart:convert';

import 'models.dart';

const storageKey = 'nomi.mobilecp.v1';

/// Stable id for a paired computer: the TLS pin, else the relay mailbox, else host:port.
String hostId(ConnInfo c) {
  if (c.tlsPin.isNotEmpty) return c.tlsPin;
  final mb = c.relay?.mailbox ?? '';
  if (mb.isNotEmpty) return 'relay:$mb';
  return '${c.host}:${c.port}';
}

/// The phone's book of paired computers (keychain JSON).
class HostBook {
  HostBook({List<ConnInfo>? hosts, String? currentId})
      : hosts = List<ConnInfo>.from(hosts ?? const []),
        currentId = currentId ?? '';

  final List<ConnInfo> hosts;
  String currentId;

  ConnInfo? get current {
    if (hosts.isEmpty) return null;
    final i = hosts.indexWhere((h) => hostId(h) == currentId);
    return i >= 0 ? hosts[i] : hosts.first;
  }

  static HostBook decode(String? raw) {
    if (raw == null || raw.isEmpty) return HostBook();
    Object? j;
    try {
      j = jsonDecode(raw);
    } on FormatException {
      return HostBook();
    }
    if (j is! Map) return HostBook();
    final v = j['v'];
    if (v is int && v >= 2) {
      final list = <ConnInfo>[];
      for (final item in (j['hosts'] as List? ?? const [])) {
        final c = ConnInfo.fromJson(item);
        if (c != null) list.add(c);
      }
      var id = '${j['current'] ?? ''}';
      if (id.isEmpty && list.isNotEmpty) id = hostId(list.first);
      return HostBook(hosts: list, currentId: id);
    }
    final c = ConnInfo.fromJson(j['conn']);
    if (c == null) return HostBook();
    return HostBook(hosts: [c], currentId: hostId(c));
  }

  String encode() => jsonEncode({
        'v': 2,
        'current': currentId,
        'hosts': hosts.map((h) => h.toJson()).toList(),
      });

  void put(ConnInfo c, {bool select = false}) {
    final id = hostId(c);
    final i = hosts.indexWhere((h) => hostId(h) == id);
    if (i >= 0) {
      hosts[i] = c;
    } else {
      hosts.add(c);
    }
    if (select) currentId = id;
  }

  void upsert(ConnInfo c) => put(c, select: true);

  /// Replaces [oldId] in place with [next] (e.g. once a static-link host learns its TLS pin),
  /// deduplicating if [hostId(next)] already exists and keeping [currentId] aligned.
  void replace(String oldId, ConnInfo next) {
    final newId = hostId(next);
    final oldIdx = hosts.indexWhere((h) => hostId(h) == oldId);
    final dupIdx = oldId == newId ? -1 : hosts.indexWhere((h) => hostId(h) == newId);
    if (oldIdx >= 0) {
      hosts[oldIdx] = next;
      if (dupIdx >= 0) {
        hosts.removeAt(dupIdx);
      }
    } else if (dupIdx >= 0) {
      hosts[dupIdx] = next;
    } else {
      hosts.add(next);
    }
    if (currentId == oldId) currentId = newId;
  }

  /// Returns the next current computer after removal, or null if the book is empty.
  ConnInfo? remove(String id) {
    hosts.removeWhere((h) => hostId(h) == id);
    if (hosts.isEmpty) {
      currentId = '';
      return null;
    }
    if (currentId == id || hosts.every((h) => hostId(h) != currentId)) {
      currentId = hostId(hosts.last);
    }
    return current;
  }

  bool select(String id) {
    if (hosts.every((h) => hostId(h) != id)) return false;
    currentId = id;
    return true;
  }
}


abstract class SecretStore {
  Future<String?> read(String key);
  Future<void> write(String key, String value);
  Future<void> delete(String key);
}

class MemorySecretStore implements SecretStore {
  final Map<String, String> values = {};
  @override
  Future<String?> read(String key) async => values[key];
  @override
  Future<void> write(String key, String value) async => values[key] = value;
  @override
  Future<void> delete(String key) async => values.remove(key);
}

abstract class Cache {
  Future<List<SessionSummary>> loadSessions();
  Future<void> saveSessions(List<SessionSummary> list);
  Future<List<HistoryMessage>> loadTranscript(String sessionId);
  Future<void> saveTranscript(String sessionId, List<HistoryMessage> messages);
  Future<List<BotSummary>> loadBots();
  Future<void> saveBots(List<BotSummary> list);
  Future<BotTimeline?> loadBotTimeline(String botId);
  Future<void> saveBotTimeline(String botId, BotTimeline timeline);
  Future<void> clear();
}

class MemoryCache implements Cache {
  final Map<String, String> data = {};
  @override
  Future<List<SessionSummary>> loadSessions() async => _list(data['sessions'], SessionSummary.fromJson);
  @override
  Future<void> saveSessions(List<SessionSummary> list) async =>
      data['sessions'] = jsonEncode(list.map((s) => s.toJson()).toList());
  @override
  Future<List<HistoryMessage>> loadTranscript(String id) async => _list(data['t:$id'], HistoryMessage.fromJson);
  @override
  Future<void> saveTranscript(String id, List<HistoryMessage> m) async =>
      data['t:$id'] = jsonEncode(trimTranscriptForCache(m).map((e) => e.toJson()).toList());
  @override
  Future<List<BotSummary>> loadBots() async => _list(data['bots'], BotSummary.fromJson);
  @override
  Future<void> saveBots(List<BotSummary> list) async =>
      data['bots'] = jsonEncode(list.map((b) => b.toJson()).toList());
  @override
  Future<BotTimeline?> loadBotTimeline(String botId) async {
    final raw = data['bt:$botId'];
    if (raw == null) return null;
    try {
      return BotTimeline.fromJson(jsonDecode(raw));
    } on FormatException {
      return null;
    }
  }

  @override
  Future<void> saveBotTimeline(String botId, BotTimeline timeline) async =>
      data['bt:$botId'] = jsonEncode(timeline.toJson());
  @override
  Future<void> clear() async => data.clear();
}

const int maxCachedTranscriptMessages = 200;

List<HistoryMessage> trimTranscriptForCache(List<HistoryMessage> messages) {
  final settled = messages.where((m) => !m.pending).toList();
  if (settled.length <= maxCachedTranscriptMessages) return settled;
  return settled.sublist(settled.length - maxCachedTranscriptMessages);
}

List<T> decodeList<T>(String? raw, T? Function(Object?) f) => _list(raw, f);

List<T> _list<T>(String? raw, T? Function(Object?) f) {
  if (raw == null) return [];
  try {
    final j = jsonDecode(raw);
    if (j is! List) return [];
    return j.map(f).whereType<T>().toList();
  } on FormatException {
    return [];
  }
}
