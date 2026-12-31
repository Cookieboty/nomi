// Extended mobilecp.v1 models for session lifecycle, workspace files, gateway balances,
// host system metrics, memory, and knowledge base.

class SendTextAttachment {
  const SendTextAttachment({
    required this.name,
    required this.content,
    this.mime = 'text/plain',
  });

  final String name;
  final String content;
  final String mime;

  Map<String, Object?> toJson() => {
        'name': name,
        'mime': mime,
        'content': content,
      };

  static SendTextAttachment? fromJson(Object? raw) {
    if (raw is! Map) return null;
    final name = '${raw['name'] ?? ''}'.trim();
    if (name.isEmpty) return null;
    return SendTextAttachment(
      name: name,
      mime: '${raw['mime'] ?? 'text/plain'}',
      content: '${raw['content'] ?? ''}',
    );
  }
}

class RewindResult {
  const RewindResult({
    required this.sessionId,
    required this.rewoundToId,
    this.resent = false,
    this.resentText = '',
  });

  final String sessionId;
  final String rewoundToId;
  final bool resent;
  final String resentText;

  static RewindResult fromJson(Object? raw) {
    final m = raw is Map ? raw : const {};
    return RewindResult(
      sessionId: '${m['sessionId'] ?? ''}',
      rewoundToId: '${m['rewoundToId'] ?? ''}',
      resent: m['resent'] == true,
      resentText: '${m['resentText'] ?? ''}',
    );
  }
}

class WorkspaceFileEntry {
  const WorkspaceFileEntry({
    required this.relPath,
    required this.name,
    required this.isDir,
    this.size = 0,
    this.ext = '',
  });

  final String relPath;
  final String name;
  final bool isDir;
  final int size;
  final String ext;

  static WorkspaceFileEntry? fromJson(Object? raw) {
    if (raw is! Map) return null;
    final rel = '${raw['relPath'] ?? ''}';
    final name = '${raw['name'] ?? ''}';
    if (rel.isEmpty || name.isEmpty) return null;
    return WorkspaceFileEntry(
      relPath: rel,
      name: name,
      isDir: raw['isDir'] == true,
      size: raw['size'] is num ? (raw['size'] as num).toInt() : 0,
      ext: '${raw['ext'] ?? ''}',
    );
  }
}

class WorkspaceFilesResult {
  const WorkspaceFilesResult({
    this.projectName = '',
    this.subPath = '',
    this.truncated = false,
    this.entries = const [],
  });

  final String projectName;
  final String subPath;
  final bool truncated;
  final List<WorkspaceFileEntry> entries;

  static WorkspaceFilesResult fromJson(Object? raw) {
    final m = raw is Map ? raw : const {};
    return WorkspaceFilesResult(
      projectName: '${m['projectName'] ?? ''}',
      subPath: '${m['subPath'] ?? ''}',
      truncated: m['truncated'] == true,
      entries: [
        for (final e in m['entries'] as List? ?? const []) ?WorkspaceFileEntry.fromJson(e),
      ],
    );
  }
}

class WorkspaceFileContent {
  const WorkspaceFileContent({
    required this.relPath,
    required this.name,
    this.language = '',
    this.size = 0,
    this.isBinary = false,
    this.truncated = false,
    this.content = '',
  });

  final String relPath;
  final String name;
  final String language;
  final int size;
  final bool isBinary;
  final bool truncated;
  final String content;

  static WorkspaceFileContent fromJson(Object? raw) {
    final m = raw is Map ? raw : const {};
    return WorkspaceFileContent(
      relPath: '${m['relPath'] ?? ''}',
      name: '${m['name'] ?? ''}',
      language: '${m['language'] ?? ''}',
      size: m['size'] is num ? (m['size'] as num).toInt() : 0,
      isBinary: m['isBinary'] == true,
      truncated: m['truncated'] == true,
      content: '${m['content'] ?? ''}',
    );
  }
}

class GatewayBalanceWindow {
  const GatewayBalanceWindow({
    required this.id,
    this.label = '',
    this.usedPercent = 0,
    this.total,
    this.used,
    this.remaining,
    this.unit = '',
    this.resetAt,
  });

  final String id;
  final String label;
  final double usedPercent;
  final double? total;
  final double? used;
  final double? remaining;
  final String unit;
  final int? resetAt;

  static GatewayBalanceWindow? fromJson(Object? raw) {
    if (raw is! Map) return null;
    final id = '${raw['id'] ?? ''}';
    if (id.isEmpty) return null;
    return GatewayBalanceWindow(
      id: id,
      label: '${raw['label'] ?? ''}',
      usedPercent: raw['usedPercent'] is num ? (raw['usedPercent'] as num).toDouble() : 0,
      total: raw['total'] is num ? (raw['total'] as num).toDouble() : null,
      used: raw['used'] is num ? (raw['used'] as num).toDouble() : null,
      remaining: raw['remaining'] is num ? (raw['remaining'] as num).toDouble() : null,
      unit: '${raw['unit'] ?? ''}',
      resetAt: raw['resetAt'] is num ? (raw['resetAt'] as num).toInt() : null,
    );
  }
}

class GatewayBalanceEntry {
  const GatewayBalanceEntry({
    required this.providerId,
    required this.name,
    this.enabled = true,
    this.balanceSupported = false,
    this.codingPlan = false,
    this.status = 'pending',
    this.amount,
    this.currency = '',
    this.plan = '',
    this.usedPercent,
    this.unit = '',
    this.windows = const [],
    this.checkedAt = 0,
    this.error = '',
  });

  final String providerId;
  final String name;
  final bool enabled;
  final bool balanceSupported;
  final bool codingPlan;
  final String status;
  final double? amount;
  final String currency;
  final String plan;
  final double? usedPercent;
  final String unit;
  final List<GatewayBalanceWindow> windows;
  final int checkedAt;
  final String error;

  static GatewayBalanceEntry? fromJson(Object? raw) {
    if (raw is! Map) return null;
    final id = '${raw['providerId'] ?? ''}';
    if (id.isEmpty) return null;
    return GatewayBalanceEntry(
      providerId: id,
      name: '${raw['name'] ?? id}',
      enabled: raw['enabled'] != false,
      balanceSupported: raw['balanceSupported'] == true,
      codingPlan: raw['codingPlan'] == true,
      status: '${raw['status'] ?? 'pending'}',
      amount: raw['amount'] is num ? (raw['amount'] as num).toDouble() : null,
      currency: '${raw['currency'] ?? ''}',
      plan: '${raw['plan'] ?? ''}',
      usedPercent: raw['usedPercent'] is num ? (raw['usedPercent'] as num).toDouble() : null,
      unit: '${raw['unit'] ?? ''}',
      windows: [
        for (final w in raw['windows'] as List? ?? const []) ?GatewayBalanceWindow.fromJson(w),
      ],
      checkedAt: raw['checkedAt'] is num ? (raw['checkedAt'] as num).toInt() : 0,
      error: '${raw['error'] ?? ''}',
    );
  }
}

class GatewayBalancesReport {
  const GatewayBalancesReport({
    this.todayRequests = 0,
    this.entries = const [],
  });

  final int todayRequests;
  final List<GatewayBalanceEntry> entries;

  static GatewayBalancesReport fromJson(Object? raw) {
    final m = raw is Map ? raw : const {};
    return GatewayBalancesReport(
      todayRequests: m['todayRequests'] is num ? (m['todayRequests'] as num).toInt() : 0,
      entries: [
        for (final e in m['entries'] as List? ?? const []) ?GatewayBalanceEntry.fromJson(e),
      ],
    );
  }
}

class HostMetrics {
  const HostMetrics({
    this.cpuPercent = -1,
    this.memLevel = 'unknown',
    this.memAvailPercent = -1,
    this.diskTotalBytes = 0,
    this.diskFreeBytes = 0,
    this.os = '',
    this.arch = '',
    this.numCpu = 0,
    this.uptimeSec = 0,
    this.goAllocBytes = 0,
    this.activeSessions = 0,
    this.activeBotRuns = 0,
  });

  final double cpuPercent;
  final String memLevel;
  final double memAvailPercent;
  final int diskTotalBytes;
  final int diskFreeBytes;
  final String os;
  final String arch;
  final int numCpu;
  final int uptimeSec;
  final int goAllocBytes;
  final int activeSessions;
  final int activeBotRuns;

  static HostMetrics fromJson(Object? raw) {
    final m = raw is Map ? raw : const {};
    return HostMetrics(
      cpuPercent: m['cpuPercent'] is num ? (m['cpuPercent'] as num).toDouble() : -1,
      memLevel: '${m['memLevel'] ?? 'unknown'}',
      memAvailPercent: m['memAvailPercent'] is num ? (m['memAvailPercent'] as num).toDouble() : -1,
      diskTotalBytes: m['diskTotalBytes'] is num ? (m['diskTotalBytes'] as num).toInt() : 0,
      diskFreeBytes: m['diskFreeBytes'] is num ? (m['diskFreeBytes'] as num).toInt() : 0,
      os: '${m['os'] ?? ''}',
      arch: '${m['arch'] ?? ''}',
      numCpu: m['numCpu'] is num ? (m['numCpu'] as num).toInt() : 0,
      uptimeSec: m['uptimeSec'] is num ? (m['uptimeSec'] as num).toInt() : 0,
      goAllocBytes: m['goAllocBytes'] is num ? (m['goAllocBytes'] as num).toInt() : 0,
      activeSessions: m['activeSessions'] is num ? (m['activeSessions'] as num).toInt() : 0,
      activeBotRuns: m['activeBotRuns'] is num ? (m['activeBotRuns'] as num).toInt() : 0,
    );
  }
}

class MemorySettings {
  const MemorySettings({
    this.enabled = true,
    this.autoSummarize = true,
    this.recall = true,
  });

  final bool enabled;
  final bool autoSummarize;
  final bool recall;

  static MemorySettings fromJson(Object? raw) {
    final m = raw is Map ? raw : const {};
    return MemorySettings(
      enabled: m['enabled'] != false,
      autoSummarize: m['autoSummarize'] != false,
      recall: m['recall'] != false,
    );
  }
}

class MemoryFactItem {
  const MemoryFactItem({
    required this.id,
    this.kind = 'fact',
    required this.text,
    this.source = '',
    this.updatedAt = 0,
  });

  final String id;
  final String kind;
  final String text;
  final String source;
  final int updatedAt;

  static MemoryFactItem? fromJson(Object? raw) {
    if (raw is! Map) return null;
    final id = '${raw['id'] ?? ''}';
    final text = '${raw['text'] ?? ''}';
    if (id.isEmpty) return null;
    return MemoryFactItem(
      id: id,
      kind: '${raw['kind'] ?? 'fact'}',
      text: text,
      source: '${raw['source'] ?? ''}',
      updatedAt: raw['updatedAt'] is num ? (raw['updatedAt'] as num).toInt() : 0,
    );
  }
}

class MemoryEpisodeItem {
  const MemoryEpisodeItem({
    required this.id,
    required this.title,
    this.summary = '',
    this.keywords = const [],
    this.pinned = false,
    this.updatedAt = 0,
  });

  final String id;
  final String title;
  final String summary;
  final List<String> keywords;
  final bool pinned;
  final int updatedAt;

  static MemoryEpisodeItem? fromJson(Object? raw) {
    if (raw is! Map) return null;
    final id = '${raw['id'] ?? ''}';
    if (id.isEmpty) return null;
    return MemoryEpisodeItem(
      id: id,
      title: '${raw['title'] ?? ''}',
      summary: '${raw['summary'] ?? ''}',
      keywords: [for (final k in raw['keywords'] as List? ?? const []) '$k'],
      pinned: raw['pinned'] == true,
      updatedAt: raw['updatedAt'] is num ? (raw['updatedAt'] as num).toInt() : 0,
    );
  }
}

class MemoryListReport {
  const MemoryListReport({
    this.settings = const MemorySettings(),
    this.factCount = 0,
    this.episodeCount = 0,
    this.facts = const [],
    this.episodes = const [],
  });

  final MemorySettings settings;
  final int factCount;
  final int episodeCount;
  final List<MemoryFactItem> facts;
  final List<MemoryEpisodeItem> episodes;

  static MemoryListReport fromJson(Object? raw) {
    final m = raw is Map ? raw : const {};
    return MemoryListReport(
      settings: MemorySettings.fromJson(m['settings']),
      factCount: m['factCount'] is num ? (m['factCount'] as num).toInt() : 0,
      episodeCount: m['episodeCount'] is num ? (m['episodeCount'] as num).toInt() : 0,
      facts: [for (final f in m['facts'] as List? ?? const []) ?MemoryFactItem.fromJson(f)],
      episodes: [for (final e in m['episodes'] as List? ?? const []) ?MemoryEpisodeItem.fromJson(e)],
    );
  }
}

class KbSourceItem {
  const KbSourceItem({
    required this.id,
    required this.label,
    this.kind = 'folder',
    this.enabled = true,
    this.docs = 0,
    this.chunks = 0,
    this.errors = 0,
  });

  final String id;
  final String label;
  final String kind;
  final bool enabled;
  final int docs;
  final int chunks;
  final int errors;

  static KbSourceItem? fromJson(Object? raw) {
    if (raw is! Map) return null;
    final id = '${raw['id'] ?? ''}';
    if (id.isEmpty) return null;
    return KbSourceItem(
      id: id,
      label: '${raw['label'] ?? id}',
      kind: '${raw['kind'] ?? 'folder'}',
      enabled: raw['enabled'] != false,
      docs: raw['docs'] is num ? (raw['docs'] as num).toInt() : 0,
      chunks: raw['chunks'] is num ? (raw['chunks'] as num).toInt() : 0,
      errors: raw['errors'] is num ? (raw['errors'] as num).toInt() : 0,
    );
  }
}

class KbProgressInfo {
  const KbProgressInfo({
    this.running = false,
    this.phase = '',
    this.done = 0,
    this.total = 0,
    this.error = '',
  });

  final bool running;
  final String phase;
  final int done;
  final int total;
  final String error;

  static KbProgressInfo fromJson(Object? raw) {
    final m = raw is Map ? raw : const {};
    return KbProgressInfo(
      running: m['running'] == true,
      phase: '${m['phase'] ?? ''}',
      done: m['done'] is num ? (m['done'] as num).toInt() : 0,
      total: m['total'] is num ? (m['total'] as num).toInt() : 0,
      error: '${m['error'] ?? ''}',
    );
  }
}

class KbStateReport {
  const KbStateReport({
    this.sources = const [],
    this.docs = 0,
    this.chunks = 0,
    this.localOnly = true,
    this.progress = const KbProgressInfo(),
    this.embedStatus = '',
  });

  final List<KbSourceItem> sources;
  final int docs;
  final int chunks;
  final bool localOnly;
  final KbProgressInfo progress;
  final String embedStatus;

  static KbStateReport fromJson(Object? raw) {
    final m = raw is Map ? raw : const {};
    return KbStateReport(
      sources: [for (final s in m['sources'] as List? ?? const []) ?KbSourceItem.fromJson(s)],
      docs: m['docs'] is num ? (m['docs'] as num).toInt() : 0,
      chunks: m['chunks'] is num ? (m['chunks'] as num).toInt() : 0,
      localOnly: m['localOnly'] != false,
      progress: KbProgressInfo.fromJson(m['progress']),
      embedStatus: '${m['embedStatus'] ?? ''}',
    );
  }
}

class KbSearchHit {
  const KbSearchHit({
    required this.docId,
    required this.title,
    this.page = 0,
    required this.text,
    this.score = 0,
  });

  final String docId;
  final String title;
  final int page;
  final String text;
  final double score;

  static KbSearchHit? fromJson(Object? raw) {
    if (raw is! Map) return null;
    final id = '${raw['docId'] ?? ''}';
    return KbSearchHit(
      docId: id,
      title: '${raw['title'] ?? ''}',
      page: raw['page'] is num ? (raw['page'] as num).toInt() : 0,
      text: '${raw['text'] ?? ''}',
      score: raw['score'] is num ? (raw['score'] as num).toDouble() : 0,
    );
  }
}

class KbSearchReport {
  const KbSearchReport({this.mode = '', this.hits = const []});

  final String mode;
  final List<KbSearchHit> hits;

  static KbSearchReport fromJson(Object? raw) {
    final m = raw is Map ? raw : const {};
    return KbSearchReport(
      mode: '${m['mode'] ?? ''}',
      hits: [for (final h in m['hits'] as List? ?? const []) ?KbSearchHit.fromJson(h)],
    );
  }
}
