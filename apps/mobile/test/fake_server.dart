import 'dart:async';
import 'dart:convert';

import 'package:nomi_mobile/core/errors.dart';
import 'package:nomi_mobile/core/models.dart';
import 'package:nomi_mobile/core/transport.dart';

typedef Handler = FutureOr<Object?> Function(Map<String, dynamic> params);

/// An in-memory mobilecp.v1 server: handlers per method, push() for events.
class FakeServer {
  final handlers = <String, Handler>{};
  final links = <FakeLink>[];
  final calls = <String>[];
  FakeLink? get current {
    for (final l in links.reversed) {
      if (!l.isClosed) return l;
    }
    return null;
  }

  FakeLink connect(String route) {
    final l = FakeLink(route, this);
    links.add(l);
    return l;
  }

  void push(String event, Map<String, Object?> data) {
    current?._deliver(jsonEncode({'v': 1, 'event': event, 'data': {...data, 'type': event}}));
  }

  void _handle(FakeLink l, String text) {
    final f = jsonDecode(text) as Map<String, dynamic>;
    final method = f['method'] as String;
    calls.add(method);
    final h = handlers[method];
    Future<void> reply() async {
      Object? out;
      try {
        if (h == null) throw RpcError('NOT_FOUND', method);
        final result = await h((f['params'] as Map?)?.cast<String, dynamic>() ?? {});
        out = {'v': 1, 'id': f['id'], 'result': result};
      } on RpcError catch (e) {
        out = {'v': 1, 'id': f['id'], 'error': {'code': e.code, 'message': e.message}};
      }
      l._deliver(jsonEncode(out));
    }
    scheduleMicrotask(reply);
  }
}

class FakeLink implements Link {
  FakeLink(this.route, this.server);
  @override
  final String route;
  final FakeServer server;
  final _out = StreamController<String>.broadcast();
  bool _closed = false;

  void _deliver(String text) {
    if (!_closed) _out.add(text);
  }

  @override
  Stream<String> get messages => _out.stream;
  @override
  bool get isClosed => _closed;
  @override
  void send(String text) {
    if (_closed) throw RpcError('DISCONNECTED');
    server._handle(this, text);
  }

  /// Simulates the network dropping.
  void drop() {
    if (_closed) return;
    _closed = true;
    _out.close();
  }

  @override
  Future<void> close() async => drop();
}

/// Dialer scripted per call: each entry is 'ok' or an error code.
class FakeDialer implements Dialer {
  FakeDialer(this.server);
  final FakeServer server;
  final dials = <String>[];
  final directResults = <String, String>{}; // "host:port" → 'ok' | code
  final servers = <String, FakeServer>{}; // optional per-host server
  String relayResult = 'ok';
  String relayPairResult = 'ok';

  FakeServer _server(String host, int port) => servers['$host:$port'] ?? server;

  @override
  Future<Link> direct({required String host, required int port, required String pin, String? token}) async {
    dials.add('direct $host:$port${token == null ? ' pair' : ''}');
    final r = directResults['$host:$port'] ?? 'UNREACHABLE';
    if (r != 'ok') throw RpcError(r);
    return _server(host, port).connect('direct');
  }

  @override
  Future<Link> relay({required RelayCreds relay, required String token}) async {
    dials.add('relay');
    if (relayResult != 'ok') throw RpcError(relayResult);
    return server.connect('relay');
  }

  @override
  Future<Link> relayPairing({required RelayCreds relay}) async {
    dials.add('relay pair');
    if (relayPairResult != 'ok') throw RpcError(relayPairResult);
    return server.connect('relay');
  }
}

/// Registers in-memory handlers for the extended mobilecp.v1 parity RPCs
/// without altering `hello` capabilities so legacy 3-tab widget tests stay stable.
void installFakeParity(FakeServer s) {
  final sessionMeta = <String, Map<String, Object?>>{
    'c:a': {'id': 'c:a', 'title': '整理发布说明', 'status': 'idle', 'backend': 'claude', 'pinned': false, 'archived': false},
    'c:b': {'id': 'c:b', 'title': '修复登录超时', 'status': 'waitingApproval', 'backend': 'codex', 'pinned': false, 'archived': false},
    't:c': {'id': 't:c', 'title': '跑一遍端到端测试', 'status': 'running', 'backend': 'claude', 'pinned': false, 'archived': false},
  };
  Map<String, Object?> ensureMeta(String id) =>
      sessionMeta.putIfAbsent(id, () => {'id': id, 'title': id, 'status': 'idle', 'pinned': false, 'archived': false});

  final facts = <Map<String, Object?>>[
    {'id': 'f1', 'kind': 'preference', 'text': 'Prefer concise answers', 'updatedAt': 1},
  ];
  var memEnabled = true;
  var memRecall = true;
  final kbSources = <Map<String, Object?>>[
    {'id': 'src1', 'label': 'docs', 'kind': 'folder', 'enabled': true, 'docs': 12, 'chunks': 48, 'errors': 0},
  ];
  final bots = <String, Map<String, Object?>>{
    'bot1': {'id': 'bot1', 'name': 'Helper Bot', 'description': 'Demo bot', 'enabled': true, 'systemPrompt': 'Be helpful'},
  };

  s.handlers['sessions.rename'] = (p) {
    final id = '${p['sessionId'] ?? ''}';
    final meta = ensureMeta(id);
    meta['title'] = '${p['title'] ?? ''}';
    return {'session': Map<String, Object?>.of(meta)};
  };
  s.handlers['sessions.pin'] = (p) {
    final id = '${p['sessionId'] ?? ''}';
    final meta = ensureMeta(id);
    meta['pinned'] = p['pinned'] == true;
    return {'session': Map<String, Object?>.of(meta)};
  };
  s.handlers['sessions.archive'] = (p) {
    final id = '${p['sessionId'] ?? ''}';
    final meta = ensureMeta(id);
    meta['archived'] = p['archived'] == true;
    return {'session': Map<String, Object?>.of(meta)};
  };
  s.handlers['sessions.delete'] = (p) {
    final id = '${p['sessionId'] ?? ''}';
    final removed = sessionMeta.remove(id) != null;
    return {'deleted': removed || id.isNotEmpty};
  };
  s.handlers['sessions.resolveRecovery'] = (p) {
    final id = '${p['sessionId'] ?? ''}';
    final meta = ensureMeta(id);
    meta['status'] = 'idle';
    return {'session': Map<String, Object?>.of(meta)};
  };
  s.handlers['sessions.rewind'] = (p) {
    final id = '${p['sessionId'] ?? ''}';
    final edit = '${p['editText'] ?? ''}';
    final regen = p['regenerate'] == true;
    return {
      'sessionId': id,
      'rewoundToId': '${p['messageId'] ?? 'm1'}',
      'resent': edit.isNotEmpty || regen,
      if (edit.isNotEmpty) 'resentText': edit,
    };
  };

  const sampleFiles = <Map<String, Object?>>[
    {'relPath': 'lib', 'name': 'lib', 'isDir': true, 'size': 0, 'ext': ''},
    {'relPath': 'lib/main.dart', 'name': 'main.dart', 'isDir': false, 'size': 128, 'ext': '.dart'},
    {'relPath': 'README.md', 'name': 'README.md', 'isDir': false, 'size': 64, 'ext': '.md'},
  ];
  s.handlers['workspace.files'] = (p) {
    final q = '${p['query'] ?? ''}'.trim().toLowerCase();
    final entries = q.isEmpty
        ? sampleFiles
        : sampleFiles.where((e) => '${e['relPath']}'.toLowerCase().contains(q)).toList();
    return {
      'projectName': 'demo',
      'subPath': '${p['subPath'] ?? ''}',
      'entries': entries,
    };
  };
  s.handlers['workspace.readFile'] = (p) {
    final rel = '${p['relPath'] ?? ''}';
    final name = rel.split('/').last;
    return {
      'relPath': rel,
      'name': name,
      'language': name.endsWith('.dart') ? 'dart' : 'text',
      'content': 'void main() {}\n',
      'size': 15,
      'truncated': false,
      'isBinary': false,
    };
  };

  s.handlers['gateway.balances'] = (_) => {
        'todayRequests': 7,
        'entries': [
          {
            'providerId': 'openai',
            'name': 'OpenAI',
            'enabled': true,
            'balanceSupported': true,
            'status': 'ok',
            'amount': 12.5,
            'currency': 'USD',
          },
        ],
      };
  s.handlers['host.metrics'] = (_) => {
        'cpuPercent': 18.5,
        'memLevel': 'ok',
        'memAvailPercent': 62.0,
        'diskTotalBytes': 512 * 1024 * 1024 * 1024,
        'diskFreeBytes': 120 * 1024 * 1024 * 1024,
        'os': 'darwin',
        'arch': 'arm64',
        'numCpu': 8,
        'uptimeSec': 3600,
        'goAllocBytes': 64 * 1024 * 1024,
        'activeSessions': 1,
        'activeBotRuns': 0,
      };

  s.handlers['memory.list'] = (p) {
    final filter = '${p['filter'] ?? ''}'.trim().toLowerCase();
    final filtered = filter.isEmpty
        ? facts
        : facts.where((f) => '${f['text']}'.toLowerCase().contains(filter)).toList();
    return {
      'settings': {'enabled': memEnabled, 'autoSummarize': true, 'recall': memRecall},
      'factCount': filtered.length,
      'episodeCount': 0,
      'facts': filtered,
      'episodes': const <Map<String, Object?>>[],
    };
  };
  s.handlers['memory.upsertFact'] = (p) {
    final id = '${p['id'] ?? ''}'.isNotEmpty ? '${p['id']}' : 'f${facts.length + 1}';
    final fact = <String, Object?>{
      'id': id,
      'kind': '${p['kind'] ?? 'preference'}',
      'text': '${p['text'] ?? ''}',
      'updatedAt': DateTime.now().millisecondsSinceEpoch,
    };
    final idx = facts.indexWhere((f) => f['id'] == id);
    if (idx >= 0) {
      facts[idx] = fact;
    } else {
      facts.add(fact);
    }
    return {'fact': fact};
  };
  s.handlers['memory.remove'] = (p) {
    final id = '${p['id'] ?? ''}';
    final before = facts.length;
    facts.removeWhere((f) => f['id'] == id);
    return {'removed': facts.length < before};
  };
  s.handlers['memory.setEnabled'] = (p) {
    memEnabled = p['enabled'] == true;
    if (p.containsKey('recall')) memRecall = p['recall'] == true;
    return {'settings': {'enabled': memEnabled, 'recall': memRecall}};
  };

  s.handlers['kb.state'] = (_) => {
        'docs': 12,
        'chunks': 48,
        'localOnly': true,
        'embedStatus': 'local',
        'sources': kbSources,
        'progress': {'running': false, 'phase': 'idle', 'done': 12, 'total': 12, 'error': ''},
      };
  s.handlers['kb.search'] = (p) {
    final q = '${p['query'] ?? ''}';
    return {
      'mode': 'hybrid',
      'hits': [
        {'docId': 'd1', 'title': 'Guide', 'page': 1, 'text': 'Match for $q', 'score': 0.92},
      ],
    };
  };
  s.handlers['kb.toggleSource'] = (p) {
    final id = '${p['id'] ?? ''}';
    for (final src in kbSources) {
      if (src['id'] == id) src['enabled'] = p['enabled'] == true;
    }
    return {'ok': true};
  };
  s.handlers['kb.reindex'] = (_) => {'running': false, 'done': 12, 'total': 12};

  s.handlers['bots.updateMeta'] = (p) {
    final id = '${p['botId'] ?? ''}';
    final bot = bots.putIfAbsent(id, () => {'id': id, 'name': id, 'description': '', 'enabled': true});
    if (p.containsKey('name')) bot['name'] = '${p['name']}';
    if (p.containsKey('description')) bot['description'] = '${p['description']}';
    if (p.containsKey('systemPrompt')) bot['systemPrompt'] = '${p['systemPrompt']}';
    if (p.containsKey('modelRef')) bot['modelRef'] = '${p['modelRef']}';
    return {'bot': Map<String, Object?>.of(bot)};
  };
  s.handlers['bots.delete'] = (p) {
    final id = '${p['botId'] ?? ''}';
    final deleted = bots.remove(id) != null || id.isNotEmpty;
    return {'deleted': deleted};
  };
}
