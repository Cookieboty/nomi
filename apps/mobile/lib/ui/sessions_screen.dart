import 'dart:async';

import 'package:material_ui/material_ui.dart';

import '../core/client.dart';
import '../core/errors.dart';
import '../core/models.dart';
import 'chrome.dart';
import 'devices_screen.dart';
import 'format.dart';
import 'home_screen.dart';
import 'icons.dart';
import 'runtime_sheet.dart';
import 'scope.dart';
import 'session_screen.dart';
import 'strings.dart';
import 'theme.dart';
import 'widgets.dart';

enum AgentFilter { all, running, confirm, done }

/// The "Chats" tab: device capsule, new-session entry, four-state filter,
/// pinned-in-progress + clean card list.
class SessionsTab extends StatefulWidget {
  const SessionsTab({super.key, this.filter, this.onFilterChanged});
  final AgentFilter? filter;
  final ValueChanged<AgentFilter>? onFilterChanged;

  @override
  State<SessionsTab> createState() => _SessionsTabState();
}

class _SessionsTabState extends State<SessionsTab> {
  AgentFilter _localFilter = AgentFilter.all;
  final _search = TextEditingController();
  String _query = '';
  String _projectFilter = '';
  bool _creatingSession = false;

  @override
  void dispose() {
    _search.dispose();
    super.dispose();
  }

  AgentFilter get _filter => widget.filter ?? _localFilter;

  void _setFilter(AgentFilter f) {
    if (widget.onFilterChanged != null) {
      widget.onFilterChanged!(f);
    } else {
      setState(() => _localFilter = f);
    }
  }

  static bool _keep(SessionSummary x, AgentFilter f) => switch (f) {
    AgentFilter.all => true,
    AgentFilter.running => x.status == SessionStatus.running && !x.needsYou,
    AgentFilter.confirm => x.needsYou,
    AgentFilter.done => !(x.status == SessionStatus.running || x.needsYou),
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
    return title.contains(q) || backend.contains(q) || label.contains(q) || project.contains(q);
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

  @override
  Widget build(BuildContext context) {
    final client = AppScope.of(context).client;
    final s = S.of(context);
    final c = context.colors;
    return SafeArea(
      bottom: false,
      child: Column(
        children: [
          ShellHeader(
            title: s.sessions,
            subtitle: Text(
              s.sessionsSubtitle,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: context.type.footnote,
            ),
            onDeviceTap: () => showDeviceSheet(context),
            action: HeaderAction(
              key: const Key('new-session'),
              icon: NomiIconData.plus,
              tooltip: s.newSession,
              onTap: () => unawaited(_handleNewSession(context)),
            ),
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

                final pinned = all.where((x) => x.needsYou || x.status == SessionStatus.running).toList();
                final recent = all.where((x) => !(x.needsYou || x.status == SessionStatus.running)).toList();
                final filtered = all.where((x) => _keep(x, filter) && _matchesSearchAndProject(x)).toList();

                return Column(
                  children: [
                    Padding(
                      padding: const EdgeInsets.fromLTRB(Space.page, 0, Space.page, Space.x2),
                      child: SlidingSegmented(
                        labels: [
                          s.filterAll,
                          runningCount > 0 ? '${s.filterRunning} $runningCount' : s.filterRunning,
                          confirmCount > 0 ? '${s.filterConfirm} $confirmCount' : s.filterConfirm,
                          s.filterDone,
                        ],
                        index: filter.index,
                        keys: const [
                          Key('filter-all'),
                          Key('filter-running'),
                          Key('filter-confirm'),
                          Key('filter-done'),
                        ],
                        onChanged: (i) => _setFilter(AgentFilter.values[i]),
                      ),
                    ),
                    Padding(
                      padding: const EdgeInsets.fromLTRB(Space.page, 0, Space.page, Space.x2),
                      child: TextField(
                        key: const Key('session-search'),
                        controller: _search,
                        textInputAction: TextInputAction.search,
                        onChanged: (v) => setState(() => _query = v),
                        onTapOutside: (_) => FocusManager.instance.primaryFocus?.unfocus(),
                        style: context.type.subhead.copyWith(color: c.text),
                        decoration: InputDecoration(
                          hintText: s.searchSessionsHint,
                          hintStyle: context.type.subhead.copyWith(color: c.textTertiary),
                          isDense: true,
                          filled: true,
                          fillColor: c.surfaceMuted.withValues(alpha: 0.72),
                          contentPadding: const EdgeInsets.symmetric(horizontal: Space.x2_5, vertical: Space.x1_5),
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
                            borderRadius: BorderRadius.circular(Radii.sm),
                            borderSide: BorderSide(color: c.cardBorder, width: 0.75),
                          ),
                          enabledBorder: OutlineInputBorder(
                            borderRadius: BorderRadius.circular(Radii.sm),
                            borderSide: BorderSide(color: c.cardBorder, width: 0.75),
                          ),
                        ),
                      ),
                    ),
                    if (projects.isNotEmpty)
                      SizedBox(
                        height: 28,
                        child: ListView(
                          scrollDirection: Axis.horizontal,
                          padding: const EdgeInsets.fromLTRB(Space.page, 0, Space.page, Space.x1_5),
                          children: [
                            _ProjectFilterPill(
                              key: const Key('project-filter-all'),
                              label: s.allProjectsFilter,
                              selected: activeProj.isEmpty,
                              onTap: () => setState(() => _projectFilter = ''),
                            ),
                            for (final entry in projects.entries) ...[
                              const SizedBox(width: Space.x1_5),
                              _ProjectFilterPill(
                                key: Key('project-filter-${entry.key}'),
                                label: entry.value,
                                selected: activeProj == entry.key,
                                onTap: () => setState(() => _projectFilter = entry.key),
                              ),
                            ],
                          ],
                        ),
                      ),
                    Expanded(
                      child: RefreshIndicator(
                        onRefresh: () => refreshAll(client),
                        color: c.accent,
                        backgroundColor: c.surface,
                        child: filter == AgentFilter.all && !hasExtraFilter
                            ? ListView(
                                key: const Key('session-list'),
                                padding: const EdgeInsets.fromLTRB(Space.page, Space.x1, Space.page, Space.x8),
                                children: [
                                  if (pinned.isNotEmpty) ...[
                                    _SectionBar(
                                      title: s.pinnedSection,
                                      trailing: s.runningNow(pinned.length),
                                      accent: true,
                                    ),
                                    for (final x in pinned) ...[
                                      SessionRow(session: x, highlight: true),
                                      const SizedBox(height: Space.x2),
                                    ],
                                    const SizedBox(height: Space.x3),
                                  ],
                                  if (recent.isNotEmpty) ...[
                                    _SectionBar(title: s.recentTimeline, trailing: s.sessionCount(all.length)),
                                    for (final x in recent) ...[
                                      SessionRow(session: x),
                                      const SizedBox(height: Space.x2),
                                    ],
                                  ],
                                  if (client.sessionsFromCache) const _CacheNote(),
                                ],
                              )
                            : ListView.builder(
                                key: const Key('session-list'),
                                padding: const EdgeInsets.fromLTRB(Space.page, Space.x1, Space.page, Space.x8),
                                itemCount: filtered.isEmpty
                                    ? 1
                                    : filtered.length + (client.sessionsFromCache ? 1 : 0),
                                itemBuilder: (context, i) {
                                  if (filtered.isEmpty) {
                                    final empty = switch (filter) {
                                      AgentFilter.done => s.noDone,
                                      AgentFilter.confirm => s.noConfirm,
                                      _ => s.noRunning,
                                    };
                                    return Padding(
                                      padding: const EdgeInsets.only(top: Space.x10),
                                      child: EmptyState(
                                        icon: filter == AgentFilter.confirm
                                            ? NomiIconData.circleCheck
                                            : NomiIconData.messages,
                                        title: empty,
                                      ),
                                    );
                                  }
                                  if (i == filtered.length) return const _CacheNote();
                                  return Padding(
                                    padding: const EdgeInsets.only(bottom: Space.x2),
                                    child: SessionRow(session: filtered[i], badge: true, highlight: filtered[i].needsYou),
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
  const SessionRow({super.key, required this.session, this.badge = false, this.highlight = false});
  final SessionSummary session;
  final bool badge;
  final bool highlight;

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
    final meta = [
      if (x.projectName.isNotEmpty) x.projectName,
      if (agent.isNotEmpty) agent,
      if (stamp.isNotEmpty) stamp,
    ].join(' · ');
    return AppCard(
      key: Key('session-${x.id}'),
      onTap: () => Navigator.of(context).push(MaterialPageRoute(builder: (_) => SessionScreen(summary: x))),
      padding: const EdgeInsets.symmetric(horizontal: Space.x3, vertical: Space.x2_5),
      color: activeHighlight ? c.accentSoft : null,
      borderColor: activeHighlight ? c.accent.withValues(alpha: 0.32) : null,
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
                    style: t.footnote,
                  ),
                ],
              ],
            ),
          ),
          const SizedBox(width: Space.x2),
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
    );
  }
}

class _ProjectFilterPill extends StatelessWidget {
  const _ProjectFilterPill({super.key, required this.label, required this.selected, required this.onTap});
  final String label;
  final bool selected;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    final t = context.type;
    return Pressable(
      onTap: onTap,
      borderRadius: BorderRadius.circular(Radii.pill),
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: Space.x2_5, vertical: 2.5),
        decoration: BoxDecoration(
          color: selected ? c.accentSoft : c.surfaceMuted.withValues(alpha: 0.72),
          borderRadius: BorderRadius.circular(Radii.pill),
          border: Border.all(color: selected ? c.accent.withValues(alpha: 0.45) : c.cardBorder, width: 0.75),
        ),
        child: Text(
          label,
          maxLines: 1,
          overflow: TextOverflow.ellipsis,
          style: t.caption.copyWith(
            color: selected ? c.accentText : c.textSecondary,
            fontWeight: selected ? FontWeight.w600 : FontWeight.w500,
          ),
        ),
      ),
    );
  }
}
