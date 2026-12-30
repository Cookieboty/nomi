// Offline pending message queue persisted in non-secret app support storage.
// When the client reconnects (Phase.online), queued messages are flushed in FIFO order.
import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'client.dart';
import 'parity_models.dart';
import 'signal.dart';
import 'store.dart';

class OutboxItem {
  const OutboxItem({
    required this.id,
    required this.hostId,
    required this.sessionId,
    required this.text,
    required this.createdAt,
    this.fileRefs = const [],
    this.attachments = const [],
  });

  final String id;
  final String hostId;
  final String sessionId;
  final String text;
  final int createdAt;
  final List<String> fileRefs;
  final List<SendTextAttachment> attachments;

  Map<String, Object?> toJson() => {
        'id': id,
        'hostId': hostId,
        'sessionId': sessionId,
        'text': text,
        'createdAt': createdAt,
        if (fileRefs.isNotEmpty) 'fileRefs': fileRefs,
        if (attachments.isNotEmpty) 'attachments': attachments.map((a) => a.toJson()).toList(),
      };

  static OutboxItem? fromJson(Object? raw) {
    if (raw is! Map) return null;
    final id = '${raw['id'] ?? ''}';
    final sid = '${raw['sessionId'] ?? ''}';
    if (id.isEmpty || sid.isEmpty) return null;
    return OutboxItem(
      id: id,
      hostId: '${raw['hostId'] ?? ''}',
      sessionId: sid,
      text: '${raw['text'] ?? ''}',
      createdAt: raw['createdAt'] is num ? (raw['createdAt'] as num).toInt() : 0,
      fileRefs: [for (final r in raw['fileRefs'] as List? ?? const []) '$r'],
      attachments: [
        for (final a in raw['attachments'] as List? ?? const []) ?SendTextAttachment.fromJson(a),
      ],
    );
  }
}

class OutboxQueue {
  OutboxQueue({this.path, NomiClient? client}) : _client = client {
    if (_client != null) {
      _client!.changed.listen(_onClientChanged);
    }
  }

  final String? path;
  NomiClient? _client;
  final changed = Signal();
  final List<OutboxItem> _items = [];
  bool _flushing = false;
  int _seq = 0;

  List<OutboxItem> get items => List.unmodifiable(_items);

  void attachClient(NomiClient client) {
    if (identical(_client, client)) return;
    _client?.changed.unlisten(_onClientChanged);
    _client = client;
    client.changed.listen(_onClientChanged);
  }

  void dispose() {
    _client?.changed.unlisten(_onClientChanged);
    _client = null;
  }

  List<OutboxItem> forSession(String sessionId, {String hostKey = ''}) => _items
      .where((i) => i.sessionId == sessionId && (hostKey.isEmpty || i.hostId == hostKey))
      .toList();

  Future<void> load() async {
    final p = path;
    if (p == null || p.isEmpty) return;
    try {
      final f = File(p);
      if (!await f.exists()) return;
      final decoded = jsonDecode(await f.readAsString());
      if (decoded is! List) return;
      _items
        ..clear()
        ..addAll([for (final e in decoded) ?OutboxItem.fromJson(e)]);
      changed.notify();
    } on Object {
      // Ignore corrupt queue file
    }
  }

  Future<void> _save() async {
    final p = path;
    if (p == null || p.isEmpty) return;
    try {
      final f = File(p);
      await f.parent.create(recursive: true);
      final tmp = File('$p.tmp');
      await tmp.writeAsString(jsonEncode(_items.map((e) => e.toJson()).toList()), flush: true);
      await tmp.rename(p);
    } on Object {
      // Best-effort persistence
    }
  }

  Future<OutboxItem> enqueue({
    required String hostKey,
    required String sessionId,
    required String text,
    List<String> fileRefs = const [],
    List<SendTextAttachment> attachments = const [],
  }) async {
    final item = OutboxItem(
      id: 'out_${DateTime.now().millisecondsSinceEpoch}_${_seq++}',
      hostId: hostKey,
      sessionId: sessionId,
      text: text,
      createdAt: DateTime.now().millisecondsSinceEpoch,
      fileRefs: List.of(fileRefs),
      attachments: List.of(attachments),
    );
    _items.add(item);
    changed.notify();
    await _save();
    return item;
  }

  Future<void> remove(String id) async {
    final before = _items.length;
    _items.removeWhere((e) => e.id == id);
    if (_items.length != before) {
      changed.notify();
      await _save();
    }
  }

  void _onClientChanged() {
    final c = _client;
    if (c != null && c.phase == Phase.online && _items.isNotEmpty) {
      unawaited(flush(c));
    }
  }

  Future<void> flush(NomiClient client) async {
    if (_flushing || client.phase != Phase.online || _items.isEmpty) return;
    _flushing = true;
    try {
      final currentHost = client.conn == null ? '' : hostId(client.conn!);
      final snapshot = List<OutboxItem>.from(_items);
      for (final item in snapshot) {
        if (client.phase != Phase.online) break;
        if (item.hostId.isNotEmpty && currentHost.isNotEmpty && item.hostId != currentHost) {
          continue;
        }
        try {
          await client.sendRichMessage(
            item.sessionId,
            item.text,
            fileRefs: item.fileRefs,
            attachments: item.attachments,
          );
          if (client.open?.id == item.sessionId) {
            unawaited(client.reloadSession(client.open!));
          }
          _items.removeWhere((e) => e.id == item.id);
          changed.notify();
          await _save();
        } on Object {
          // Stop on first delivery failure so ordering is preserved
          break;
        }
      }
    } finally {
      _flushing = false;
    }
  }
}
