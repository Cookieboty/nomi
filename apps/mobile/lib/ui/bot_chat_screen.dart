import 'dart:async';

import 'package:material_ui/material_ui.dart';

import '../core/client.dart';
import '../core/models.dart';
import '../platform/speech.dart';
import 'bot_approval_card.dart';
import 'bot_avatar.dart';
import 'bot_detail_sheet.dart';
import 'bot_run_timeline_sheet.dart';
import 'format.dart';
import 'icons.dart';
import 'markdown.dart';
import 'scope.dart';
import 'strings.dart';
import 'theme.dart';
import 'widgets.dart';

/// Mobile Bot conversation & execution stream screen (aligns with desktop `BotChatPanel.tsx`).
class BotChatScreen extends StatefulWidget {
  const BotChatScreen({
    super.key,
    required this.botId,
    this.initialBot,
    this.initialInboxItemId,
    this.initialDlqItemId,
    this.embedded = false,
  });
  final String botId;
  final BotSummary? initialBot;
  final String? initialInboxItemId;
  final String? initialDlqItemId;
  final bool embedded;

  @override
  State<BotChatScreen> createState() => _BotChatScreenState();
}

class _BotChatScreenState extends State<BotChatScreen> {
  final _scroll = ScrollController();
  final _text = TextEditingController();
  BotTimeline? _timeline;
  BotExample? _example;
  String _mode = 'auto'; // 'auto' | 'chat' | workflowId
  bool _loading = true;
  bool _sending = false;
  bool _buffered = false;
  String _error = '';
  String _speechBaseText = '';
  StreamSubscription<dynamic>? _eventSub;
  Timer? _eventTimer;
  Future<void>? _refreshTask;
  bool _pendingRefresh = false;
  bool _pendingRefreshQuiet = true;
  int _refreshSeq = 0;
  SpeechInputController? _speech;
  NomiClient? _client;

  @override
  void initState() {
    super.initState();
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final scope = AppScope.of(context);
    if (_speech != scope.speech) {
      _speech?.changed.unlisten(_onSpeechChanged);
      _speech = scope.speech;
      _speech?.changed.listen(_onSpeechChanged);
    }
    if (_client == null) {
      _client = scope.client;
      _eventSub = _client!.botEvents.stream.listen((e) {
        final bid = '${e.data['botId'] ?? ''}';
        if (bid.isEmpty || bid == widget.botId) {
          _eventTimer?.cancel();
          _eventTimer = Timer(const Duration(milliseconds: 120), () {
            if (mounted) unawaited(_refresh(quiet: true));
          });
        }
      });
      unawaited(_loadInitial());
    }
  }

  @override
  void dispose() {
    _eventTimer?.cancel();
    _eventSub?.cancel();
    _speech?.changed.unlisten(_onSpeechChanged);
    if (_speech?.listening == true) unawaited(_speech!.stop());
    _scroll.dispose();
    _text.dispose();
    super.dispose();
  }

  void _onSpeechChanged() {
    if (mounted) setState(() {});
  }

  Future<void> _loadInitial() async {
    final client = _client!;
    final cached = await client.loadCachedBotTimeline(widget.botId);
    if (mounted && cached != null && _timeline == null) {
      setState(() {
        _timeline = cached;
        _loading = false;
      });
    }
    await _refresh();
    final dlqId = widget.initialDlqItemId;
    if (!mounted ||
        dlqId == null ||
        dlqId.isEmpty ||
        client.phase != Phase.online) {
      return;
    }
    try {
      final items = await client.listBotDlq(botId: widget.botId);
      if (!mounted || !items.any((item) => item.id == dlqId)) return;
      unawaited(
        push(
          context,
          BotDlqScreen(
            botId: widget.botId,
            botName: _bot?.name ?? '',
            initialItemId: dlqId,
          ),
        ),
      );
    } on Object {
      // Missing or unavailable DLQ entries still leave the correct Bot open.
    }
  }

  Future<void> _refresh({bool quiet = false}) {
    if (_refreshTask != null) {
      _pendingRefresh = true;
      if (!quiet) _pendingRefreshQuiet = false;
      return _refreshTask!;
    }
    final client = _client;
    if (client == null || !mounted) return Future<void>.value();
    if (client.phase != Phase.online) {
      if (_loading) setState(() => _loading = false);
      return Future<void>.value();
    }
    late final Future<void> task;
    task = _doRefresh(quiet: quiet).whenComplete(() {
      if (identical(_refreshTask, task)) _refreshTask = null;
    });
    _refreshTask = task;
    return task;
  }

  Future<void> _doRefresh({bool quiet = false}) async {
    var curQuiet = quiet;
    while (true) {
      _pendingRefresh = false;
      _pendingRefreshQuiet = true;
      final client = _client;
      if (client == null || !mounted) return;
      if (client.phase != Phase.online) {
        if (mounted) setState(() => _loading = false);
        return;
      }
      final seq = ++_refreshSeq;
      try {
        final tl = await client.getBotTimeline(widget.botId);
        if (!mounted || seq != _refreshSeq || tl == null) return;
        setState(() {
          _timeline = tl;
          _loading = false;
          if (!curQuiet) _error = '';
        });
      } on Object catch (e) {
        if (mounted && !curQuiet && seq == _refreshSeq) {
          setState(() {
            _loading = false;
            _error = S.of(context).sendError(e);
          });
        }
      }
      if (!_pendingRefresh || !mounted) break;
      curQuiet = _pendingRefreshQuiet;
    }
  }

  BotSummary? get _bot => _timeline?.bot ?? widget.initialBot;

  List<({String id, String name, String desc})> _allTasks(
    S s,
    BotSummary bot,
  ) => [
    (id: 'primary', name: bot.name, desc: bot.description),
    for (final w in bot.workflows)
      (id: w.id, name: w.name, desc: w.description),
  ];

  ({String id, String name, String desc})? _selectedTask(S s, BotSummary bot) {
    for (final t in _allTasks(s, bot)) {
      if (t.id == _mode) return t;
    }
    return null;
  }

  Future<void> _send({String? forcedMessage, String? forcedWorkflowId}) async {
    final client = _client;
    final bot = _bot;
    if (client == null ||
        bot == null ||
        _sending ||
        !bot.enabled ||
        client.phase != Phase.online) {
      return;
    }
    if (_speech?.listening == true) await _speech!.stop();
    final msg = (forcedMessage ?? _text.text).trim();
    final wfId =
        forcedWorkflowId ?? (_mode != 'auto' && _mode != 'chat' ? _mode : null);
    if (msg.isEmpty && wfId == null) return;

    setState(() {
      _sending = true;
      _buffered = false;
      _error = '';
      _example = null;
    });
    try {
      final routing = _timeline?.routing ?? bot.routing;
      if (routing && wfId == null) {
        await client.chatBot(
          botId: widget.botId,
          message: msg,
          chatOnly: _mode == 'chat',
        );
      } else {
        final res = await client.triggerBot(
          botId: widget.botId,
          message: msg,
          workflowId: wfId ?? '',
        );
        if (res.buffered && mounted) {
          setState(() => _buffered = true);
        }
      }
      if (forcedMessage == null) _text.clear();
      await _refresh(quiet: true);
      _scrollToBottom();
    } on Object catch (e) {
      if (mounted) {
        setState(() => _error = S.of(context).sendError(e));
      }
    } finally {
      if (mounted) setState(() => _sending = false);
    }
  }

  void _scrollToBottom() {
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (_scroll.hasClients) {
        unawaited(
          _scroll.animateTo(
            _scroll.position.maxScrollExtent,
            duration: Motion.fast,
            curve: Motion.fluid,
          ),
        );
      }
    });
  }

  Future<void> _pickRouteMode(S s, BotSummary bot) async {
    final tasks = _allTasks(s, bot);
    final chosen = await showModalBottomSheet<String>(
      context: context,
      backgroundColor: Colors.transparent,
      builder: (ctx) {
        final c = ctx.colors;
        final t = ctx.type;
        return Container(
          padding: const EdgeInsets.fromLTRB(
            Space.page,
            Space.x4,
            Space.page,
            Space.x6,
          ),
          decoration: BoxDecoration(
            color: c.surface,
            borderRadius: const BorderRadius.vertical(
              top: Radius.circular(Radii.lg),
            ),
          ),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              Text(s.botsRouteModeTitle, style: t.headline),
              const SizedBox(height: Space.x2_5),
              ListTile(
                leading: NomiIcon(
                  NomiIconData.sparkles,
                  color: _mode == 'auto' ? c.accentText : c.textSecondary,
                ),
                title: Text(s.botsRouteAuto),
                trailing: _mode == 'auto'
                    ? NomiIcon(NomiIconData.check, color: c.accentText)
                    : null,
                onTap: () => Navigator.of(ctx).pop('auto'),
              ),
              ListTile(
                leading: NomiIcon(
                  NomiIconData.messageCircle,
                  color: _mode == 'chat' ? c.accentText : c.textSecondary,
                ),
                title: Text(s.botsRouteChat),
                trailing: _mode == 'chat'
                    ? NomiIcon(NomiIconData.check, color: c.accentText)
                    : null,
                onTap: () => Navigator.of(ctx).pop('chat'),
              ),
              for (final task in tasks)
                ListTile(
                  leading: NomiIcon(
                    NomiIconData.playerPlay,
                    color: _mode == task.id ? c.accentText : c.textSecondary,
                  ),
                  title: Text(task.name),
                  subtitle: task.desc.isEmpty
                      ? null
                      : Text(
                          task.desc,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                        ),
                  trailing: _mode == task.id
                      ? NomiIcon(NomiIconData.check, color: c.accentText)
                      : null,
                  onTap: () => Navigator.of(ctx).pop(task.id),
                ),
            ],
          ),
        );
      },
    );
    if (chosen != null && mounted) setState(() => _mode = chosen);
  }

  Future<void> _quickRun(S s, BotSummary bot) async {
    final tasks = _allTasks(s, bot);
    final selected = _selectedTask(s, bot);
    if (selected != null) {
      await _send(forcedWorkflowId: selected.id);
      return;
    }
    if (tasks.length == 1) {
      await _send(forcedWorkflowId: tasks.first.id);
      return;
    }
    final picked = await showModalBottomSheet<String>(
      context: context,
      backgroundColor: Colors.transparent,
      builder: (ctx) {
        final c = ctx.colors;
        final t = ctx.type;
        return Container(
          padding: const EdgeInsets.fromLTRB(
            Space.page,
            Space.x4,
            Space.page,
            Space.x6,
          ),
          decoration: BoxDecoration(
            color: c.surface,
            borderRadius: const BorderRadius.vertical(
              top: Radius.circular(Radii.lg),
            ),
          ),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              Text(s.botsQuickRun, style: t.headline),
              const SizedBox(height: Space.x2),
              for (final task in tasks)
                ListTile(
                  leading: NomiIcon(
                    NomiIconData.playerPlay,
                    color: c.accentText,
                  ),
                  title: Text(s.botsRunNamed(task.name)),
                  subtitle: task.desc.isEmpty
                      ? null
                      : Text(
                          task.desc,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                        ),
                  onTap: () => Navigator.of(ctx).pop(task.id),
                ),
            ],
          ),
        );
      },
    );
    if (picked != null && mounted) {
      await _send(forcedWorkflowId: picked);
    }
  }

  Future<void> _loadExample(S s, BotSummary bot) async {
    final client = _client;
    if (client == null || client.phase != Phase.online) return;
    try {
      final selected = _selectedTask(s, bot);
      final ex = await client.getBotExample(
        botId: bot.id,
        workflowId: selected?.id ?? '',
        language: s.zh ? 'zh' : 'en',
      );
      if (mounted && ex != null) {
        setState(() => _example = ex);
        _scrollToBottom();
      }
    } on Object {
      // ignore optional preview failure
    }
  }

  Future<void> _toggleVoice() async {
    final sp = _speech;
    final s = S.of(context);
    if (sp == null) {
      ScaffoldMessenger.of(context)
          .showSnackBar(SnackBar(content: Text(s.voiceUnavailable)));
      return;
    }
    if (sp.listening) {
      await sp.stop();
      return;
    }
    _speechBaseText = _text.text;
    await sp.start(
      locale: s.zh ? 'zh-CN' : 'en-US',
      onResult: (recognized, _) {
        if (!mounted) return;
        final trimmed = recognized.trim();
        final combined = _speechBaseText.isEmpty
            ? trimmed
            : '$_speechBaseText $trimmed';
        _text.value = TextEditingValue(
          text: combined,
          selection: TextSelection.collapsed(offset: combined.length),
        );
      },
      onAudio: (wav) async {
        final c = _client;
        if (c == null || c.phase != Phase.online) return;
        try {
          final txt = await c.transcribeVoice(wav);
          if (!mounted || txt.trim().isEmpty) return;
          final combined = _speechBaseText.isEmpty
              ? txt.trim()
              : '$_speechBaseText ${txt.trim()}';
          _text.value = TextEditingValue(
            text: combined,
            selection: TextSelection.collapsed(offset: combined.length),
          );
        } on Object {
          // ignore
        }
      },
    );
  }

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final c = context.colors;
    final t = context.type;
    final client = _client ?? AppScope.of(context).client;
    final online = client.phase == Phase.online;
    final bot = _bot;
    final tl = _timeline;
    final runs = tl?.runs ?? const <BotRunSummary>[];
    final dialogue = tl?.dialogue ?? const <BotDialogueTurn>[];
    final inbox = tl?.inbox ?? const <BotInboxItem>[];
    final routing = tl?.routing ?? bot?.routing ?? false;

    final entries = <_TimelineEntry>[
      for (final r in runs) _TimelineEntry(time: r.startedAt, run: r),
      for (final d in dialogue) _TimelineEntry(time: d.createdAt, turn: d),
    ]..sort((a, b) => a.time.compareTo(b.time));

    final selectedTask = bot != null ? _selectedTask(s, bot) : null;
    final badge = bot == null
        ? 'none'
        : (!bot.enabled
              ? 'disabled'
              : (inbox.isNotEmpty
                    ? 'pending'
                    : (bot.isRunning ? 'running' : 'none')));

    return WarmBackground(
      child: Scaffold(
        key: Key('bot-chat-screen-${widget.botId}'),
        backgroundColor: Colors.transparent,
        appBar: AppBar(
          automaticallyImplyLeading: false,
          titleSpacing: widget.embedded ? Space.page : null,
          leading: widget.embedded
              ? null
              : IconButton(
                  key: const Key('page-back'),
                  tooltip: s.back,
                  icon: NomiIcon(
                    NomiIconData.arrowLeft,
                    size: IconSizes.lg,
                    color: c.text,
                  ),
                  onPressed: () => Navigator.of(context).maybePop(),
                ),
          title: Row(
            children: [
              BotAvatarWidget(
                seed: widget.botId,
                icon: bot?.icon ?? '',
                size: 32,
                badge: badge,
              ),
              const SizedBox(width: Space.x2_5),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      bot?.name ?? widget.botId,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: t.headline,
                    ),
                    Text(
                      !online
                          ? s.offline
                          : (inbox.isNotEmpty
                                ? s.botsPendingCount(inbox.length)
                                : (bot != null && !bot.enabled
                                      ? s.botsFilterDisabled
                                      : routeText(s, client, short: true))),
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: t.caption.copyWith(color: c.textSecondary),
                    ),
                  ],
                ),
              ),
            ],
          ),
          actions: [
            if (bot != null)
              IconButton(
                key: const Key('bot-chat-history'),
                tooltip: s.botsRunsHistory,
                icon: NomiIcon(
                  NomiIconData.history,
                  size: IconSizes.md,
                  color: c.text,
                ),
                onPressed: () => push(
                  context,
                  BotRunsScreen(bot: bot, initialRuns: runs.reversed.toList()),
                ),
              ),
            if (bot != null)
              IconButton(
                key: const Key('bot-chat-info'),
                tooltip: s.botsDetailTitle,
                icon: NomiIcon(
                  NomiIconData.infoCircle,
                  size: IconSizes.md,
                  color: c.text,
                ),
                onPressed: () => unawaited(
                  showBotDetailSheet(
                    context,
                    bot: bot,
                    runs: runs.reversed.toList(),
                    onEnabledChanged: (_) => unawaited(_refresh(quiet: true)),
                    onRunWorkflow: (wfId) => _send(
                      forcedMessage: _text.text.trim(),
                      forcedWorkflowId: wfId,
                    ),
                  ),
                ),
              ),
          ],
        ),
        body: Column(
          children: [
            if (!online)
              Padding(
                padding: const EdgeInsets.fromLTRB(
                  Space.page,
                  0,
                  Space.page,
                  Space.x2,
                ),
                child: Notice(text: '${s.offline} · ${s.composerOffline}'),
              ),
            if (_error.isNotEmpty)
              Padding(
                padding: const EdgeInsets.fromLTRB(
                  Space.page,
                  0,
                  Space.page,
                  Space.x2,
                ),
                child: Notice(text: _error, danger: true),
              ),
            Expanded(
              child: _loading && entries.isEmpty
                  ? const Center(child: CircularProgressIndicator())
                  : entries.isEmpty && _example == null
                  ? Center(
                      child: Padding(
                        padding: const EdgeInsets.all(Space.x6),
                        child: Column(
                          mainAxisSize: MainAxisSize.min,
                          children: [
                            BotAvatarWidget(
                              seed: widget.botId,
                              icon: bot?.icon ?? '',
                              size: 64,
                            ),
                            const SizedBox(height: Space.x3),
                            Text(
                              bot?.name ?? '',
                              style: t.title,
                              textAlign: TextAlign.center,
                            ),
                            if (bot != null && bot.description.isNotEmpty) ...[
                              const SizedBox(height: Space.x1_5),
                              Text(
                                bot.description,
                                style: t.footnote,
                                textAlign: TextAlign.center,
                              ),
                            ],
                          ],
                        ),
                      ),
                    )
                  : ListView(
                      controller: _scroll,
                      padding: const EdgeInsets.fromLTRB(
                        Space.page,
                        Space.x2,
                        Space.page,
                        Space.x4,
                      ),
                      children: [
                        for (var i = 0; i < entries.length; i++) ...[
                          if (entries[i].turn != null)
                            _buildDialogueTurn(
                              context,
                              s,
                              c,
                              t,
                              entries[i].turn!,
                              bot,
                              isLatest: i == entries.length - 1,
                              online: online,
                            )
                          else if (entries[i].run != null)
                            _buildRunTurn(
                              context,
                              s,
                              c,
                              t,
                              entries[i].run!,
                              bot,
                              online: online,
                            ),
                          const SizedBox(height: Space.x3),
                        ],
                        if (_example != null)
                          AppCard(
                            key: const Key('bot-example-preview'),
                            child: Column(
                              crossAxisAlignment: CrossAxisAlignment.start,
                              children: [
                                Text(
                                  s.botsExampleLabel,
                                  style: t.caption.copyWith(
                                    color: c.accentText,
                                  ),
                                ),
                                const SizedBox(height: Space.x1_5),
                                Text(_example!.input, style: t.subhead),
                                const SizedBox(height: Space.x1_5),
                                MarkdownView(text: _example!.result),
                                const SizedBox(height: Space.x2),
                                Align(
                                  alignment: Alignment.centerRight,
                                  child: TextButton(
                                    onPressed: () {
                                      _text.text = _example!.input;
                                      setState(() => _example = null);
                                    },
                                    child: Text(s.botsExampleUse),
                                  ),
                                ),
                              ],
                            ),
                          ),
                      ],
                    ),
            ),
            if (inbox.isNotEmpty)
              BotApprovalCard(
                items: inbox,
                initialItemId: widget.initialInboxItemId,
                onResolved: () => unawaited(_refresh(quiet: true)),
              ),
            if (_buffered)
              Padding(
                padding: const EdgeInsets.fromLTRB(
                  Space.page,
                  0,
                  Space.page,
                  Space.x1_5,
                ),
                child: Notice(text: s.botsBufferedNotice),
              ),
            if (bot != null && !bot.enabled)
              Padding(
                padding: const EdgeInsets.fromLTRB(
                  Space.page,
                  0,
                  Space.page,
                  Space.x4,
                ),
                child: AppCard(
                  child: Row(
                    children: [
                      Expanded(
                        child: Text(s.botsPausedBanner, style: t.subhead),
                      ),
                      FilledButton(
                        key: const Key('bot-enable-inline'),
                        onPressed: online
                            ? () async {
                                try {
                                  await client.setBotEnabled(bot.id, true);
                                  await _refresh(quiet: true);
                                } on Object catch (e) {
                                  if (mounted) {
                                    setState(() => _error = s.sendError(e));
                                  }
                                }
                              }
                            : null,
                        child: Text(s.botsEnableNow),
                      ),
                    ],
                  ),
                ),
              )
            else
              _buildComposer(
                context,
                s,
                c,
                t,
                bot,
                routing,
                selectedTask,
                online,
              ),
          ],
        ),
      ),
    );
  }

  Widget _buildDialogueTurn(
    BuildContext context,
    S s,
    NomiColors c,
    NomiType t,
    BotDialogueTurn turn,
    BotSummary? bot, {
    required bool isLatest,
    required bool online,
  }) {
    final tasks = bot != null
        ? _allTasks(s, bot)
        : const <({String id, String name, String desc})>[];
    final suggested = tasks.where((w) => w.id == turn.workflowId).firstOrNull;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Align(
          alignment: Alignment.centerRight,
          child: Container(
            constraints: BoxConstraints(
              maxWidth: MediaQuery.sizeOf(context).width * 0.78,
            ),
            padding: const EdgeInsets.symmetric(
              horizontal: Space.x3_5,
              vertical: Space.x2_5,
            ),
            decoration: BoxDecoration(
              color: c.bubble,
              borderRadius: BorderRadius.circular(Radii.lg),
            ),
            child: Text(turn.message, style: t.body),
          ),
        ),
        const SizedBox(height: Space.x2),
        MarkdownView(text: turn.reply),
        if (suggested != null &&
            _mode == 'auto' &&
            isLatest &&
            bot?.enabled == true) ...[
          const SizedBox(height: Space.x2),
          Align(
            alignment: Alignment.centerLeft,
            child: OutlinedButton.icon(
              key: Key('bot-suggest-run-${suggested.id}'),
              onPressed: online && !_sending
                  ? () => unawaited(
                      _send(
                        forcedMessage: turn.message,
                        forcedWorkflowId: suggested.id,
                      ),
                    )
                  : null,
              icon: NomiIcon(
                NomiIconData.playerPlay,
                size: IconSizes.sm,
                color: c.accentText,
              ),
              label: Text(s.botsRunNamed(suggested.name)),
            ),
          ),
        ],
      ],
    );
  }

  Widget _buildRunTurn(
    BuildContext context,
    S s,
    NomiColors c,
    NomiType t,
    BotRunSummary run,
    BotSummary? bot, {
    required bool online,
  }) {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        if (run.triggerText.isNotEmpty)
          Align(
            alignment: Alignment.centerRight,
            child: Container(
              constraints: BoxConstraints(
                maxWidth: MediaQuery.sizeOf(context).width * 0.78,
              ),
              padding: const EdgeInsets.symmetric(
                horizontal: Space.x3_5,
                vertical: Space.x2_5,
              ),
              decoration: BoxDecoration(
                color: c.bubble,
                borderRadius: BorderRadius.circular(Radii.lg),
              ),
              child: Text(run.triggerText, style: t.body),
            ),
          )
        else
          Center(
            child: Container(
              padding: const EdgeInsets.symmetric(
                horizontal: Space.x3,
                vertical: Space.x1,
              ),
              decoration: BoxDecoration(
                color: c.surfaceMuted,
                borderRadius: BorderRadius.circular(Radii.pill),
              ),
              child: Text(
                '${s.botsTriggerSourceLabel(run.triggerKind)} · ${ago(s, run.startedAt)}',
                style: t.caption.copyWith(color: c.textSecondary),
              ),
            ),
          ),
        const SizedBox(height: Space.x2),
        if (run.isActive)
          Row(
            children: [
              SizedBox(
                width: 12,
                height: 12,
                child: CircularProgressIndicator(
                  strokeWidth: 2,
                  color: c.accent,
                ),
              ),
              const SizedBox(width: Space.x2),
              Expanded(
                child: Text(
                  s.botsRunningStep,
                  style: t.subhead.copyWith(color: c.textSecondary),
                ),
              ),
              TextButton(
                key: Key('bot-run-cancel-${run.id}'),
                onPressed: online
                    ? () async {
                        await _client?.cancelBotRun(run.id);
                        await _refresh(quiet: true);
                      }
                    : null,
                child: Text(s.stop),
              ),
            ],
          )
        else if (run.isWaiting)
          Notice(text: s.botsWaitingApproval)
        else if (run.isFailed) ...[
          Notice(
            text: run.error.isNotEmpty
                ? run.error
                : (run.status == 'cancelled'
                      ? s.botsRunCancelled
                      : s.botsRunFailed),
            danger: true,
          ),
          const SizedBox(height: Space.x1_5),
          Row(
            children: [
              if (run.triggerText.isNotEmpty && run.triggerKind == 'manual')
                TextButton(
                  onPressed: () => _text.text = run.triggerText,
                  child: Text(s.botsEditRetry),
                ),
              TextButton(
                onPressed: () => unawaited(
                  showBotRunTimelineSheet(
                    context,
                    runId: run.id,
                    botName: bot?.name ?? '',
                    onChanged: () => unawaited(_refresh(quiet: true)),
                  ),
                ),
                child: Text(s.botsRunDetails),
              ),
            ],
          ),
        ] else ...[
          MarkdownView(
            text: run.replyText.isNotEmpty ? run.replyText : s.botsEmptyOutput,
          ),
          const SizedBox(height: Space.x1),
          Row(
            children: [
              Expanded(
                child: Text(
                  '${run.workflowName.isNotEmpty ? '${run.workflowName} · ' : ''}${run.stepCount} steps · ${run.durationMs}ms · ${run.totalTokens} tok',
                  style: t.caption.copyWith(color: c.textTertiary),
                ),
              ),
              const SizedBox(width: Space.x2),
              GestureDetector(
                key: Key('bot-run-detail-${run.id}'),
                onTap: () => unawaited(
                  showBotRunTimelineSheet(
                    context,
                    runId: run.id,
                    botName: bot?.name ?? '',
                    onChanged: () => unawaited(_refresh(quiet: true)),
                  ),
                ),
                child: Text(
                  '${s.botsRunDetails} >',
                  style: t.caption.copyWith(
                    color: c.accentText,
                    fontWeight: FontWeight.w600,
                  ),
                ),
              ),
            ],
          ),
        ],
      ],
    );
  }

  Widget _buildComposer(
    BuildContext context,
    S s,
    NomiColors c,
    NomiType t,
    BotSummary? bot,
    bool routing,
    ({String id, String name, String desc})? selectedTask,
    bool online,
  ) {
    final listening = _speech?.listening == true;
    return SafeArea(
      top: false,
      child: Padding(
        padding: const EdgeInsets.fromLTRB(
          Space.page,
          Space.x1,
          Space.page,
          Space.x2_5,
        ),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            if (routing && bot != null)
              Padding(
                padding: const EdgeInsets.only(bottom: Space.x2),
                child: SingleChildScrollView(
                  scrollDirection: Axis.horizontal,
                  child: Row(
                    children: [
                      ActionChip(
                        key: const Key('bot-route-mode-chip'),
                        avatar: NomiIcon(
                          NomiIconData.sparkles,
                          size: IconSizes.xs,
                          color: c.accentText,
                        ),
                        label: Text(
                          selectedTask != null
                              ? selectedTask.name
                              : (_mode == 'chat'
                                    ? s.botsRouteChat
                                    : s.botsRouteAuto),
                        ),
                        onPressed: online && !_sending
                            ? () => unawaited(_pickRouteMode(s, bot))
                            : null,
                      ),
                      const SizedBox(width: Space.x2),
                      ActionChip(
                        key: const Key('bot-quick-run-chip'),
                        avatar: NomiIcon(
                          NomiIconData.playerPlay,
                          size: IconSizes.xs,
                          color: c.accentText,
                        ),
                        label: Text(s.botsQuickRun),
                        onPressed: online && !_sending
                            ? () => unawaited(_quickRun(s, bot))
                            : null,
                      ),
                      const SizedBox(width: Space.x2),
                      ActionChip(
                        key: const Key('bot-example-chip'),
                        avatar: NomiIcon(
                          NomiIconData.bulb,
                          size: IconSizes.xs,
                          color: c.textSecondary,
                        ),
                        label: Text(s.botsShowExample),
                        onPressed: online && !_sending
                            ? () => unawaited(_loadExample(s, bot))
                            : null,
                      ),
                    ],
                  ),
                ),
              ),
            Container(
              padding: const EdgeInsets.fromLTRB(
                Space.x3_5,
                Space.x1,
                Space.x1_5,
                Space.x1,
              ),
              decoration: BoxDecoration(
                color: c.surface,
                borderRadius: BorderRadius.circular(Radii.xl),
                border: Border.all(color: c.cardBorder, width: 0.9),
                boxShadow: c.cardShadow,
              ),
              child: Row(
                children: [
                  Expanded(
                    child: TextField(
                      key: const Key('bot-chat-input'),
                      controller: _text,
                      enabled: online && !_sending,
                      minLines: 1,
                      maxLines: 4,
                      textInputAction: TextInputAction.send,
                      onSubmitted: (_) => unawaited(_send()),
                      decoration: InputDecoration(
                        hintText: selectedTask != null
                            ? s.botsWorkflowHint
                            : s.botsChatHint,
                        border: InputBorder.none,
                        isDense: true,
                      ),
                    ),
                  ),
                  IconButton(
                    key: const Key('bot-chat-mic'),
                    onPressed: online && !_sending
                        ? () => unawaited(_toggleVoice())
                        : null,
                    icon: NomiIcon(
                      NomiIconData.microphone,
                      size: IconSizes.md,
                      color: listening ? c.accent : c.textSecondary,
                    ),
                  ),
                  ValueListenableBuilder<TextEditingValue>(
                    valueListenable: _text,
                    builder: (_, val, _) {
                      final canSend =
                          online &&
                          !_sending &&
                          (val.text.trim().isNotEmpty || selectedTask != null);
                      return IconButton(
                        key: const Key('bot-chat-send'),
                        onPressed: canSend ? () => unawaited(_send()) : null,
                        style: IconButton.styleFrom(
                          backgroundColor: canSend ? c.accent : c.surfaceMuted,
                          foregroundColor: canSend
                              ? c.onAccent
                              : c.textTertiary,
                        ),
                        icon: NomiIcon(
                          selectedTask != null
                              ? NomiIconData.playerPlay
                              : NomiIconData.send,
                          size: IconSizes.sm,
                          color: canSend ? c.onAccent : c.textTertiary,
                        ),
                      );
                    },
                  ),
                ],
              ),
            ),
          ],
        ),
      ),
    );
  }
}

class _TimelineEntry {
  const _TimelineEntry({required this.time, this.run, this.turn});
  final int time;
  final BotRunSummary? run;
  final BotDialogueTurn? turn;
}
