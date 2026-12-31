import 'dart:async';
import 'dart:io';

import 'package:material_ui/material_ui.dart';

import '../core/client.dart';
import '../core/errors.dart';
import '../core/models.dart';
import 'chrome.dart';
import 'devices_screen.dart';
import 'format.dart';
import 'home_screen.dart';
import 'icons.dart';
import 'keep_alive_dialog.dart';
import 'runtime_sheet.dart';
import 'scope.dart';
import 'session_screen.dart';
import 'strings.dart';
import 'theme.dart';
import 'widgets.dart';

enum AgentFilter { all, running, confirm, done, archived }

/// The "Chats" tab: device capsule, new-session entry, five-state filter (incl. archived),
/// pinned-in-progress + clean card list with rename/pin/archive/delete actions.
class SessionsTab extends StatefulWidget {
  const SessionsTab({
    super.key,
    this.filter,
    this.onFilterChanged,
    this.selectedSessionId,
    this.onSelectSession,
  });
  final AgentFilter? filter;
  final ValueChanged<AgentFilter>? onFilterChanged;
  final String? selectedSessionId;
  final ValueChanged<SessionSummary>? onSelectSession;

  @override
  State<SessionsTab> createState() => _SessionsTabState();
}

class _SessionsTabState extends State<SessionsTab> {
  AgentFilter _localFilter = AgentFilter.all;
  final _search = TextEditingController();
  final _searchFocus = FocusNode();
  String _query = '';
  String _projectFilter = '';
  bool _searching = false;
  bool _creatingSession = false;
  bool _keepAliveDialogScheduled = false;
  List<SessionSummary> _archived = const [];
  bool _loadingArchived = false;

  @override
  void dispose() {
    _search.dispose();
    _searchFocus.dispose();
    super.dispose();
  }

  void _openSearch() {
    setState(() => _searching = true);
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) _searchFocus.requestFocus();
    });
  }

  void _closeSearch() {
    _search.clear();
    FocusManager.instance.primaryFocus?.unfocus();
    setState(() {
      _query = '';
      _searching = false;
    });
  }

  AgentFilter get _filter => widget.filter ?? _localFilter;

  void _setFilter(AgentFilter f) {
    if (f == AgentFilter.archived) {
      unawaited(_loadArchived());
    }
    if (widget.onFilterChanged != null) {
      widget.onFilterChanged!(f);
    } else {
      setState(() => _localFilter = f);
    }
  }

  Future<void> _loadArchived() async {
    final client = AppScope.of(context).client;
    if (client.phase != Phase.online || _loadingArchived) return;
    setState(() => _loadingArchived = true);
    try {
      final list = await client.listSessionsWithOptions(includeArchived: true);
      if (!mounted) return;
      setState(() {
        _archived = list.where((x) => x.archived).toList();
        _loadingArchived = false;
      });
    } on Object {
      if (mounted) setState(() => _loadingArchived = false);
    }
  }

  static bool _keep(SessionSummary x, AgentFilter f) => switch (f) {
    AgentFilter.all => !x.archived,
    AgentFilter.running => !x.archived && x.status == SessionStatus.running && !x.needsYou,
    AgentFilter.confirm => !x.archived && x.needsYou,
    AgentFilter.done => !x.archived && !(x.status == SessionStatus.running || x.needsYou),
    AgentFilter.archived => x.archived,
  };

  bool _matchesSearchAndProject(SessionSummary x) {
    if (_projectFilter.isNotEmpty && x.projectId != _projectFilter) {
      return false;
    }
    final q = _query.trim().toLowerCase();
    if (q.isEmpty) return true;
    final title = x.title.toLowerCase();
    final backend = x.backend.toLowerCase();
    final label = backendName(x.backend).toLowerCase();
    final project = x.projectName.toLowerCase();
    final preview = x.lastMessage.toLowerCase();
    return title.contains(q) || backend.contains(q) || label.contains(q) || project.contains(q) || preview.contains(q);
  }

  String _activeProjectId(NomiClient client) {
    if (_projectFilter.isEmpty) return '';
    return client.sessions.any((x) => x.projectId == _projectFilter) ? _projectFilter : '';
  }

  Future<void> _handleNewSession(BuildContext context) async {
    final client = AppScope.of(context).client;
    final s = S.of(context);
    final messenger = ScaffoldMessenger.of(context);
    if (client.phase != Phase.online) {
      messenger.showSnackBar(SnackBar(content: Text(s.newSessionOnlineRequired)));
      return;
    }
    final projectId = _activeProjectId(client);
    if (projectId.isEmpty) {
      await showNewSessionSheet(context);
      return;
    }
    if (_creatingSession) return;
    _creatingSession = true;
    try {
      final created = await client.createSession(backend: 'api', projectId: projectId);
      if (!context.mounted) return;
      await push(context, SessionScreen(summary: created));
    } on RpcError catch (e) {
      if (!context.mounted) return;
      if (e.code == 'NOT_FOUND') {
        await push(
          context,
          ComingSoonScreen(
            title: s.newSession,
            icon: NomiIconData.messagePlus,
            body: s.newSessionSoon,
          ),
        );
        return;
      }
      messenger.showSnackBar(SnackBar(content: Text(s.sendError(e))));
    } on Object catch (e) {
      if (!context.mounted) return;
      messenger.showSnackBar(SnackBar(content: Text(s.sendError(e))));
    } finally {
      _creatingSession = false;
    }
  }

  Widget _buildHeader(BuildContext context, NomiClient client, S s, NomiColors c) {
    final showSearch = _searching && client.sessions.isNotEmpty;
    return Padding(
      padding: const EdgeInsets.fromLTRB(Space.page, Space.x1_5, Space.page, Space.x1_5),
      child: AnimatedSwitcher(
        duration: Motion.of(context, Motion.fast),
        child: showSearch
            ? ConstrainedBox(
                key: const ValueKey('header-search'),
                constraints: const BoxConstraints(minHeight: 36),
                child: Row(
                  children: [
                    Expanded(
                      child: TextField(
                        key: const Key('session-search'),
                        controller: _search,
                        focusNode: _searchFocus,
                        autofocus: true,
                        textInputAction: TextInputAction.search,
                        onChanged: (v) => setState(() => _query = v),
                        onTapOutside: (_) => FocusManager.instance.primaryFocus?.unfocus(),
                        style: context.type.subhead.copyWith(color: c.text),
                        decoration: InputDecoration(
                          hintText: s.searchSessionsHint,
                          hintStyle: context.type.subhead.copyWith(color: c.textTertiary),
                          isDense: true,
                          filled: true,
                          fillColor: c.surfaceMuted,
                          contentPadding: const EdgeInsets.symmetric(horizontal: Space.x3, vertical: Space.x1_5),
                          prefixIconConstraints: const BoxConstraints(minWidth: 32, minHeight: 32),
                          prefixIcon: Padding(
                            padding: const EdgeInsets.only(left: Space.x2_5, right: Space.x1),
                            child: NomiIcon(NomiIconData.search, size: IconSizes.sm, color: c.textTertiary),
                          ),
                          suffixIconConstraints: const BoxConstraints(minWidth: 30, minHeight: 30),
                          suffixIcon: _query.isNotEmpty
                              ? IconButton(
                                  key: const Key('session-search-clear'),
                                  tooltip: s.cancel,
                                  padding: EdgeInsets.zero,
                                  onPressed: () {
                                    _search.clear();
                                    FocusManager.instance.primaryFocus?.unfocus();
                                    setState(() => _query = '');
                                  },
                                  icon: NomiIcon(NomiIconData.x, size: IconSizes.xs, color: c.textSecondary),
                                )
                              : null,
                          border: OutlineInputBorder(
                            borderRadius: BorderRadius.circular(Radii.pill),
                            borderSide: BorderSide.none,
                          ),
                          enabledBorder: OutlineInputBorder(
                            borderRadius: BorderRadius.circular(Radii.pill),
                            borderSide: BorderSide.none,
                          ),
                          focusedBorder: OutlineInputBorder(
                            borderRadius: BorderRadius.circular(Radii.pill),
                            borderSide: BorderSide(color: c.accent.withValues(alpha: 0.45), width: 1),
                          ),
                        ),
                      ),
                    ),
                    const SizedBox(width: Space.x2),
                    Pressable(
                      onTap: _closeSearch,
                      borderRadius: BorderRadius.circular(Radii.sm),
                      child: Padding(
                        key: const Key('session-search-cancel'),
                        padding: const EdgeInsets.symmetric(horizontal: Space.x1_5, vertical: Space.x1_5),
                        child: Text(
                          s.cancel,
                          style: context.type.subhead.copyWith(color: c.accentText, fontWeight: FontWeight.w500),
                        ),
                      ),
                    ),
                  ],
                ),
              )
            : Row(
                key: const ValueKey('header-default'),
                children: [
                  Expanded(
                    child: Align(
                      alignment: Alignment.centerLeft,
                      child: DeviceCapsule(onTap: () => showDeviceSheet(context)),
                    ),
                  ),
                  const SizedBox(width: Space.x2),
                  if (client.sessions.isNotEmpty) ...[
                    Tooltip(
                      message: s.searchSessions,
                      child: Semantics(
                        button: true,
                        label: s.searchSessions,
                        child: Pressable(
                          onTap: _openSearch,
                          borderRadius: BorderRadius.circular(Radii.pill),
                          child: Container(
                            key: const Key('session-search-toggle'),
                            width: 32,
                            height: 32,
                            decoration: BoxDecoration(
                              color: c.surface,
                              shape: BoxShape.circle,
                              border: Border.all(color: c.cardBorder, width: 0.75),
                              boxShadow: c.subtleShadow,
                            ),
                            child: Center(
                              child: NomiIcon(NomiIconData.search, size: IconSizes.sm, color: c.textSecondary),
                            ),
                          ),
                        ),
                      ),
                    ),
                    const SizedBox(width: Space.x2),
                  ],
                  HeaderAction(
                    key: const Key('new-session'),
                    icon: NomiIconData.plus,
                    tooltip: s.newSession,
                    onTap: () => unawaited(_handleNewSession(context)),
                  ),
                ],
              ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final scope = AppScope.of(context);
    final client = scope.client;
    final liveActivity = scope.liveActivity;
    final s = S.of(context);
    final c = context.colors;
    return SafeArea(
      bottom: false,
      child: Column(
        children: [
          SignalBuilder(
            signal: client.changed,
            builder: (context) => _buildHeader(context, client, s, c),
          ),
          SignalBuilder(
            signal: client.changed,
            builder: (context) => client.phase == Phase.offline
                ? const Padding(
                    padding: EdgeInsets.fromLTRB(Space.page, 0, Space.page, Space.x2),
                    child: Align(alignment: Alignment.centerLeft, child: StatusLine()),
                  )
                : const SizedBox.shrink(),
          ),
          if (Platform.isAndroid && liveActivity != null && !scope.prefs.keepAliveGuideSeen)
            SignalBuilder(
              signal: client.changed,
              builder: (context) {
                if (client.phase == Phase.online &&
                    !scope.prefs.keepAliveGuideSeen &&
                    !liveActivity.ignoringBatteryOptimizations &&
                    !_keepAliveDialogScheduled) {
                  _keepAliveDialogScheduled = true;
                  WidgetsBinding.instance.addPostFrameCallback((_) async {
                    await liveActivity.refreshCapabilities();
                    if (!mounted ||
                        scope.prefs.keepAliveGuideSeen ||
                        liveActivity.ignoringBatteryOptimizations) {
                      return;
                    }
                    await showKeepAliveSetupDialog(this.context, markSeenOnDismiss: true);
                  });
                }
                return const SizedBox.shrink();
              },
            ),
          Expanded(
            child: SignalBuilder(
              signal: client.changed,
              builder: (context) {
                final all = client.sessions;
                if (all.isEmpty) {
                  if (client.phase == Phase.connecting || client.phase == Phase.loading) return const _ListSkeleton();
                  return RefreshIndicator(
                    onRefresh: () => refreshAll(client),
                    color: c.accent,
                    backgroundColor: c.surface,
                    child: LayoutBuilder(
                      builder: (context, box) => ListView(
                        children: [
                          SizedBox(
                            height: box.maxHeight * 0.85,
                            child: client.phase == Phase.offline
                                ? EmptyState(
                                    icon: NomiIconData.wifiOff,
                                    title: s.cannotReach,
                                    body: s.cannotReachBody,
                                    action: OutlinedButton(onPressed: client.resume, child: Text(s.retryNow)),
                                  )
                                : EmptyState(
                                    icon: NomiIconData.messages,
                                    title: s.noSessions,
                                    body: s.noSessionsBody,
                                    art: Art.homeMascot,
                                  ),
                          ),
                        ],
                      ),
                    ),
                  );
                }

                final runningCount = all.where((x) => x.status == SessionStatus.running && !x.needsYou).length;
                final confirmCount = all.where((x) => x.needsYou).length;
                final filter = _filter;

                final projects = <String, String>{};
                for (final x in all) {
                  if (x.projectId.isNotEmpty) {
                    projects.putIfAbsent(x.projectId, () => x.projectName.isNotEmpty ? x.projectName : x.projectId);
                  }
                }
                final activeProj = projects.containsKey(_projectFilter) ? _projectFilter : '';
                final hasExtraFilter = _query.trim().isNotEmpty || activeProj.isNotEmpty;

                final pinned = all.where((x) => !x.archived && (x.pinned || x.needsYou || x.status == SessionStatus.running)).toList();
                final recent = all.where((x) => !x.archived && !(x.pinned || x.needsYou || x.status == SessionStatus.running)).toList();
                final sourceList = filter == AgentFilter.archived ? _archived : all;
                final filtered = sourceList.where((x) => _keep(x, filter) && _matchesSearchAndProject(x)).toList();
                final hasProjectBar = projects.isNotEmpty;

                return Column(
                  children: [
                    _StatusFilterTabs(
                      filter: filter,
                      runningCount: runningCount,
                      confirmCount: confirmCount,
                      onChanged: _setFilter,
                    ),
                    Expanded(
                      child: RefreshIndicator(
                        onRefresh: () => refreshAll(client),
                        color: c.accent,
                        backgroundColor: c.surface,
                        child: filter == AgentFilter.all && !hasExtraFilter
                            ? ListView(
                                key: const Key('session-list'),
                                padding: const EdgeInsets.only(top: Space.x2_5, bottom: Space.x8),
                                children: [
                                  if (hasProjectBar) ...[
                                    _ProjectFilterBar(
                                      projects: projects,
                                      activeProj: activeProj,
                                      onSelected: (id) => setState(() => _projectFilter = id),
                                    ),
                                    const SizedBox(height: Space.x2_5),
                                  ],
                                  if (pinned.isNotEmpty) ...[
                                    Padding(
                                      padding: const EdgeInsets.symmetric(horizontal: Space.page),
                                      child: _SectionBar(
                                        title: s.pinnedSection,
                                        trailing: s.runningNow(pinned.length),
                                        accent: true,
                                      ),
                                    ),
                                    for (final x in pinned)
                                      Padding(
                                        padding: const EdgeInsets.fromLTRB(Space.page, 0, Space.page, Space.x2),
                                        child: SessionRow(
                                          session: x,
                                          highlight: true,
                                          selected: widget.selectedSessionId == x.id,
                                          onSelect: widget.onSelectSession,
                                          onActionDone: _loadArchived,
                                        ),
                                      ),
                                    const SizedBox(height: Space.x3),
                                  ],
                                  if (recent.isNotEmpty) ...[
                                    Padding(
                                      padding: const EdgeInsets.symmetric(horizontal: Space.page),
                                      child: _SectionBar(title: s.recentTimeline, trailing: s.sessionCount(all.length)),
                                    ),
                                    for (final x in recent)
                                      Padding(
                                        padding: const EdgeInsets.fromLTRB(Space.page, 0, Space.page, Space.x2),
                                        child: SessionRow(
                                          session: x,
                                          selected: widget.selectedSessionId == x.id,
                                          onSelect: widget.onSelectSession,
                                          onActionDone: _loadArchived,
                                        ),
                                      ),
                                  ],
                                  if (client.sessionsFromCache) const _CacheNote(),
                                ],
                              )
                            : ListView.builder(
                                key: const Key('session-list'),
                                padding: const EdgeInsets.only(top: Space.x2_5, bottom: Space.x8),
                                itemCount: (hasProjectBar ? 1 : 0) +
                                    (filtered.isEmpty ? 1 : filtered.length + (client.sessionsFromCache ? 1 : 0)),
                                itemBuilder: (context, i) {
                                  if (hasProjectBar && i == 0) {
                                    return Padding(
                                      padding: const EdgeInsets.only(bottom: Space.x2_5),
                                      child: _ProjectFilterBar(
                                        projects: projects,
                                        activeProj: activeProj,
                                        onSelected: (id) => setState(() => _projectFilter = id),
                                      ),
                                    );
                                  }
                                  final idx = hasProjectBar ? i - 1 : i;
                                  if (filtered.isEmpty) {
                                    final (icon, empty) = switch (filter) {
                                      AgentFilter.all => (NomiIconData.search, s.noMatchingSessions),
                                      AgentFilter.done => (NomiIconData.messages, s.noDone),
                                      AgentFilter.confirm => (NomiIconData.circleCheck, s.noConfirm),
                                      AgentFilter.running => (NomiIconData.messages, s.noRunning),
                                      AgentFilter.archived => (NomiIconData.archive, s.noSessions),
                                    };
                                    return Padding(
                                      padding: const EdgeInsets.fromLTRB(Space.page, Space.x10, Space.page, 0),
                                      child: EmptyState(icon: icon, title: empty),
                                    );
                                  }
                                  if (idx == filtered.length) return const _CacheNote();
                                  return Padding(
                                    padding: const EdgeInsets.fromLTRB(Space.page, 0, Space.page, Space.x2),
                                    child: SessionRow(
                                      session: filtered[idx],
                                      badge: true,
                                      highlight: filtered[idx].needsYou,
                                      selected: widget.selectedSessionId == filtered[idx].id,
                                      onSelect: widget.onSelectSession,
                                      onActionDone: _loadArchived,
                                    ),
                                  );
                                },
                              ),
                      ),
                    ),
                  ],
                );
              },
            ),
          ),
        ],
      ),
    );
  }
}

class _StatusFilterTabs extends StatelessWidget {
  const _StatusFilterTabs({
    required this.filter,
    required this.runningCount,
    required this.confirmCount,
    required this.onChanged,
  });

  final AgentFilter filter;
  final int runningCount;
  final int confirmCount;
  final ValueChanged<AgentFilter> onChanged;

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final c = context.colors;
    final t = context.type;
    final items = [
      (key: const Key('filter-all'), f: AgentFilter.all, label: s.filterAll, count: 0, accentBadge: false),
      (
        key: const Key('filter-running'),
        f: AgentFilter.running,
        label: s.filterRunning,
        count: runningCount,
        accentBadge: false,
      ),
      (
        key: const Key('filter-confirm'),
        f: AgentFilter.confirm,
        label: s.filterConfirm,
        count: confirmCount,
        accentBadge: true,
      ),
      (key: const Key('filter-done'), f: AgentFilter.done, label: s.filterDone, count: 0, accentBadge: false),
      (key: const Key('filter-archived'), f: AgentFilter.archived, label: s.filterArchived, count: 0, accentBadge: false),
    ];

    return Column(
      mainAxisSize: MainAxisSize.min,
      children: [
        Padding(
          padding: const EdgeInsets.symmetric(horizontal: Space.page),
          child: LayoutBuilder(
            builder: (context, box) {
              final tabW = box.maxWidth / items.length;
              final indicatorW = tabW < 24.0 ? tabW : 24.0;
              final indicatorLeft = tabW * filter.index + (tabW - indicatorW) / 2;
              return Stack(
                children: [
                  Row(
                    children: [
                      for (final item in items)
                        Expanded(
                          child: Pressable(
                            onTap: () => onChanged(item.f),
                            child: Container(
                              key: item.key,
                              padding: const EdgeInsets.symmetric(horizontal: 2, vertical: Space.x2),
                              alignment: Alignment.center,
                              child: Row(
                                mainAxisSize: MainAxisSize.min,
                                mainAxisAlignment: MainAxisAlignment.center,
                                children: [
                                  Flexible(
                                    child: Text(
                                      item.label,
                                      maxLines: 1,
                                      overflow: TextOverflow.ellipsis,
                                      style: t.subhead.copyWith(
                                        color: item.f == filter ? c.text : c.textSecondary,
                                        fontWeight: item.f == filter ? FontWeight.w600 : FontWeight.w500,
                                      ),
                                    ),
                                  ),
                                  if (item.count > 0) ...[
                                    const SizedBox(width: 4),
                                    item.accentBadge
                                        ? Container(
                                            padding: const EdgeInsets.symmetric(horizontal: 5, vertical: 1),
                                            decoration: BoxDecoration(
                                              color: c.accentSoft,
                                              borderRadius: BorderRadius.circular(Radii.pill),
                                            ),
                                            child: Text(
                                              '${item.count}',
                                              style: t.caption.copyWith(
                                                color: c.accentText,
                                                fontWeight: FontWeight.w600,
                                                height: 1.1,
                                              ),
                                            ),
                                          )
                                        : Text(
                                            '${item.count}',
                                            style: t.caption.copyWith(
                                              color: item.f == filter ? c.textSecondary : c.textTertiary,
                                              fontWeight: FontWeight.w600,
                                            ),
                                          ),
                                  ],
                                ],
                              ),
                            ),
                          ),
                        ),
                    ],
                  ),
                  AnimatedPositioned(
                    duration: Motion.of(context, Motion.normal),
                    curve: Motion.spring,
                    left: indicatorLeft,
                    bottom: 0,
                    width: indicatorW,
                    height: 2,
                    child: DecoratedBox(
                      decoration: BoxDecoration(
                        color: c.accent,
                        borderRadius: BorderRadius.circular(Radii.pill),
                      ),
                    ),
                  ),
                ],
              );
            },
          ),
        ),
        Container(height: Sizes.hairline, color: c.separator),
      ],
    );
  }
}

class _ProjectFilterBar extends StatelessWidget {
  const _ProjectFilterBar({
    required this.projects,
    required this.activeProj,
    required this.onSelected,
  });

  final Map<String, String> projects;
  final String activeProj;
  final ValueChanged<String> onSelected;

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    return SizedBox(
      height: 30,
      child: ListView(
        scrollDirection: Axis.horizontal,
        padding: const EdgeInsets.symmetric(horizontal: Space.page),
        children: [
          _ProjectFilterPill(
            key: const Key('project-filter-all'),
            label: s.allProjectsFilter,
            selected: activeProj.isEmpty,
            onTap: () => onSelected(''),
          ),
          for (final entry in projects.entries) ...[
            const SizedBox(width: Space.x1_5),
            _ProjectFilterPill(
              key: Key('project-filter-${entry.key}'),
              label: entry.value,
              icon: NomiIconData.folder,
              selected: activeProj == entry.key,
              onTap: () => onSelected(entry.key),
            ),
          ],
        ],
      ),
    );
  }
}

class _SectionBar extends StatelessWidget {
  const _SectionBar({required this.title, this.trailing, this.accent = false});
  final String title;
  final String? trailing;
  final bool accent;
  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    final t = context.type;
    return Padding(
      padding: const EdgeInsets.fromLTRB(Space.x1, 0, Space.x1, Space.x2),
      child: Row(
        children: [
          Expanded(
            child: Text(
              title,
              style: t.caption.copyWith(color: c.textSecondary, fontWeight: FontWeight.w600, letterSpacing: 0.4),
            ),
          ),
          if (trailing != null)
            Container(
              padding: const EdgeInsets.symmetric(horizontal: Space.x2, vertical: 2),
              decoration: BoxDecoration(
                color: accent ? c.accentSoft : Colors.transparent,
                borderRadius: BorderRadius.circular(Radii.pill),
              ),
              child: Text(
                trailing!,
                style: t.caption.copyWith(
                  color: accent ? c.accentText : c.textTertiary,
                  fontWeight: FontWeight.w600,
                ),
              ),
            ),
        ],
      ),
    );
  }
}

class _CacheNote extends StatelessWidget {
  const _CacheNote();
  @override
  Widget build(BuildContext context) => Padding(
    padding: const EdgeInsets.symmetric(vertical: Space.x3),
    child: Center(child: Text(S.of(context).fromCache, style: context.type.caption)),
  );
}

class _ListSkeleton extends StatelessWidget {
  const _ListSkeleton();
  @override
  Widget build(BuildContext context) => Skeleton(
    child: ListView.builder(
      key: const Key('session-skeleton'),
      physics: const NeverScrollableScrollPhysics(),
      padding: const EdgeInsets.fromLTRB(Space.page, Space.x2, Space.page, 0),
      itemCount: 6,
      itemBuilder: (context, i) => Padding(
        padding: const EdgeInsets.only(bottom: Space.x2),
        child: AppCard(
          padding: const EdgeInsets.symmetric(horizontal: Space.x3, vertical: Space.x2_5),
          child: Row(
            children: [
              const Bone(width: Sizes.avatar, height: Sizes.avatar, radius: Radii.sm),
              const SizedBox(width: Space.x2_5),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Bone(width: 120.0 + (i % 3) * 40, height: 13),
                    const SizedBox(height: Space.x2),
                    Bone(width: 80.0 + (i % 2) * 50, height: 10),
                  ],
                ),
              ),
              const Bone(width: 36, height: 10),
            ],
          ),
        ),
      ),
    ),
  );
}

NomiIconData sessionIcon(SessionSummary x) =>
    x.id.startsWith('t:') ? NomiIconData.terminal2 : NomiIconData.messageCircle;

/// One session as a crisp card: agent tile with status dot, title, status · agent, time or badge.
class SessionRow extends StatelessWidget {
  const SessionRow({
    super.key,
    required this.session,
    this.badge = false,
    this.highlight = false,
    this.selected = false,
    this.onSelect,
    this.onActionDone,
  });
  final SessionSummary session;
  final bool badge;
  final bool highlight;
  final bool selected;
  final ValueChanged<SessionSummary>? onSelect;
  final VoidCallback? onActionDone;

  Future<void> _showActions(BuildContext context) async {
    final s = S.of(context);
    final c = context.colors;
    final client = AppScope.of(context).client;
    if (client.phase != Phase.online) return;
    final action = await showModalBottomSheet<String>(
      context: context,
      backgroundColor: Colors.transparent,
      builder: (ctx) => SafeArea(
        child: Container(
          margin: const EdgeInsets.all(Space.x3),
          decoration: BoxDecoration(
            color: c.surface,
            borderRadius: BorderRadius.circular(Radii.xl),
          ),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              ListTile(
                leading: NomiIcon(NomiIconData.pencil, size: IconSizes.md, color: c.text),
                title: Text(s.renameSession),
                onTap: () => Navigator.pop(ctx, 'rename'),
              ),
              if (session.id.startsWith('c:')) ...[
                ListTile(
                  leading: NomiIcon(NomiIconData.pin, size: IconSizes.md, color: c.accentText),
                  title: Text(session.pinned ? s.unpinSession : s.pinSession),
                  onTap: () => Navigator.pop(ctx, 'pin'),
                ),
                ListTile(
                  leading: NomiIcon(NomiIconData.archive, size: IconSizes.md, color: c.text),
                  title: Text(session.archived ? s.unarchiveSession : s.archiveSession),
                  onTap: () => Navigator.pop(ctx, 'archive'),
                ),
              ],
              ListTile(
                leading: NomiIcon(NomiIconData.trash, size: IconSizes.md, color: c.danger),
                title: Text(s.deleteSession, style: TextStyle(color: c.danger)),
                onTap: () => Navigator.pop(ctx, 'delete'),
              ),
            ],
          ),
        ),
      ),
    );
    if (action == null || !context.mounted) return;
    try {
      switch (action) {
        case 'rename':
          final ctrl = TextEditingController(text: session.title);
          final nextTitle = await showDialog<String>(
            context: context,
            builder: (ctx) => AlertDialog(
              title: Text(s.renameSessionTitle),
              content: TextField(controller: ctrl, autofocus: true),
              actions: [
                TextButton(onPressed: () => Navigator.pop(ctx), child: Text(s.cancel)),
                FilledButton(onPressed: () => Navigator.pop(ctx, ctrl.text.trim()), child: Text(s.save)),
              ],
            ),
          );
          ctrl.dispose();
          if (nextTitle != null && nextTitle.isNotEmpty) {
            await client.renameSession(session.id, nextTitle);
          }
        case 'pin':
          await client.pinSession(session.id, !session.pinned);
        case 'archive':
          await client.archiveSession(session.id, !session.archived);
        case 'delete':
          final ok = await confirmAction(
            context,
            title: s.deleteSession,
            body: s.deleteSessionConfirm,
            action: s.deleteSession,
          );
          if (ok) await client.deleteSession(session.id);
      }
      onActionDone?.call();
    } on Object catch (e) {
      if (context.mounted) {
        ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(s.sendError(e))));
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final c = context.colors;
    final t = context.type;
    final x = session;
    final dot = x.needsYou
        ? c.accent
        : switch (x.status) {
            SessionStatus.running => c.success,
            SessionStatus.error => c.danger,
            _ => null,
          };
    final agent = backendName(x.backend);
    final label = statusLabel(s, x);
    final activeHighlight = highlight && x.needsYou;
    final showPill = badge || activeHighlight;
    final stamp = listTime(s, x.updatedAt);
    final rawPreview = x.lastMessage.trim();
    final previewText = rawPreview.isEmpty
        ? ''
        : (x.lastMessageRole == 'user' ? '${s.youPrefix}$rawPreview' : rawPreview);
    final meta = [
      if (x.projectName.isNotEmpty) x.projectName,
      if (agent.isNotEmpty) agent,
      if (stamp.isNotEmpty) stamp,
    ].join(' · ');
    return GestureDetector(
      onLongPress: () => unawaited(_showActions(context)),
      child: AppCard(
        key: Key('session-${x.id}'),
        onTap: () {
          if (onSelect != null) {
            onSelect!(x);
          } else {
            Navigator.of(context).push(MaterialPageRoute(builder: (_) => SessionScreen(summary: x)));
          }
        },
        padding: const EdgeInsets.symmetric(horizontal: Space.x3, vertical: Space.x2_5),
        color: (selected || activeHighlight) ? c.accentSoft : null,
        borderColor: (selected || activeHighlight) ? c.accent.withValues(alpha: selected ? 0.55 : 0.32) : null,
        child: Row(
        children: [
          AgentIcon(
            backend: x.backend,
            fallback: sessionIcon(x),
            dot: dot,
            dotKey: x.needsYou ? Key('needs-you-${x.id}') : null,
          ),
          const SizedBox(width: Space.x2_5),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  x.title.isEmpty ? s.untitled : x.title,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: t.rowTitle.copyWith(fontWeight: activeHighlight ? FontWeight.w600 : FontWeight.w500),
                ),
                if (previewText.isNotEmpty) ...[
                  const SizedBox(height: 2),
                  Text(
                    previewText,
                    key: Key('session-preview-${x.id}'),
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: t.footnote.copyWith(color: c.textSecondary),
                  ),
                ],
                if (showPill && meta.isNotEmpty) ...[
                  const SizedBox(height: 2),
                  Text(
                    meta,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: t.footnote.copyWith(
                      color: c.textTertiary,
                      fontFeatures: const [FontFeature.tabularFigures()],
                    ),
                  ),
                ] else if (!showPill) ...[
                  const SizedBox(height: 2),
                  Text.rich(
                    TextSpan(
                      children: [
                        TextSpan(
                          text: label,
                          style: x.needsYou
                              ? TextStyle(color: c.accentText, fontWeight: FontWeight.w600)
                              : (x.status == SessionStatus.running
                                    ? TextStyle(color: c.success, fontWeight: FontWeight.w500)
                                    : null),
                        ),
                        if (x.projectName.isNotEmpty) TextSpan(text: ' · ${x.projectName}'),
                        if (agent.isNotEmpty) TextSpan(text: ' · $agent'),
                      ],
                    ),
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: previewText.isNotEmpty ? t.footnote.copyWith(color: c.textTertiary) : t.footnote,
                  ),
                ],
              ],
            ),
          ),
          const SizedBox(width: Space.x2),
          if (x.pinned) ...[
            NomiIcon(NomiIconData.pin, size: 12, color: c.accentText),
            const SizedBox(width: Space.x1),
          ],
          if (x.unreadSwarmNotes > 0) ...[
            Container(
              key: Key('session-swarm-notify-${x.id}'),
              padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
              decoration: BoxDecoration(color: c.accentSoft, borderRadius: BorderRadius.circular(Radii.pill)),
              child: Row(
                mainAxisSize: MainAxisSize.min,
                children: [
                  NomiIcon(NomiIconData.bell, size: 11, color: c.accentText),
                  const SizedBox(width: 2),
                  Text('${x.unreadSwarmNotes}', style: t.caption.copyWith(color: c.accentText, fontWeight: FontWeight.w600)),
                ],
              ),
            ),
            const SizedBox(width: Space.x1),
          ],
          if (x.swarmActive) ...[
            Container(
              key: Key('session-swarm-badge-${x.id}'),
              padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
              decoration: BoxDecoration(color: c.accentSoft, borderRadius: BorderRadius.circular(Radii.pill)),
              child: Row(
                mainAxisSize: MainAxisSize.min,
                children: [
                  NomiIcon(NomiIconData.binaryTree2, size: 11, color: c.accentText),
                  if (x.swarmWorkers > 0) ...[
                    const SizedBox(width: 2),
                    Text('${x.swarmWorkers}', style: t.caption.copyWith(color: c.accentText, fontWeight: FontWeight.w600)),
                  ],
                ],
              ),
            ),
            const SizedBox(width: Space.x1),
          ] else if (x.joinable) ...[
            Container(
              key: Key('session-joinable-badge-${x.id}'),
              padding: const EdgeInsets.all(3),
              decoration: BoxDecoration(
                color: c.success.withValues(alpha: 0.14),
                borderRadius: BorderRadius.circular(Radii.pill),
              ),
              child: NomiIcon(NomiIconData.binaryTree2, size: 11, color: c.success),
            ),
            const SizedBox(width: Space.x1),
          ],
          if (showPill)
            Container(
              padding: const EdgeInsets.symmetric(horizontal: Space.x2, vertical: 2.5),
              decoration: BoxDecoration(
                color: activeHighlight ? c.accent : c.surfaceMuted,
                borderRadius: BorderRadius.circular(Radii.pill),
              ),
              child: Text(
                label,
                style: t.caption.copyWith(
                  color: activeHighlight ? c.onAccent : (x.needsYou ? c.accentText : c.textSecondary),
                  fontWeight: FontWeight.w600,
                ),
              ),
            )
          else
            Text(
              stamp,
              style: t.caption.copyWith(color: c.textTertiary, fontFeatures: const [FontFeature.tabularFigures()]),
            ),
        ],
      ),
    ),
    );
  }
}

class _ProjectFilterPill extends StatelessWidget {
  const _ProjectFilterPill({
    super.key,
    required this.label,
    this.icon,
    required this.selected,
    required this.onTap,
  });
  final String label;
  final NomiIconData? icon;
  final bool selected;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    final t = context.type;
    final fg = selected ? c.accentText : c.textSecondary;
    return Pressable(
      onTap: onTap,
      borderRadius: BorderRadius.circular(Radii.pill),
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: Space.x2_5, vertical: 4),
        decoration: BoxDecoration(
          color: selected ? c.accentSoft : c.surface,
          borderRadius: BorderRadius.circular(Radii.pill),
          border: Border.all(color: selected ? c.accent.withValues(alpha: 0.38) : c.cardBorder, width: 0.75),
        ),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            if (icon != null) ...[
              NomiIcon(icon!, size: 12, color: fg),
              const SizedBox(width: Space.x1),
            ],
            Text(
              label,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: t.caption.copyWith(
                color: fg,
                fontWeight: selected ? FontWeight.w600 : FontWeight.w500,
              ),
            ),
          ],
        ),
      ),
    );
  }
}
