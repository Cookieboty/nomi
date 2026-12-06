int _intVal(Object? v) => v is int ? v : (v is num ? v.toInt() : 0);

double _doubleVal(Object? v) => v is num ? v.toDouble() : 0;

List<String> _strList(Object? raw) {
  if (raw is! List) return const [];
  return [for (final item in raw) if (item != null) '$item'];
}

// ───────────────────────── Agents 看板模型 ─────────────────────────

class MobileFleetUsage {
  const MobileFleetUsage({this.rssBytes = 0, this.cpuPercent = 0, this.processes = 0});
  final double rssBytes;
  final double cpuPercent;
  final int processes;

  static MobileFleetUsage? fromJson(Object? j) {
    if (j is! Map) return null;
    return MobileFleetUsage(
      rssBytes: _doubleVal(j['rssBytes']),
      cpuPercent: _doubleVal(j['cpuPercent']),
      processes: _intVal(j['processes']),
    );
  }
}

class MobileFleetAgent {
  const MobileFleetAgent({
    required this.id,
    this.kind = '',
    this.backend = '',
    this.scope = '',
    this.origin = '',
    this.title = '',
    this.column = 'todo',
    this.needsYou = '',
    this.failed = false,
    this.sessionId = '',
    this.taskId = '',
    this.tabId = '',
    this.conversationId = '',
    this.folder = '',
    this.usage,
    this.updatedAt = 0,
    this.pausedBy = '',
    this.pausable = false,
    this.summary = '',
    this.queueReason = '',
    this.retryAt = 0,
  });

  final String id;
  final String kind;
  final String backend;
  final String scope;
  final String origin;
  final String title;
  final String column;
  final String needsYou;
  final bool failed;
  final String sessionId;
  final String taskId;
  final String tabId;
  final String conversationId;
  final String folder;
  final MobileFleetUsage? usage;
  final int updatedAt;
  final String pausedBy;
  final bool pausable;
  final String summary;
  final String queueReason;
  final int retryAt;

  static MobileFleetAgent? fromJson(Object? j) {
    if (j is! Map || j['id'] is! String) return null;
    final paused = j['paused'];
    return MobileFleetAgent(
      id: j['id'] as String,
      kind: '${j['kind'] ?? ''}',
      backend: '${j['backend'] ?? ''}',
      scope: '${j['scope'] ?? ''}',
      origin: '${j['origin'] ?? ''}',
      title: '${j['title'] ?? ''}',
      column: '${j['column'] ?? 'todo'}',
      needsYou: '${j['needsYou'] ?? ''}',
      failed: j['failed'] == true,
      sessionId: '${j['sessionId'] ?? ''}',
      taskId: '${j['taskId'] ?? ''}',
      tabId: '${j['tabId'] ?? ''}',
      conversationId: '${j['conversationId'] ?? ''}',
      folder: '${j['folder'] ?? ''}',
      usage: MobileFleetUsage.fromJson(j['usage']),
      updatedAt: _intVal(j['updatedAt']),
      pausedBy: paused is Map ? '${paused['by'] ?? ''}' : '',
      pausable: j['pausable'] == true,
      summary: '${j['summary'] ?? ''}',
      queueReason: '${j['queueReason'] ?? ''}',
      retryAt: _intVal(j['retryAt']),
    );
  }
}

class MobileFleetSystem {
  const MobileFleetSystem({
    this.totalMemBytes = 0,
    this.cores = 0,
    this.cpuPercent = 0,
    this.pressure = 'unknown',
    this.availablePercent,
  });
  final double totalMemBytes;
  final int cores;
  final double cpuPercent;
  final String pressure;
  final double? availablePercent;

  factory MobileFleetSystem.fromJson(Object? j) {
    if (j is! Map) return const MobileFleetSystem();
    return MobileFleetSystem(
      totalMemBytes: _doubleVal(j['totalMemBytes']),
      cores: _intVal(j['cores']),
      cpuPercent: _doubleVal(j['cpuPercent']),
      pressure: '${j['pressure'] ?? 'unknown'}',
      availablePercent: (j['availablePercent'] as num?)?.toDouble(),
    );
  }
}

class MobileFleetPolicy {
  const MobileFleetPolicy({required this.mode, this.maxParallel = 0});
  final String mode;
  final int maxParallel;

  static MobileFleetPolicy? fromJson(Object? j) {
    if (j is! Map || j['mode'] is! String) return null;
    return MobileFleetPolicy(
      mode: j['mode'] as String,
      maxParallel: _intVal(j['maxParallel']),
    );
  }
}

class MobileFleetState {
  const MobileFleetState({
    this.agents = const [],
    this.nomiUsage,
    this.idleProcesses = 0,
    this.idleRssBytes = 0,
    this.system = const MobileFleetSystem(),
    this.autoPause = false,
    this.policy = const MobileFleetPolicy(mode: 'balanced', maxParallel: 10),
    this.policyOptions = const [],
    this.sampledAt = 0,
  });

  final List<MobileFleetAgent> agents;
  final MobileFleetUsage? nomiUsage;
  final int idleProcesses;
  final double idleRssBytes;
  final MobileFleetSystem system;
  final bool autoPause;
  final MobileFleetPolicy policy;
  final List<MobileFleetPolicy> policyOptions;
  final int sampledAt;

  factory MobileFleetState.fromJson(Object? j) {
    if (j is! Map) return const MobileFleetState();
    return MobileFleetState(
      agents: (j['agents'] as List? ?? const []).map(MobileFleetAgent.fromJson).whereType<MobileFleetAgent>().toList(),
      nomiUsage: MobileFleetUsage.fromJson(j['nomiUsage']),
      idleProcesses: _intVal(j['idleProcesses']),
      idleRssBytes: _doubleVal(j['idleRssBytes']),
      system: MobileFleetSystem.fromJson(j['system']),
      autoPause: j['autoPause'] == true,
      policy: MobileFleetPolicy.fromJson(j['policy']) ?? const MobileFleetPolicy(mode: 'balanced', maxParallel: 10),
      policyOptions: (j['policyOptions'] as List? ?? const []).map(MobileFleetPolicy.fromJson).whereType<MobileFleetPolicy>().toList(),
      sampledAt: _intVal(j['sampledAt']),
    );
  }
}

// ───────────────────────── 蜂群协作模型 ─────────────────────────

class MobileSwarmWorker {
  const MobileSwarmWorker({
    required this.name,
    this.role = '',
    this.cli = '',
    this.model = '',
    this.workspaceMode = 'inherit',
    this.status = 'queued',
    this.sessionId = '',
    this.tabId = '',
    this.changedFiles = const [],
    this.turns = 0,
    this.reviewRound = 0,
    this.summary = '',
    this.error = '',
    this.updatedAt = 0,
  });

  final String name;
  final String role;
  final String cli;
  final String model;
  final String workspaceMode;
  final String status;
  final String sessionId;
  final String tabId;
  final List<String> changedFiles;
  final int turns;
  final int reviewRound;
  final String summary;
  final String error;
  final int updatedAt;

  static MobileSwarmWorker? fromJson(Object? j) {
    if (j is! Map || j['name'] is! String) return null;
    return MobileSwarmWorker(
      name: j['name'] as String,
      role: '${j['role'] ?? ''}',
      cli: '${j['cli'] ?? ''}',
      model: '${j['model'] ?? ''}',
      workspaceMode: '${j['workspaceMode'] ?? 'inherit'}',
      status: '${j['status'] ?? 'queued'}',
      sessionId: '${j['sessionId'] ?? ''}',
      tabId: '${j['tabId'] ?? ''}',
      changedFiles: _strList(j['changedFiles']),
      turns: _intVal(j['turns']),
      reviewRound: _intVal(j['reviewRound']),
      summary: '${j['summary'] ?? ''}',
      error: '${j['error'] ?? ''}',
      updatedAt: _intVal(j['updatedAt']),
    );
  }
}

class MobileSwarmBoardPost {
  const MobileSwarmBoardPost({
    required this.id,
    this.seq = 0,
    this.swarmId = '',
    this.from = '',
    this.mentions = const [],
    this.triggeredWorkers = const [],
    this.toConversationId = '',
    this.toConversationTitle = '',
    this.kind = 'update',
    this.content = '',
    this.createdAt = 0,
  });

  final String id;
  final int seq;
  final String swarmId;
  final String from;
  final List<String> mentions;
  final List<String> triggeredWorkers;
  final String toConversationId;
  final String toConversationTitle;
  final String kind;
  final String content;
  final int createdAt;

  static MobileSwarmBoardPost? fromJson(Object? j) {
    if (j is! Map || j['id'] is! String) return null;
    return MobileSwarmBoardPost(
      id: j['id'] as String,
      seq: _intVal(j['seq']),
      swarmId: '${j['swarmId'] ?? ''}',
      from: '${j['from'] ?? ''}',
      mentions: _strList(j['mentions']),
      triggeredWorkers: _strList(j['triggeredWorkers']),
      toConversationId: '${j['toConversationId'] ?? ''}',
      toConversationTitle: '${j['toConversationTitle'] ?? ''}',
      kind: '${j['kind'] ?? 'update'}',
      content: '${j['content'] ?? ''}',
      createdAt: _intVal(j['createdAt']),
    );
  }
}

class MobileSwarmOverlap {
  const MobileSwarmOverlap({
    required this.swarmId,
    required this.conversationId,
    this.sessionId = '',
    this.title = '',
    this.files = const [],
  });

  final String swarmId;
  final String conversationId;
  final String sessionId;
  final String title;
  final List<String> files;

  static MobileSwarmOverlap? fromJson(Object? j) {
    if (j is! Map || j['swarmId'] is! String) return null;
    return MobileSwarmOverlap(
      swarmId: j['swarmId'] as String,
      conversationId: '${j['conversationId'] ?? ''}',
      sessionId: '${j['sessionId'] ?? ''}',
      title: '${j['title'] ?? ''}',
      files: _strList(j['files']),
    );
  }
}

class MobileSwarmLinkedPeer {
  const MobileSwarmLinkedPeer({
    required this.conversationId,
    required this.sessionId,
    this.title = '',
    this.projectId = '',
    this.projectName = '',
    this.joinable = false,
  });
  final String conversationId;
  final String sessionId;
  final String title;
  final String projectId;
  final String projectName;
  final bool joinable;

  static MobileSwarmLinkedPeer? fromJson(Object? j) {
    if (j is! Map) return null;
    final sid = '${j['sessionId'] ?? ''}';
    final cid = '${j['conversationId'] ?? ''}';
    if (sid.isEmpty && cid.isEmpty) return null;
    return MobileSwarmLinkedPeer(
      conversationId: cid,
      sessionId: sid.isNotEmpty ? sid : 'c:$cid',
      title: '${j['title'] ?? ''}',
      projectId: '${j['projectId'] ?? ''}',
      projectName: '${j['projectName'] ?? ''}',
      joinable: j['joinable'] == true,
    );
  }
}

class MobileSwarmSessionSnapshot {
  const MobileSwarmSessionSnapshot({
    required this.id,
    this.conversationId = '',
    this.sessionId = '',
    this.projectId = '',
    this.title = '',
    this.goal = '',
    this.status = 'active',
    this.preferredCLIs = const [],
    this.linkedPeers = const [],
    this.totalTurns = 0,
    this.workers = const [],
    this.board = const [],
    this.overlappingSwarms = const [],
    this.createdAt = 0,
    this.updatedAt = 0,
  });

  final String id;
  final String conversationId;
  final String sessionId;
  final String projectId;
  final String title;
  final String goal;
  final String status;
  final List<String> preferredCLIs;
  final List<MobileSwarmLinkedPeer> linkedPeers;
  final int totalTurns;
  final List<MobileSwarmWorker> workers;
  final List<MobileSwarmBoardPost> board;
  final List<MobileSwarmOverlap> overlappingSwarms;
  final int createdAt;
  final int updatedAt;

  static MobileSwarmSessionSnapshot? fromJson(Object? j) {
    if (j is! Map || j['id'] is! String) return null;
    return MobileSwarmSessionSnapshot(
      id: j['id'] as String,
      conversationId: '${j['conversationId'] ?? ''}',
      sessionId: '${j['sessionId'] ?? ''}',
      projectId: '${j['projectId'] ?? ''}',
      title: '${j['title'] ?? ''}',
      goal: '${j['goal'] ?? ''}',
      status: '${j['status'] ?? 'active'}',
      preferredCLIs: _strList(j['preferredCLIs']),
      linkedPeers: (j['linkedPeers'] as List? ?? const [])
          .map(MobileSwarmLinkedPeer.fromJson)
          .whereType<MobileSwarmLinkedPeer>()
          .toList(),
      totalTurns: _intVal(j['totalTurns']),
      workers: (j['workers'] as List? ?? const [])
          .map(MobileSwarmWorker.fromJson)
          .whereType<MobileSwarmWorker>()
          .toList(),
      board: (j['board'] as List? ?? const [])
          .map(MobileSwarmBoardPost.fromJson)
          .whereType<MobileSwarmBoardPost>()
          .toList(),
      overlappingSwarms: (j['overlappingSwarms'] as List? ?? const [])
          .map(MobileSwarmOverlap.fromJson)
          .whereType<MobileSwarmOverlap>()
          .toList(),
      createdAt: _intVal(j['createdAt']),
      updatedAt: _intVal(j['updatedAt']),
    );
  }
}

class MobileSwarmSuperagent {
  const MobileSwarmSuperagent({
    required this.conversationId,
    required this.sessionId,
    this.title = '',
    this.projectId = '',
    this.projectName = '',
    this.swarmId = '',
    this.status = 'idle',
    this.goal = '',
    this.totalTurns = 0,
    this.workers = const [],
    this.updatedAt = 0,
  });

  final String conversationId;
  final String sessionId;
  final String title;
  final String projectId;
  final String projectName;
  final String swarmId;
  final String status;
  final String goal;
  final int totalTurns;
  final List<MobileSwarmWorker> workers;
  final int updatedAt;

  static MobileSwarmSuperagent? fromJson(Object? j) {
    if (j is! Map || j['conversationId'] is! String) return null;
    final cid = j['conversationId'] as String;
    final sid = '${j['sessionId'] ?? ''}';
    return MobileSwarmSuperagent(
      conversationId: cid,
      sessionId: sid.isNotEmpty ? sid : 'c:$cid',
      title: '${j['title'] ?? ''}',
      projectId: '${j['projectId'] ?? ''}',
      projectName: '${j['projectName'] ?? ''}',
      swarmId: '${j['swarmId'] ?? ''}',
      status: '${j['status'] ?? 'idle'}',
      goal: '${j['goal'] ?? ''}',
      totalTurns: _intVal(j['totalTurns']),
      workers: (j['workers'] as List? ?? const [])
          .map(MobileSwarmWorker.fromJson)
          .whereType<MobileSwarmWorker>()
          .toList(),
      updatedAt: _intVal(j['updatedAt']),
    );
  }
}

class MobileSwarmHop {
  const MobileSwarmHop({
    required this.id,
    this.at = 0,
    this.swarmId = '',
    this.sessionId = '',
    this.targetSessionId = '',
    this.fromId = '',
    this.fromKind = '',
    this.fromLabel = '',
    this.toId = '',
    this.toKind = '',
    this.toLabel = '',
    this.action = 'dispatch',
    this.triggered = false,
    this.round = 0,
    this.summary = '',
  });

  final String id;
  final int at;
  final String swarmId;
  final String sessionId;
  final String targetSessionId;
  final String fromId;
  final String fromKind;
  final String fromLabel;
  final String toId;
  final String toKind;
  final String toLabel;
  final String action;
  final bool triggered;
  final int round;
  final String summary;

  static MobileSwarmHop? fromJson(Object? j) {
    if (j is! Map || j['id'] is! String) return null;
    return MobileSwarmHop(
      id: j['id'] as String,
      at: _intVal(j['at']),
      swarmId: '${j['swarmId'] ?? ''}',
      sessionId: '${j['sessionId'] ?? ''}',
      targetSessionId: '${j['targetSessionId'] ?? ''}',
      fromId: '${j['fromId'] ?? ''}',
      fromKind: '${j['fromKind'] ?? ''}',
      fromLabel: '${j['fromLabel'] ?? ''}',
      toId: '${j['toId'] ?? ''}',
      toKind: '${j['toKind'] ?? ''}',
      toLabel: '${j['toLabel'] ?? ''}',
      action: '${j['action'] ?? 'dispatch'}',
      triggered: j['triggered'] == true,
      round: _intVal(j['round']),
      summary: '${j['summary'] ?? ''}',
    );
  }
}

class MobileSwarmCluster {
  const MobileSwarmCluster({
    required this.clusterId,
    this.title = '',
    this.status = 'active',
    this.nomiCount = 0,
    this.workerCount = 0,
    this.activeWorkerCount = 0,
    this.hopCount = 0,
    this.totalTurns = 0,
    this.superagents = const [],
    this.hops = const [],
    this.updatedAt = 0,
  });

  final String clusterId;
  final String title;
  final String status;
  final int nomiCount;
  final int workerCount;
  final int activeWorkerCount;
  final int hopCount;
  final int totalTurns;
  final List<MobileSwarmSuperagent> superagents;
  final List<MobileSwarmHop> hops;
  final int updatedAt;

  static MobileSwarmCluster? fromJson(Object? j) {
    if (j is! Map || j['clusterId'] is! String) return null;
    return MobileSwarmCluster(
      clusterId: j['clusterId'] as String,
      title: '${j['title'] ?? ''}',
      status: '${j['status'] ?? 'active'}',
      nomiCount: _intVal(j['nomiCount']),
      workerCount: _intVal(j['workerCount']),
      activeWorkerCount: _intVal(j['activeWorkerCount']),
      hopCount: _intVal(j['hopCount']),
      totalTurns: _intVal(j['totalTurns']),
      superagents: (j['superagents'] as List? ?? const [])
          .map(MobileSwarmSuperagent.fromJson)
          .whereType<MobileSwarmSuperagent>()
          .toList(),
      hops: (j['hops'] as List? ?? const [])
          .map(MobileSwarmHop.fromJson)
          .whereType<MobileSwarmHop>()
          .toList(),
      updatedAt: _intVal(j['updatedAt']),
    );
  }
}

class MobileSwarmJoinable {
  const MobileSwarmJoinable({
    required this.conversationId,
    required this.sessionId,
    this.title = '',
    this.projectId = '',
    this.projectName = '',
    this.joinable = true,
    this.brief = '',
    this.rolePrompt = '',
    this.updatedAt = 0,
  });

  final String conversationId;
  final String sessionId;
  final String title;
  final String projectId;
  final String projectName;
  final bool joinable;
  final String brief;
  final String rolePrompt;
  final int updatedAt;

  static MobileSwarmJoinable? fromJson(Object? j) {
    if (j is! Map || j['conversationId'] is! String) return null;
    final cid = j['conversationId'] as String;
    final sid = '${j['sessionId'] ?? ''}';
    return MobileSwarmJoinable(
      conversationId: cid,
      sessionId: sid.isNotEmpty ? sid : 'c:$cid',
      title: '${j['title'] ?? ''}',
      projectId: '${j['projectId'] ?? ''}',
      projectName: '${j['projectName'] ?? ''}',
      joinable: j['joinable'] == true,
      brief: '${j['brief'] ?? ''}',
      rolePrompt: '${j['rolePrompt'] ?? ''}',
      updatedAt: _intVal(j['updatedAt']),
    );
  }
}

class MobileSwarmNotification {
  const MobileSwarmNotification({
    required this.id,
    this.fromSwarmId = '',
    this.fromConversationId = '',
    this.fromSessionId = '',
    this.fromTitle = '',
    this.fromActor = '',
    this.toConversationId = '',
    this.toSessionId = '',
    this.title = '',
    this.content = '',
    this.kind = 'handoff',
    this.status = 'unread',
    this.autoWake = false,
    this.hopDepth = 0,
    this.createdAt = 0,
  });

  final String id;
  final String fromSwarmId;
  final String fromConversationId;
  final String fromSessionId;
  final String fromTitle;
  final String fromActor;
  final String toConversationId;
  final String toSessionId;
  final String title;
  final String content;
  final String kind;
  final String status;
  final bool autoWake;
  final int hopDepth;
  final int createdAt;

  static MobileSwarmNotification? fromJson(Object? j) {
    if (j is! Map || j['id'] is! String) return null;
    return MobileSwarmNotification(
      id: j['id'] as String,
      fromSwarmId: '${j['fromSwarmId'] ?? ''}',
      fromConversationId: '${j['fromConversationId'] ?? ''}',
      fromSessionId: '${j['fromSessionId'] ?? ''}',
      fromTitle: '${j['fromTitle'] ?? ''}',
      fromActor: '${j['fromActor'] ?? ''}',
      toConversationId: '${j['toConversationId'] ?? ''}',
      toSessionId: '${j['toSessionId'] ?? ''}',
      title: '${j['title'] ?? ''}',
      content: '${j['content'] ?? ''}',
      kind: '${j['kind'] ?? 'handoff'}',
      status: '${j['status'] ?? 'unread'}',
      autoWake: j['autoWake'] == true,
      hopDepth: _intVal(j['hopDepth']),
      createdAt: _intVal(j['createdAt']),
    );
  }
}

class MobileSwarmOverview {
  const MobileSwarmOverview({this.clusters = const [], this.joinables = const []});
  final List<MobileSwarmCluster> clusters;
  final List<MobileSwarmJoinable> joinables;

  factory MobileSwarmOverview.fromJson(Object? j) {
    if (j is! Map) return const MobileSwarmOverview();
    return MobileSwarmOverview(
      clusters: (j['clusters'] as List? ?? const [])
          .map(MobileSwarmCluster.fromJson)
          .whereType<MobileSwarmCluster>()
          .toList(),
      joinables: (j['joinables'] as List? ?? const [])
          .map(MobileSwarmJoinable.fromJson)
          .whereType<MobileSwarmJoinable>()
          .toList(),
    );
  }
}

class MobileSwarmSessionState {
  const MobileSwarmSessionState({
    required this.sessionId,
    this.swarm,
    this.cluster,
    this.joinable = false,
    this.joinableRolePrompt = '',
    this.notifications = const [],
    this.availablePeers = const [],
  });

  final String sessionId;
  final MobileSwarmSessionSnapshot? swarm;
  final MobileSwarmCluster? cluster;
  final bool joinable;
  final String joinableRolePrompt;
  final List<MobileSwarmNotification> notifications;
  final List<MobileSwarmLinkedPeer> availablePeers;

  factory MobileSwarmSessionState.fromJson(Object? j, {String fallbackSessionId = ''}) {
    if (j is! Map) return MobileSwarmSessionState(sessionId: fallbackSessionId);
    return MobileSwarmSessionState(
      sessionId: '${j['sessionId'] ?? fallbackSessionId}',
      swarm: MobileSwarmSessionSnapshot.fromJson(j['swarm']),
      cluster: MobileSwarmCluster.fromJson(j['cluster']),
      joinable: j['joinable'] == true,
      joinableRolePrompt: '${j['joinableRolePrompt'] ?? ''}',
      notifications: (j['notifications'] as List? ?? const [])
          .map(MobileSwarmNotification.fromJson)
          .whereType<MobileSwarmNotification>()
          .toList(),
      availablePeers: (j['availablePeers'] as List? ?? const [])
          .map(MobileSwarmLinkedPeer.fromJson)
          .whereType<MobileSwarmLinkedPeer>()
          .toList(),
    );
  }
}

class MobileSwarmMergeResult {
  const MobileSwarmMergeResult({
    this.ok = false,
    this.swarmId = '',
    this.mergedFiles = const [],
    this.conflictedFiles = const [],
    this.summary = '',
    this.error = '',
  });
  final bool ok;
  final String swarmId;
  final List<String> mergedFiles;
  final List<String> conflictedFiles;
  final String summary;
  final String error;

  static MobileSwarmMergeResult? fromJson(Object? j) {
    if (j is! Map) return null;
    return MobileSwarmMergeResult(
      ok: j['ok'] == true,
      swarmId: '${j['swarmId'] ?? ''}',
      mergedFiles: _strList(j['mergedFiles']),
      conflictedFiles: _strList(j['conflictedFiles']),
      summary: '${j['summary'] ?? ''}',
      error: '${j['error'] ?? ''}',
    );
  }
}

class MobileSwarmControlResult {
  const MobileSwarmControlResult({this.swarm, this.merge});
  final MobileSwarmSessionSnapshot? swarm;
  final MobileSwarmMergeResult? merge;

  factory MobileSwarmControlResult.fromJson(Object? j) {
    if (j is! Map) return const MobileSwarmControlResult();
    return MobileSwarmControlResult(
      swarm: MobileSwarmSessionSnapshot.fromJson(j['swarm']),
      merge: MobileSwarmMergeResult.fromJson(j['merge']),
    );
  }
}

// ───────────────────────── 持续任务模型 ─────────────────────────

class MobileTaskItem {
  const MobileTaskItem({
    required this.id,
    this.title = '',
    this.goal = '',
    this.status = 'idle',
    this.needsYou = false,
    this.enabled = true,
    this.triggerKind = 'manual',
    this.everyMinutes = 0,
    this.executorKind = 'nomi',
    this.priority = '',
    this.projectId = '',
    this.sessionId = '',
    this.waitKind = '',
    this.waitRequestId = '',
    this.waitDetail = '',
    this.summary = '',
    this.errorMessage = '',
    this.queueReason = '',
    this.retryCount = 0,
    this.nextRunAt,
    this.lastRunAt,
    this.updatedAt = 0,
  });

  final String id;
  final String title;
  final String goal;
  final String status;
  final bool needsYou;
  final bool enabled;
  final String triggerKind;
  final int everyMinutes;
  final String executorKind;
  final String priority;
  final String projectId;
  final String sessionId;
  final String waitKind;
  final String waitRequestId;
  final String waitDetail;
  final String summary;
  final String errorMessage;
  final String queueReason;
  final int retryCount;
  final int? nextRunAt;
  final int? lastRunAt;
  final int updatedAt;

  bool get isEnded =>
      status == 'done' || status == 'failed' || status == 'cancelled' || status == 'expired';

  static MobileTaskItem? fromJson(Object? j) {
    if (j is! Map || j['id'] is! String) return null;
    return MobileTaskItem(
      id: j['id'] as String,
      title: '${j['title'] ?? ''}',
      goal: '${j['goal'] ?? ''}',
      status: '${j['status'] ?? 'idle'}',
      needsYou: j['needsYou'] == true,
      enabled: j['enabled'] != false,
      triggerKind: '${j['triggerKind'] ?? 'manual'}',
      everyMinutes: _intVal(j['everyMinutes']),
      executorKind: '${j['executorKind'] ?? 'nomi'}',
      priority: '${j['priority'] ?? ''}',
      projectId: '${j['projectId'] ?? ''}',
      sessionId: '${j['sessionId'] ?? ''}',
      waitKind: '${j['waitKind'] ?? ''}',
      waitRequestId: '${j['waitRequestId'] ?? ''}',
      waitDetail: '${j['waitDetail'] ?? ''}',
      summary: '${j['summary'] ?? ''}',
      errorMessage: '${j['errorMessage'] ?? ''}',
      queueReason: '${j['queueReason'] ?? ''}',
      retryCount: _intVal(j['retryCount']),
      nextRunAt: j['nextRunAt'] is num ? (j['nextRunAt'] as num).toInt() : null,
      lastRunAt: j['lastRunAt'] is num ? (j['lastRunAt'] as num).toInt() : null,
      updatedAt: _intVal(j['updatedAt']),
    );
  }
}

class MobileTaskDetail {
  const MobileTaskDetail({required this.task, this.traceLines = const []});
  final MobileTaskItem task;
  final List<String> traceLines;

  static MobileTaskDetail? fromJson(Object? j) {
    if (j is! Map) return null;
    final t = MobileTaskItem.fromJson(j['task']);
    if (t == null) return null;
    return MobileTaskDetail(
      task: t,
      traceLines: _strList(j['traceLines']),
    );
  }
}
