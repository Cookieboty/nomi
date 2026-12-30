import 'dart:async';
import 'dart:convert';
import 'dart:typed_data';

import 'package:flutter/rendering.dart';
import 'package:flutter/scheduler.dart';
import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';

import '../core/client.dart';
import '../core/errors.dart';
import '../core/files.dart';
import '../core/models.dart';
import '../core/outbox.dart';
import '../core/session_stream.dart';
import '../core/store.dart';
import '../platform/live_activity.dart';
import '../platform/speech.dart';
import '../platform/transfer_picker.dart';
import 'chrome.dart';
import 'context_sheet.dart';
import 'diff_sheet.dart';
import 'folder_browser_sheet.dart';
import 'haptics.dart';
import 'icons.dart';
import 'markdown.dart';
import 'model_sheet.dart';
import 'question_card.dart';
import 'scope.dart';
import 'sessions_screen.dart' show sessionIcon;
import 'strings.dart';
import 'swarm_sheet.dart';
import 'theme.dart';
import 'transfer_scope.dart';
import 'widgets.dart';
import 'workspace_files_sheet.dart';

/// Offset (px from the newest message) within which the transcript follows new output.
const _followSlack = 40.0;
const _maxFileRefs = 8;
const _maxTextAttachments = 4;
const _maxTextAttachmentBytes = 64 * 1024;
final _atFileRefRe = RegExp(r'(?:^|\s)@([^\s\[\]@]+/[^\s\[\]@]+|[^\s\[\]@]+\.[A-Za-z0-9]{1,12})');

const _quickCommands = ['/compact', '/review', '/plan', '/status', '/diff'];

typedef ApprovalAnswerCallback = void Function(
  PendingApproval a,
  bool approve, {
  String? optionId,
  String? choice,
  String? feedback,
});

/// One session: reading-style transcript, the pinned approval card, and the capsule composer
/// with send / stop, image attachments, slash commands, and voice dictation.
class SessionScreen extends StatefulWidget {
  const SessionScreen({super.key, required this.summary, this.embedded = false});
  final SessionSummary summary;
  final bool embedded;
  @override
  State<SessionScreen> createState() => _SessionScreenState();
}

class _SessionScreenState extends State<SessionScreen> {
  SessionStream? _stream;
  NomiClient? _client;
  LiveActivityController? _liveActivity;
  SpeechInputController? _speech;
  final _scroll = ScrollController();
  final _text = TextEditingController();
  final List<PendingImageAttachment> _attachments = [];
  final List<String> _fileRefs = [];
  final List<SendTextAttachment> _textAttachments = [];
  OutboxQueue? _outbox;
  bool _showLatest = false;
  bool _jumpingToLatest = false;
  bool _answering = false;
  bool _sending = false;
  bool _loadingOlder = false;
  bool _showSlash = false;
  SessionChanges? _changes;
  SessionContext? _contextUsage;
  SessionModelState? _modelState;
  QuotaEntry? _backendQuota;
  MobileSwarmSessionState? _swarmState;
  bool _swarmMode = false;
  bool _swarmBusy = false;
  bool _transcribing = false;
  String? _atQuery;
  final List<String> _pendingPeerIds = [];
  String _lastStatus = '';
  String _speechBaseText = '';
  Object _shape = const Object();
  String? _lastId;
  String? _pendingBottom;
  final _anchor = _Anchor();
  String _lastComposerText = '';

  @override
  void initState() {
    super.initState();
    _lastStatus = widget.summary.status;
    _scroll.addListener(_onScroll);
    _text.addListener(_onTextChanged);
  }

  void _onTextChanged() {
    final rawText = _text.text;
    var nextSlash = _showSlash;
    if (rawText != _lastComposerText) {
      _lastComposerText = rawText;
      final trimmedLeft = rawText.trimLeft();
      nextSlash = trimmedLeft.startsWith('/') && !trimmedLeft.contains(' ') && !trimmedLeft.contains('\n');
    }
    final nextAt = widget.summary.id.startsWith('c:') ? _atQueryOf(_text) : null;
    if (nextSlash != _showSlash || nextAt != _atQuery) {
      setState(() {
        _showSlash = nextSlash;
        _atQuery = nextAt;
      });
    }
  }

  static String? _atQueryOf(TextEditingController ctrl) {
    final text = ctrl.text;
    final sel = ctrl.selection.baseOffset;
    final cursor = sel >= 0 && sel <= text.length ? sel : text.length;
    final left = text.substring(0, cursor);
    final at = left.lastIndexOf('@');
    if (at < 0) return null;
    if (at > 0 && !RegExp(r'\s').hasMatch(left[at - 1])) return null;
    final between = left.substring(at + 1);
    if (RegExp(r'\s').hasMatch(between)) return null;
    return between;
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final scope = AppScope.of(context);
    _liveActivity = scope.liveActivity;
    _liveActivity?.setActiveSession(widget.summary.id);
    if (_speech != scope.speech) {
      _speech?.changed.unlisten(_onSpeechChanged);
      _speech = scope.speech;
      _speech?.changed.listen(_onSpeechChanged);
    }
    final nextOutbox = TransferScope.maybeOf(context)?.outbox;
    if (_outbox != nextOutbox) {
      _outbox?.changed.unlisten(_onOutboxChanged);
      _outbox = nextOutbox;
      _outbox?.changed.listen(_onOutboxChanged);
    }
    if (_client != null) return;
    _client = scope.client;
    unawaited(
      _client!.openSession(widget.summary.id).then((s) {
        if (!mounted) {
          _client!.closeSession(s);
          return;
        }
        s.changed.listen(_onStream);
        setState(() {
          _stream = s;
          _lastStatus = s.summary?.status ?? widget.summary.status;
          _shape = _shapeOf(s);
          _lastId = s.messages.isEmpty ? null : s.messages.last.id;
        });
        unawaited(_refreshChanges());
        unawaited(_refreshContext());
        unawaited(_refreshModelAndQuota());
        unawaited(_refreshSwarmSession());
      }),
    );
  }

  @override
  void dispose() {
    if (_liveActivity?.activeSessionId == widget.summary.id) {
      _liveActivity?.setActiveSession(null);
    }
    _speech?.changed.unlisten(_onSpeechChanged);
    _outbox?.changed.unlisten(_onOutboxChanged);
    if (_speech?.listening == true) {
      unawaited(_speech!.stop());
    }
    final s = _stream;
    if (s != null) {
      s.changed.unlisten(_onStream);
      _client?.closeSession(s);
    }
    _scroll.dispose();
    _text.dispose();
    super.dispose();
  }

  void _onSpeechChanged() {
    if (mounted) setState(() {});
  }

  void _onOutboxChanged() {
    if (mounted) setState(() {});
  }

  /// What the list itself depends on. When only a message's text changes the list does not
  /// rebuild; that row repaints alone through its revision (principle 8).
  static Object _shapeOf(SessionStream s) {
    final last = s.messages.isEmpty ? null : s.messages.last;
    return Object.hash(
      s.messages.length,
      last?.id.isEmpty == true ? identityHashCode(last) : last?.id,
      last?.partial,
      s.messages.isEmpty ? null : s.messages.first.id,
      Object.hashAll(s.approvals.map((a) => '${a.id}:${a.canApprovePlan}:${a.canAllowSession}')),
      Object.hashAll(s.questions.map((q) => q.id)),
      s.summary?.status,
      s.summary?.backend,
      s.summary?.projectId,
      s.more,
      s.live,
      s.lastError,
    );
  }

  void _onStream() {
    final s = _stream;
    if (s == null || !mounted) return;
    final nextStatus = s.summary?.status ?? _lastStatus;
    if (_lastStatus == SessionStatus.running &&
        (nextStatus == SessionStatus.idle || nextStatus == SessionStatus.error)) {
      unawaited(_refreshChanges());
      unawaited(_refreshContext());
      unawaited(_refreshSwarmSession());
    }
    _lastStatus = nextStatus;

    final shape = _shapeOf(s);
    if (shape == _shape) return;
    final last = s.messages.isEmpty ? null : s.messages.last.id;
    if (last != _lastId && _away) {
      // A new newest row: when it lays out, shift the offset by its height so what the reader
      // is looking at stays put.
      _pendingBottom = last;
      WidgetsBinding.instance.addPostFrameCallback((_) => _pendingBottom = null);
    }
    _lastId = last;
    setState(() => _shape = shape);
  }

  bool get _away =>
      _scroll.hasClients && _scroll.position.maxScrollExtent > 0 && _scroll.position.pixels > _followSlack;

  void _syncShowLatest({bool forceHide = false}) {
    final away = forceHide ? false : _away;
    if (away == _showLatest) return;
    if (SchedulerBinding.instance.schedulerPhase == SchedulerPhase.persistentCallbacks) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (!mounted) return;
        final next = forceHide ? false : _away;
        if (next != _showLatest) setState(() => _showLatest = next);
      });
      return;
    }
    setState(() => _showLatest = away);
  }

  void _onScroll() {
    // The list is reversed: offset 0 is the newest message, so it follows new output only while
    // the reader is already at the bottom.
    _syncShowLatest();

    if (_scroll.hasClients &&
        _scroll.position.maxScrollExtent > 0 &&
        _scroll.position.pixels >= _scroll.position.maxScrollExtent - 160 &&
        _stream?.more == true &&
        !_loadingOlder &&
        _client?.phase == Phase.online) {
      unawaited(_loadOlder());
    }
  }

  Future<void> _loadOlder() async {
    final s = _stream;
    final c = _client;
    if (s == null || c == null || !s.more || _loadingOlder) return;
    setState(() => _loadingOlder = true);
    try {
      await c.loadOlderHistory(s);
    } on Object {
      // Older history stays loadable on manual tap.
    } finally {
      if (mounted) setState(() => _loadingOlder = false);
    }
  }

  Future<void> _refreshChanges() async {
    final c = _client;
    if (c == null || c.phase != Phase.online) return;
    try {
      final ch = await c.getSessionChanges(widget.summary.id);
      if (mounted) setState(() => _changes = ch);
    } on Object {
      // Optional capability on older hosts: keep silent.
    }
  }

  SessionContext _localContextEstimate(SessionStream? stream, SessionSummary summary) {
    final activeBackend = _activeBackendOf(summary);
    final model = _modelState?.model.isNotEmpty == true
        ? _modelState!.model
        : (summary.model.isNotEmpty ? summary.model : '');
    return SessionContext.estimateLocal(
      messages: stream?.messages ?? const [],
      model: model,
      backend: activeBackend,
    );
  }

  SessionContext _effectiveContext(SessionStream? stream, SessionSummary summary) {
    final live = _contextUsage;
    if (live != null && live.available) return live;
    return _localContextEstimate(stream, summary);
  }

  Future<void> _refreshContext() async {
    final c = _client;
    final stream = _stream;
    final summary = stream?.summary ?? widget.summary;
    if (c == null || c.phase != Phase.online) {
      if (mounted) {
        setState(() => _contextUsage = _localContextEstimate(stream, summary));
      }
      return;
    }
    try {
      final ctx = await c.getSessionContext(widget.summary.id);
      if (mounted) setState(() => _contextUsage = ctx);
    } on RpcError {
      if (mounted) {
        setState(() => _contextUsage = _localContextEstimate(stream, summary));
      }
    } on Object {
      // Keep previous or fallback estimate when transient transport error happens.
    }
  }

  void _openContextSheet(SessionStream? stream, SessionSummary summary) {
    final c = _client;
    if (c == null) return;
    final activeBackend = _activeBackendOf(summary);
    final model = _modelState?.model.isNotEmpty == true
        ? _modelState!.model
        : (summary.model.isNotEmpty ? summary.model : '');
    final online = c.phase == Phase.online;
    final running = summary.status == SessionStatus.running || summary.status == SessionStatus.waitingApproval;
    unawaited(
      showSessionContextSheet(
        context,
        sessionId: widget.summary.id,
        initial: _effectiveContext(stream, summary),
        messagesProvider: () => _stream?.messages ?? const [],
        model: model,
        backend: activeBackend,
        online: online,
        running: running,
        onLoaded: (fresh) {
          if (mounted) setState(() => _contextUsage = fresh);
        },
        onCompact: () => unawaited(_sendTextDirect('/compact')),
        onOpenQuota: (supportsSubscriptionQuota(activeBackend) && _modelState?.source != 'thirdParty' && online)
            ? () => unawaited(showQuotaSheet(context, client: c, focusBackend: activeBackend))
            : null,
      ),
    );
  }

  Future<void> _sendTextDirect(String text) async {
    final s = _stream;
    final trimmed = text.trim();
    if (s == null || trimmed.isEmpty || _sending) return;
    final str = S.of(context);
    setState(() => _sending = true);
    try {
      unawaited(NomiHaptics.light());
      await _client!.send(s, trimmed);
      unawaited(_refreshContext());
      if (_scroll.hasClients) _toLatest();
    } on Object catch (e) {
      _snack(str.sendError(e));
    } finally {
      if (mounted) setState(() => _sending = false);
    }
  }

  Future<void> _refreshModelAndQuota() async {
    final c = _client;
    if (c == null || c.phase != Phase.online) return;
    try {
      final cat = await c.getSessionModelCatalog(sessionId: widget.summary.id);
      if (!mounted) return;
      setState(() => _modelState = cat.state);
      if (supportsSubscriptionQuota(cat.state.backend) && cat.state.source != 'thirdParty') {
        final quotas = await c.listQuotas();
        if (!mounted) return;
        setState(() {
          _backendQuota = quotas.where((e) => e.id == cat.state.backend).firstOrNull;
        });
      } else if (_backendQuota != null) {
        setState(() => _backendQuota = null);
      }
    } on Object {
      // Optional on older hosts: keep silent.
    }
  }

  Future<void> _refreshSwarmSession() async {
    final c = _client;
    if (c == null || c.phase != Phase.online || !widget.summary.id.startsWith('c:')) return;
    try {
      final st = await c.getSwarmSession(widget.summary.id);
      if (!mounted) return;
      setState(() {
        _swarmState = st;
        if (st.swarm != null &&
            (st.swarm!.status == 'active' || st.swarm!.status == 'paused' || st.swarm!.status == 'merging')) {
          _swarmMode = true;
        }
      });
    } on Object {
      // Optional on older hosts without swarm RPC.
    }
  }

  Future<void> _toggleJoinable() async {
    final c = _client;
    if (c == null || _swarmBusy || c.phase != Phase.online || !widget.summary.id.startsWith('c:')) return;
    final nextVal = !(_swarmState?.joinable ?? widget.summary.joinable);
    String? rolePrompt;
    if (nextVal) {
      final raw = await showJoinableRolePromptDialog(
        context,
        initialValue: _swarmState?.joinableRolePrompt ?? '',
        confirmLabel: S.of(context).joinableEnableConfirm,
      );
      if (raw == null || !mounted) return;
      rolePrompt = raw.trim();
    }
    setState(() => _swarmBusy = true);
    try {
      await c.setSessionJoinable(widget.summary.id, nextVal, rolePrompt: rolePrompt);
      await _refreshSwarmSession();
      if (mounted) {
        final s = S.of(context);
        _snack(nextVal ? s.joinableEnabledNotice : s.joinableDisabledNotice);
      }
    } on Object catch (e) {
      if (!mounted) return;
      final s = S.of(context);
      _snack(e is RpcError && e.code == 'NOT_FOUND' ? s.desktopUpgradeRequired : '$e');
    } finally {
      if (mounted) setState(() => _swarmBusy = false);
    }
  }

  Future<void> _ackSwarmNote(MobileSwarmNotification note, {required bool wake}) async {
    final c = _client;
    if (c == null || _swarmBusy || c.phase != Phase.online) return;
    setState(() => _swarmBusy = true);
    try {
      await c.ackSwarmNotification(
        notificationId: note.id,
        status: 'acknowledged',
        wake: wake,
      );
      await _refreshSwarmSession();
    } on Object catch (e) {
      if (!mounted) return;
      final s = S.of(context);
      _snack(e is RpcError && e.code == 'NOT_FOUND' ? s.desktopUpgradeRequired : '$e');
    } finally {
      if (mounted) setState(() => _swarmBusy = false);
    }
  }

  List<SessionSummary> _atPeerCandidates() {
    final q = _atQuery;
    final c = _client;
    if (q == null || c == null || !widget.summary.id.startsWith('c:')) return const [];
    final tokens = q.trim().toLowerCase().split(RegExp(r'\s+')).where((e) => e.isNotEmpty).toList();
    final curProj = widget.summary.projectId;
    final items = c.sessions.where((x) {
      if (!x.id.startsWith('c:') || x.id == widget.summary.id) return false;
      if (tokens.isEmpty) return true;
      final hay = '${x.title} ${x.projectName} ${x.id}'.toLowerCase();
      return tokens.every((tok) => hay.contains(tok));
    }).toList();
    items.sort((a, b) {
      final aProj = curProj.isNotEmpty && a.projectId == curProj ? 0 : 1;
      final bProj = curProj.isNotEmpty && b.projectId == curProj ? 0 : 1;
      if (aProj != bProj) return aProj - bProj;
      final aJoin = a.joinable ? 0 : 1;
      final bJoin = b.joinable ? 0 : 1;
      if (aJoin != bJoin) return aJoin - bJoin;
      final aHasFolder = a.projectName.isNotEmpty ? 0 : 1;
      final bHasFolder = b.projectName.isNotEmpty ? 0 : 1;
      if (aHasFolder != bHasFolder) return aHasFolder - bHasFolder;
      return b.updatedAt.compareTo(a.updatedAt);
    });
    return items.take(10).toList();
  }

  void _pickAtPeer(SessionSummary peer) {
    final s = S.of(context);
    final text = _text.text;
    final sel = _text.selection.baseOffset;
    final cursor = sel >= 0 && sel <= text.length ? sel : text.length;
    final left = text.substring(0, cursor);
    final at = left.lastIndexOf('@');
    if (at < 0) return;
    final label = peer.title.isNotEmpty ? peer.title : s.untitled;
    final ins = '@[$label] ';
    final nextText = text.substring(0, at) + ins + text.substring(cursor);
    _text.value = TextEditingValue(
      text: nextText,
      selection: TextSelection.collapsed(offset: at + ins.length),
    );
    setState(() {
      _atQuery = null;
      _swarmMode = true;
      if (!_pendingPeerIds.contains(peer.id)) {
        _pendingPeerIds.add(peer.id);
      }
    });
  }

  /// Called during layout when the newest row's height changes. Away from the bottom, the
  /// offset absorbs the growth in the same frame, so the text being read does not drift.
  void _onBottomHeight(String id, double? old, double now) {
    if (!_scroll.hasClients || _jumpingToLatest) return;
    double delta;
    if (old == null) {
      if (_pendingBottom != id) return;
      _pendingBottom = null;
      delta = now;
    } else {
      delta = now - old;
    }
    final p = _scroll.position;
    if (delta == 0 || p.pixels <= _followSlack) return;
    _anchor.pending += delta;
    // Flags the position so the viewport re-checks its dimensions this frame; the physics
    // then applies [_anchor.pending] and the viewport lays out again before painting.
    p.correctBy(0);
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) _syncShowLatest();
    });
  }

  void _toLatest() {
    if (!_scroll.hasClients) {
      _syncShowLatest(forceHide: true);
      return;
    }
    if (_scroll.position.pixels <= _followSlack) {
      if (_scroll.position.pixels != 0) {
        _scroll.jumpTo(0);
      }
      _syncShowLatest(forceHide: true);
      return;
    }
    if (MediaQuery.disableAnimationsOf(context)) {
      _scroll.jumpTo(0);
      _syncShowLatest(forceHide: true);
    } else {
      _jumpingToLatest = true;
      _anchor.pending = 0;
      unawaited(
        _scroll.animateTo(0, duration: Motion.slow, curve: Motion.curve).whenComplete(() {
          _jumpingToLatest = false;
          if (mounted) _syncShowLatest();
        }),
      );
    }
  }

  static String _mimeForName(String name) {
    final lower = name.toLowerCase();
    if (lower.endsWith('.png')) return 'image/png';
    if (lower.endsWith('.webp')) return 'image/webp';
    if (lower.endsWith('.gif')) return 'image/gif';
    return 'image/jpeg';
  }

  Future<void> _pickImages() async {
    final str = S.of(context);
    final picker = TransferScope.maybeOf(context)?.picker ?? FilePickerTransferPicker();
    try {
      final picked = await picker.pick(photos: true);
      if (!mounted || picked.isEmpty) return;
      final added = <PendingImageAttachment>[];
      for (final f in picked) {
        if (f.size > fileMaxBytes) {
          _snack(str.transferTooLarge);
          continue;
        }
        final bytes = await f.read();
        if (!mounted) return;
        if (bytes.length > fileMaxBytes) {
          _snack(str.transferTooLarge);
          continue;
        }
        if (bytes.isEmpty) continue;
        added.add(PendingImageAttachment(name: f.name, mime: f.mime ?? _mimeForName(f.name), bytes: bytes));
      }
      if (added.isNotEmpty) {
        unawaited(NomiHaptics.selection());
        setState(() => _attachments.addAll(added));
      }
    } on Object catch (e) {
      if (mounted) _snack(str.sendError(e));
    }
  }

  Future<void> _toggleVoice() async {
    final sp = _speech;
    final str = S.of(context);
    if (sp == null) {
      _snack(str.voiceUnavailable);
      return;
    }
    if (_transcribing) return;
    if (sp.listening) {
      await sp.stop();
      return;
    }
    _speechBaseText = _text.text;
    final ok = await sp.start(
      locale: str.zh ? 'zh-CN' : 'en-US',
      onResult: (recognized, _) {
        if (!mounted) return;
        final trimmed = recognized.trim();
        final base = _speechBaseText;
        final combined = base.isEmpty ? trimmed : (trimmed.isEmpty ? base : '$base $trimmed');
        _text.value = TextEditingValue(
          text: combined,
          selection: TextSelection.collapsed(offset: combined.length),
        );
      },
      onAudio: (wav) => unawaited(_transcribeRecordedAudio(wav)),
    );
    if (!ok && mounted) {
      _snack(sp.lastError == 'PERMISSION_DENIED' ? str.voicePermissionDenied : str.voiceDesktopRequired);
    } else {
      unawaited(NomiHaptics.light());
    }
  }

  Future<void> _transcribeRecordedAudio(Uint8List wav) async {
    final str = S.of(context);
    final c = _client;
    if (c == null || c.phase != Phase.online) {
      _snack(str.voiceDesktopRequired);
      return;
    }
    setState(() => _transcribing = true);
    try {
      final recognized = await c.transcribeVoice(wav);
      if (!mounted) return;
      final trimmed = recognized.trim();
      if (trimmed.isNotEmpty) {
        final base = _speechBaseText;
        final combined = base.isEmpty ? trimmed : '$base $trimmed';
        _text.value = TextEditingValue(
          text: combined,
          selection: TextSelection.collapsed(offset: combined.length),
        );
      }
    } on RpcError catch (e) {
      if (!mounted) return;
      if (e.code == 'NOT_FOUND') {
        _snack(str.voiceDesktopRequired);
      } else {
        _snack(e.message.isNotEmpty ? e.message : str.sendError(e));
      }
    } on Object catch (e) {
      if (mounted) _snack(str.sendError(e));
    } finally {
      if (mounted) setState(() => _transcribing = false);
    }
  }

  void _pickCommand(String cmd) {
    unawaited(NomiHaptics.selection());
    final value = '$cmd ';
    _text.value = TextEditingValue(
      text: value,
      selection: TextSelection.collapsed(offset: value.length),
    );
    setState(() => _showSlash = false);
  }

  List<String> _mergeFileRefs(String text, List<String> explicit) {
    final out = <String>[];
    final seen = <String>{};
    void addRef(String raw) {
      final clean = raw.trim().replaceAll('\\', '/').replaceFirst(RegExp(r'^\./+'), '');
      if (clean.isEmpty || clean.contains('..') || clean.startsWith('/')) return;
      if (seen.add(clean) && out.length < _maxFileRefs) {
        out.add(clean);
      }
    }
    for (final r in explicit) {
      addRef(r);
    }
    for (final m in _atFileRefRe.allMatches(text)) {
      final token = m.group(1);
      if (token != null) addRef(token);
    }
    return out;
  }

  static String _textMimeForName(String name) {
    final lower = name.toLowerCase();
    if (lower.endsWith('.md') || lower.endsWith('.markdown')) return 'text/markdown';
    if (lower.endsWith('.json')) return 'application/json';
    return 'text/plain';
  }

  Future<void> _pickTextFiles() async {
    final str = S.of(context);
    final picker = TransferScope.maybeOf(context)?.picker ?? FilePickerTransferPicker();
    try {
      final picked = await picker.pick(photos: false);
      if (!mounted || picked.isEmpty) return;
      final added = <SendTextAttachment>[];
      for (final f in picked) {
        if (_textAttachments.length + added.length >= _maxTextAttachments) {
          _snack(str.attachmentLimitReached);
          break;
        }
        if (f.size > _maxTextAttachmentBytes) {
          _snack(str.attachmentTooLarge);
          continue;
        }
        final bytes = await f.read();
        if (!mounted) return;
        if (bytes.length > _maxTextAttachmentBytes) {
          _snack(str.attachmentTooLarge);
          continue;
        }
        if (bytes.isEmpty) continue;
        if (bytes.contains(0)) {
          _snack(str.attachmentBinaryUnsupported);
          continue;
        }
        String content;
        try {
          content = utf8.decode(bytes);
        } on FormatException {
          _snack(str.attachmentBinaryUnsupported);
          continue;
        }
        if (utf8.encode(content).length > _maxTextAttachmentBytes) {
          _snack(str.attachmentTooLarge);
          continue;
        }
        added.add(SendTextAttachment(name: f.name, mime: _textMimeForName(f.name), content: content));
      }
      if (added.isNotEmpty) {
        unawaited(NomiHaptics.selection());
        setState(() => _textAttachments.addAll(added));
      }
    } on Object catch (e) {
      if (mounted) _snack(str.sendError(e));
    }
  }

  Future<void> _queueOffline() async {
    final q = _outbox;
    if (q == null || _client?.phase == Phase.online) return;
    final text = _text.text.trim();
    final refs = _mergeFileRefs(text, _fileRefs);
    final docs = List<SendTextAttachment>.of(_textAttachments);
    if (text.isEmpty && refs.isEmpty && docs.isEmpty) return;
    final hostKey = _client?.conn == null ? '' : hostId(_client!.conn!);
    await q.enqueue(
      hostKey: hostKey,
      sessionId: widget.summary.id,
      text: text,
      fileRefs: refs,
      attachments: docs,
    );
    if (!mounted) return;
    unawaited(NomiHaptics.selection());
    setState(() {
      _fileRefs.clear();
      _textAttachments.clear();
      _showSlash = false;
      _atQuery = null;
    });
    _text.clear();
  }

  Future<void> _rewindAndRefresh({
    required String messageId,
    String editText = '',
    bool regenerate = false,
  }) async {
    final c = _client;
    final s = _stream;
    if (_sending || c == null || s == null) return;
    final str = S.of(context);
    setState(() => _sending = true);
    try {
      unawaited(NomiHaptics.medium());
      await c.rewindSession(
        sessionId: widget.summary.id,
        messageId: messageId,
        editText: editText,
        regenerate: regenerate,
      );
      await c.reloadSession(s);
      unawaited(_refreshContext());
      if (_scroll.hasClients) _toLatest();
    } on Object catch (e) {
      _snack(str.sendError(e));
    } finally {
      if (mounted) setState(() => _sending = false);
    }
  }

  Future<void> _showMessageActions(HistoryMessage m) async {
    final s = S.of(context);
    final c = context.colors;
    final t = context.type;
    final online = _client?.phase == Phase.online;
    final summary = _stream?.summary ?? widget.summary;
    final running = summary.status == SessionStatus.running || summary.status == SessionStatus.waitingApproval;
    final canCopy = m.text.trim().isNotEmpty;
    final canEdit = m.role == 'user' && m.id.isNotEmpty && online && !running;
    final canRegen = m.role == 'assistant' && m.id.isNotEmpty && online && !running;
    if (!canCopy && !canEdit && !canRegen) return;
    final chosen = await showModalBottomSheet<String>(
      context: context,
      backgroundColor: Colors.transparent,
      builder: (ctx) => Container(
        key: const Key('message-actions-sheet'),
        padding: const EdgeInsets.fromLTRB(Space.page, Space.x3, Space.page, Space.x5),
        decoration: BoxDecoration(
          color: c.surface,
          borderRadius: const BorderRadius.vertical(top: Radius.circular(Radii.lg)),
        ),
        child: SafeArea(
          top: false,
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              if (canCopy)
                ListTile(
                  key: const Key('msg-action-copy'),
                  leading: NomiIcon(NomiIconData.copy, color: c.text),
                  title: Text(s.copyMessage, style: t.body),
                  onTap: () => Navigator.of(ctx).pop('copy'),
                ),
              if (canEdit)
                ListTile(
                  key: const Key('msg-action-edit-resend'),
                  leading: NomiIcon(NomiIconData.pencil, color: c.accentText),
                  title: Text(s.editAndResend, style: t.body),
                  onTap: () => Navigator.of(ctx).pop('edit'),
                ),
              if (canRegen)
                ListTile(
                  key: const Key('msg-action-regenerate'),
                  leading: NomiIcon(NomiIconData.refresh, color: c.accentText),
                  title: Text(s.regenerateReply, style: t.body),
                  onTap: () => Navigator.of(ctx).pop('regenerate'),
                ),
            ],
          ),
        ),
      ),
    );
    if (!mounted || chosen == null) return;
    if (chosen == 'copy') {
      await Clipboard.setData(ClipboardData(text: m.text));
      if (mounted) _snack(s.copiedNotice);
      return;
    }
    if (chosen == 'regenerate') {
      await _rewindAndRefresh(messageId: m.id, regenerate: true);
      return;
    }
    if (chosen == 'edit') {
      final editCtrl = TextEditingController(text: m.text);
      String? edited;
      try {
        edited = await showDialog<String>(
          context: context,
          builder: (ctx) => AlertDialog(
            key: const Key('edit-resend-dialog'),
            title: Text(s.editAndResend),
            content: TextField(
              key: const Key('edit-resend-field'),
              controller: editCtrl,
              autofocus: true,
              minLines: 2,
              maxLines: 8,
            ),
            actions: [
              TextButton(
                onPressed: () => Navigator.of(ctx).pop(),
                child: Text(s.cancel),
              ),
              FilledButton(
                key: const Key('edit-resend-confirm'),
                onPressed: () => Navigator.of(ctx).pop(editCtrl.text.trim()),
                child: Text(s.editAndResend),
              ),
            ],
          ),
        );
      } finally {
        editCtrl.dispose();
      }
      if (mounted && edited != null && edited.isNotEmpty) {
        await _rewindAndRefresh(messageId: m.id, editText: edited);
      }
    }
  }

  Future<void> _send() async {
    final s = _stream;
    final text = _text.text.trim();
    final images = List<PendingImageAttachment>.from(_attachments);
    final explicitRefs = List<String>.from(_fileRefs);
    final refs = _mergeFileRefs(text, explicitRefs);
    final docs = List<SendTextAttachment>.from(_textAttachments);
    final linkedPeers = List<String>.from(_pendingPeerIds);
    final useSwarm = _swarmMode && widget.summary.id.startsWith('c:');
    if (s == null || (text.isEmpty && images.isEmpty && refs.isEmpty && docs.isEmpty) || _sending) return;
    final str = S.of(context);
    if (_speech?.listening == true) {
      await _speech!.stop();
    }
    setState(() {
      _sending = true;
      _attachments.clear();
      _fileRefs.clear();
      _textAttachments.clear();
      _pendingPeerIds.clear();
      _atQuery = null;
      _showSlash = false;
    });
    _text.clear();
    try {
      unawaited(NomiHaptics.light());
      await _client!.send(
        s,
        text,
        images: images,
        fileRefs: refs,
        textAttachments: docs,
        swarm: useSwarm,
        linkedPeerIds: linkedPeers,
      );
      if (useSwarm) unawaited(_refreshSwarmSession());
      if (_scroll.hasClients) _toLatest();
    } on Object catch (e) {
      if (_text.text.isEmpty) _text.text = text;
      if (_attachments.isEmpty && images.isNotEmpty) _attachments.addAll(images);
      if (_fileRefs.isEmpty && explicitRefs.isNotEmpty) _fileRefs.addAll(explicitRefs);
      if (_textAttachments.isEmpty && docs.isNotEmpty) _textAttachments.addAll(docs);
      if (_pendingPeerIds.isEmpty && linkedPeers.isNotEmpty) _pendingPeerIds.addAll(linkedPeers);
      _snack(str.sendError(e));
    } finally {
      if (mounted) setState(() => _sending = false);
    }
  }

  Future<void> _stop() async {
    final s = _stream;
    if (s == null) return;
    final str = S.of(context);
    try {
      unawaited(NomiHaptics.medium());
      await _client!.cancel(s);
    } on Object {
      _snack(str.stopFailed);
    }
  }

  Future<void> _answer(
    PendingApproval a,
    bool approve, {
    String? optionId,
    String? choice,
    String? feedback,
  }) async {
    final s = _stream;
    if (s == null || _answering) return;
    final str = S.of(context);
    setState(() => _answering = true);
    try {
      unawaited(NomiHaptics.medium());
      if (a.id == 'pending-plan' &&
          (optionId == 'new-native' || optionId == 'rollback-switch' || optionId == 'abandon')) {
        await _client!.resolveSessionRecovery(widget.summary.id, optionId!);
      } else {
        await _client!.answer(s, a, approve: approve, optionId: optionId, choice: choice, feedback: feedback);
      }
      unawaited(_refreshChanges());
    } on RpcError {
      _snack(str.answerFailed);
    } on Object {
      _snack(str.answerFailed);
    } finally {
      if (mounted) setState(() => _answering = false);
    }
  }

  Future<void> _answerQuestion(
    PendingQuestion q, {
    required String action,
    required List<QuestionAnswerPick> answers,
    String? details,
  }) async {
    final s = _stream;
    if (s == null || _answering) return;
    final str = S.of(context);
    setState(() => _answering = true);
    try {
      unawaited(NomiHaptics.medium());
      await _client!.answerQuestion(s, q, action: action, answers: answers, details: details);
      unawaited(_refreshChanges());
    } on Object catch (e) {
      _snack(e is RpcError && e.message.isNotEmpty ? e.message : str.questionFailed);
    } finally {
      if (mounted) setState(() => _answering = false);
    }
  }

  void _snack(String msg) {
    if (!mounted) return;
    ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(msg)));
  }

  String _activeBackendOf(SessionSummary summary) {
    if (_modelState?.backend.isNotEmpty == true) return _modelState!.backend;
    if (summary.backend.isNotEmpty) return summary.backend;
    return widget.summary.backend;
  }

  Widget _buildQuotaHeaderPill(BuildContext context, String activeBackend) {
    final s = S.of(context);
    final c = context.colors;
    final t = context.type;
    final minRem = _backendQuota?.minRemainingPercent;
    final tight = _backendQuota?.tightestWindow;
    final quotaColor = (tight?.isDanger ?? false)
        ? c.danger
        : ((tight?.isWarning ?? false) ? const Color(0xFFD97706) : c.accentText);
    return Pressable(
      onTap: () => unawaited(
        showQuotaSheet(
          context,
          client: _client!,
          focusBackend: activeBackend,
        ),
      ),
      borderRadius: BorderRadius.circular(Radii.pill),
      child: Container(
        key: const Key('session-quota-pill'),
        height: 26,
        alignment: Alignment.center,
        padding: const EdgeInsets.symmetric(horizontal: Space.x2),
        decoration: BoxDecoration(
          color: c.surface,
          borderRadius: BorderRadius.circular(Radii.pill),
          border: Border.all(color: c.cardBorder, width: 0.75),
        ),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            Container(
              width: 6,
              height: 6,
              decoration: BoxDecoration(
                color: minRem != null ? quotaColor : c.textTertiary,
                shape: BoxShape.circle,
              ),
            ),
            const SizedBox(width: 4),
            Text(
              minRem != null ? s.quotaRemaining(minRem) : s.quotaRefresh,
              style: t.caption.copyWith(
                fontSize: 11.5,
                color: minRem != null ? quotaColor : c.textSecondary,
                fontWeight: FontWeight.w600,
              ),
            ),
          ],
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final t = context.type;
    final stream = _stream;
    final summary = stream?.summary ?? widget.summary;
    final activeBackend = _activeBackendOf(summary);
    final showDiffChip =
        _changes != null && _changes!.available && (_changes!.files.isNotEmpty || _changes!.branch.isNotEmpty);
    return WarmBackground(
      child: Scaffold(
        backgroundColor: Colors.transparent,
        appBar: AppBar(
          automaticallyImplyLeading: false,
          toolbarHeight: 56,
          leadingWidth: widget.embedded ? 0 : 48,
          titleSpacing: widget.embedded ? Space.page : 0,
          leading: widget.embedded
              ? null
              : IconButton(
                  key: const Key('page-back'),
                  tooltip: s.back,
                  icon: NomiIcon(NomiIconData.arrowLeft, size: IconSizes.lg, color: context.colors.text),
                  onPressed: () => Navigator.of(context).maybePop(),
                ),
          title: Row(
            children: [
              AgentIcon(
                backend: summary.backend.isNotEmpty ? summary.backend : widget.summary.backend,
                fallback: sessionIcon(widget.summary),
                size: 32,
              ),
              const SizedBox(width: Space.x2_5),
              Expanded(
                child: Column(
                  mainAxisSize: MainAxisSize.min,
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      summary.title.isEmpty ? s.untitled : summary.title,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: t.headline,
                    ),
                    const SizedBox(height: 1),
                    const StatusLine(),
                  ],
                ),
              ),
            ],
          ),
          actions: [
            if (_client != null)
              Padding(
                padding: const EdgeInsets.only(right: Space.page),
                child: SignalBuilder(
                  signal: _client!.changed,
                  builder: (context) {
                    final showQuotaPill = supportsSubscriptionQuota(activeBackend) &&
                        _modelState?.source != 'thirdParty' &&
                        _client!.phase == Phase.online;
                    if (!showQuotaPill && !showDiffChip) return const SizedBox.shrink();
                    return Row(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        if (_client!.phase == Phase.online) ...[
                          Pressable(
                            onTap: () => unawaited(
                              showWorkspaceFilesSheet(
                                context,
                                sessionId: widget.summary.id,
                                projectId: summary.projectId,
                                onQuoteFile: (rel) {
                                  final clean = rel.trim().replaceAll('\\', '/').replaceFirst(RegExp(r'^\./+'), '');
                                  if (clean.isEmpty || clean.contains('..') || clean.startsWith('/')) return;
                                  setState(() {
                                    if (!_fileRefs.contains(clean) && _fileRefs.length < _maxFileRefs) {
                                      _fileRefs.add(clean);
                                    }
                                  });
                                },
                              ),
                            ),
                            borderRadius: BorderRadius.circular(Radii.pill),
                            child: Container(
                              key: const Key('session-files-chip'),
                              width: 26,
                              height: 26,
                              alignment: Alignment.center,
                              decoration: BoxDecoration(
                                color: context.colors.surface,
                                borderRadius: BorderRadius.circular(Radii.pill),
                                border: Border.all(color: context.colors.cardBorder, width: 0.75),
                              ),
                              child: NomiIcon(NomiIconData.folder, size: 13, color: context.colors.textSecondary),
                            ),
                          ),
                          const SizedBox(width: Space.x1_5),
                        ],
                        if (showQuotaPill) _buildQuotaHeaderPill(context, activeBackend),
                        if (showQuotaPill && showDiffChip) const SizedBox(width: Space.x1_5),
                        if (showDiffChip)
                          Pressable(
                            onTap: () => unawaited(
                              showSessionDiffSheet(context, sessionId: widget.summary.id, initial: _changes),
                            ),
                            borderRadius: BorderRadius.circular(Radii.pill),
                            child: Container(
                              key: const Key('session-diff-chip'),
                              height: 26,
                              alignment: Alignment.center,
                              padding: const EdgeInsets.symmetric(horizontal: Space.x2),
                              decoration: BoxDecoration(
                                color: context.colors.surface,
                                borderRadius: BorderRadius.circular(Radii.pill),
                                border: Border.all(
                                  color: _changes!.files.isNotEmpty
                                      ? context.colors.accent.withValues(alpha: 0.4)
                                      : context.colors.cardBorder,
                                  width: 0.75,
                                ),
                              ),
                              child: Row(
                                mainAxisSize: MainAxisSize.min,
                                children: [
                                  NomiIcon(
                                    NomiIconData.gitBranch,
                                    size: IconSizes.xs,
                                    color: _changes!.files.isNotEmpty
                                        ? context.colors.accentText
                                        : context.colors.textSecondary,
                                  ),
                                  const SizedBox(width: 4),
                                  Text(
                                    _changes!.files.isNotEmpty ? '${_changes!.files.length}' : s.diffChipLabel,
                                    style: t.caption.copyWith(
                                      fontSize: 11.5,
                                      color: _changes!.files.isNotEmpty ? context.colors.accentText : context.colors.text,
                                      fontWeight: FontWeight.w600,
                                    ),
                                  ),
                                ],
                              ),
                            ),
                          ),
                      ],
                    );
                  },
                ),
              ),
          ],
          bottom: PreferredSize(
            preferredSize: const Size.fromHeight(Sizes.hairline),
            child: Divider(height: Sizes.hairline, thickness: Sizes.hairline, color: context.colors.separator),
          ),
        ),
          body: SafeArea(
          top: false,
          child: Column(
            children: [
              if (_swarmState?.swarm != null)
                SwarmMobileOverviewBar(
                  swarm: _swarmState!.swarm!,
                  onTap: () => unawaited(
                    showSwarmDetailSheet(
                      context,
                      client: _client!,
                      initialState: _swarmState!,
                      onStateUpdated: (fresh) {
                        if (mounted) setState(() => _swarmState = fresh);
                      },
                      onOpenSession: (sid) {
                        final match = _client!.sessions.where((x) => x.id == sid).firstOrNull ??
                            SessionSummary(id: sid, kind: sid.startsWith('t:') ? 'agentTab' : 'conversation');
                        Navigator.of(context).push(MaterialPageRoute<void>(builder: (_) => SessionScreen(summary: match)));
                      },
                    ),
                  ),
                ),
              if (_swarmState != null && _swarmState!.notifications.isNotEmpty)
                SwarmMobileInboxBanner(
                  notifications: _swarmState!.notifications,
                  busy: _swarmBusy,
                  onWake: (n) => unawaited(_ackSwarmNote(n, wake: true)),
                  onDismiss: (n) => unawaited(_ackSwarmNote(n, wake: false)),
                ),
              if (stream?.lastError case final err? when err.isNotEmpty)
                Padding(
                  padding: const EdgeInsets.fromLTRB(Space.page, Space.x2, Space.page, 0),
                  child: Notice(key: const Key('session-error'), text: s.error(err), danger: true),
                ),
              Expanded(
                child: Stack(
                  children: [
                    if (stream == null)
                      const _TranscriptSkeleton()
                    else if (stream.messages.isEmpty)
                      SignalBuilder(
                        signal: _client!.changed,
                        builder: (context) => _client!.phase == Phase.offline && !stream.live
                            ? EmptyState(icon: NomiIconData.cloudOff, title: s.noCache, body: s.noCacheBody)
                            : EmptyState(
                                icon: NomiIconData.messageCircle,
                                title: s.emptySession,
                                body: s.emptySessionBody,
                              ),
                      )
                    else
                      NotificationListener<ScrollMetricsNotification>(
                        onNotification: (notification) {
                          if (notification.depth == 0) {
                            _syncShowLatest();
                          }
                          return false;
                        },
                        child: _Transcript(
                          stream: stream,
                          controller: _scroll,
                          physics: _AnchorPhysics(_anchor),
                          onBottomHeight: _onBottomHeight,
                          typing: _showTyping(stream, summary) && !_away,
                          loadingOlder: _loadingOlder,
                          onLoadOlder: _loadOlder,
                          onMessageLongPress: (m) => unawaited(_showMessageActions(m)),
                        ),
                      ),
                    Positioned(
                      bottom: Space.x3,
                      left: 0,
                      right: 0,
                      child: Center(
                        child: IgnorePointer(
                          ignoring: !_showLatest,
                          child: AnimatedOpacity(
                            duration: MediaQuery.disableAnimationsOf(context) ? Duration.zero : Motion.normal,
                            opacity: _showLatest ? 1 : 0,
                            child: AnimatedScale(
                              duration: MediaQuery.disableAnimationsOf(context) ? Duration.zero : Motion.normal,
                              curve: Motion.curve,
                              scale: _showLatest ? 1 : 0.9,
                              child: _showLatest ? _BackToLatest(onTap: _toLatest) : const SizedBox.shrink(),
                            ),
                          ),
                        ),
                      ),
                    ),
                  ],
                ),
              ),
              if (stream != null && stream.approvals.isNotEmpty)
                SignalBuilder(
                  signal: _client!.changed,
                  builder: (context) => ApprovalCard(
                    approval: stream.approvals.first,
                    more: stream.approvals.length - 1,
                    busy: _answering || _client!.phase != Phase.online,
                    offline: _client!.phase != Phase.online,
                    onAnswer: _answer,
                  ),
                ),
              if (stream != null && stream.questions.isNotEmpty)
                SignalBuilder(
                  signal: _client!.changed,
                  builder: (context) => QuestionCard(
                    question: stream.questions.first,
                    busy: _answering || _client!.phase != Phase.online,
                    offline: _client!.phase != Phase.online,
                    onSubmit: _answerQuestion,
                  ),
                ),
              SignalBuilder(
                signal: _client!.changed,
                builder: (context) {
                  final online = _client!.phase == Phase.online;
                  final activeBackend = _activeBackendOf(summary);
                  final modelDisplay = (_modelState?.displayModel.isNotEmpty == true)
                      ? _modelState!.displayModel
                      : (summary.modelLabel.isNotEmpty
                          ? summary.modelLabel
                          : (summary.model.isNotEmpty ? summary.model : ''));
                  final effortVal = (_modelState?.effort.isNotEmpty == true)
                      ? _modelState!.effort
                      : summary.effort;
                  final projectLabel = summary.projectName;
                  final hostKey = _client!.conn == null ? '' : hostId(_client!.conn!);
                  final outboxItems = _outbox?.forSession(widget.summary.id, hostKey: hostKey) ?? const [];
                  return DecoratedBox(
                    decoration: BoxDecoration(
                      color: context.colors.bg,
                      border: Border(
                        top: BorderSide(color: context.colors.separator, width: Sizes.hairline),
                      ),
                    ),
                    child: Composer(
                      controller: _text,
                      online: online,
                      running: summary.status == SessionStatus.running || summary.status == SessionStatus.waitingApproval,
                      sending: _sending,
                      onSend: _send,
                      onStop: _stop,
                      onQueueOffline: _outbox != null ? () => unawaited(_queueOffline()) : null,
                      outboxItems: outboxItems,
                      onRemoveOutboxItem: (id) {
                        final q = _outbox;
                        if (q != null) unawaited(q.remove(id));
                      },
                      attachments: _attachments,
                      onPickImages: _pickImages,
                      onRemoveAttachment: (i) => setState(() => _attachments.removeAt(i)),
                      fileRefs: _fileRefs,
                      onRemoveFileRef: (i) => setState(() => _fileRefs.removeAt(i)),
                      textAttachments: _textAttachments,
                      onPickTextFiles: _pickTextFiles,
                      onRemoveTextAttachment: (i) => setState(() => _textAttachments.removeAt(i)),
                      showSlash: _showSlash,
                      onToggleSlash: () => setState(() => _showSlash = !_showSlash),
                      onPickCommand: _pickCommand,
                      atPeers: _atPeerCandidates(),
                      onPickAtPeer: _pickAtPeer,
                      listening: _speech?.listening == true,
                      transcribing: _transcribing,
                      onToggleVoice: _toggleVoice,
                      backend: activeBackend,
                      modelDisplay: modelDisplay,
                      effort: effortVal,
                      projectLabel: projectLabel,
                      hasProject: summary.projectId.isNotEmpty,
                      isMainNomiChat: widget.summary.id.startsWith('c:'),
                      swarmMode: _swarmMode,
                      joinable: _swarmState?.joinable ?? summary.joinable,
                      contextUsage: _effectiveContext(stream, summary),
                      onTapContext: () => _openContextSheet(stream, summary),
                      onToggleSwarmMode: online ? () => setState(() => _swarmMode = !_swarmMode) : null,
                      onToggleJoinable: online && !_swarmBusy ? () => unawaited(_toggleJoinable()) : null,
                      onTapModel: () {
                        if (!online) {
                          _snack(s.runtimeOnlineRequired);
                          return;
                        }
                        unawaited(
                          showModelSheet(
                            context,
                            client: _client!,
                            sessionId: widget.summary.id,
                            initialState: _modelState,
                            summary: summary,
                            stream: stream,
                            onChanged: (st) {
                              if (mounted) setState(() => _modelState = st);
                              unawaited(_refreshModelAndQuota());
                              unawaited(_refreshContext());
                            },
                            onProjectChanged: () {
                              if (mounted) setState(() {});
                              unawaited(_refreshChanges());
                              unawaited(_refreshContext());
                              unawaited(_refreshModelAndQuota());
                            },
                            onCreatedSession: (created) {
                              if (!mounted) return;
                              unawaited(
                                Navigator.of(context).pushReplacement(
                                  MaterialPageRoute<void>(
                                    builder: (_) => SessionScreen(summary: created),
                                  ),
                                ),
                              );
                            },
                          ),
                        );
                      },
                      onTapFolder: () async {
                        if (!online) {
                          _snack(s.runtimeOnlineRequired);
                          return;
                        }
                        final outcome = await showFolderBrowserSheet(
                          context,
                          client: _client!,
                          sessionId: widget.summary.id,
                          currentProjectId: summary.projectId,
                          allowClear: activeBackend == 'api',
                          onSessionUpdated: (sum) {
                            if (stream != null) {
                              stream.summary = sum;
                              stream.changed.notify();
                            }
                          },
                          onCreateSessionWithProject: (proj) async {
                            final created = await _client!.createSession(
                              backend: activeBackend.isNotEmpty ? activeBackend : 'api',
                              projectId: proj.id,
                            );
                            if (!context.mounted) return;
                            await Navigator.of(context).pushReplacement(
                              MaterialPageRoute<void>(
                                builder: (_) => SessionScreen(summary: created),
                              ),
                            );
                          },
                        );
                        if (!mounted || outcome == null) return;
                        if (outcome.updatedSession != null) {
                          setState(() {});
                          unawaited(_refreshChanges());
                          unawaited(_refreshContext());
                          unawaited(_refreshModelAndQuota());
                          _snack(s.folderSwitchedNotice);
                        }
                      },
                    ),
                  );
                },
              ),
            ],
          ),
        ),
      ),
    );
  }

  /// Breathing dots after a send / while a run has started, before the first streamed token.
  bool _showTyping(SessionStream stream, SessionSummary summary) {
    final running = summary.status == SessionStatus.running || summary.status == SessionStatus.waitingApproval;
    if (!_sending && !running) return false;
    final msgs = stream.messages;
    if (msgs.isEmpty) return true;
    final last = msgs.last;
    if (last.role == 'assistant' && last.partial) return false;
    // Only the gap after a user message (or the local echo), before the first assistant token.
    return last.role == 'user' || last.pending;
  }
}

class _BackToLatest extends StatelessWidget {
  const _BackToLatest({required this.onTap});
  final VoidCallback onTap;
  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    final t = context.type;
    return Material(
      key: const Key('back-to-latest'),
      color: c.surface,
      elevation: 0,
      shape: StadiumBorder(
        side: BorderSide(color: c.border, width: Sizes.hairline * 2),
      ),
      shadowColor: c.shadow,
      child: InkWell(
        customBorder: const StadiumBorder(),
        onTap: onTap,
        child: Container(
          decoration: BoxDecoration(
            borderRadius: BorderRadius.circular(Radii.pill),
            boxShadow: [BoxShadow(color: c.shadow, blurRadius: 16, spreadRadius: -3, offset: const Offset(0, 4))],
          ),
          padding: const EdgeInsets.symmetric(horizontal: Space.x4, vertical: Space.x2),
          child: Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              NomiIcon(NomiIconData.arrowDown, size: IconSizes.sm, color: c.text),
              const SizedBox(width: Space.x1_5),
              Text(
                S.of(context).backToLatest,
                style: t.footnote.copyWith(color: c.text, fontWeight: FontWeight.w600),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

class _TranscriptSkeleton extends StatelessWidget {
  const _TranscriptSkeleton();
  @override
  Widget build(BuildContext context) => Skeleton(
    child: ListView(
      key: const Key('transcript-skeleton'),
      reverse: true,
      physics: const NeverScrollableScrollPhysics(),
      padding: const EdgeInsets.all(Space.page),
      children: const [
        Bone(height: 12, width: 260),
        SizedBox(height: Space.x2),
        Bone(height: 12),
        SizedBox(height: Space.x2),
        Bone(height: 12),
        SizedBox(height: Space.x6),
        Align(
          alignment: Alignment.centerRight,
          child: Bone(width: 180, height: 40, radius: Radii.lg),
        ),
        SizedBox(height: Space.x6),
        Bone(height: 12, width: 200),
        SizedBox(height: Space.x2),
        Bone(height: 12),
      ],
    ),
  );
}

class _Transcript extends StatelessWidget {
  const _Transcript({
    required this.stream,
    required this.controller,
    required this.physics,
    required this.onBottomHeight,
    this.typing = false,
    this.loadingOlder = false,
    this.onLoadOlder,
    this.onMessageLongPress,
  });
  final SessionStream stream;
  final ScrollController controller;
  final ScrollPhysics physics;
  final void Function(String id, double? old, double now) onBottomHeight;
  final bool typing;
  final bool loadingOlder;
  final VoidCallback? onLoadOlder;
  final void Function(HistoryMessage)? onMessageLongPress;

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final c = context.colors;
    final t = context.type;
    final msgs = stream.messages;
    final extra = stream.more ? 1 : 0;
    final lead = typing ? 1 : 0;
    final indexOf = <String, int>{
      for (var i = 0; i < msgs.length; i++)
        if (msgs[i].id.isNotEmpty) msgs[i].id: msgs.length - 1 - i + lead,
    };
    if (typing) indexOf['typing'] = 0;
    return SelectionArea(
      child: ListView.builder(
        key: const Key('transcript'),
        controller: controller,
        physics: physics,
        reverse: true,
        padding: const EdgeInsets.fromLTRB(Space.page, Space.x3, Space.page, Space.x4),
        itemCount: msgs.length + extra + lead,
        findChildIndexCallback: (key) {
          final v = key is ValueKey<String> ? key.value : null;
          return v == null ? null : indexOf[v];
        },
        itemBuilder: (context, i) {
          if (typing && i == 0) {
            return const Padding(
              padding: EdgeInsets.only(top: Space.x3, bottom: Space.x2),
              child: Align(alignment: Alignment.centerLeft, child: TypingDots()),
            );
          }
          final iMsg = i - lead;
          if (iMsg == msgs.length) {
            return Padding(
              padding: const EdgeInsets.symmetric(vertical: Space.x4),
              child: Center(
                child: Pressable(
                  onTap: loadingOlder ? () {} : (onLoadOlder ?? () {}),
                  borderRadius: BorderRadius.circular(Radii.pill),
                  child: Container(
                    key: const Key('load-older-history'),
                    padding: const EdgeInsets.symmetric(horizontal: Space.x3_5, vertical: Space.x1_5),
                    decoration: BoxDecoration(
                      color: c.surfaceMuted,
                      borderRadius: BorderRadius.circular(Radii.pill),
                      border: Border.all(color: c.cardBorder, width: 0.75),
                    ),
                    child: Row(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        NomiIcon(NomiIconData.history, size: IconSizes.xs, color: c.textSecondary),
                        const SizedBox(width: Space.x1_5),
                        Text(
                          loadingOlder ? s.loadingOlder : s.loadOlder,
                          style: t.caption.copyWith(color: c.textSecondary, fontWeight: FontWeight.w600),
                        ),
                      ],
                    ),
                  ),
                ),
              ),
            );
          }
          final at = msgs.length - 1 - iMsg;
          final m = msgs[at];
          final prev = at > 0 ? msgs[at - 1] : null;
          final id = m.id.isEmpty ? 'i$at' : m.id;
          return KeyedSubtree(
            key: ValueKey(id),
            child: _MeasureHeight(
              onHeight: iMsg == 0 ? (old, now) => onBottomHeight(m.id, old, now) : null,
              child: RepaintBoundary(
                child: Padding(
                  padding: EdgeInsets.only(top: _gapBefore(prev, m)),
                  child: MessageTile(
                    key: ValueKey('m:$id'),
                    stream: stream,
                    message: m,
                    onLongPress: onMessageLongPress == null ? null : () => onMessageLongPress!(m),
                  ),
                ),
              ),
            ),
          );
        },
      ),
    );
  }

  static double _gapBefore(HistoryMessage? prev, HistoryMessage m) {
    if (prev == null) return 0;
    bool quiet(String r) => r != 'user' && r != 'assistant';
    if (quiet(prev.role) && quiet(m.role)) return Space.x1;
    if (prev.role == m.role) return Space.x2_5;
    return Space.x4;
  }
}

/// Growth of the newest row that the offset still has to absorb.
class _Anchor {
  double pending = 0;
}

/// Keeps the reader's place: when the newest row grew while they are scrolled up, the new
/// offset is the old one plus that growth (applied during layout, so nothing jumps).
class _AnchorPhysics extends ScrollPhysics {
  const _AnchorPhysics(this.anchor, {super.parent});
  final _Anchor anchor;

  @override
  _AnchorPhysics applyTo(ScrollPhysics? ancestor) => _AnchorPhysics(anchor, parent: buildParent(ancestor));

  @override
  double adjustPositionForNewDimensions({
    required ScrollMetrics oldPosition,
    required ScrollMetrics newPosition,
    required bool isScrolling,
    required double velocity,
  }) {
    final d = anchor.pending;
    if (d != 0) {
      anchor.pending = 0;
      return (newPosition.pixels + d).clamp(newPosition.minScrollExtent, newPosition.maxScrollExtent);
    }
    return super.adjustPositionForNewDimensions(
      oldPosition: oldPosition,
      newPosition: newPosition,
      isScrolling: isScrolling,
      velocity: velocity,
    );
  }
}

/// Reports its child's height after every layout (used on the newest row only).
class _MeasureHeight extends SingleChildRenderObjectWidget {
  const _MeasureHeight({required this.onHeight, super.child});
  final void Function(double? old, double now)? onHeight;
  @override
  RenderObject createRenderObject(BuildContext context) => _RenderMeasure(onHeight);
  @override
  void updateRenderObject(BuildContext context, _RenderMeasure r) => r.onHeight = onHeight;
}

class _RenderMeasure extends RenderProxyBox {
  _RenderMeasure(this.onHeight);
  void Function(double? old, double now)? onHeight;
  double? _last;
  @override
  void performLayout() {
    super.performLayout();
    final h = size.height;
    if (_last == h) return;
    final old = _last;
    _last = h;
    onHeight?.call(old, h);
  }
}

/// A transcript row that repaints on its own when its message's revision changes.
class MessageTile extends StatefulWidget {
  const MessageTile({super.key, required this.stream, required this.message, this.onLongPress});
  final SessionStream stream;
  final HistoryMessage message;
  final VoidCallback? onLongPress;
  @override
  State<MessageTile> createState() => _MessageTileState();
}

class _MessageTileState extends State<MessageTile> {
  late HistoryMessage _m = widget.message;
  int _rev = 0;

  @override
  void initState() {
    super.initState();
    _rev = widget.stream.messageRevision[_m.id] ?? 0;
    widget.stream.changed.listen(_on);
  }

  @override
  void didUpdateWidget(MessageTile old) {
    super.didUpdateWidget(old);
    _m = widget.message;
    _rev = widget.stream.messageRevision[_m.id] ?? 0;
    if (old.stream != widget.stream) {
      old.stream.changed.unlisten(_on);
      widget.stream.changed.listen(_on);
    }
  }

  @override
  void dispose() {
    widget.stream.changed.unlisten(_on);
    super.dispose();
  }

  void _on() {
    if (_m.id.isEmpty || !mounted) return;
    final rev = widget.stream.messageRevision[_m.id] ?? 0;
    if (rev == _rev) return;
    final msgs = widget.stream.messages;
    for (var i = msgs.length - 1; i >= 0; i--) {
      if (msgs[i].id == _m.id) {
        setState(() {
          _m = msgs[i];
          _rev = rev;
        });
        return;
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final c = context.colors;
    final t = context.type;
    final m = _m;
    final imgs = (m.imageItems.isEmpty && m.images > 0) ? s.images(m.images) : '';
    switch (m.role) {
      case 'user':
        final textPart = [if (m.text.isNotEmpty) m.text, if (imgs.isNotEmpty) imgs].join('\n');
        return GestureDetector(
          behavior: HitTestBehavior.opaque,
          onLongPress: (!m.partial && !m.pending) ? widget.onLongPress : null,
          child: Align(
            alignment: Alignment.centerRight,
            child: ConstrainedBox(
              constraints: BoxConstraints(maxWidth: MediaQuery.sizeOf(context).width * 0.82),
              child: AnimatedOpacity(
                duration: Motion.normal,
                opacity: m.pending ? 0.6 : 1,
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.end,
                  children: [
                    if (m.imageItems.isNotEmpty) ...[
                      _MessageImagesStrip(images: m.imageItems),
                      if (textPart.isNotEmpty) const SizedBox(height: Space.x1_5),
                    ],
                    if (textPart.isNotEmpty)
                      DecoratedBox(
                        decoration: BoxDecoration(
                          color: c.bubble,
                          borderRadius: const BorderRadius.only(
                            topLeft: Radius.circular(Radii.lg),
                            topRight: Radius.circular(Radii.lg),
                            bottomLeft: Radius.circular(Radii.lg),
                            bottomRight: Radius.circular(Radii.xs),
                          ),
                          border: Border.all(color: c.cardBorder, width: 0.6),
                        ),
                        child: Padding(
                          padding: const EdgeInsets.symmetric(horizontal: Space.x3_5, vertical: Space.x2_5),
                          child: LinkifiedText(
                            textPart,
                            style: t.body.copyWith(height: 1.48),
                          ),
                        ),
                      ),
                    if (m.pending)
                      Padding(
                        padding: const EdgeInsets.only(top: Space.x1, right: Space.x1),
                        child: Text(s.sending, style: t.caption),
                      ),
                  ],
                ),
              ),
            ),
          ),
        );
      case 'assistant':
        if (m.trace.isNotEmpty) {
          final showMetaLine = m.stopped;
          return GestureDetector(
            behavior: HitTestBehavior.opaque,
            onLongPress: (!m.partial && !m.pending) ? widget.onLongPress : null,
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                Align(
                  alignment: Alignment.centerLeft,
                  child: _MinimalStepsCard(
                    structuredTraces: m.trace,
                    durationMs: m.durationMs,
                    streaming: m.partial,
                    stopped: m.stopped,
                    buildStructuredTrace: (tr) => _buildStructuredTrace(tr, settled: !m.partial, stopped: m.stopped),
                  ),
                ),
                if (m.text.isNotEmpty) ...[
                  const SizedBox(height: Space.x2_5),
                  MarkdownView(text: m.text, streaming: m.partial),
                ],
                if (m.imageItems.isNotEmpty) ...[
                  const SizedBox(height: Space.x2),
                  _MessageImagesStrip(images: m.imageItems),
                ],
                if (imgs.isNotEmpty) ...[const SizedBox(height: Space.x2), Text(imgs, style: t.footnote)],
                if (showMetaLine) ...[
                  const SizedBox(height: Space.x1_5),
                  _AssistantMetaLine(stopped: m.stopped, durationMs: 0),
                ],
              ],
            ),
          );
        }
        final (:body, :traces) = splitAssistantTrace(m.text);
        final hasLegacyTraces = traces.isNotEmpty;
        final showLegacyMeta = m.stopped || (!hasLegacyTraces && m.durationMs >= 1000);
        return GestureDetector(
          behavior: HitTestBehavior.opaque,
          onLongPress: (!m.partial && !m.pending) ? widget.onLongPress : null,
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              if (hasLegacyTraces) ...[
                Align(
                  alignment: Alignment.centerLeft,
                  child: _MinimalStepsCard(
                    legacyTraces: traces,
                    durationMs: m.durationMs,
                    streaming: m.partial,
                    stopped: m.stopped,
                    buildStructuredTrace: (tr) => _buildStructuredTrace(tr, settled: !m.partial, stopped: m.stopped),
                  ),
                ),
                if (body.isNotEmpty) const SizedBox(height: Space.x2_5),
              ],
              if (body.isNotEmpty) MarkdownView(text: body, streaming: m.partial),
              if (m.imageItems.isNotEmpty) ...[
                const SizedBox(height: Space.x2),
                _MessageImagesStrip(images: m.imageItems),
              ],
              if (imgs.isNotEmpty) ...[const SizedBox(height: Space.x2), Text(imgs, style: t.footnote)],
              if (showLegacyMeta) ...[
                const SizedBox(height: Space.x1_5),
                _AssistantMetaLine(
                  stopped: m.stopped,
                  durationMs: hasLegacyTraces ? 0 : m.durationMs,
                ),
              ],
            ],
          ),
        );
      case 'tool':
        return ToolRow(text: m.text);
      default:
        return Center(
          child: Container(
            padding: const EdgeInsets.symmetric(horizontal: Space.x3, vertical: Space.x1),
            decoration: BoxDecoration(color: c.surfaceMuted, borderRadius: BorderRadius.circular(Radii.pill)),
            child: Text(
              m.text.replaceAll('\n', ' '),
              maxLines: 2,
              overflow: TextOverflow.ellipsis,
              textAlign: TextAlign.center,
              style: t.caption,
            ),
          ),
        );
    }
  }

  Widget _buildStructuredTrace(TraceItem tr, {bool settled = false, bool stopped = false}) {
    final effStatus = (settled && tr.status == 'running')
        ? (stopped ? 'error' : 'done')
        : tr.status;
    if (tr.kind == 'thinking') {
      return ThinkingTile(text: tr.detail.isNotEmpty ? tr.detail : tr.title);
    }
    if (tr.kind == 'plan') {
      final header = tr.title.isNotEmpty ? tr.title : S.of(context).planTitle;
      final body = tr.detail.isNotEmpty ? tr.detail : tr.output;
      return ToolRow(
        text: body.isEmpty ? header : '$header\n$body',
        status: effStatus,
        durationMs: tr.durationMs,
        isAgent: true,
      );
    }
    final title = tr.title.isNotEmpty ? tr.title : tr.name;
    final detail = [
      if (tr.input.isNotEmpty) tr.input,
      if (tr.output.isNotEmpty) tr.output,
      if (tr.input.isEmpty && tr.output.isEmpty && tr.detail.isNotEmpty) tr.detail,
    ].join('\n');
    return ToolRow(
      text: detail.isEmpty ? title : '$title\n$detail',
      status: effStatus,
      durationMs: tr.durationMs,
      isAgent: tr.kind == 'agent',
    );
  }
}

/// 移动端默认极简模式的过程折叠条：默认收起为单行横条（「已处理 · N 步」），点开后限高内滚查看完整思考与工具调用。
class _MinimalStepsCard extends StatefulWidget {
  const _MinimalStepsCard({
    this.structuredTraces = const [],
    this.legacyTraces = const [],
    required this.durationMs,
    required this.streaming,
    required this.stopped,
    required this.buildStructuredTrace,
  });

  final List<TraceItem> structuredTraces;
  final List<AssistantTraceItem> legacyTraces;
  final int durationMs;
  final bool streaming;
  final bool stopped;
  final Widget Function(TraceItem) buildStructuredTrace;

  @override
  State<_MinimalStepsCard> createState() => _MinimalStepsCardState();
}

class _MinimalStepsCardState extends State<_MinimalStepsCard> {
  bool _open = false;

  String _formatDuration(int ms) {
    if (ms >= 60000) {
      final secs = (ms / 1000).floor();
      final m = secs ~/ 60;
      final rem = secs % 60;
      return '${m}m ${rem}s';
    }
    return '${(ms / 1000).toStringAsFixed(1)}s';
  }

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final c = context.colors;
    final t = context.type;
    final settled = !widget.streaming;

    var stepCount = 0;
    var errorCount = 0;
    var activeAction = '';

    if (widget.structuredTraces.isNotEmpty) {
      stepCount = widget.structuredTraces.length;
      for (final tr in widget.structuredTraces) {
        final st = (settled && tr.status == 'running')
            ? (widget.stopped ? 'error' : 'done')
            : tr.status;
        if (st == 'error') errorCount++;
        if (widget.streaming) {
          if (st == 'running' && tr.kind == 'tool') {
            final label = tr.title.isNotEmpty ? tr.title : tr.name;
            activeAction = label.isNotEmpty ? s.minimalStepTool(label) : s.minimalStepThinking;
          } else if (tr.kind == 'thinking' && activeAction.isEmpty) {
            activeAction = s.minimalStepThinking;
          }
        }
      }
    } else {
      stepCount = widget.legacyTraces.length;
      for (final tr in widget.legacyTraces) {
        switch (tr) {
          case AssistantThinkingTrace():
            if (widget.streaming && activeAction.isEmpty) activeAction = s.minimalStepThinking;
          case AssistantToolTrace(:final header, :final status):
            final eff = (settled && status == 'running')
                ? (widget.stopped ? 'error' : 'done')
                : status;
            if (eff == 'error') errorCount++;
            if (widget.streaming && eff == 'running') {
              activeAction = s.minimalStepTool(header);
            }
        }
      }
    }

    if (stepCount == 0) return const SizedBox.shrink();

    final summaryText = widget.streaming
        ? s.minimalStepsRunning(stepCount, activeAction)
        : [
            if (widget.durationMs >= 1000)
              s.minimalStepsWorked(_formatDuration(widget.durationMs), stepCount)
            else
              s.minimalStepsDone(stepCount),
            if (errorCount > 0) s.minimalStepsErrors(errorCount),
          ].join(' · ');

    final hasWarn = errorCount > 0 && !widget.streaming;

    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        InkWell(
          key: const Key('minimal-steps-toggle'),
          borderRadius: BorderRadius.circular(Radii.sm),
          onTap: () => setState(() => _open = !_open),
          child: Container(
            height: 30,
            padding: const EdgeInsets.symmetric(horizontal: Space.x2_5),
            decoration: BoxDecoration(
              color: c.surfaceMuted.withValues(alpha: 0.72),
              borderRadius: BorderRadius.circular(Radii.sm),
              border: Border.all(
                color: hasWarn ? c.danger.withValues(alpha: 0.32) : c.cardBorder,
                width: 0.75,
              ),
            ),
            child: Row(
              mainAxisSize: MainAxisSize.min,
              children: [
                if (widget.streaming)
                  SizedBox(
                    width: 12,
                    height: 12,
                    child: CircularProgressIndicator(strokeWidth: 1.6, color: c.accent),
                  )
                else
                  NomiIcon(
                    hasWarn ? NomiIconData.alertCircle : NomiIconData.sparkles,
                    size: 13,
                    color: hasWarn ? c.danger : c.textSecondary,
                  ),
                const SizedBox(width: Space.x2),
                Flexible(
                  child: Text(
                    summaryText,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: t.caption.copyWith(
                      color: hasWarn ? c.danger : c.textSecondary,
                      fontWeight: FontWeight.w500,
                    ),
                  ),
                ),
                const SizedBox(width: Space.x1_5),
                AnimatedRotation(
                  turns: _open ? 0.25 : 0,
                  duration: Motion.fast,
                  child: NomiIcon(NomiIconData.chevronRight, size: 13, color: c.textTertiary),
                ),
              ],
            ),
          ),
        ),
        AnimatedSize(
          duration: Motion.normal,
          curve: Motion.curve,
          alignment: Alignment.topLeft,
          child: _open
              ? Container(
                  key: const Key('minimal-steps-body'),
                  width: double.infinity,
                  margin: const EdgeInsets.only(top: Space.x1_5),
                  padding: const EdgeInsets.all(Space.x2_5),
                  constraints: const BoxConstraints(maxHeight: 280),
                  decoration: BoxDecoration(
                    color: c.surfaceSunken.withValues(alpha: 0.8),
                    borderRadius: BorderRadius.circular(Radii.sm),
                    border: Border.all(color: c.cardBorder, width: 0.75),
                  ),
                  child: SingleChildScrollView(
                    primary: false,
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        if (widget.structuredTraces.isNotEmpty)
                          for (var i = 0; i < widget.structuredTraces.length; i++) ...[
                            if (i > 0) const SizedBox(height: Space.x1_5),
                            widget.buildStructuredTrace(widget.structuredTraces[i]),
                          ]
                        else
                          for (var i = 0; i < widget.legacyTraces.length; i++) ...[
                            if (i > 0) const SizedBox(height: Space.x1_5),
                            switch (widget.legacyTraces[i]) {
                              AssistantThinkingTrace(:final text) => ThinkingTile(text: text),
                              AssistantToolTrace(:final header, :final status, :final output) => ToolRow(
                                  text: output.isEmpty ? header : '$header\n$output',
                                  status: (settled && status == 'running')
                                      ? (widget.stopped ? 'error' : 'done')
                                      : status,
                                ),
                            },
                          ],
                      ],
                    ),
                  ),
                )
              : const SizedBox(width: double.infinity),
        ),
      ],
    );
  }
}

sealed class AssistantTraceItem {
  const AssistantTraceItem();
}

final class AssistantThinkingTrace extends AssistantTraceItem {
  const AssistantThinkingTrace(this.text);
  final String text;
}

final class AssistantToolTrace extends AssistantTraceItem {
  const AssistantToolTrace({required this.header, required this.status, this.output = ''});
  final String header;
  final String status; // 'running' | 'error' | 'done'
  final String output;
}

final _fenceRe = RegExp(r'^ {0,3}(`{3,}|~{3,})');
final _toolTraceRe = RegExp(r'^🔧\s+(.+?)\s+(…|✓|✗)\s*$');
final _thinkingTraceRe = RegExp(r'^💭\s+(.+)$');

/// Splits trailing CLI thinking (`💭 ...`) and tool (`🔧 ... ✓/✗/…`) trace blocks emitted
/// by the desktop adapter out of an assistant message body for collapsible rendering.
({String body, List<AssistantTraceItem> traces}) splitAssistantTrace(String raw) {
  if (!raw.contains('🔧') && !raw.contains('💭')) {
    return (body: raw, traces: const []);
  }
  final lines = raw.replaceAll(RegExp(r'\r\n?'), '\n').split('\n');
  var inFence = false;
  var firstTraceLine = -1;
  for (var i = 0; i < lines.length; i++) {
    final l = lines[i];
    if (_fenceRe.hasMatch(l)) {
      inFence = !inFence;
      continue;
    }
    if (inFence) continue;
    if (_toolTraceRe.hasMatch(l) || _thinkingTraceRe.hasMatch(l)) {
      firstTraceLine = i;
      break;
    }
  }
  if (firstTraceLine < 0) return (body: raw, traces: const []);

  final items = <AssistantTraceItem>[];
  var i = firstTraceLine;
  while (i < lines.length) {
    final l = lines[i];
    if (l.trim().isEmpty) {
      i++;
      continue;
    }
    final tm = _thinkingTraceRe.firstMatch(l);
    if (tm != null) {
      items.add(AssistantThinkingTrace(tm[1]!.trim()));
      i++;
      continue;
    }
    final toolM = _toolTraceRe.firstMatch(l);
    if (toolM != null) {
      final header = toolM[1]!.trim();
      final mark = toolM[2]!;
      final status = switch (mark) {
        '…' => 'running',
        '✗' => 'error',
        _ => 'done',
      };
      i++;
      final outLines = <String>[];
      while (i < lines.length) {
        final next = lines[i];
        if (_toolTraceRe.hasMatch(next) || _thinkingTraceRe.hasMatch(next)) break;
        outLines.add(next);
        i++;
      }
      final output = outLines.join('\n').trim();
      items.add(AssistantToolTrace(header: header, status: status, output: output));
      continue;
    }
    // Unexpected non-trace block after a marker: keep raw text untouched to avoid dropping prose.
    return (body: raw, traces: const []);
  }
  if (items.isEmpty) return (body: raw, traces: const []);
  final body = lines.sublist(0, firstTraceLine).join('\n').trimRight();
  return (body: body, traces: items);
}

NomiIconData toolIcon(String name) {
  final n = name.toLowerCase();
  if (n.startsWith('bash') || n.startsWith('shell') || n.startsWith('run')) return NomiIconData.terminal2;
  if (n.startsWith('read') || n.startsWith('view') || n.startsWith('open')) return NomiIconData.fileText;
  if (n.startsWith('edit') || n.startsWith('write') || n.startsWith('patch')) return NomiIconData.pencil;
  if (n.startsWith('grep') || n.startsWith('search') || n.startsWith('find') || n.startsWith('glob')) {
    return NomiIconData.search;
  }
  if (n.startsWith('web') || n.startsWith('fetch')) return NomiIconData.world;
  return NomiIconData.tool;
}

/// Collapsible thinking trace pill from CLI sessions.
class ThinkingTile extends StatefulWidget {
  const ThinkingTile({super.key, required this.text});
  final String text;
  @override
  State<ThinkingTile> createState() => _ThinkingTileState();
}

class _ThinkingTileState extends State<ThinkingTile> {
  bool _open = false;
  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    final t = context.type;
    final s = S.of(context);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        InkWell(
          key: const Key('thinking-tile'),
          borderRadius: BorderRadius.circular(Radii.sm),
          onTap: () => setState(() => _open = !_open),
          child: Container(
            padding: const EdgeInsets.symmetric(horizontal: Space.x2_5, vertical: Space.x1_5),
            decoration: BoxDecoration(
              color: c.surfaceMuted.withValues(alpha: 0.75),
              borderRadius: BorderRadius.circular(Radii.sm),
              border: Border.all(color: c.cardBorder, width: 0.6),
            ),
            child: Row(
              mainAxisSize: MainAxisSize.min,
              children: [
                NomiIcon(NomiIconData.bulb, size: IconSizes.xs, color: c.textSecondary),
                const SizedBox(width: Space.x1_5),
                Text(s.thinkingLabel, style: t.caption.copyWith(color: c.textSecondary, fontWeight: FontWeight.w600)),
                const SizedBox(width: Space.x1_5),
                Flexible(
                  child: Text(
                    widget.text,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: t.caption.copyWith(color: c.textTertiary),
                  ),
                ),
                const SizedBox(width: Space.x1),
                AnimatedRotation(
                  turns: _open ? 0.5 : 0,
                  duration: Motion.fast,
                  child: NomiIcon(NomiIconData.chevronDown, size: IconSizes.xs, color: c.textTertiary),
                ),
              ],
            ),
          ),
        ),
        AnimatedSize(
          duration: Motion.normal,
          curve: Motion.curve,
          alignment: Alignment.topLeft,
          child: _open
              ? Container(
                  width: double.infinity,
                  margin: const EdgeInsets.only(top: Space.x1, bottom: Space.x1),
                  padding: const EdgeInsets.all(Space.x3),
                  decoration: BoxDecoration(
                    color: c.surfaceSunken,
                    borderRadius: BorderRadius.circular(Radii.sm),
                    border: Border.all(color: c.cardBorder, width: 0.6),
                  ),
                  child: Text(widget.text, style: t.footnote.copyWith(color: c.textSecondary)),
                )
              : const SizedBox(width: double.infinity),
        ),
      ],
    );
  }
}

/// One quiet line per tool call (principle 6); tap to see the full text.
class ToolRow extends StatefulWidget {
  const ToolRow({super.key, required this.text, this.status, this.durationMs = 0, this.isAgent = false});
  final String text;
  final String? status;
  final int durationMs;
  final bool isAgent;
  @override
  State<ToolRow> createState() => _ToolRowState();
}

class _ToolRowState extends State<ToolRow> {
  bool _open = false;
  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    final t = context.type;
    final first = widget.text.split('\n').first;
    final more = widget.text.contains('\n') || first.length > 48;
    // Like the desktop, only a subagent's (Task / Agent) result is Markdown; other output is raw.
    final rest = widget.text.contains('\n') ? widget.text.substring(widget.text.indexOf('\n') + 1) : '';
    final markdown =
        rest.trim().isNotEmpty &&
        (widget.isAgent || RegExp(r'^\W*(task|agent|subagent)\b', caseSensitive: false).hasMatch(first));
    final durLabel = widget.durationMs >= 1000
        ? '${(widget.durationMs / 1000).toStringAsFixed(1)}s'
        : (widget.durationMs > 0 ? '${widget.durationMs}ms' : '');
    final statusGlyph = switch (widget.status) {
      'running' => SizedBox(
          width: 12,
          height: 12,
          child: CircularProgressIndicator(strokeWidth: 1.6, color: c.accent),
        ),
      'error' => NomiIcon(NomiIconData.x, size: IconSizes.xs, color: c.danger),
      'done' => NomiIcon(NomiIconData.check, size: IconSizes.xs, color: c.success),
      _ => null,
    };
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        InkWell(
          borderRadius: BorderRadius.circular(Radii.sm),
          onTap: more ? () => setState(() => _open = !_open) : null,
          child: Container(
            padding: const EdgeInsets.symmetric(horizontal: Space.x2_5, vertical: Space.x1_5),
            decoration: BoxDecoration(
              color: c.surface,
              borderRadius: BorderRadius.circular(Radii.sm),
              border: Border.all(color: c.cardBorder, width: 0.6),
            ),
            child: Row(
              mainAxisSize: MainAxisSize.min,
              children: [
                NomiIcon(
                  widget.isAgent ? NomiIconData.sparkles : toolIcon(first),
                  size: IconSizes.xs,
                  color: c.accent,
                ),
                const SizedBox(width: Space.x2),
                Flexible(
                  child: Text(first, maxLines: 1, overflow: TextOverflow.ellipsis, style: t.footnote),
                ),
                if (durLabel.isNotEmpty) ...[
                  const SizedBox(width: Space.x1_5),
                  Text(durLabel, style: t.caption.copyWith(color: c.textTertiary)),
                ],
                if (statusGlyph != null) ...[const SizedBox(width: Space.x1_5), statusGlyph],
                if (more) ...[
                  const SizedBox(width: Space.x1),
                  AnimatedRotation(
                    turns: _open ? 0.5 : 0,
                    duration: Motion.fast,
                    child: NomiIcon(NomiIconData.chevronDown, size: IconSizes.xs, color: c.textTertiary),
                  ),
                ],
              ],
            ),
          ),
        ),
        AnimatedSize(
          duration: Motion.normal,
          curve: Motion.curve,
          alignment: Alignment.topLeft,
          child: _open
              ? Container(
                  width: double.infinity,
                  margin: const EdgeInsets.only(top: Space.x1, bottom: Space.x1),
                  padding: const EdgeInsets.all(Space.x3),
                  decoration: BoxDecoration(
                    color: c.surfaceSunken,
                    borderRadius: BorderRadius.circular(Radii.sm),
                    border: Border.all(color: c.cardBorder, width: 0.6),
                  ),
                  child: markdown
                      ? Column(
                          crossAxisAlignment: CrossAxisAlignment.stretch,
                          spacing: Space.x2,
                          children: [
                            Text(first, style: t.mono.copyWith(color: c.textSecondary)),
                            MarkdownView(text: rest, style: t.callout),
                          ],
                        )
                      : Text(rest.trim().isNotEmpty ? rest : widget.text, style: t.mono.copyWith(color: c.textSecondary)),
                )
              : const SizedBox(width: double.infinity),
        ),
      ],
    );
  }
}

/// Pinned above the composer while the session waits on the user (principle 5). Visible but
/// calm: a raised card with an accent hairline, not a coloured slab.
class ApprovalCard extends StatefulWidget {
  const ApprovalCard({
    super.key,
    required this.approval,
    required this.more,
    required this.busy,
    this.offline = false,
    required this.onAnswer,
  });
  final PendingApproval approval;
  final int more;
  final bool busy;
  final bool offline;
  final ApprovalAnswerCallback onAnswer;

  @override
  State<ApprovalCard> createState() => _ApprovalCardState();
}

class _ApprovalCardState extends State<ApprovalCard> {
  String _planChoice = 'manual';
  bool _showFeedback = false;
  final _feedbackCtrl = TextEditingController();

  @override
  void didUpdateWidget(ApprovalCard old) {
    super.didUpdateWidget(old);
    if (widget.approval.id != old.approval.id) {
      _planChoice = 'manual';
      _showFeedback = false;
      _feedbackCtrl.clear();
    }
  }

  @override
  void dispose() {
    _feedbackCtrl.dispose();
    super.dispose();
  }

  String _sessionOptionId(PendingApproval a) {
    for (final opt in a.options) {
      if (opt.kind == 'allow_always' || opt.id == 'allow_session') {
        return opt.id;
      }
    }
    return 'allow_session';
  }

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final c = context.colors;
    final t = context.type;
    final a = widget.approval;
    final more = widget.more;
    final busy = widget.busy;
    final offline = widget.offline;
    final head = a.isPlan ? s.planTitle : (a.toolName.isNotEmpty ? s.toolWants(a.toolName) : s.approvalNeeded);
    final canApprove = a.isPlan ? a.canApprovePlan : true;

    return Padding(
      padding: const EdgeInsets.fromLTRB(Space.page, Space.x1_5, Space.page, Space.x2),
      child: Container(
        key: const Key('approval-card'),
        width: double.infinity,
        padding: const EdgeInsets.all(Space.x3_5),
        decoration: BoxDecoration(
          color: c.surface,
          borderRadius: BorderRadius.circular(Radii.lg),
          border: Border.all(color: c.accent.withValues(alpha: 0.28)),
          boxShadow: [
            BoxShadow(
              color: c.accent.withValues(alpha: 0.14),
              blurRadius: 28,
              spreadRadius: -7,
              offset: const Offset(0, 8),
            ),
          ],
        ),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Container(
                  width: 34,
                  height: 34,
                  decoration: BoxDecoration(color: c.accentSoft, borderRadius: BorderRadius.circular(Radii.sm)),
                  alignment: Alignment.center,
                  child: NomiIcon(
                    a.isPlan ? NomiIconData.listCheck : toolIcon(a.toolName),
                    size: IconSizes.md,
                    color: c.accent,
                  ),
                ),
                const SizedBox(width: Space.x3),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        s.approvalEyebrow,
                        style: t.caption.copyWith(color: c.accentText, fontWeight: FontWeight.w600),
                      ),
                      const SizedBox(height: 2),
                      Text(head, style: t.headline),
                    ],
                  ),
                ),
                if (more > 0)
                  Container(
                    key: const Key('approval-more'),
                    padding: const EdgeInsets.symmetric(horizontal: Space.x2, vertical: 3),
                    decoration: BoxDecoration(color: c.surfaceMuted, borderRadius: BorderRadius.circular(Radii.pill)),
                    child: Text(s.moreApprovals(more), style: t.caption.copyWith(color: c.textSecondary)),
                  ),
              ],
            ),
            if (a.summary.isNotEmpty) ...[
              const SizedBox(height: Space.x3),
              Container(
                width: double.infinity,
                padding: const EdgeInsets.symmetric(horizontal: Space.x3, vertical: Space.x2_5),
                decoration: BoxDecoration(color: c.surfaceMuted, borderRadius: BorderRadius.circular(Radii.sm)),
                child: a.isPlan
                    ? ConstrainedBox(
                        constraints: const BoxConstraints(maxHeight: 220),
                        child: SingleChildScrollView(
                          primary: false,
                          key: const ValueKey('plan-markdown'),
                          child: MarkdownView(text: a.summary, style: t.callout),
                        ),
                      )
                    : Text(
                        a.summary,
                        maxLines: 4,
                        overflow: TextOverflow.ellipsis,
                        style: t.mono.copyWith(fontSize: 13),
                      ),
              ),
            ],
            if (offline) ...[
              const SizedBox(height: Space.x2),
              Text(s.answerNeedsOnline, key: const Key('approval-offline'), style: t.footnote),
            ] else if (a.isPlan) ...[
              const SizedBox(height: Space.x2),
              Text(
                a.canApprovePlan ? s.planApproveReady : s.planOnComputer,
                style: t.footnote,
              ),
              if (a.canApprovePlan) ...[
                const SizedBox(height: Space.x2),
                Wrap(
                  spacing: Space.x2,
                  children: [
                    _PlanModeChip(
                      key: const Key('plan-mode-manual'),
                      label: s.planModeManual,
                      selected: _planChoice == 'manual',
                      onTap: busy ? null : () => setState(() => _planChoice = 'manual'),
                    ),
                    _PlanModeChip(
                      key: const Key('plan-mode-auto'),
                      label: s.planModeAuto,
                      selected: _planChoice == 'acceptEdits',
                      onTap: busy ? null : () => setState(() => _planChoice = 'acceptEdits'),
                    ),
                  ],
                ),
              ],
            ],
            if (a.id == 'pending-plan') ...[
              const SizedBox(height: Space.x3),
              Container(height: Sizes.hairline, color: c.separator),
              const SizedBox(height: Space.x2_5),
              Wrap(
                spacing: Space.x2,
                runSpacing: Space.x2,
                children: [
                  FilledButton(
                    key: const Key('recovery-new-native'),
                    style: CardButtonStyles.primary(context, compact: true),
                    onPressed: busy ? null : () => widget.onAnswer(a, true, optionId: 'new-native'),
                    child: CardButtonLabel(label: s.recoveryNewSession, color: c.onAccent),
                  ),
                  OutlinedButton(
                    key: const Key('recovery-rollback'),
                    style: CardButtonStyles.secondary(context, compact: true),
                    onPressed: busy ? null : () => widget.onAnswer(a, true, optionId: 'rollback-switch'),
                    child: CardButtonLabel(label: s.recoveryRollback),
                  ),
                  OutlinedButton(
                    key: const Key('recovery-abandon'),
                    style: CardButtonStyles.secondary(context, compact: true),
                    onPressed: busy ? null : () => widget.onAnswer(a, false, optionId: 'abandon'),
                    child: CardButtonLabel(label: s.recoveryAbandon, color: c.danger),
                  ),
                ],
              ),
            ],
            if (a.id != 'pending-plan') ...[
              if (_showFeedback) ...[
                const SizedBox(height: Space.x2_5),
                TextField(
                  key: const Key('approval-feedback-input'),
                  controller: _feedbackCtrl,
                  enabled: !busy,
                  maxLines: 2,
                  minLines: 1,
                  style: t.callout,
                  decoration: InputDecoration(
                    hintText: s.rejectFeedbackHint,
                    isDense: true,
                    filled: true,
                    fillColor: c.surfaceMuted,
                    border: OutlineInputBorder(
                      borderRadius: BorderRadius.circular(Radii.md),
                      borderSide: BorderSide(color: c.border),
                    ),
                    enabledBorder: OutlineInputBorder(
                      borderRadius: BorderRadius.circular(Radii.md),
                      borderSide: BorderSide(color: c.border),
                    ),
                  ),
                ),
                const SizedBox(height: Space.x2),
                Row(
                  children: [
                    OutlinedButton(
                      style: CardButtonStyles.secondary(context, compact: true),
                      onPressed: busy ? null : () => setState(() => _showFeedback = false),
                      child: CardButtonLabel(label: s.cancel),
                    ),
                    const Spacer(),
                    FilledButton(
                      key: const Key('approval-reject-with-feedback'),
                      style: CardButtonStyles.primary(context, compact: true, danger: true),
                      onPressed: busy
                          ? null
                          : () => widget.onAnswer(a, false, feedback: _feedbackCtrl.text),
                      child: CardButtonLabel(label: s.sendRejection),
                    ),
                  ],
                ),
              ] else ...[
                const SizedBox(height: Space.x3),
                Container(height: Sizes.hairline, color: c.separator),
                const SizedBox(height: Space.x2_5),
                Row(
                  children: [
                    Expanded(
                      flex: canApprove ? 2 : 1,
                      child: OutlinedButton(
                        key: const Key('approval-reject'),
                        style: CardButtonStyles.secondary(context),
                        onPressed: busy ? null : () => widget.onAnswer(a, false),
                        child: CardButtonLabel(
                          icon: NomiIconData.x,
                          label: s.reject,
                          color: busy ? c.textTertiary : c.textSecondary,
                        ),
                      ),
                    ),
                    if (canApprove) ...[
                      const SizedBox(width: Space.x2),
                      Expanded(
                        flex: 3,
                        child: FilledButton(
                          key: const Key('approval-approve'),
                          style: CardButtonStyles.primary(context),
                          onPressed: busy
                              ? null
                              : () => widget.onAnswer(
                                  a,
                                  true,
                                  choice: a.isPlan ? _planChoice : null,
                                ),
                          child: CardButtonLabel(
                            icon: NomiIconData.check,
                            label: s.approve,
                            color: busy ? c.textTertiary : c.onAccent,
                          ),
                        ),
                      ),
                    ],
                  ],
                ),
                if (!a.isPlan && a.canAllowSession) ...[
                  const SizedBox(height: Space.x2),
                  SizedBox(
                    width: double.infinity,
                    child: OutlinedButton(
                      key: const Key('approval-allow-session'),
                      style: CardButtonStyles.tonal(context, compact: true),
                      onPressed: busy
                          ? null
                          : () => widget.onAnswer(a, true, optionId: _sessionOptionId(a)),
                      child: CardButtonLabel(label: s.allowForSession),
                    ),
                  ),
                ],
                const SizedBox(height: Space.x1_5),
                Align(
                  alignment: Alignment.centerRight,
                  child: TextButton(
                    key: const Key('approval-feedback-toggle'),
                    style: CardButtonStyles.ghost(context, compact: true),
                    onPressed: busy ? null : () => setState(() => _showFeedback = true),
                    child: CardButtonLabel(
                      icon: NomiIconData.pencil,
                      iconSize: 12,
                      label: s.rejectWithFeedback,
                      color: busy ? c.textTertiary : c.textSecondary,
                    ),
                  ),
                ),
              ],
            ],
          ],
        ),
      ),
    );
  }
}

class _PlanModeChip extends StatelessWidget {
  const _PlanModeChip({super.key, required this.label, required this.selected, this.onTap});
  final String label;
  final bool selected;
  final VoidCallback? onTap;

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    final t = context.type;
    return Pressable(
      onTap: onTap ?? () {},
      borderRadius: BorderRadius.circular(Radii.pill),
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: Space.x2_5, vertical: Space.x1),
        decoration: BoxDecoration(
          color: selected ? c.accentSoft : c.surfaceMuted,
          borderRadius: BorderRadius.circular(Radii.pill),
          border: Border.all(color: selected ? c.accent : c.cardBorder, width: 0.8),
        ),
        child: Text(
          label,
          style: t.caption.copyWith(
            color: selected ? c.accentText : c.textSecondary,
            fontWeight: selected ? FontWeight.w600 : FontWeight.w500,
          ),
        ),
      ),
    );
  }
}

/// Unified zero-horizontal-scroll composer card: top model & folder context strip,
/// middle attachments/status/text field, and bottom 32px tool row.
class Composer extends StatelessWidget {
  const Composer({
    super.key,
    required this.controller,
    required this.online,
    required this.running,
    required this.sending,
    required this.onSend,
    required this.onStop,
    this.onQueueOffline,
    this.outboxItems = const [],
    this.onRemoveOutboxItem,
    this.attachments = const [],
    this.onPickImages,
    this.onRemoveAttachment,
    this.fileRefs = const [],
    this.onRemoveFileRef,
    this.textAttachments = const [],
    this.onPickTextFiles,
    this.onRemoveTextAttachment,
    this.showSlash = false,
    this.onToggleSlash,
    this.onPickCommand,
    this.atPeers = const [],
    this.onPickAtPeer,
    this.listening = false,
    this.transcribing = false,
    this.onToggleVoice,
    this.backend = '',
    this.modelDisplay = '',
    this.effort = '',
    this.projectLabel = '',
    this.hasProject = false,
    this.isMainNomiChat = false,
    this.swarmMode = false,
    this.joinable = false,
    this.contextUsage,
    this.onTapContext,
    this.onTapModel,
    this.onTapFolder,
    this.onToggleSwarmMode,
    this.onToggleJoinable,
  });
  final TextEditingController controller;
  final bool online;
  final bool running;
  final bool sending;
  final VoidCallback onSend;
  final VoidCallback onStop;
  final VoidCallback? onQueueOffline;
  final List<OutboxItem> outboxItems;
  final ValueChanged<String>? onRemoveOutboxItem;
  final List<PendingImageAttachment> attachments;
  final VoidCallback? onPickImages;
  final ValueChanged<int>? onRemoveAttachment;
  final List<String> fileRefs;
  final ValueChanged<int>? onRemoveFileRef;
  final List<SendTextAttachment> textAttachments;
  final VoidCallback? onPickTextFiles;
  final ValueChanged<int>? onRemoveTextAttachment;
  final bool showSlash;
  final VoidCallback? onToggleSlash;
  final ValueChanged<String>? onPickCommand;
  final List<SessionSummary> atPeers;
  final ValueChanged<SessionSummary>? onPickAtPeer;
  final bool listening;
  final bool transcribing;
  final VoidCallback? onToggleVoice;
  final String backend;
  final String modelDisplay;
  final String effort;
  final String projectLabel;
  final bool hasProject;
  final bool isMainNomiChat;
  final bool swarmMode;
  final bool joinable;
  final SessionContext? contextUsage;
  final VoidCallback? onTapContext;
  final VoidCallback? onTapModel;
  final VoidCallback? onTapFolder;
  final VoidCallback? onToggleSwarmMode;
  final VoidCallback? onToggleJoinable;

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final c = context.colors;
    final t = context.type;

    final fallbackBackend = backendName(backend).isNotEmpty ? backendName(backend) : 'Nomi';
    final modelText = modelDisplay.isNotEmpty ? modelDisplay : fallbackBackend;
    final effortText = effort.isNotEmpty ? s.effortLabel(effort) : '';
    final fullLabel = effortText.isNotEmpty ? '$modelText · $effortText' : modelText;
    final folderText = projectLabel.isNotEmpty ? projectLabel : s.folderUnbound;
    final thumbCacheW = (56 * MediaQuery.devicePixelRatioOf(context).clamp(1.0, 3.0)).round();

    Widget buildActionButton(bool hasText) {
      final hasContent =
          hasText || attachments.isNotEmpty || fileRefs.isNotEmpty || textAttachments.isNotEmpty;
      final canSend = online && !sending && hasContent;
      final showStop = online && running && !hasContent;
      final showQueueOffline = !online && hasContent && onQueueOffline != null;
      final Widget action = showStop
          ? IconButton(
              key: const Key('composer-stop'),
              tooltip: s.stop,
              onPressed: onStop,
              style: IconButton.styleFrom(
                backgroundColor: c.brand,
                foregroundColor: c.onBrand,
                fixedSize: const Size.square(32),
                minimumSize: const Size.square(32),
                padding: EdgeInsets.zero,
                tapTargetSize: MaterialTapTargetSize.shrinkWrap,
              ),
              icon: NomiIcon(NomiIconData.playerStop, size: IconSizes.sm, color: c.onBrand),
            )
          : IconButton(
              key: const Key('composer-send'),
              tooltip: s.send,
              onPressed: canSend ? onSend : null,
              style: IconButton.styleFrom(
                backgroundColor: c.accent,
                foregroundColor: c.onAccent,
                disabledBackgroundColor: c.border,
                disabledForegroundColor: c.surface,
                fixedSize: const Size.square(32),
                minimumSize: const Size.square(32),
                padding: EdgeInsets.zero,
                tapTargetSize: MaterialTapTargetSize.shrinkWrap,
              ),
              icon: NomiIcon(
                NomiIconData.arrowUp,
                size: IconSizes.md,
                color: canSend ? c.onAccent : c.surface,
                strokeWidth: 2.0,
              ),
            );
      final switched = AnimatedSwitcher(
        duration: Motion.fast,
        transitionBuilder: (child, a) => ScaleTransition(scale: a, child: child),
        child: KeyedSubtree(key: ValueKey(showStop), child: action),
      );
      if (!showQueueOffline) return switched;
      return Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          Pressable(
            onTap: onQueueOffline!,
            borderRadius: BorderRadius.circular(Radii.pill),
            child: Container(
              key: const Key('composer-queue-offline'),
              height: 32,
              padding: const EdgeInsets.symmetric(horizontal: Space.x2_5),
              alignment: Alignment.center,
              decoration: BoxDecoration(
                color: c.accentSoft,
                borderRadius: BorderRadius.circular(Radii.pill),
                border: Border.all(color: c.accent.withValues(alpha: 0.35), width: 0.75),
              ),
              child: Text(
                s.outboxQueueAction,
                style: t.caption.copyWith(color: c.accentText, fontWeight: FontWeight.w600),
              ),
            ),
          ),
          const SizedBox(width: Space.x1),
          switched,
        ],
      );
    }

    return Padding(
      padding: const EdgeInsets.fromLTRB(Space.page, Space.x2, Space.page, Space.x2_5),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          if (outboxItems.isNotEmpty)
            Container(
              key: const Key('composer-outbox-banner'),
              margin: const EdgeInsets.only(bottom: Space.x1_5),
              padding: const EdgeInsets.symmetric(horizontal: Space.x3, vertical: Space.x1_5),
              decoration: BoxDecoration(
                color: c.accentSoft,
                borderRadius: BorderRadius.circular(Radii.md),
                border: Border.all(color: c.accent.withValues(alpha: 0.28), width: 0.75),
              ),
              child: Row(
                children: [
                  NomiIcon(NomiIconData.clock, size: IconSizes.xs, color: c.accentText),
                  const SizedBox(width: Space.x1_5),
                  Expanded(
                    child: Text(
                      s.outboxPendingBanner(outboxItems.length),
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: t.caption.copyWith(color: c.accentText, fontWeight: FontWeight.w600),
                    ),
                  ),
                  if (onRemoveOutboxItem != null)
                    InkWell(
                      key: const Key('composer-outbox-remove-last'),
                      onTap: () => onRemoveOutboxItem!(outboxItems.last.id),
                      child: Padding(
                        padding: const EdgeInsets.all(2),
                        child: NomiIcon(NomiIconData.x, size: IconSizes.xs, color: c.accentText),
                      ),
                    ),
                ],
              ),
            ),
          if (atPeers.isNotEmpty && online)
            Container(
              key: const Key('composer-at-peer-bar'),
              margin: const EdgeInsets.only(bottom: Space.x1_5),
              padding: const EdgeInsets.symmetric(horizontal: Space.x2, vertical: Space.x1_5),
              decoration: BoxDecoration(
                color: c.surface,
                borderRadius: BorderRadius.circular(Radii.md),
                border: Border.all(color: c.accent.withValues(alpha: 0.35), width: 0.75),
                boxShadow: c.subtleShadow,
              ),
              child: SingleChildScrollView(
                scrollDirection: Axis.horizontal,
                child: Row(
                  children: [
                    NomiIcon(NomiIconData.binaryTree2, size: IconSizes.xs, color: c.accentText),
                    const SizedBox(width: Space.x1_5),
                    for (var i = 0; i < atPeers.length; i++) ...[
                      if (i > 0) const SizedBox(width: Space.x1_5),
                      ActionChip(
                        key: Key('at-peer-chip-${atPeers[i].id}'),
                        label: Text(
                          () {
                            final title = atPeers[i].title.isEmpty ? s.untitled : atPeers[i].title;
                            final folder = atPeers[i].projectName.isNotEmpty
                                ? atPeers[i].projectName
                                : s.folderUnbound;
                            return atPeers[i].joinable
                                ? '@$title · $folder · ${s.joinableLabel}'
                                : '@$title · $folder';
                          }(),
                          style: t.caption.copyWith(color: c.accentText, fontWeight: FontWeight.w600),
                        ),
                        backgroundColor: atPeers[i].joinable ? c.success.withValues(alpha: 0.12) : c.accentSoft,
                        side: BorderSide(
                          color: (atPeers[i].joinable ? c.success : c.accent).withValues(alpha: 0.35),
                          width: 0.6,
                        ),
                        materialTapTargetSize: MaterialTapTargetSize.shrinkWrap,
                        visualDensity: VisualDensity.compact,
                        onPressed: () => onPickAtPeer?.call(atPeers[i]),
                      ),
                    ],
                  ],
                ),
              ),
            ),
          if (showSlash && online)
            Container(
              key: const Key('composer-slash-panel'),
              margin: const EdgeInsets.only(bottom: Space.x1_5),
              padding: const EdgeInsets.symmetric(horizontal: Space.x2, vertical: Space.x1_5),
              decoration: BoxDecoration(
                color: c.surface,
                borderRadius: BorderRadius.circular(Radii.md),
                border: Border.all(color: c.cardBorder, width: 0.75),
                boxShadow: c.subtleShadow,
              ),
              child: SingleChildScrollView(
                scrollDirection: Axis.horizontal,
                child: Row(
                  children: [
                    for (var i = 0; i < _quickCommands.length; i++) ...[
                      if (i > 0) const SizedBox(width: Space.x1_5),
                      ActionChip(
                        key: Key('slash-cmd-${_quickCommands[i].substring(1)}'),
                        label: Text(_quickCommands[i], style: t.mono.copyWith(fontSize: 12.5, color: c.accentText)),
                        backgroundColor: c.accentSoft,
                        side: BorderSide(color: c.accent.withValues(alpha: 0.25), width: 0.6),
                        materialTapTargetSize: MaterialTapTargetSize.shrinkWrap,
                        visualDensity: VisualDensity.compact,
                        onPressed: () => onPickCommand?.call(_quickCommands[i]),
                      ),
                    ],
                  ],
                ),
              ),
            ),
          Container(
            decoration: BoxDecoration(
              color: c.surface,
              borderRadius: BorderRadius.circular(Radii.lg),
              border: Border.all(
                color: listening ? c.danger : (transcribing ? c.accent : c.cardBorder),
                width: (listening || transcribing) ? 1.2 : 0.75,
              ),
              boxShadow: c.subtleShadow,
            ),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                if (onTapModel != null || onTapFolder != null)
                  ClipRRect(
                    borderRadius: const BorderRadius.vertical(top: Radius.circular(Radii.lg - 1)),
                    child: Container(
                      height: 36,
                      decoration: BoxDecoration(
                        color: c.surfaceMuted.withValues(alpha: 0.45),
                        border: Border(bottom: BorderSide(color: c.separator, width: Sizes.hairline)),
                      ),
                      child: Row(
                        crossAxisAlignment: CrossAxisAlignment.center,
                        children: [
                          Expanded(
                            flex: 6,
                            child: Pressable(
                              onTap: onTapModel ?? () {},
                              child: Container(
                                key: const Key('model-selector-pill'),
                                height: 36,
                                padding: const EdgeInsets.symmetric(horizontal: Space.x3),
                                alignment: Alignment.centerLeft,
                                child: Row(
                                  children: [
                                    AgentIcon(backend: backend, fallback: NomiIconData.sparkles, size: 16),
                                    const SizedBox(width: Space.x1_5),
                                    Expanded(
                                      child: Text(
                                        fullLabel,
                                        maxLines: 1,
                                        overflow: TextOverflow.ellipsis,
                                        style: t.caption.copyWith(color: c.text, fontWeight: FontWeight.w600),
                                      ),
                                    ),
                                    const SizedBox(width: 2),
                                    NomiIcon(NomiIconData.chevronDown, size: 12, color: c.textSecondary),
                                  ],
                                ),
                              ),
                            ),
                          ),
                          Container(width: 0.75, height: 14, color: c.separator),
                          Expanded(
                            flex: 5,
                            child: Pressable(
                              onTap: onTapFolder ?? () {},
                              child: Container(
                                key: const Key('session-folder-pill'),
                                height: 36,
                                padding: const EdgeInsets.symmetric(horizontal: Space.x3),
                                alignment: Alignment.centerLeft,
                                child: Row(
                                  children: [
                                    NomiIcon(
                                      NomiIconData.folder,
                                      size: 13,
                                      color: hasProject ? c.accentText : c.textSecondary,
                                    ),
                                    const SizedBox(width: Space.x1_5),
                                    Expanded(
                                      child: Text(
                                        folderText,
                                        maxLines: 1,
                                        overflow: TextOverflow.ellipsis,
                                        style: t.caption.copyWith(
                                          color: hasProject ? c.accentText : c.textSecondary,
                                          fontWeight: FontWeight.w600,
                                        ),
                                      ),
                                    ),
                                    const SizedBox(width: 2),
                                    NomiIcon(
                                      NomiIconData.chevronDown,
                                      size: 12,
                                      color: hasProject ? c.accentText : c.textSecondary,
                                    ),
                                  ],
                                ),
                              ),
                            ),
                          ),
                        ],
                      ),
                    ),
                  ),
                if (attachments.isNotEmpty)
                  Container(
                    height: 68,
                    padding: const EdgeInsets.fromLTRB(Space.x3, Space.x2_5, Space.x3, 0),
                    child: ListView.separated(
                      scrollDirection: Axis.horizontal,
                      clipBehavior: Clip.none,
                      itemCount: attachments.length,
                      separatorBuilder: (_, _) => const SizedBox(width: Space.x2),
                      itemBuilder: (context, i) => Align(
                        alignment: Alignment.bottomCenter,
                        child: Stack(
                          clipBehavior: Clip.none,
                          children: [
                            ClipRRect(
                              borderRadius: BorderRadius.circular(Radii.sm),
                              child: Image.memory(
                                attachments[i].bytes,
                                width: 56,
                                height: 56,
                                fit: BoxFit.cover,
                                cacheWidth: thumbCacheW,
                                gaplessPlayback: true,
                              ),
                            ),
                            Positioned(
                              top: -4,
                              right: -4,
                              child: InkWell(
                                key: Key('composer-remove-image-$i'),
                                onTap: () => onRemoveAttachment?.call(i),
                                child: Container(
                                  width: 20,
                                  height: 20,
                                  decoration: BoxDecoration(
                                    color: c.danger,
                                    shape: BoxShape.circle,
                                    border: Border.all(color: c.surface, width: 1.5),
                                  ),
                                  alignment: Alignment.center,
                                  child: const NomiIcon(NomiIconData.x, size: 11, color: Colors.white),
                                ),
                              ),
                            ),
                          ],
                        ),
                      ),
                    ),
                  ),
                if (fileRefs.isNotEmpty || textAttachments.isNotEmpty)
                  Padding(
                    padding: const EdgeInsets.fromLTRB(Space.x3, Space.x2, Space.x3, 0),
                    child: Wrap(
                      key: const Key('composer-rich-chips'),
                      spacing: Space.x1_5,
                      runSpacing: Space.x1_5,
                      children: [
                        for (var i = 0; i < fileRefs.length; i++)
                          InputChip(
                            key: Key('composer-remove-ref-$i'),
                            avatar: NomiIcon(NomiIconData.at, size: 13, color: c.accentText),
                            label: Text(fileRefs[i], style: t.caption.copyWith(color: c.accentText)),
                            backgroundColor: c.accentSoft,
                            side: BorderSide(color: c.accent.withValues(alpha: 0.28), width: 0.6),
                            visualDensity: VisualDensity.compact,
                            materialTapTargetSize: MaterialTapTargetSize.shrinkWrap,
                            onDeleted: onRemoveFileRef == null ? null : () => onRemoveFileRef!(i),
                          ),
                        for (var i = 0; i < textAttachments.length; i++)
                          InputChip(
                            key: Key('composer-remove-doc-$i'),
                            avatar: NomiIcon(NomiIconData.fileCode, size: 13, color: c.textSecondary),
                            label: Text(textAttachments[i].name, style: t.caption.copyWith(color: c.text)),
                            backgroundColor: c.surfaceMuted,
                            side: BorderSide(color: c.cardBorder, width: 0.6),
                            visualDensity: VisualDensity.compact,
                            materialTapTargetSize: MaterialTapTargetSize.shrinkWrap,
                            onDeleted:
                                onRemoveTextAttachment == null ? null : () => onRemoveTextAttachment!(i),
                          ),
                      ],
                    ),
                  ),
                if (listening)
                  Padding(
                    padding: const EdgeInsets.fromLTRB(Space.x3_5, Space.x2, Space.x3_5, 0),
                    child: Text(
                      s.voiceRecordingHint,
                      style: t.caption.copyWith(color: c.danger, fontWeight: FontWeight.w600),
                    ),
                  )
                else if (transcribing)
                  Padding(
                    padding: const EdgeInsets.fromLTRB(Space.x3_5, Space.x2, Space.x3_5, 0),
                    child: Row(
                      children: [
                        SizedBox(
                          width: 12,
                          height: 12,
                          child: CircularProgressIndicator(strokeWidth: 1.8, color: c.accent),
                        ),
                        const SizedBox(width: Space.x1_5),
                        Text(
                          s.voiceTranscribing,
                          style: t.caption.copyWith(color: c.accentText, fontWeight: FontWeight.w600),
                        ),
                      ],
                    ),
                  ),
                Padding(
                  padding: const EdgeInsets.fromLTRB(Space.x3_5, Space.x2_5, Space.x3_5, Space.x1_5),
                  child: TextField(
                    key: const Key('composer'),
                    controller: controller,
                    enabled: online || onQueueOffline != null,
                    minLines: 1,
                    maxLines: 5,
                    style: t.body.copyWith(height: 1.45),
                    textInputAction: TextInputAction.newline,
                    decoration: InputDecoration(
                      hintText: online ? s.composerHint : s.composerOffline,
                      isCollapsed: true,
                      border: InputBorder.none,
                      enabledBorder: InputBorder.none,
                      focusedBorder: InputBorder.none,
                      disabledBorder: InputBorder.none,
                      contentPadding: EdgeInsets.zero,
                    ),
                  ),
                ),
                Padding(
                  padding: const EdgeInsets.fromLTRB(Space.x2, Space.x0_5, Space.x2, Space.x2),
                  child: Row(
                    crossAxisAlignment: CrossAxisAlignment.center,
                    children: [
                      if (onPickImages != null) ...[
                        IconButton(
                          key: const Key('composer-attach'),
                          tooltip: s.attachImage,
                          onPressed: online && !sending ? onPickImages : null,
                          style: IconButton.styleFrom(
                            fixedSize: const Size.square(32),
                            minimumSize: const Size.square(32),
                            padding: EdgeInsets.zero,
                            tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                          ),
                          icon: NomiIcon(
                            NomiIconData.photo,
                            size: IconSizes.md,
                            color: online ? c.textSecondary : c.textTertiary,
                          ),
                        ),
                        const SizedBox(width: Space.x1),
                      ],
                      if (onPickTextFiles != null) ...[
                        IconButton(
                          key: const Key('composer-attach-doc'),
                          tooltip: s.attachTextFile,
                          onPressed: (online || onQueueOffline != null) && !sending ? onPickTextFiles : null,
                          style: IconButton.styleFrom(
                            fixedSize: const Size.square(32),
                            minimumSize: const Size.square(32),
                            padding: EdgeInsets.zero,
                            tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                          ),
                          icon: NomiIcon(
                            NomiIconData.paperclip,
                            size: IconSizes.md,
                            color: (online || onQueueOffline != null) ? c.textSecondary : c.textTertiary,
                          ),
                        ),
                        const SizedBox(width: Space.x1),
                      ],
                      if (onToggleSlash != null) ...[
                        IconButton(
                          key: const Key('composer-slash'),
                          tooltip: s.slashCommands,
                          onPressed: online ? onToggleSlash : null,
                          style: IconButton.styleFrom(
                            backgroundColor: showSlash ? c.accentSoft : null,
                            fixedSize: const Size.square(32),
                            minimumSize: const Size.square(32),
                            padding: EdgeInsets.zero,
                            tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                          ),
                          icon: NomiIcon(
                            NomiIconData.command,
                            size: IconSizes.md,
                            color: showSlash ? c.accentText : (online ? c.textSecondary : c.textTertiary),
                          ),
                        ),
                        const SizedBox(width: Space.x1),
                      ],
                      if (isMainNomiChat) ...[
                        Tooltip(
                          message: swarmMode ? s.swarmModeLabel : s.orchestraModeLabel,
                          child: Pressable(
                            onTap: onToggleSwarmMode ?? () {},
                            enabled: onToggleSwarmMode != null,
                            borderRadius: BorderRadius.circular(Radii.pill),
                            child: Container(
                              key: const Key('session-swarm-mode-pill'),
                              height: 32,
                              width: swarmMode ? null : 32,
                              padding: swarmMode ? const EdgeInsets.symmetric(horizontal: Space.x2_5) : EdgeInsets.zero,
                              alignment: Alignment.center,
                              decoration: BoxDecoration(
                                color: swarmMode ? c.accentSoft : Colors.transparent,
                                borderRadius: BorderRadius.circular(Radii.pill),
                              ),
                              child: Row(
                                mainAxisSize: MainAxisSize.min,
                                children: [
                                  NomiIcon(
                                    NomiIconData.binaryTree2,
                                    size: swarmMode ? IconSizes.sm : IconSizes.md,
                                    color: swarmMode
                                        ? c.accentText
                                        : (onToggleSwarmMode != null ? c.textSecondary : c.textTertiary),
                                  ),
                                  if (swarmMode) ...[
                                    const SizedBox(width: 4),
                                    Text(
                                      s.swarmShortLabel,
                                      style: t.caption.copyWith(color: c.accentText, fontWeight: FontWeight.w600),
                                    ),
                                  ],
                                ],
                              ),
                            ),
                          ),
                        ),
                        const SizedBox(width: Space.x1),
                        Tooltip(
                          message: s.joinableLabel,
                          child: Pressable(
                            onTap: onToggleJoinable ?? () {},
                            enabled: onToggleJoinable != null,
                            borderRadius: BorderRadius.circular(Radii.pill),
                            child: Container(
                              key: const Key('session-joinable-pill'),
                              width: 32,
                              height: 32,
                              alignment: Alignment.center,
                              decoration: BoxDecoration(
                                color: joinable ? c.success.withValues(alpha: 0.14) : Colors.transparent,
                                shape: BoxShape.circle,
                              ),
                              child: NomiIcon(
                                NomiIconData.world,
                                size: IconSizes.md,
                                color: joinable
                                    ? c.success
                                    : (onToggleJoinable != null ? c.textSecondary : c.textTertiary),
                              ),
                            ),
                          ),
                        ),
                        const SizedBox(width: Space.x1),
                      ],
                      const Spacer(),
                      if (contextUsage != null && onTapContext != null) ...[
                        ContextUsagePill(
                          contextUsage: contextUsage!,
                          onTap: onTapContext!,
                        ),
                        const SizedBox(width: Space.x1),
                      ],
                      if (onToggleVoice != null) ...[
                        IconButton(
                          key: const Key('composer-voice'),
                          tooltip: s.voiceInput,
                          onPressed: online && !transcribing ? onToggleVoice : null,
                          style: IconButton.styleFrom(
                            backgroundColor: listening ? c.dangerSoft : null,
                            fixedSize: const Size.square(32),
                            minimumSize: const Size.square(32),
                            padding: EdgeInsets.zero,
                            tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                          ),
                          icon: transcribing
                              ? SizedBox(
                                  width: 14,
                                  height: 14,
                                  child: CircularProgressIndicator(strokeWidth: 1.8, color: c.accent),
                                )
                              : NomiIcon(
                                  NomiIconData.microphone,
                                  size: IconSizes.md,
                                  color: listening
                                      ? c.danger
                                      : (online ? c.textSecondary : c.textTertiary),
                                ),
                        ),
                        const SizedBox(width: Space.x1),
                      ],
                      ValueListenableBuilder<TextEditingValue>(
                        valueListenable: controller,
                        builder: (_, value, _) => buildActionButton(value.text.trim().isNotEmpty),
                      ),
                    ],
                  ),
                ),
              ],
            ),
          ),
        ],
      ),
    );
  }
}

class _MessageImagesStrip extends StatelessWidget {
  const _MessageImagesStrip({required this.images});
  final List<MessageImage> images;

  @override
  Widget build(BuildContext context) {
    return Wrap(
      spacing: Space.x2,
      runSpacing: Space.x2,
      children: [
        for (final img in images) _MessageImageThumb(image: img),
      ],
    );
  }
}

class _MessageImageThumb extends StatefulWidget {
  const _MessageImageThumb({required this.image});
  final MessageImage image;

  @override
  State<_MessageImageThumb> createState() => _MessageImageThumbState();
}

class _MessageImageThumbState extends State<_MessageImageThumb> {
  Uint8List? _bytes;

  @override
  void initState() {
    super.initState();
    _resolveBytes();
  }

  @override
  void didUpdateWidget(_MessageImageThumb oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (!identical(oldWidget.image.localBytes, widget.image.localBytes) ||
        oldWidget.image.thumb != widget.image.thumb) {
      _resolveBytes();
    }
  }

  void _resolveBytes() {
    final local = widget.image.localBytes;
    if (local != null && local.isNotEmpty) {
      _bytes = local;
      return;
    }
    final thumb = widget.image.thumb;
    if (thumb.startsWith('data:image/')) {
      try {
        _bytes = UriData.parse(thumb).contentAsBytes();
        return;
      } on Object {
        // Fall through to remote asset URL.
      }
    } else if (thumb.isNotEmpty) {
      try {
        _bytes = base64Decode(thumb);
        return;
      } on Object {
        // Ignore invalid base64.
      }
    }
    _bytes = null;
  }

  @override
  Widget build(BuildContext context) {
    final bytes = _bytes;
    if (bytes != null && bytes.isNotEmpty) {
      final dpr = MediaQuery.devicePixelRatioOf(context).clamp(1.0, 3.0);
      final thumbCacheW = (120 * dpr).round();
      return _wrapPreview(
        context,
        bytes,
        Image.memory(
          bytes,
          width: 120,
          height: 90,
          fit: BoxFit.cover,
          cacheWidth: thumbCacheW,
          gaplessPlayback: true,
        ),
      );
    }
    if (widget.image.url.isNotEmpty) {
      return SizedBox(
        width: 140,
        child: MarkdownImage(src: widget.image.url),
      );
    }
    return const SizedBox.shrink();
  }

  Widget _wrapPreview(BuildContext context, Uint8List bytes, Widget child) {
    return GestureDetector(
      onTap: () => showDialog<void>(
        context: context,
        builder: (ctx) {
          final fullCacheW =
              (MediaQuery.sizeOf(ctx).width * MediaQuery.devicePixelRatioOf(ctx).clamp(1.0, 3.0) * 2)
                  .round()
                  .clamp(720, 2400);
          return GestureDetector(
            onTap: () => Navigator.of(ctx).pop(),
            child: InteractiveViewer(
              child: Center(child: Image.memory(bytes, cacheWidth: fullCacheW)),
            ),
          );
        },
      ),
      child: ClipRRect(
        borderRadius: BorderRadius.circular(Radii.sm),
        child: child,
      ),
    );
  }
}

class _AssistantMetaLine extends StatelessWidget {
  const _AssistantMetaLine({required this.stopped, required this.durationMs});
  final bool stopped;
  final int durationMs;

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    final t = context.type;
    final s = S.of(context);
    final parts = <String>[
      if (stopped) s.stoppedTag,
      if (durationMs >= 1000) '${(durationMs / 1000).toStringAsFixed(1)}s',
    ];
    return Text(
      parts.join(' · '),
      style: t.caption.copyWith(color: c.textTertiary),
    );
  }
}
