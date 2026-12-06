import 'dart:async';

import 'package:material_ui/material_ui.dart';

import '../core/client.dart';
import '../core/errors.dart';
import '../core/models.dart';
import 'chrome.dart';
import 'haptics.dart';
import 'icons.dart';
import 'strings.dart';
import 'theme.dart';
import 'widgets.dart';

class FolderPickOutcome {
  const FolderPickOutcome({this.project, this.updatedSession, this.cleared = false});
  final ProjectOption? project;
  final SessionSummary? updatedSession;
  final bool cleared;
}

/// 打开电脑文件夹浏览器：有常用项目时默认直达单列快速选择，也可一键切到精简目录浏览。
Future<FolderPickOutcome?> showFolderBrowserSheet(
  BuildContext context, {
  required NomiClient client,
  String? sessionId,
  String currentProjectId = '',
  bool allowClear = false,
  ValueChanged<SessionSummary>? onSessionUpdated,
  ValueChanged<ProjectOption>? onCreateSessionWithProject,
}) async {
  return showModalBottomSheet<FolderPickOutcome>(
    context: context,
    backgroundColor: Colors.transparent,
    barrierColor: context.colors.text.withValues(alpha: 0.35),
    isScrollControlled: true,
    builder: (_) => _FolderBrowserSheet(
      client: client,
      sessionId: sessionId,
      currentProjectId: currentProjectId,
      allowClear: allowClear,
      onSessionUpdated: onSessionUpdated,
      onCreateSessionWithProject: onCreateSessionWithProject,
    ),
  );
}

class _FolderBrowserSheet extends StatefulWidget {
  const _FolderBrowserSheet({
    required this.client,
    this.sessionId,
    this.currentProjectId = '',
    this.allowClear = false,
    this.onSessionUpdated,
    this.onCreateSessionWithProject,
  });

  final NomiClient client;
  final String? sessionId;
  final String currentProjectId;
  final bool allowClear;
  final ValueChanged<SessionSummary>? onSessionUpdated;
  final ValueChanged<ProjectOption>? onCreateSessionWithProject;

  @override
  State<_FolderBrowserSheet> createState() => _FolderBrowserSheetState();
}

class _FolderBrowserSheetState extends State<_FolderBrowserSheet> {
  final _filterCtrl = TextEditingController();
  bool _loading = true;
  bool _submitting = false;
  bool _tabInitialized = false;
  bool _searchOpen = false;
  int _tab = 1; // 0 = 常用项目, 1 = 浏览目录
  String _error = '';
  WorkspaceDirsResult? _dirs;
  ProjectOption? _blockedNewProject;

  @override
  void initState() {
    super.initState();
    _filterCtrl.addListener(() => setState(() {}));
    WidgetsBinding.instance.addPostFrameCallback((_) => _loadDir(''));
  }

  @override
  void dispose() {
    _filterCtrl.dispose();
    super.dispose();
  }

  Future<void> _loadDir(String path) async {
    if (!mounted) return;
    setState(() {
      _loading = true;
      _error = '';
      _blockedNewProject = null;
    });
    try {
      final res = await widget.client.listWorkspaceDirs(path: path);
      if (!mounted) return;
      _filterCtrl.clear();
      setState(() {
        _dirs = res;
        _loading = false;
        if (!_tabInitialized) {
          _tabInitialized = true;
          _tab = res.projects.isNotEmpty ? 0 : 1;
        }
      });
    } on RpcError catch (e) {
      if (!mounted) return;
      setState(() {
        _loading = false;
        _error = e.message.isNotEmpty ? e.message : S.of(context).folderLoadFailed;
      });
    } on Object {
      if (!mounted) return;
      setState(() {
        _loading = false;
        _error = S.of(context).folderLoadFailed;
      });
    }
  }

  Future<void> _selectProject(ProjectOption? proj) async {
    if (_submitting) return;
    unawaited(NomiHaptics.selection());
    setState(() {
      _submitting = true;
      _error = '';
      _blockedNewProject = null;
    });
    try {
      if (widget.sessionId != null && widget.sessionId!.isNotEmpty) {
        final updated = await widget.client.setSessionProject(
          sessionId: widget.sessionId!,
          projectId: proj?.id ?? '',
        );
        if (!mounted) return;
        widget.onSessionUpdated?.call(updated);
        Navigator.of(context).pop(
          FolderPickOutcome(project: proj, updatedSession: updated, cleared: proj == null),
        );
        return;
      }
      if (!mounted) return;
      Navigator.of(context).pop(FolderPickOutcome(project: proj, cleared: proj == null));
    } on RpcError catch (e) {
      if (!mounted) return;
      setState(() {
        _submitting = false;
        _error = e.message.isNotEmpty ? e.message : S.of(context).folderLoadFailed;
        if (proj != null && widget.onCreateSessionWithProject != null) {
          _blockedNewProject = proj;
        }
      });
    } on Object {
      if (!mounted) return;
      setState(() {
        _submitting = false;
        _error = S.of(context).folderLoadFailed;
      });
    }
  }

  Future<void> _selectCurrentFolder() async {
    final dirs = _dirs;
    if (dirs == null || !dirs.canSelect || dirs.currentPath.isEmpty || _submitting) return;
    unawaited(NomiHaptics.medium());
    setState(() {
      _submitting = true;
      _error = '';
      _blockedNewProject = null;
    });
    try {
      final proj = await widget.client.pickWorkspaceDir(path: dirs.currentPath);
      if (!mounted) return;
      if (widget.sessionId != null && widget.sessionId!.isNotEmpty) {
        try {
          final updated = await widget.client.setSessionProject(
            sessionId: widget.sessionId!,
            projectId: proj.id,
          );
          if (!mounted) return;
          widget.onSessionUpdated?.call(updated);
          Navigator.of(context).pop(FolderPickOutcome(project: proj, updatedSession: updated));
          return;
        } on RpcError catch (e) {
          if (!mounted) return;
          setState(() {
            _submitting = false;
            _error = e.message.isNotEmpty ? e.message : S.of(context).folderLoadFailed;
            if (widget.onCreateSessionWithProject != null) {
              _blockedNewProject = proj;
            }
          });
          return;
        }
      }
      Navigator.of(context).pop(FolderPickOutcome(project: proj));
    } on RpcError catch (e) {
      if (!mounted) return;
      setState(() {
        _submitting = false;
        _error = e.message.isNotEmpty ? e.message : S.of(context).folderLoadFailed;
      });
    } on Object {
      if (!mounted) return;
      setState(() {
        _submitting = false;
        _error = S.of(context).folderLoadFailed;
      });
    }
  }

  void _toggleSearch() {
    setState(() {
      _searchOpen = !_searchOpen;
      if (!_searchOpen) _filterCtrl.clear();
    });
  }

  void _switchTab(int next) {
    if (_tab == next) return;
    unawaited(NomiHaptics.selection());
    setState(() {
      _tab = next;
      _error = '';
      _blockedNewProject = null;
      _filterCtrl.clear();
    });
  }

  static String _compactPath(String raw) {
    if (raw.isEmpty) return '';
    final normalized = raw.replaceAll('\\', '/');
    final homeMatch = RegExp(r'^/(?:Users|home)/[^/]+').firstMatch(normalized);
    if (homeMatch != null) {
      final tail = normalized.substring(homeMatch.end);
      return tail.isEmpty ? '~' : '~$tail';
    }
    return raw;
  }

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final c = context.colors;
    final t = context.type;
    final dirs = _dirs;
    final q = _filterCtrl.text.trim().toLowerCase();
    final savedProjects = dirs?.projects ?? const <ProjectOption>[];
    final hasSavedTab = savedProjects.isNotEmpty;
    final showSavedPane = hasSavedTab && _tab == 0;

    final filteredProjects = savedProjects.where((p) {
      if (q.isEmpty) return true;
      return p.displayName.toLowerCase().contains(q) || p.folder.toLowerCase().contains(q);
    }).toList();

    final entries = (dirs?.entries ?? const <WorkspaceDirEntry>[]).where((e) {
      if (q.isEmpty) return true;
      return e.name.toLowerCase().contains(q);
    }).toList();

    final height = MediaQuery.sizeOf(context).height * 0.76;

    return Padding(
      padding: EdgeInsets.only(bottom: MediaQuery.viewInsetsOf(context).bottom),
      child: SizedBox(
        height: height,
        child: Container(
          key: const Key('folder-browser-sheet'),
          decoration: BoxDecoration(
            color: c.surface,
            borderRadius: const BorderRadius.vertical(top: Radius.circular(Radii.xl)),
            border: Border(top: BorderSide(color: c.cardBorder, width: 0.75)),
          ),
          child: SafeArea(
            top: false,
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                const SizedBox(height: Space.x2),
                Center(
                  child: Container(
                    width: 32,
                    height: 3.5,
                    decoration: BoxDecoration(
                      color: c.border,
                      borderRadius: BorderRadius.circular(Radii.pill),
                    ),
                  ),
                ),
                Padding(
                  padding: const EdgeInsets.fromLTRB(Space.page, Space.x2, Space.x3, Space.x2),
                  child: Row(
                    children: [
                      Expanded(child: Text(s.folderPickerTitle, style: t.headline)),
                      if (_loading || _submitting)
                        const Padding(
                          padding: EdgeInsets.only(right: Space.x2),
                          child: SizedBox(width: 16, height: 16, child: CircularProgressIndicator(strokeWidth: 2)),
                        ),
                      Tooltip(
                        message: s.folderSearchHint,
                        child: Pressable(
                          onTap: _toggleSearch,
                          borderRadius: BorderRadius.circular(Radii.pill),
                          child: Container(
                            key: const Key('folder-search-toggle'),
                            width: 32,
                            height: 32,
                            decoration: BoxDecoration(
                              color: _searchOpen ? c.accentSoft : c.surface,
                              shape: BoxShape.circle,
                              border: Border.all(
                                color: _searchOpen ? c.accent.withValues(alpha: 0.45) : c.cardBorder,
                                width: 0.75,
                              ),
                            ),
                            child: Center(
                              child: NomiIcon(
                                NomiIconData.search,
                                size: IconSizes.sm,
                                color: _searchOpen ? c.accentText : c.textSecondary,
                              ),
                            ),
                          ),
                        ),
                      ),
                      const SizedBox(width: Space.x1_5),
                      RoundIconButton(
                        key: const Key('folder-browser-close'),
                        icon: NomiIconData.x,
                        tooltip: s.back,
                        size: 32,
                        onPressed: () => Navigator.of(context).maybePop(),
                      ),
                    ],
                  ),
                ),
                if (hasSavedTab)
                  Padding(
                    padding: const EdgeInsets.fromLTRB(Space.page, 0, Space.page, Space.x2),
                    child: SlidingSegmented(
                      labels: ['${s.folderSavedProjects} (${savedProjects.length})', s.folderBrowseTab],
                      keys: const [Key('folder-tab-saved'), Key('folder-tab-browse')],
                      index: showSavedPane ? 0 : 1,
                      onChanged: _switchTab,
                    ),
                  ),
                if (_searchOpen)
                  Padding(
                    padding: const EdgeInsets.fromLTRB(Space.page, 0, Space.page, Space.x2),
                    child: Container(
                      height: 36,
                      padding: const EdgeInsets.symmetric(horizontal: Space.x2_5),
                      decoration: BoxDecoration(
                        color: c.surfaceMuted,
                        borderRadius: BorderRadius.circular(Radii.sm),
                        border: Border.all(color: c.cardBorder, width: 0.75),
                      ),
                      child: Row(
                        children: [
                          NomiIcon(NomiIconData.search, size: IconSizes.sm, color: c.textTertiary),
                          const SizedBox(width: Space.x2),
                          Expanded(
                            child: TextField(
                              key: const Key('folder-filter-field'),
                              controller: _filterCtrl,
                              autofocus: true,
                              style: t.callout,
                              decoration: InputDecoration(
                                hintText: s.folderSearchHint,
                                hintStyle: t.callout.copyWith(color: c.textTertiary),
                                border: InputBorder.none,
                                isDense: true,
                                contentPadding: const EdgeInsets.symmetric(vertical: 7),
                              ),
                            ),
                          ),
                          if (_filterCtrl.text.isNotEmpty)
                            GestureDetector(
                              onTap: _filterCtrl.clear,
                              child: NomiIcon(NomiIconData.x, size: IconSizes.xs, color: c.textTertiary),
                            ),
                        ],
                      ),
                    ),
                  ),
                if (!showSavedPane) _buildBrowseNavBar(context, dirs),
                if (_error.isNotEmpty)
                  Padding(
                    padding: const EdgeInsets.fromLTRB(Space.page, 0, Space.page, Space.x2),
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.stretch,
                      children: [
                        Notice(text: _error, danger: true),
                        if (_blockedNewProject != null && widget.onCreateSessionWithProject != null) ...[
                          const SizedBox(height: Space.x1_5),
                          OutlinedButton.icon(
                            key: const Key('folder-create-session-fallback'),
                            onPressed: () {
                              final proj = _blockedNewProject!;
                              Navigator.of(context).pop();
                              widget.onCreateSessionWithProject!(proj);
                            },
                            icon: NomiIcon(NomiIconData.messagePlus, size: IconSizes.sm, color: c.accentText),
                            label: Text(s.folderCreateNewSession),
                          ),
                        ],
                      ],
                    ),
                  ),
                Expanded(
                  child: showSavedPane
                      ? _buildSavedProjectsPane(context, filteredProjects, query: q)
                      : _buildBrowseEntriesPane(context, dirs, entries, hasSavedTab: hasSavedTab),
                ),
                if (!showSavedPane) _buildBrowseFooter(context, dirs),
              ],
            ),
          ),
        ),
      ),
    );
  }

  Widget _buildBrowseNavBar(BuildContext context, WorkspaceDirsResult? dirs) {
    final s = S.of(context);
    final c = context.colors;
    final t = context.type;
    final canUp = dirs != null && dirs.parentPath.isNotEmpty && !_loading;
    final shortcuts = dirs?.shortcuts ?? const <WorkspaceShortcut>[];

    return Padding(
      padding: const EdgeInsets.fromLTRB(Space.page, 0, Space.page, Space.x2),
      child: SizedBox(
        height: 36,
        child: Row(
          children: [
            Tooltip(
              message: s.folderUpLevel,
              child: Pressable(
                onTap: canUp ? () => unawaited(_loadDir(dirs.parentPath)) : () {},
                borderRadius: BorderRadius.circular(Radii.sm),
                child: Container(
                  key: const Key('folder-up-btn'),
                  width: 32,
                  height: 32,
                  decoration: BoxDecoration(
                    color: c.surfaceMuted,
                    borderRadius: BorderRadius.circular(Radii.sm),
                    border: Border.all(color: c.cardBorder, width: 0.75),
                  ),
                  child: Center(
                    child: NomiIcon(
                      NomiIconData.chevronLeft,
                      size: IconSizes.sm,
                      color: canUp ? c.text : c.textTertiary,
                    ),
                  ),
                ),
              ),
            ),
            const SizedBox(width: Space.x1_5),
            Expanded(
              child: Container(
                height: 32,
                alignment: Alignment.centerLeft,
                padding: const EdgeInsets.symmetric(horizontal: Space.x2_5),
                decoration: BoxDecoration(
                  color: c.surfaceMuted.withValues(alpha: 0.65),
                  borderRadius: BorderRadius.circular(Radii.sm),
                  border: Border.all(color: c.cardBorder, width: 0.75),
                ),
                child: Text(
                  dirs?.displayPath.isNotEmpty == true ? dirs!.displayPath : '…',
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: t.mono.copyWith(fontSize: 12.5, color: c.text),
                ),
              ),
            ),
            if (shortcuts.isNotEmpty) ...[
              const SizedBox(width: Space.x1_5),
              PopupMenuButton<String>(
                key: const Key('folder-shortcuts-menu'),
                tooltip: s.folderQuickLocations,
                enabled: !_loading,
                padding: EdgeInsets.zero,
                onSelected: (path) => unawaited(_loadDir(path)),
                itemBuilder: (context) => [
                  for (final sc in shortcuts)
                    PopupMenuItem<String>(
                      key: Key('folder-shortcut-${sc.name}'),
                      value: sc.path,
                      child: Row(
                        mainAxisSize: MainAxisSize.min,
                        children: [
                          NomiIcon(NomiIconData.folderOpen, size: IconSizes.sm, color: c.accentText),
                          const SizedBox(width: Space.x2),
                          Text(sc.name, style: t.callout),
                        ],
                      ),
                    ),
                ],
                child: Container(
                  height: 32,
                  padding: const EdgeInsets.symmetric(horizontal: Space.x2),
                  decoration: BoxDecoration(
                    color: c.surfaceMuted,
                    borderRadius: BorderRadius.circular(Radii.sm),
                    border: Border.all(color: c.cardBorder, width: 0.75),
                  ),
                  child: Row(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      NomiIcon(NomiIconData.folderOpen, size: IconSizes.sm, color: c.textSecondary),
                      const SizedBox(width: 2),
                      NomiIcon(NomiIconData.chevronDown, size: IconSizes.xs, color: c.textTertiary),
                    ],
                  ),
                ),
              ),
            ],
          ],
        ),
      ),
    );
  }

  Widget _buildSavedProjectsPane(
    BuildContext context,
    List<ProjectOption> projects, {
    required String query,
  }) {
    final s = S.of(context);
    final c = context.colors;
    final t = context.type;

    final rows = <Widget>[
      if (widget.allowClear && query.isEmpty)
        _FlatActionRow(
          key: const Key('folder-clear-project'),
          icon: NomiIconData.messageCircle,
          iconColor: c.textSecondary,
          title: s.noProjectOption,
          selected: widget.currentProjectId.isEmpty,
          onTap: _submitting ? () {} : () => unawaited(_selectProject(null)),
        ),
      for (final p in projects)
        _FlatActionRow(
          key: Key('folder-saved-${p.id}'),
          icon: NomiIconData.folder,
          iconColor: widget.currentProjectId == p.id ? c.accentText : c.textSecondary,
          title: p.displayName,
          subtitle: p.folder.isNotEmpty && p.folder != p.displayName ? _compactPath(p.folder) : '',
          selected: widget.currentProjectId == p.id,
          onTap: _submitting ? () {} : () => unawaited(_selectProject(p)),
        ),
      if (query.isEmpty)
        _FlatActionRow(
          key: const Key('folder-browse-other'),
          icon: NomiIconData.folderOpen,
          iconColor: c.accentText,
          title: s.folderBrowseComputer,
          trailingIcon: NomiIconData.chevronRight,
          onTap: () => _switchTab(1),
        ),
    ];

    if (rows.isEmpty) {
      return Center(
        child: Text(
          s.folderEmpty,
          style: t.footnote.copyWith(color: c.textSecondary),
        ),
      );
    }

    return ListView.separated(
      padding: const EdgeInsets.only(bottom: Space.x3),
      itemCount: rows.length,
      separatorBuilder: (_, _) => Divider(
        height: 1,
        thickness: Sizes.hairline,
        indent: Space.page + IconSizes.md + Space.x2_5,
        endIndent: Space.page,
        color: c.cardBorder,
      ),
      itemBuilder: (_, idx) => rows[idx],
    );
  }

  Widget _buildBrowseEntriesPane(
    BuildContext context,
    WorkspaceDirsResult? dirs,
    List<WorkspaceDirEntry> entries, {
    required bool hasSavedTab,
  }) {
    final s = S.of(context);
    final c = context.colors;
    final t = context.type;

    if (_loading && dirs == null) {
      return const Center(child: CircularProgressIndicator());
    }

    final showInlineClear = !hasSavedTab && widget.allowClear;
    if (entries.isEmpty && !showInlineClear) {
      return Center(
        child: Text(
          s.folderEmpty,
          style: t.footnote.copyWith(color: c.textSecondary),
        ),
      );
    }

    final totalCount = entries.length + (showInlineClear ? 1 : 0);
    return ListView.separated(
      padding: const EdgeInsets.only(bottom: Space.x3),
      itemCount: totalCount,
      separatorBuilder: (_, _) => Divider(
        height: 1,
        thickness: Sizes.hairline,
        indent: Space.page + IconSizes.md + Space.x2_5,
        endIndent: Space.page,
        color: c.cardBorder,
      ),
      itemBuilder: (context, idx) {
        if (showInlineClear && idx == 0) {
          return _FlatActionRow(
            key: const Key('folder-clear-project'),
            icon: NomiIconData.messageCircle,
            iconColor: c.textSecondary,
            title: s.noProjectOption,
            selected: widget.currentProjectId.isEmpty,
            onTap: _submitting ? () {} : () => unawaited(_selectProject(null)),
          );
        }
        final entry = entries[idx - (showInlineClear ? 1 : 0)];
        return Pressable(
          onTap: _loading ? () {} : () => unawaited(_loadDir(entry.path)),
          child: Container(
            key: Key('folder-entry-${entry.name}'),
            padding: const EdgeInsets.symmetric(horizontal: Space.page, vertical: 11),
            child: Row(
              children: [
                NomiIcon(
                  entry.isGit ? NomiIconData.gitBranch : NomiIconData.folder,
                  size: IconSizes.md,
                  color: entry.isGit ? c.accentText : c.textSecondary,
                ),
                const SizedBox(width: Space.x2_5),
                Expanded(
                  child: Text(
                    entry.name,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: t.body.copyWith(fontSize: 14, fontWeight: FontWeight.w500),
                  ),
                ),
                if (entry.isSavedProject) ...[
                  Container(
                    padding: const EdgeInsets.symmetric(horizontal: Space.x1_5, vertical: 1.5),
                    decoration: BoxDecoration(
                      color: c.accentSoft,
                      borderRadius: BorderRadius.circular(Radii.pill),
                    ),
                    child: Text(
                      s.folderAddedBadge,
                      style: t.caption.copyWith(
                        color: c.accentText,
                        fontSize: 10.5,
                        fontWeight: FontWeight.w600,
                      ),
                    ),
                  ),
                  const SizedBox(width: Space.x1_5),
                ],
                NomiIcon(NomiIconData.chevronRight, size: IconSizes.sm, color: c.textTertiary),
              ],
            ),
          ),
        );
      },
    );
  }

  Widget _buildBrowseFooter(BuildContext context, WorkspaceDirsResult? dirs) {
    final s = S.of(context);
    final c = context.colors;
    final t = context.type;
    final canSelect = dirs != null && dirs.canSelect && !_submitting && !_loading;

    return Container(
      padding: const EdgeInsets.fromLTRB(Space.page, Space.x2_5, Space.page, Space.x2_5),
      decoration: BoxDecoration(
        color: c.surface,
        border: Border(top: BorderSide(color: c.cardBorder, width: 0.75)),
      ),
      child: Row(
        children: [
          Expanded(
            child: dirs != null && dirs.canSelect
                ? Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      Text(
                        dirs.currentFolderName,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: t.callout.copyWith(fontSize: 13, fontWeight: FontWeight.w600),
                      ),
                      if (dirs.displayPath.isNotEmpty)
                        Text(
                          dirs.displayPath,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: t.caption.copyWith(fontSize: 11.5, color: c.textTertiary),
                        ),
                    ],
                  )
                : Text(
                    dirs?.selectReason.isNotEmpty == true ? dirs!.selectReason : s.folderSelectPrompt,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: t.caption.copyWith(color: c.textSecondary),
                  ),
          ),
          const SizedBox(width: Space.x3),
          FilledButton(
            key: const Key('folder-confirm-select'),
            style: FilledButton.styleFrom(
              minimumSize: const Size(0, Sizes.buttonSm),
              padding: const EdgeInsets.symmetric(horizontal: Space.x3_5, vertical: Space.x2),
            ),
            onPressed: canSelect ? () => unawaited(_selectCurrentFolder()) : null,
            child: Text(s.folderUseCurrent),
          ),
        ],
      ),
    );
  }
}

class _FlatActionRow extends StatelessWidget {
  const _FlatActionRow({
    super.key,
    required this.icon,
    required this.iconColor,
    required this.title,
    this.subtitle = '',
    this.selected = false,
    this.trailingIcon,
    required this.onTap,
  });

  final NomiIconData icon;
  final Color iconColor;
  final String title;
  final String subtitle;
  final bool selected;
  final NomiIconData? trailingIcon;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    final t = context.type;

    return Pressable(
      onTap: onTap,
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: Space.page, vertical: 11),
        child: Row(
          children: [
            NomiIcon(icon, size: IconSizes.md, color: iconColor),
            const SizedBox(width: Space.x2_5),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                mainAxisSize: MainAxisSize.min,
                children: [
                  Text(
                    title,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: t.body.copyWith(
                      fontSize: 14,
                      fontWeight: selected ? FontWeight.w600 : FontWeight.w500,
                      color: selected ? c.accentText : c.text,
                    ),
                  ),
                  if (subtitle.isNotEmpty)
                    Text(
                      subtitle,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: t.caption.copyWith(fontSize: 11.5, color: c.textTertiary),
                    ),
                ],
              ),
            ),
            if (selected)
              NomiIcon(NomiIconData.check, size: IconSizes.sm, color: c.accentText)
            else if (trailingIcon != null)
              NomiIcon(trailingIcon!, size: IconSizes.sm, color: c.textTertiary),
          ],
        ),
      ),
    );
  }
}
