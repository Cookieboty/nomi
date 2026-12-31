import 'dart:async';

import 'package:material_ui/material_ui.dart';

import '../core/errors.dart';
import '../core/models.dart';
import '../core/session_stream.dart';
import 'chrome.dart';
import 'folder_browser_sheet.dart';
import 'icons.dart';
import 'scope.dart';
import 'session_screen.dart';
import 'strings.dart';
import 'theme.dart';
import 'widgets.dart';

/// Opens a bottom sheet to switch the current session's backend runtime (and bind a project if needed).
Future<bool> showSwitchRuntimeSheet(
  BuildContext context, {
  required SessionSummary summary,
  SessionStream? stream,
}) async {
  final s = S.of(context);
  final result = await showModalBottomSheet<Object?>(
    context: context,
    backgroundColor: Colors.transparent,
    barrierColor: context.colors.text.withValues(alpha: 0.35),
    isScrollControlled: true,
    builder: (_) => _RuntimePickerSheet(
      sheetKey: const Key('runtime-switch-sheet'),
      sessionId: summary.id,
      initialBackend: summary.backend,
    ),
  );
  if (result == 'not_found' && context.mounted) {
    ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(s.runtimeNeedsDesktopUpgrade)));
    return false;
  }
  if (result is SessionSummary && context.mounted) {
    if (stream != null) {
      stream.summary = result;
      stream.changed.notify();
    }
    ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(s.runtimeSwitchedNotice)));
    return true;
  }
  return false;
}

/// Opens a bottom sheet to pick a runtime and project to create a new session;
/// falls back to [ComingSoonScreen] when talking to an older desktop without `sessions.runtimes`.
Future<void> showNewSessionSheet(BuildContext context) async {
  final s = S.of(context);
  final result = await showModalBottomSheet<Object?>(
    context: context,
    backgroundColor: Colors.transparent,
    barrierColor: context.colors.text.withValues(alpha: 0.35),
    isScrollControlled: true,
    builder: (_) => const _RuntimePickerSheet(
      sheetKey: Key('new-session-sheet'),
    ),
  );
  if (!context.mounted) return;
  if (result == 'not_found') {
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
  if (result is SessionSummary) {
    await push(context, SessionScreen(summary: result));
  }
}

class _RuntimePickerSheet extends StatefulWidget {
  const _RuntimePickerSheet({
    required this.sheetKey,
    this.sessionId,
    this.initialBackend = '',
  });
  final Key sheetKey;
  final String? sessionId;
  final String initialBackend;

  bool get isCreate => sessionId == null || sessionId!.isEmpty;

  @override
  State<_RuntimePickerSheet> createState() => _RuntimePickerSheetState();
}

class _RuntimePickerSheetState extends State<_RuntimePickerSheet> {
  final _title = TextEditingController();
  bool _loading = true;
  bool _submitting = false;
  String _error = '';
  SessionRuntimes? _info;
  String _selectedBackend = 'api';
  String _selectedProject = '';
  bool _projectPickerOpen = false;
  final List<ProjectOption> _extraProjects = [];

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) => _load());
  }

  @override
  void dispose() {
    _title.dispose();
    super.dispose();
  }

  Future<void> _load() async {
    if (!mounted) return;
    final client = AppScope.of(context).client;
    final s = S.of(context);
    setState(() {
      _loading = true;
      _error = '';
    });
    try {
      final info = await client.getSessionRuntimes(widget.sessionId);
      if (!mounted) return;
      final cur = info.current.isNotEmpty
          ? info.current
          : (widget.initialBackend.isNotEmpty ? widget.initialBackend : 'api');
      final firstAvailable = info.runtimes.where((r) => r.available).firstOrNull?.id;
      final selectedBackend = info.runtimes.any((r) => r.id == cur) ? cur : (firstAvailable ?? cur);
      final selectedOpt = info.runtimes.where((r) => r.id == selectedBackend).firstOrNull;
      final mustPickProject = !widget.isCreate || (selectedOpt?.requiresProject == true);
      setState(() {
        _info = info;
        _selectedBackend = selectedBackend;
        _selectedProject = info.projectId.isNotEmpty
            ? info.projectId
            : (mustPickProject && info.projects.isNotEmpty ? info.projects.first.id : '');
        _loading = false;
      });
    } on RpcError catch (e) {
      if (!mounted) return;
      if (e.code == 'NOT_FOUND') {
        Navigator.of(context).pop('not_found');
        return;
      }
      setState(() {
        _loading = false;
        _error = e.message.isNotEmpty ? e.message : s.runtimeLoadFailed;
      });
    } on Object {
      if (!mounted) return;
      setState(() {
        _loading = false;
        _error = s.runtimeLoadFailed;
      });
    }
  }

  RuntimeOption? get _selectedOption {
    final info = _info;
    if (info == null) return null;
    for (final r in info.runtimes) {
      if (r.id == _selectedBackend) return r;
    }
    return null;
  }

  Future<void> _openFolderBrowser() async {
    if (_submitting) return;
    final outcome = await showFolderBrowserSheet(
      context,
      client: AppScope.of(context).client,
      currentProjectId: _selectedProject,
    );
    if (!mounted || outcome?.project == null) return;
    final p = outcome!.project!;
    setState(() {
      _extraProjects.removeWhere((x) => x.id == p.id);
      _extraProjects.insert(0, p);
      _selectedProject = p.id;
      _projectPickerOpen = false;
    });
  }

  Future<void> _submit() async {
    final info = _info;
    if (info == null || _submitting) return;
    final client = AppScope.of(context).client;
    final s = S.of(context);
    final opt = _selectedOption;
    final proj = (opt?.requiresProject == true && info.projectId.isEmpty)
        ? _selectedProject
        : (info.projectId.isNotEmpty ? info.projectId : _selectedProject);
    setState(() {
      _submitting = true;
      _error = '';
    });
    try {
      final SessionSummary res;
      if (widget.isCreate) {
        res = await client.createSession(
          backend: _selectedBackend,
          projectId: _selectedProject.isEmpty ? null : _selectedProject,
          title: _title.text.trim(),
        );
      } else {
        res = await client.switchRuntime(
          widget.sessionId!,
          backend: _selectedBackend,
          projectId: proj.isEmpty ? null : proj,
        );
      }
      if (!mounted) return;
      Navigator.of(context).pop(res);
    } on Object catch (e) {
      if (!mounted) return;
      setState(() {
        _submitting = false;
        _error = s.sendError(e);
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final c = context.colors;
    final t = context.type;
    final info = _info;
    final opt = _selectedOption;
    final projects = info == null
        ? const <ProjectOption>[]
        : <ProjectOption>[
            ..._extraProjects.where((e) => !info.projects.any((p) => p.id == e.id)),
            ...info.projects,
          ];
    final needsProject = info != null && (opt?.requiresProject == true) && info.projectId.isEmpty;
    final showProjects = info != null && (needsProject || widget.isCreate);
    final hasValidProject = !needsProject || _selectedProject.isNotEmpty;
    final isChanged = widget.isCreate ||
        (info != null && (_selectedBackend != info.current || (needsProject && _selectedProject.isNotEmpty)));
    final canConfirm = info != null &&
        !_loading &&
        !_submitting &&
        info.canSwitch &&
        (opt?.available == true) &&
        hasValidProject &&
        isChanged;

    final ProjectOption? selectedProjectObj = _selectedProject.isEmpty
        ? null
        : projects.where((p) => p.id == _selectedProject).firstOrNull;
    final statusText = opt == null
        ? ''
        : (opt.lockedReason.isNotEmpty
              ? opt.lockedReason
              : (!widget.isCreate && opt.id == info?.current ? s.runtimeCurrent : opt.detail));
    final statusDanger = opt?.lockedReason.isNotEmpty == true;

    final media = MediaQuery.of(context);
    final maxHeight = (media.size.height - media.viewInsets.bottom - Space.x4)
        .clamp(260.0, media.size.height * 0.78);
    return SafeArea(
      top: false,
      child: Container(
        key: widget.sheetKey,
        margin: EdgeInsets.fromLTRB(
          Space.x3,
          0,
          Space.x3,
          Space.x3 + media.viewInsets.bottom,
        ),
        constraints: BoxConstraints(maxHeight: maxHeight),
        padding: const EdgeInsets.fromLTRB(Space.x4, Space.x2_5, Space.x4, Space.x3_5),
        decoration: BoxDecoration(
          color: c.surface,
          borderRadius: BorderRadius.circular(Radii.xl),
          border: Border.all(color: c.cardBorder, width: 0.75),
          boxShadow: c.cardShadow,
        ),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Center(
              child: Container(
                width: 36,
                height: 4,
                decoration: BoxDecoration(
                  color: c.border,
                  borderRadius: BorderRadius.circular(Radii.pill),
                ),
              ),
            ),
            const SizedBox(height: Space.x2_5),
            Row(
              children: [
                Expanded(
                  child: Text(
                    widget.isCreate ? s.newSession : s.switchRuntimeTitle,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: t.headline,
                  ),
                ),
                const SizedBox(width: Space.x2),
                RoundIconButton(
                  key: const Key('runtime-sheet-close'),
                  icon: NomiIconData.x,
                  size: 30,
                  tooltip: s.back,
                  onPressed: () => Navigator.of(context).maybePop(),
                ),
              ],
            ),
            const SizedBox(height: Space.x3),
            if (_loading)
              Padding(
                padding: const EdgeInsets.symmetric(vertical: Space.x6),
                child: Row(
                  mainAxisAlignment: MainAxisAlignment.center,
                  children: [
                    SizedBox(
                      width: 16,
                      height: 16,
                      child: CircularProgressIndicator(strokeWidth: 2, color: c.accent),
                    ),
                    const SizedBox(width: Space.x3),
                    Text(s.runtimeLoading, style: t.footnote),
                  ],
                ),
              )
            else if (info != null)
              Flexible(
                child: SingleChildScrollView(
                  child: Column(
                    mainAxisSize: MainAxisSize.min,
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: [
                      if (!info.canSwitch && info.lockReason.isNotEmpty) ...[
                        Notice(text: info.lockReason, danger: true),
                        const SizedBox(height: Space.x3),
                      ],
                      Row(
                        children: [
                          Text(
                            s.runtimeSectionTitle,
                            style: t.caption.copyWith(fontWeight: FontWeight.w600, color: c.textSecondary),
                          ),
                          if (statusText.isNotEmpty) ...[
                            const SizedBox(width: Space.x2),
                            Expanded(
                              child: Text(
                                statusText,
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                                textAlign: TextAlign.end,
                                style: t.caption.copyWith(
                                  color: statusDanger ? c.danger : c.textTertiary,
                                ),
                              ),
                            ),
                          ],
                        ],
                      ),
                      const SizedBox(height: Space.x1_5),
                      SingleChildScrollView(
                        scrollDirection: Axis.horizontal,
                        child: Row(
                          children: [
                            for (var i = 0; i < info.runtimes.length; i++) ...[
                              if (i > 0) const SizedBox(width: Space.x1_5),
                              _RuntimeChip(
                                option: info.runtimes[i],
                                selected: _selectedBackend == info.runtimes[i].id,
                                enabled: info.canSwitch && info.runtimes[i].available && !_submitting,
                                onTap: () => setState(() {
                                  final r = info.runtimes[i];
                                  _selectedBackend = r.id;
                                  if (r.requiresProject && _selectedProject.isEmpty && projects.isNotEmpty) {
                                    _selectedProject = projects.first.id;
                                  }
                                }),
                              ),
                            ],
                          ],
                        ),
                      ),
                      if (showProjects) ...[
                        const SizedBox(height: Space.x3),
                        Row(
                          children: [
                            Text(
                              s.runtimeProjectTitle,
                              style: t.caption.copyWith(fontWeight: FontWeight.w600, color: c.textSecondary),
                            ),
                            const SizedBox(width: Space.x1_5),
                            Container(
                              padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 1.5),
                              decoration: BoxDecoration(
                                color: needsProject ? c.accentSoft : c.surfaceMuted,
                                borderRadius: BorderRadius.circular(Radii.pill),
                              ),
                              child: Text(
                                needsProject ? s.projectRequiredBadge : s.projectOptionalBadge,
                                style: t.caption.copyWith(
                                  fontSize: 10.5,
                                  color: needsProject ? c.accentText : c.textTertiary,
                                  fontWeight: FontWeight.w600,
                                ),
                              ),
                            ),
                            const Spacer(),
                            Pressable(
                              onTap: _submitting ? () {} : () => unawaited(_openFolderBrowser()),
                              borderRadius: BorderRadius.circular(Radii.pill),
                              child: Container(
                                key: const Key('runtime-browse-folder-btn'),
                                padding: const EdgeInsets.symmetric(horizontal: Space.x2_5, vertical: 4),
                                decoration: BoxDecoration(
                                  color: c.accentSoft,
                                  borderRadius: BorderRadius.circular(Radii.pill),
                                  border: Border.all(color: c.accent.withValues(alpha: 0.4), width: 0.75),
                                ),
                                child: Row(
                                  mainAxisSize: MainAxisSize.min,
                                  children: [
                                    NomiIcon(NomiIconData.folderOpen, size: 13, color: c.accentText),
                                    const SizedBox(width: 4),
                                    Text(
                                      s.folderBrowseComputer,
                                      style: t.caption.copyWith(color: c.accentText, fontWeight: FontWeight.w600),
                                    ),
                                  ],
                                ),
                              ),
                            ),
                          ],
                        ),
                        const SizedBox(height: Space.x1_5),
                        Pressable(
                          onTap: _submitting
                              ? () {}
                              : () {
                                  if (projects.isEmpty) {
                                    unawaited(_openFolderBrowser());
                                  } else {
                                    setState(() => _projectPickerOpen = !_projectPickerOpen);
                                  }
                                },
                          borderRadius: BorderRadius.circular(Radii.md),
                          child: Container(
                            key: const Key('runtime-project-trigger'),
                            padding: const EdgeInsets.symmetric(horizontal: Space.x3, vertical: Space.x2),
                            decoration: BoxDecoration(
                              color: selectedProjectObj != null ? c.accentSoft : c.surfaceMuted,
                              borderRadius: BorderRadius.circular(Radii.md),
                              border: Border.all(
                                color: _projectPickerOpen || selectedProjectObj != null ? c.accent : c.border,
                                width: _projectPickerOpen ? 1.2 : 0.75,
                              ),
                            ),
                            child: Row(
                              children: [
                                NomiIcon(
                                  selectedProjectObj == null && !needsProject
                                      ? NomiIconData.messageCircle
                                      : NomiIconData.folder,
                                  size: IconSizes.sm,
                                  color: selectedProjectObj != null ? c.accentText : c.textSecondary,
                                ),
                                const SizedBox(width: Space.x2_5),
                                Expanded(
                                  child: selectedProjectObj != null
                                      ? Row(
                                          children: [
                                            Flexible(
                                              flex: 3,
                                              child: Text(
                                                selectedProjectObj.displayName,
                                                maxLines: 1,
                                                overflow: TextOverflow.ellipsis,
                                                style: t.subhead.copyWith(fontWeight: FontWeight.w600, color: c.text),
                                              ),
                                            ),
                                            if (selectedProjectObj.folder.isNotEmpty &&
                                                selectedProjectObj.folder != selectedProjectObj.displayName) ...[
                                              const SizedBox(width: Space.x1_5),
                                              Flexible(
                                                flex: 4,
                                                child: Text(
                                                  selectedProjectObj.folder,
                                                  maxLines: 1,
                                                  overflow: TextOverflow.ellipsis,
                                                  style: t.caption.copyWith(color: c.textTertiary),
                                                ),
                                              ),
                                            ],
                                          ],
                                        )
                                      : Text(
                                          needsProject ? s.selectProjectPlaceholder : s.noProjectOption,
                                          maxLines: 1,
                                          overflow: TextOverflow.ellipsis,
                                          style: t.subhead.copyWith(
                                            color: needsProject ? c.textSecondary : c.text,
                                            fontWeight: needsProject ? FontWeight.w500 : FontWeight.w600,
                                          ),
                                        ),
                                ),
                                const SizedBox(width: Space.x2),
                                NomiIcon(
                                  projects.isEmpty
                                      ? NomiIconData.folderOpen
                                      : (_projectPickerOpen ? NomiIconData.chevronUp : NomiIconData.chevronDown),
                                  size: IconSizes.sm,
                                  color: c.textSecondary,
                                ),
                              ],
                            ),
                          ),
                        ),
                        if (projects.isEmpty && needsProject) ...[
                          const SizedBox(height: Space.x1_5),
                          Notice(key: const Key('runtime-no-project'), text: s.bindFolderToUseCli),
                        ],
                        if (_projectPickerOpen && projects.isNotEmpty) ...[
                          const SizedBox(height: Space.x1_5),
                          Container(
                            decoration: BoxDecoration(
                              color: c.surfaceMuted.withValues(alpha: 0.65),
                              borderRadius: BorderRadius.circular(Radii.md),
                              border: Border.all(color: c.cardBorder, width: 0.75),
                            ),
                            child: ConstrainedBox(
                              constraints: const BoxConstraints(maxHeight: 168),
                              child: ClipRRect(
                                borderRadius: BorderRadius.circular(Radii.md),
                                child: SingleChildScrollView(
                                  child: Column(
                                    mainAxisSize: MainAxisSize.min,
                                    children: [
                                      if (!needsProject)
                                        _ProjectOptionTile(
                                          tileKey: const Key('project-option-none'),
                                          icon: NomiIconData.messageCircle,
                                          title: s.noProjectOption,
                                          subtitle: s.noProjectOptionSub,
                                          selected: _selectedProject.isEmpty,
                                          onTap: _submitting
                                              ? null
                                              : () => setState(() {
                                                    _selectedProject = '';
                                                    _projectPickerOpen = false;
                                                  }),
                                        ),
                                      for (var i = 0; i < projects.length; i++) ...[
                                        if (!needsProject || i > 0)
                                          Divider(height: 1, thickness: 0.5, color: c.cardBorder),
                                        _ProjectOptionTile(
                                          tileKey: Key('project-option-${projects[i].id}'),
                                          icon: NomiIconData.folder,
                                          title: projects[i].displayName,
                                          subtitle: projects[i].folder != projects[i].displayName
                                              ? projects[i].folder
                                              : '',
                                          selected: _selectedProject == projects[i].id,
                                          onTap: _submitting
                                              ? null
                                              : () => setState(() {
                                                    _selectedProject = projects[i].id;
                                                    _projectPickerOpen = false;
                                                  }),
                                        ),
                                      ],
                                    ],
                                  ),
                                ),
                              ),
                            ),
                          ),
                        ],
                      ],
                      if (widget.isCreate) ...[
                        const SizedBox(height: Space.x3),
                        TextField(
                          key: const Key('new-session-title'),
                          controller: _title,
                          textInputAction: TextInputAction.done,
                          style: t.subhead.copyWith(color: c.text),
                          decoration: InputDecoration(
                            hintText: s.runtimeSessionTitleHint,
                            hintStyle: t.subhead.copyWith(color: c.textTertiary),
                            isDense: true,
                            contentPadding: const EdgeInsets.symmetric(horizontal: Space.x3, vertical: 10),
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
                      ],
                    ],
                  ),
                ),
              ),
            if (_error.isNotEmpty) ...[
              const SizedBox(height: Space.x2),
              Notice(key: const Key('runtime-sheet-error'), text: _error, danger: true),
            ],
            const SizedBox(height: Space.x3),
            SizedBox(
              width: double.infinity,
              child: FilledButton(
                key: const Key('runtime-confirm'),
                onPressed: canConfirm ? _submit : null,
                child: _submitting
                    ? SizedBox(
                        width: 18,
                        height: 18,
                        child: CircularProgressIndicator(strokeWidth: 2, color: c.onAccent),
                      )
                    : Text(widget.isCreate ? s.runtimeConfirmCreate : s.runtimeConfirmSwitch),
              ),
            ),
          ],
        ),
      ),
    );
  }
}

class _RuntimeChip extends StatelessWidget {
  const _RuntimeChip({
    required this.option,
    required this.selected,
    required this.enabled,
    required this.onTap,
  });
  final RuntimeOption option;
  final bool selected;
  final bool enabled;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    final t = context.type;
    final label = backendName(option.id).isNotEmpty ? backendName(option.id) : option.id;
    return Opacity(
      opacity: enabled || selected ? 1 : 0.45,
      child: Pressable(
        onTap: enabled ? onTap : null,
        enabled: enabled,
        borderRadius: BorderRadius.circular(Radii.pill),
        child: Container(
          key: Key('runtime-option-${option.id}'),
          padding: const EdgeInsets.fromLTRB(Space.x1_5, Space.x1, Space.x2_5, Space.x1),
          decoration: BoxDecoration(
            color: selected ? c.accentSoft : c.surfaceMuted,
            borderRadius: BorderRadius.circular(Radii.pill),
            border: Border.all(
              color: selected ? c.accent : c.cardBorder,
              width: selected ? 1.2 : 0.75,
            ),
          ),
          child: Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              AgentIcon(
                backend: option.id,
                fallback: NomiIconData.sparkles,
                size: 22,
              ),
              const SizedBox(width: Space.x1_5),
              Text(
                label,
                style: t.caption.copyWith(
                  color: selected ? c.accentText : c.text,
                  fontWeight: selected ? FontWeight.w600 : FontWeight.w500,
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

class _ProjectOptionTile extends StatelessWidget {
  const _ProjectOptionTile({
    required this.tileKey,
    required this.icon,
    required this.title,
    required this.subtitle,
    required this.selected,
    required this.onTap,
  });
  final Key tileKey;
  final NomiIconData icon;
  final String title;
  final String subtitle;
  final bool selected;
  final VoidCallback? onTap;

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    final t = context.type;
    return Material(
      color: selected ? c.accentSoft : Colors.transparent,
      child: InkWell(
        key: tileKey,
        onTap: onTap,
        child: Padding(
          padding: const EdgeInsets.symmetric(horizontal: Space.x3, vertical: Space.x1_5),
          child: Row(
            children: [
              NomiIcon(icon, size: IconSizes.sm, color: selected ? c.accentText : c.textSecondary),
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
                      style: t.subhead.copyWith(
                        fontWeight: selected ? FontWeight.w600 : FontWeight.w500,
                        color: selected ? c.accentText : c.text,
                      ),
                    ),
                    if (subtitle.isNotEmpty) ...[
                      const SizedBox(height: 1),
                      Text(
                        subtitle,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: t.caption.copyWith(color: c.textTertiary),
                      ),
                    ],
                  ],
                ),
              ),
              if (selected) NomiIcon(NomiIconData.check, color: c.accent, size: IconSizes.sm, strokeWidth: 2.0),
            ],
          ),
        ),
      ),
    );
  }
}
