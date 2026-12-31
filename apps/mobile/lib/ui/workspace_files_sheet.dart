import 'dart:async';

import 'package:material_ui/material_ui.dart';

import '../core/models.dart';
import 'icons.dart';
import 'md/highlight.dart';
import 'scope.dart';
import 'strings.dart';
import 'theme.dart';
import 'widgets.dart';

/// Opens a sheet browsing the session's authorized project files with read-only syntax preview
/// and optional `@file` reference insertion.
Future<void> showWorkspaceFilesSheet(
  BuildContext context, {
  String sessionId = '',
  String projectId = '',
  bool pickReferenceOnly = false,
  ValueChanged<String>? onQuoteFile,
}) {
  return showModalBottomSheet<void>(
    context: context,
    isScrollControlled: true,
    useSafeArea: true,
    backgroundColor: Colors.transparent,
    builder: (ctx) => WorkspaceFilesSheet(
      sessionId: sessionId,
      projectId: projectId,
      pickReferenceOnly: pickReferenceOnly,
      onQuoteFile: onQuoteFile,
    ),
  );
}

class WorkspaceFilesSheet extends StatefulWidget {
  const WorkspaceFilesSheet({
    super.key,
    this.sessionId = '',
    this.projectId = '',
    this.pickReferenceOnly = false,
    this.onQuoteFile,
  });

  final String sessionId;
  final String projectId;
  final bool pickReferenceOnly;
  final ValueChanged<String>? onQuoteFile;

  @override
  State<WorkspaceFilesSheet> createState() => _WorkspaceFilesSheetState();
}

class _WorkspaceFilesSheetState extends State<WorkspaceFilesSheet> {
  final _searchCtrl = TextEditingController();
  Timer? _debounce;
  String _subPath = '';
  String _query = '';
  WorkspaceFilesResult? _listing;
  WorkspaceFileContent? _opened;
  bool _loading = true;
  bool _loadingFile = false;
  String _error = '';

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) => _load());
  }

  @override
  void dispose() {
    _debounce?.cancel();
    _searchCtrl.dispose();
    super.dispose();
  }

  Future<void> _load() async {
    if (!mounted) return;
    final client = AppScope.of(context).client;
    setState(() {
      _loading = true;
      _error = '';
    });
    try {
      final res = await client.listWorkspaceFiles(
        sessionId: widget.sessionId,
        projectId: widget.projectId,
        subPath: _query.isEmpty ? _subPath : '',
        query: _query,
      );
      if (!mounted) return;
      setState(() {
        _listing = res;
        _loading = false;
      });
    } on Object catch (e) {
      if (!mounted) return;
      setState(() {
        _loading = false;
        _error = S.of(context).sendError(e);
      });
    }
  }

  Future<void> _openFile(WorkspaceFileEntry entry) async {
    if (entry.isDir) {
      setState(() {
        _subPath = entry.relPath;
        _query = '';
        _searchCtrl.clear();
        _opened = null;
      });
      unawaited(_load());
      return;
    }
    if (widget.pickReferenceOnly && widget.onQuoteFile != null) {
      widget.onQuoteFile!(entry.relPath);
      Navigator.of(context).maybePop();
      return;
    }
    final client = AppScope.of(context).client;
    setState(() {
      _loadingFile = true;
      _error = '';
    });
    try {
      final fc = await client.readWorkspaceFile(
        sessionId: widget.sessionId,
        projectId: widget.projectId,
        relPath: entry.relPath,
      );
      if (!mounted) return;
      setState(() {
        _opened = fc;
        _loadingFile = false;
      });
    } on Object catch (e) {
      if (!mounted) return;
      setState(() {
        _loadingFile = false;
        _error = S.of(context).sendError(e);
      });
    }
  }

  void _goUp() {
    if (_opened != null) {
      setState(() => _opened = null);
      return;
    }
    if (_subPath.isEmpty) return;
    final idx = _subPath.lastIndexOf('/');
    setState(() => _subPath = idx < 0 ? '' : _subPath.substring(0, idx));
    unawaited(_load());
  }

  void _onSearchChanged(String val) {
    _debounce?.cancel();
    _debounce = Timer(const Duration(milliseconds: 220), () {
      if (!mounted) return;
      setState(() {
        _query = val.trim();
        _opened = null;
      });
      unawaited(_load());
    });
  }

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    final t = context.type;
    final s = S.of(context);
    final maxHeight = MediaQuery.sizeOf(context).height * 0.88;
    final opened = _opened;
    final listing = _listing;

    return SafeArea(
      top: false,
      child: Container(
        key: const Key('workspace-files-sheet'),
        margin: const EdgeInsets.fromLTRB(Space.x3, 0, Space.x3, Space.x3),
        constraints: BoxConstraints(maxHeight: maxHeight),
        padding: const EdgeInsets.fromLTRB(Space.x4, Space.x3, Space.x4, Space.x4),
        decoration: BoxDecoration(
          color: c.surface,
          borderRadius: BorderRadius.circular(Radii.xl),
          border: Border.all(color: c.cardBorder, width: 0.75),
          boxShadow: c.cardShadow,
        ),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Row(
              children: [
                RoundIconButton(
                  icon: (opened != null || _subPath.isNotEmpty)
                      ? NomiIconData.arrowLeft
                      : NomiIconData.x,
                  tooltip: s.back,
                  onPressed: () {
                    if (opened != null || _subPath.isNotEmpty) {
                      _goUp();
                    } else {
                      Navigator.of(context).maybePop();
                    }
                  },
                ),
                const SizedBox(width: Space.x3),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        opened != null
                            ? opened.name
                            : (widget.pickReferenceOnly ? s.quoteFileTitle : s.workspaceFilesTitle),
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: t.headline,
                      ),
                      const SizedBox(height: 1),
                      Text(
                        opened != null
                            ? opened.relPath
                            : [
                                if (listing?.projectName.isNotEmpty == true) listing!.projectName,
                                if (_subPath.isNotEmpty) _subPath,
                              ].join(' / '),
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: t.caption.copyWith(color: c.textSecondary),
                      ),
                    ],
                  ),
                ),
                if (opened != null && widget.onQuoteFile != null)
                  TextButton.icon(
                    onPressed: () {
                      widget.onQuoteFile!(opened.relPath);
                      Navigator.of(context).maybePop();
                    },
                    icon: NomiIcon(NomiIconData.at, size: IconSizes.sm, color: c.accentText),
                    label: Text(s.quoteToChat, style: TextStyle(color: c.accentText)),
                  )
                else
                  RoundIconButton(
                    icon: NomiIconData.refresh,
                    tooltip: s.refreshList,
                    onPressed: _loading ? () {} : () => unawaited(_load()),
                  ),
              ],
            ),
            if (opened == null) ...[
              const SizedBox(height: Space.x3),
              TextField(
                controller: _searchCtrl,
                onChanged: _onSearchChanged,
                decoration: InputDecoration(
                  hintText: s.workspaceFilesSearchHint,
                  prefixIcon: Padding(
                    padding: const EdgeInsets.all(10),
                    child: NomiIcon(NomiIconData.search, size: IconSizes.sm, color: c.textSecondary),
                  ),
                  isDense: true,
                ),
              ),
            ],
            const SizedBox(height: Space.x3),
            if (_error.isNotEmpty) ...[
              Notice(text: _error, danger: true),
              const SizedBox(height: Space.x2),
            ],
            Expanded(
              child: _loadingFile || (_loading && listing == null)
                  ? const Center(child: CircularProgressIndicator())
                  : opened != null
                  ? _FilePreview(file: opened)
                  : listing == null || listing.entries.isEmpty
                  ? Center(child: Text(s.workspaceFilesEmpty, style: t.subhead))
                  : ListView.separated(
                      itemCount: listing.entries.length,
                      separatorBuilder: (_, _) => Container(height: Sizes.hairline, color: c.separator),
                      itemBuilder: (context, i) {
                        final entry = listing.entries[i];
                        return ListTile(
                          dense: true,
                          contentPadding: const EdgeInsets.symmetric(horizontal: Space.x1),
                          leading: NomiIcon(
                            entry.isDir ? NomiIconData.folder : NomiIconData.fileCode,
                            size: IconSizes.md,
                            color: entry.isDir ? c.accentText : c.textSecondary,
                          ),
                          title: Text(
                            _query.isNotEmpty ? entry.relPath : entry.name,
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: t.callout,
                          ),
                          trailing: (!entry.isDir && widget.onQuoteFile != null && !widget.pickReferenceOnly)
                              ? IconButton(
                                  icon: NomiIcon(NomiIconData.at, size: IconSizes.sm, color: c.accentText),
                                  onPressed: () {
                                    widget.onQuoteFile!(entry.relPath);
                                    Navigator.of(context).maybePop();
                                  },
                                )
                              : (entry.isDir
                                    ? NomiIcon(NomiIconData.chevronRight, size: IconSizes.sm, color: c.textTertiary)
                                    : null),
                          onTap: () => unawaited(_openFile(entry)),
                        );
                      },
                    ),
            ),
          ],
        ),
      ),
    );
  }
}

class _FilePreview extends StatelessWidget {
  const _FilePreview({required this.file});
  final WorkspaceFileContent file;

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    final t = context.type;
    final s = S.of(context);
    if (file.isBinary) {
      return Center(child: Text(s.workspaceBinaryFile, style: t.subhead));
    }
    final mono = t.mono.copyWith(fontSize: 12.5, height: 1.5);
    final tokens = file.language.isNotEmpty
        ? highlightTokens(file.language, file.content)
        : null;
    final spans = tokens
        ?.map((tok) => TextSpan(text: tok.text, style: hlStyle(c, tok.scope)))
        .toList();
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        if (file.truncated) ...[
          Notice(text: s.workspaceFileTruncated),
          const SizedBox(height: Space.x2),
        ],
        Expanded(
          child: Container(
            padding: const EdgeInsets.all(Space.x3),
            decoration: BoxDecoration(
              color: c.surfaceMuted,
              borderRadius: BorderRadius.circular(Radii.md),
              border: Border.all(color: c.cardBorder, width: 0.75),
            ),
            child: SingleChildScrollView(
              child: SingleChildScrollView(
                scrollDirection: Axis.horizontal,
                child: spans != null
                    ? SelectableText.rich(TextSpan(style: mono, children: spans))
                    : SelectableText(file.content, style: mono),
              ),
            ),
          ),
        ),
      ],
    );
  }
}
