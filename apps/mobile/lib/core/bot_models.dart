int _bInt(Object? v) => v is int ? v : (v is num ? v.toInt() : 0);

int? _bIntOpt(Object? v) => v is int ? v : (v is num ? v.toInt() : null);

List<String> _bStrList(Object? raw) {
  if (raw is! List) return const [];
  return [
    for (final item in raw)
      if (item != null) '$item',
  ];
}

Map<String, dynamic> _bMap(Object? raw) {
  if (raw is Map<String, dynamic>) return raw;
  if (raw is Map) {
    return {for (final e in raw.entries) '${e.key}': e.value};
  }
  return const {};
}

class BotTriggerSummary {
  const BotTriggerSummary({
    required this.kind,
    this.enabled = true,
    this.summary = '',
  });

  final String kind;
  final bool enabled;
  final String summary;

  static BotTriggerSummary? fromJson(Object? j) {
    if (j is! Map || j['kind'] is! String) return null;
    return BotTriggerSummary(
      kind: j['kind'] as String,
      enabled: j['enabled'] != false,
      summary: '${j['summary'] ?? ''}',
    );
  }

  Map<String, Object?> toJson() => {
    'kind': kind,
    'enabled': enabled,
    if (summary.isNotEmpty) 'summary': summary,
  };
}

class BotWorkflowSummary {
  const BotWorkflowSummary({
    required this.id,
    required this.name,
    this.description = '',
  });

  final String id;
  final String name;
  final String description;

  static BotWorkflowSummary? fromJson(Object? j) {
    if (j is! Map || j['id'] is! String) return null;
    return BotWorkflowSummary(
      id: j['id'] as String,
      name: '${j['name'] ?? ''}',
      description: '${j['description'] ?? ''}',
    );
  }

  Map<String, Object?> toJson() => {
    'id': id,
    'name': name,
    if (description.isNotEmpty) 'description': description,
  };
}

/// Read-only runtime projection. Credentials are never part of this model.
class BotRuntimeSummary {
  const BotRuntimeSummary({
    required this.kind,
    this.modelRef = '',
    this.cli = '',
    this.source = '',
    this.accountId = '',
    this.model = '',
    this.reasoningEffort = '',
  });

  final String kind;
  final String modelRef;
  final String cli;
  final String source;
  final String accountId;
  final String model;
  final String reasoningEffort;

  static BotRuntimeSummary? fromJson(Object? j) {
    if (j is! Map || (j['kind'] != 'nomi' && j['kind'] != 'cli')) return null;
    String field(String name) => j[name] is String ? j[name] as String : '';
    return BotRuntimeSummary(
      kind: j['kind'] as String,
      modelRef: field('modelRef'),
      cli: field('cli'),
      source: field('source'),
      accountId: field('accountId'),
      model: field('model'),
      reasoningEffort: field('reasoningEffort'),
    );
  }

  Map<String, Object?> toJson() => {
    'kind': kind,
    if (modelRef.isNotEmpty) 'modelRef': modelRef,
    if (cli.isNotEmpty) 'cli': cli,
    if (source.isNotEmpty) 'source': source,
    if (accountId.isNotEmpty) 'accountId': accountId,
    if (model.isNotEmpty) 'model': model,
    if (reasoningEffort.isNotEmpty) 'reasoningEffort': reasoningEffort,
  };
}

class BotSummary {
  const BotSummary({
    required this.id,
    required this.name,
    this.description = '',
    this.icon = '',
    this.enabled = true,
    this.scheduleMode = 'serial',
    this.routing = false,
    this.runtime,
    this.triggers = const [],
    this.workflows = const [],
    this.pendingInboxCount = 0,
    this.openDlqCount = 0,
    this.runningCount = 0,
    this.lastPreview = '',
    this.updatedAt = 0,
  });

  final String id;
  final String name;
  final String description;
  final String icon;
  final bool enabled;
  final String scheduleMode;
  final bool routing;
  final BotRuntimeSummary? runtime;
  final List<BotTriggerSummary> triggers;
  final List<BotWorkflowSummary> workflows;
  final int pendingInboxCount;
  final int openDlqCount;
  final int runningCount;
  final String lastPreview;
  final int updatedAt;

  bool get needsYou => pendingInboxCount > 0;
  bool get isRunning => runningCount > 0;

  static BotSummary? fromJson(Object? j) {
    if (j is! Map || j['id'] is! String) return null;
    return BotSummary(
      id: j['id'] as String,
      name: '${j['name'] ?? ''}',
      description: '${j['description'] ?? ''}',
      icon: '${j['icon'] ?? ''}',
      enabled: j['enabled'] != false,
      scheduleMode: '${j['scheduleMode'] ?? 'serial'}',
      routing: j['routing'] == true,
      runtime: BotRuntimeSummary.fromJson(j['runtime']),
      triggers: (j['triggers'] as List? ?? const [])
          .map(BotTriggerSummary.fromJson)
          .whereType<BotTriggerSummary>()
          .toList(),
      workflows: (j['workflows'] as List? ?? const [])
          .map(BotWorkflowSummary.fromJson)
          .whereType<BotWorkflowSummary>()
          .toList(),
      pendingInboxCount: _bInt(j['pendingInboxCount']),
      openDlqCount: _bInt(j['openDlqCount']),
      runningCount: _bInt(j['runningCount']),
      lastPreview: '${j['lastPreview'] ?? ''}',
      updatedAt: _bInt(j['updatedAt']),
    );
  }

  Map<String, Object?> toJson() => {
    'id': id,
    'name': name,
    if (description.isNotEmpty) 'description': description,
    if (icon.isNotEmpty) 'icon': icon,
    'enabled': enabled,
    'scheduleMode': scheduleMode,
    'routing': routing,
    if (runtime != null) 'runtime': runtime!.toJson(),
    'triggers': triggers.map((t) => t.toJson()).toList(),
    'workflows': workflows.map((w) => w.toJson()).toList(),
    'pendingInboxCount': pendingInboxCount,
    'openDlqCount': openDlqCount,
    'runningCount': runningCount,
    if (lastPreview.isNotEmpty) 'lastPreview': lastPreview,
    'updatedAt': updatedAt,
  };
}

class BotsListData {
  const BotsListData({
    this.bots = const [],
    this.pendingInboxCount = 0,
    this.openDlqCount = 0,
  });

  final List<BotSummary> bots;
  final int pendingInboxCount;
  final int openDlqCount;

  factory BotsListData.fromJson(Object? j) {
    if (j is! Map) return const BotsListData();
    return BotsListData(
      bots: (j['bots'] as List? ?? const [])
          .map(BotSummary.fromJson)
          .whereType<BotSummary>()
          .toList(),
      pendingInboxCount: _bInt(j['pendingInboxCount']),
      openDlqCount: _bInt(j['openDlqCount']),
    );
  }
}

class BotDialogueTurn {
  const BotDialogueTurn({
    required this.id,
    required this.message,
    required this.reply,
    this.workflowId = '',
    this.createdAt = 0,
  });

  final String id;
  final String message;
  final String reply;
  final String workflowId;
  final int createdAt;

  static BotDialogueTurn? fromJson(Object? j) {
    if (j is! Map || j['id'] is! String) return null;
    return BotDialogueTurn(
      id: j['id'] as String,
      message: '${j['message'] ?? ''}',
      reply: '${j['reply'] ?? ''}',
      workflowId: '${j['workflowId'] ?? ''}',
      createdAt: _bInt(j['createdAt']),
    );
  }

  Map<String, Object?> toJson() => {
    'id': id,
    'message': message,
    'reply': reply,
    if (workflowId.isNotEmpty) 'workflowId': workflowId,
    'createdAt': createdAt,
  };
}

class BotRunSummary {
  const BotRunSummary({
    required this.id,
    required this.botId,
    this.workflowId = '',
    this.workflowName = '',
    this.status = 'queued',
    this.triggerKind = 'manual',
    this.triggerText = '',
    this.taintedFromExternal = false,
    this.replyText = '',
    this.stepCount = 0,
    this.durationMs = 0,
    this.totalTokens = 0,
    this.startedAt = 0,
    this.finishedAt,
    this.error = '',
  });

  final String id;
  final String botId;
  final String workflowId;
  final String workflowName;
  final String status;
  final String triggerKind;
  final String triggerText;
  final bool taintedFromExternal;
  final String replyText;
  final int stepCount;
  final int durationMs;
  final int totalTokens;
  final int startedAt;
  final int? finishedAt;
  final String error;

  bool get isActive => status == 'queued' || status == 'running';
  bool get isWaiting => status == 'waiting_approval';
  bool get isFailed =>
      status == 'failed' || status == 'cancelled' || status == 'dead_lettered';

  static BotRunSummary? fromJson(Object? j) {
    if (j is! Map || j['id'] is! String) return null;
    return BotRunSummary(
      id: j['id'] as String,
      botId: '${j['botId'] ?? ''}',
      workflowId: '${j['workflowId'] ?? ''}',
      workflowName: '${j['workflowName'] ?? ''}',
      status: '${j['status'] ?? 'queued'}',
      triggerKind: '${j['triggerKind'] ?? 'manual'}',
      triggerText: '${j['triggerText'] ?? ''}',
      taintedFromExternal: j['taintedFromExternal'] == true,
      replyText: '${j['replyText'] ?? ''}',
      stepCount: _bInt(j['stepCount']),
      durationMs: _bInt(j['durationMs']),
      totalTokens: _bInt(j['totalTokens']),
      startedAt: _bInt(j['startedAt']),
      finishedAt: _bIntOpt(j['finishedAt']),
      error: '${j['error'] ?? ''}',
    );
  }

  Map<String, Object?> toJson() => {
    'id': id,
    'botId': botId,
    if (workflowId.isNotEmpty) 'workflowId': workflowId,
    if (workflowName.isNotEmpty) 'workflowName': workflowName,
    'status': status,
    'triggerKind': triggerKind,
    if (triggerText.isNotEmpty) 'triggerText': triggerText,
    if (taintedFromExternal) 'taintedFromExternal': true,
    if (replyText.isNotEmpty) 'replyText': replyText,
    'stepCount': stepCount,
    'durationMs': durationMs,
    'totalTokens': totalTokens,
    'startedAt': startedAt,
    if (finishedAt != null) 'finishedAt': finishedAt,
    if (error.isNotEmpty) 'error': error,
  };
}

class BotStepCheckpoint {
  const BotStepCheckpoint({
    required this.runId,
    required this.nodeId,
    this.nodeType = '',
    this.nodeLabel = '',
    this.attempt = 1,
    this.status = 'pending',
    this.input = '',
    this.output = '',
    this.selectedPorts = const [],
    this.startedAt = 0,
    this.finishedAt,
    this.durationMs = 0,
    this.tokensUsed = 0,
    this.error = '',
  });

  final String runId;
  final String nodeId;
  final String nodeType;
  final String nodeLabel;
  final int attempt;
  final String status;
  final String input;
  final String output;
  final List<String> selectedPorts;
  final int startedAt;
  final int? finishedAt;
  final int durationMs;
  final int tokensUsed;
  final String error;

  static BotStepCheckpoint? fromJson(Object? j) {
    if (j is! Map || j['nodeId'] is! String) return null;
    return BotStepCheckpoint(
      runId: '${j['runId'] ?? ''}',
      nodeId: j['nodeId'] as String,
      nodeType: '${j['nodeType'] ?? ''}',
      nodeLabel: '${j['nodeLabel'] ?? ''}',
      attempt: _bInt(j['attempt']),
      status: '${j['status'] ?? 'pending'}',
      input: '${j['input'] ?? ''}',
      output: '${j['output'] ?? ''}',
      selectedPorts: _bStrList(j['selectedPorts']),
      startedAt: _bInt(j['startedAt']),
      finishedAt: _bIntOpt(j['finishedAt']),
      durationMs: _bInt(j['durationMs']),
      tokensUsed: _bInt(j['tokensUsed']),
      error: '${j['error'] ?? ''}',
    );
  }
}

class BotRunDetail {
  const BotRunDetail({required this.run, this.checkpoints = const []});
  final BotRunSummary run;
  final List<BotStepCheckpoint> checkpoints;

  static BotRunDetail? fromJson(Object? j) {
    if (j is! Map) return null;
    final run = BotRunSummary.fromJson(j['run']);
    if (run == null) return null;
    return BotRunDetail(
      run: run,
      checkpoints: (j['checkpoints'] as List? ?? const [])
          .map(BotStepCheckpoint.fromJson)
          .whereType<BotStepCheckpoint>()
          .toList(),
    );
  }
}

class BotInboxItem {
  const BotInboxItem({
    required this.id,
    required this.botId,
    this.botName = '',
    required this.runId,
    this.nodeId = '',
    this.title = '',
    this.targetAction = '',
    this.status = 'pending',
    this.triggerKind = 'manual',
    this.causationId = '',
    this.summary = '',
    this.tainted = false,
    this.impactDiff = const {},
    this.impactDiffClipped = false,
    this.allowedActions = const [
      'approve',
      'edit_payload',
      'reject_with_feedback',
      'abort',
    ],
    this.createdAt = 0,
  });

  final String id;
  final String botId;
  final String botName;
  final String runId;
  final String nodeId;
  final String title;
  final String targetAction;
  final String status;
  final String triggerKind;
  final String causationId;
  final String summary;
  final bool tainted;
  final Map<String, dynamic> impactDiff;

  /// A clipped projection must never be submitted as editable action parameters.
  final bool impactDiffClipped;
  final List<String> allowedActions;
  final int createdAt;

  static BotInboxItem? fromJson(Object? j) {
    if (j is! Map || j['id'] is! String) return null;
    final allowed = _bStrList(j['allowedActions']);
    return BotInboxItem(
      id: j['id'] as String,
      botId: '${j['botId'] ?? ''}',
      botName: '${j['botName'] ?? ''}',
      runId: '${j['runId'] ?? ''}',
      nodeId: '${j['nodeId'] ?? ''}',
      title: '${j['title'] ?? ''}',
      targetAction: '${j['targetAction'] ?? ''}',
      status: '${j['status'] ?? 'pending'}',
      triggerKind: '${j['triggerKind'] ?? 'manual'}',
      causationId: '${j['causationId'] ?? ''}',
      summary: '${j['summary'] ?? ''}',
      tainted: j['tainted'] == true,
      impactDiff: _bMap(j['impactDiff']),
      impactDiffClipped: j['impactDiffClipped'] == true,
      allowedActions: allowed.isEmpty
          ? const ['approve', 'edit_payload', 'reject_with_feedback', 'abort']
          : allowed,
      createdAt: _bInt(j['createdAt']),
    );
  }

  Map<String, Object?> toJson() => {
    'id': id,
    'botId': botId,
    if (botName.isNotEmpty) 'botName': botName,
    'runId': runId,
    if (nodeId.isNotEmpty) 'nodeId': nodeId,
    if (title.isNotEmpty) 'title': title,
    if (targetAction.isNotEmpty) 'targetAction': targetAction,
    'status': status,
    'triggerKind': triggerKind,
    if (causationId.isNotEmpty) 'causationId': causationId,
    if (summary.isNotEmpty) 'summary': summary,
    if (tainted) 'tainted': true,
    if (impactDiff.isNotEmpty) 'impactDiff': impactDiff,
    if (impactDiffClipped) 'impactDiffClipped': true,
    'allowedActions': allowedActions,
    'createdAt': createdAt,
  };
}

class BotTimeline {
  const BotTimeline({
    required this.bot,
    this.routing = false,
    this.dialogue = const [],
    this.runs = const [],
    this.inbox = const [],
  });

  final BotSummary bot;
  final bool routing;
  final List<BotDialogueTurn> dialogue;
  final List<BotRunSummary> runs;
  final List<BotInboxItem> inbox;

  static BotTimeline? fromJson(Object? j) {
    if (j is! Map) return null;
    final bot = BotSummary.fromJson(j['bot']);
    if (bot == null) return null;
    return BotTimeline(
      bot: bot,
      routing: j['routing'] == true || bot.routing,
      dialogue: (j['dialogue'] as List? ?? const [])
          .map(BotDialogueTurn.fromJson)
          .whereType<BotDialogueTurn>()
          .toList(),
      runs: (j['runs'] as List? ?? const [])
          .map(BotRunSummary.fromJson)
          .whereType<BotRunSummary>()
          .toList(),
      inbox: (j['inbox'] as List? ?? const [])
          .map(BotInboxItem.fromJson)
          .whereType<BotInboxItem>()
          .toList(),
    );
  }

  Map<String, Object?> toJson() => {
    'bot': bot.toJson(),
    'routing': routing,
    'dialogue': dialogue.map((d) => d.toJson()).toList(),
    'runs': runs.map((r) => r.toJson()).toList(),
    'inbox': inbox.map((i) => i.toJson()).toList(),
  };
}

class BotTriggerResult {
  const BotTriggerResult({this.run, this.buffered = false});
  final BotRunSummary? run;
  final bool buffered;

  factory BotTriggerResult.fromJson(Object? j) {
    if (j is! Map) return const BotTriggerResult();
    return BotTriggerResult(
      run: BotRunSummary.fromJson(j['run']),
      buffered: j['buffered'] == true,
    );
  }
}

class BotDraft {
  const BotDraft({
    required this.name,
    this.description = '',
    required this.systemPrompt,
    this.icon = 'nomi:0',
    this.starterPrompts = const [],
    this.needsDesktopNote = '',
  });

  final String name;
  final String description;
  final String systemPrompt;
  final String icon;
  final List<String> starterPrompts;
  final String needsDesktopNote;

  static BotDraft? fromJson(Object? j) {
    if (j is! Map) return null;
    final name = '${j['name'] ?? ''}'.trim();
    final prompt = '${j['systemPrompt'] ?? ''}'.trim();
    if (name.isEmpty || prompt.isEmpty) return null;
    return BotDraft(
      name: name,
      description: '${j['description'] ?? ''}'.trim(),
      systemPrompt: prompt,
      icon: '${j['icon'] ?? 'nomi:0'}'.trim(),
      starterPrompts: _bStrList(j['starterPrompts']),
      needsDesktopNote: '${j['needsDesktopNote'] ?? ''}'.trim(),
    );
  }
}

class BotDraftChatResult {
  const BotDraftChatResult({
    required this.reply,
    this.ready = false,
    this.draft,
  });
  final String reply;
  final bool ready;
  final BotDraft? draft;

  factory BotDraftChatResult.fromJson(Object? j) {
    if (j is! Map) return const BotDraftChatResult(reply: '');
    final draft = BotDraft.fromJson(j['draft']);
    return BotDraftChatResult(
      reply: '${j['reply'] ?? ''}',
      ready: j['ready'] == true && draft != null,
      draft: draft,
    );
  }
}

class BotDlqItem {
  const BotDlqItem({
    required this.id,
    required this.botId,
    this.botName = '',
    required this.runId,
    this.failedNodeId = '',
    this.errorCode = '',
    this.errorMessage = '',
    this.triggerKind = '',
    this.retryCount = 0,
    this.status = 'open',
    this.triggerPayload = '',
    this.createdAt = 0,
  });

  final String id;
  final String botId;
  final String botName;
  final String runId;
  final String failedNodeId;
  final String errorCode;
  final String errorMessage;
  final String triggerKind;
  final int retryCount;
  final String status;
  final String triggerPayload;
  final int createdAt;

  static BotDlqItem? fromJson(Object? j) {
    if (j is! Map || j['id'] is! String) return null;
    return BotDlqItem(
      id: j['id'] as String,
      botId: '${j['botId'] ?? ''}',
      botName: '${j['botName'] ?? ''}',
      runId: '${j['runId'] ?? ''}',
      failedNodeId: '${j['failedNodeId'] ?? ''}',
      errorCode: '${j['errorCode'] ?? ''}',
      errorMessage: '${j['errorMessage'] ?? ''}',
      triggerKind: '${j['triggerKind'] ?? ''}',
      retryCount: _bInt(j['retryCount']),
      status: '${j['status'] ?? 'open'}',
      triggerPayload: '${j['triggerPayload'] ?? ''}',
      createdAt: _bInt(j['createdAt']),
    );
  }
}

class BotLedgerRecord {
  const BotLedgerRecord({
    required this.botId,
    required this.entityKey,
    this.status = '',
    this.title = '',
    this.data = const {},
    this.tags = const [],
    this.lastRunId = '',
    this.version = 1,
    this.updatedAt = 0,
  });

  final String botId;
  final String entityKey;
  final String status;
  final String title;
  final Map<String, dynamic> data;
  final List<String> tags;
  final String lastRunId;
  final int version;
  final int updatedAt;

  static BotLedgerRecord? fromJson(Object? j) {
    if (j is! Map || j['entityKey'] is! String) return null;
    return BotLedgerRecord(
      botId: '${j['botId'] ?? ''}',
      entityKey: j['entityKey'] as String,
      status: '${j['status'] ?? ''}',
      title: '${j['title'] ?? ''}',
      data: _bMap(j['data']),
      tags: _bStrList(j['tags']),
      lastRunId: '${j['lastRunId'] ?? ''}',
      version: _bInt(j['version']),
      updatedAt: _bInt(j['updatedAt']),
    );
  }
}

class BotExample {
  const BotExample({required this.input, required this.result});
  final String input;
  final String result;

  static BotExample? fromJson(Object? j) {
    if (j is! Map) return null;
    final input = '${j['input'] ?? ''}'.trim();
    final result = '${j['result'] ?? ''}'.trim();
    if (input.isEmpty && result.isEmpty) return null;
    return BotExample(input: input, result: result);
  }
}

class BlackboardSummary {
  const BlackboardSummary({
    required this.id,
    required this.name,
    this.description = '',
    this.scope = 'global',
    this.entryCount = 0,
    this.leaseCount = 0,
    this.updatedAt = 0,
  });

  final String id;
  final String name;
  final String description;
  final String scope;
  final int entryCount;
  final int leaseCount;
  final int updatedAt;

  static BlackboardSummary? fromJson(Object? j) {
    if (j is! Map || j['id'] is! String) return null;
    return BlackboardSummary(
      id: j['id'] as String,
      name: '${j['name'] ?? ''}',
      description: '${j['description'] ?? ''}',
      scope: '${j['scope'] ?? 'global'}',
      entryCount: _bInt(j['entryCount']),
      leaseCount: _bInt(j['leaseCount']),
      updatedAt: _bInt(j['updatedAt']),
    );
  }
}

class BlackboardEntry {
  const BlackboardEntry({
    required this.boardId,
    required this.key,
    this.kind = 'state',
    this.value = '',
    this.version = 1,
    this.authorType = 'bot',
    this.authorId = '',
    this.hopCount = 0,
    this.tainted = false,
    this.tags = const [],
    this.updatedAt = 0,
  });

  final String boardId;
  final String key;
  final String kind;
  final String value;
  final int version;
  final String authorType;
  final String authorId;
  final int hopCount;
  final bool tainted;
  final List<String> tags;
  final int updatedAt;

  static BlackboardEntry? fromJson(Object? j) {
    if (j is! Map || j['key'] is! String) return null;
    return BlackboardEntry(
      boardId: '${j['boardId'] ?? ''}',
      key: j['key'] as String,
      kind: '${j['kind'] ?? 'state'}',
      value: '${j['value'] ?? ''}',
      version: _bInt(j['version']),
      authorType: '${j['authorType'] ?? 'bot'}',
      authorId: '${j['authorId'] ?? ''}',
      hopCount: _bInt(j['hopCount']),
      tainted: j['tainted'] == true,
      tags: _bStrList(j['tags']),
      updatedAt: _bInt(j['updatedAt']),
    );
  }
}

class BlackboardLease {
  const BlackboardLease({
    required this.boardId,
    required this.key,
    required this.botId,
    this.runId = '',
    this.expiresAt = 0,
  });

  final String boardId;
  final String key;
  final String botId;
  final String runId;
  final int expiresAt;

  static BlackboardLease? fromJson(Object? j) {
    if (j is! Map || j['key'] is! String) return null;
    return BlackboardLease(
      boardId: '${j['boardId'] ?? ''}',
      key: j['key'] as String,
      botId: '${j['botId'] ?? ''}',
      runId: '${j['runId'] ?? ''}',
      expiresAt: _bInt(j['expiresAt']),
    );
  }
}

class BlackboardEntriesData {
  const BlackboardEntriesData({
    this.board,
    this.entries = const [],
    this.leases = const [],
  });

  final BlackboardSummary? board;
  final List<BlackboardEntry> entries;
  final List<BlackboardLease> leases;

  factory BlackboardEntriesData.fromJson(Object? j) {
    if (j is! Map) return const BlackboardEntriesData();
    return BlackboardEntriesData(
      board: BlackboardSummary.fromJson(j['board']),
      entries: (j['entries'] as List? ?? const [])
          .map(BlackboardEntry.fromJson)
          .whereType<BlackboardEntry>()
          .toList(),
      leases: (j['leases'] as List? ?? const [])
          .map(BlackboardLease.fromJson)
          .whereType<BlackboardLease>()
          .toList(),
    );
  }
}
