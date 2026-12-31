import 'dart:async';

import 'package:material_ui/material_ui.dart';

import '../core/client.dart';
import '../core/models.dart';
import 'chrome.dart';
import 'icons.dart';
import 'scope.dart';
import 'strings.dart';
import 'theme.dart';
import 'widgets.dart';

/// Combined Memory & Knowledge Base screen accessible from the Workbench tab.
class MemoryKbScreen extends StatefulWidget {
  const MemoryKbScreen({super.key});

  @override
  State<MemoryKbScreen> createState() => _MemoryKbScreenState();
}

class _MemoryKbScreenState extends State<MemoryKbScreen> {
  int _tab = 0; // 0 = Memory, 1 = Knowledge Base

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final c = context.colors;
    return WarmScaffold(
      key: const Key('memory-kb-screen'),
      body: SafeArea(
        child: Column(
          children: [
            PageHeader(title: s.memoryKbTitle, back: true),
            Padding(
              padding: const EdgeInsets.fromLTRB(Space.page, 0, Space.page, Space.x3),
              child: Container(
                padding: const EdgeInsets.all(3),
                decoration: BoxDecoration(
                  color: c.surfaceMuted,
                  borderRadius: BorderRadius.circular(Radii.md),
                ),
                child: Row(
                  children: [
                    _SegTab(
                      label: s.memoryTab,
                      active: _tab == 0,
                      onTap: () => setState(() => _tab = 0),
                    ),
                    _SegTab(
                      label: s.kbTab,
                      active: _tab == 1,
                      onTap: () => setState(() => _tab = 1),
                    ),
                  ],
                ),
              ),
            ),
            Expanded(
              child: _tab == 0 ? const _MemoryPane() : const _KbPane(),
            ),
          ],
        ),
      ),
    );
  }
}

class _SegTab extends StatelessWidget {
  const _SegTab({required this.label, required this.active, required this.onTap});
  final String label;
  final bool active;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    final t = context.type;
    return Expanded(
      child: Pressable(
        onTap: onTap,
        borderRadius: BorderRadius.circular(Radii.sm),
        child: Container(
          height: 34,
          alignment: Alignment.center,
          decoration: BoxDecoration(
            color: active ? c.surface : Colors.transparent,
            borderRadius: BorderRadius.circular(Radii.sm),
            boxShadow: active ? c.cardShadow : null,
          ),
          child: Text(
            label,
            style: t.footnote.copyWith(
              color: active ? c.text : c.textSecondary,
              fontWeight: active ? FontWeight.w600 : FontWeight.w500,
            ),
          ),
        ),
      ),
    );
  }
}

class _MemoryPane extends StatefulWidget {
  const _MemoryPane();
  @override
  State<_MemoryPane> createState() => _MemoryPaneState();
}

class _MemoryPaneState extends State<_MemoryPane> {
  final _filterCtrl = TextEditingController();
  MemoryListReport? _data;
  bool _loading = true;
  String _error = '';

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) => _load());
  }

  @override
  void dispose() {
    _filterCtrl.dispose();
    super.dispose();
  }

  Future<void> _load() async {
    if (!mounted) return;
    final client = AppScope.of(context).client;
    if (client.phase != Phase.online) {
      setState(() {
        _loading = false;
        _error = S.of(context).offlineReadOnly;
      });
      return;
    }
    setState(() {
      _loading = true;
      _error = '';
    });
    try {
      final res = await client.listMemories(filter: _filterCtrl.text.trim());
      if (!mounted) return;
      setState(() {
        _data = res;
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

  Future<void> _toggleEnabled(bool val) async {
    final client = AppScope.of(context).client;
    try {
      await client.setMemoryEnabled(enabled: val);
      await _load();
    } on Object catch (e) {
      if (mounted) setState(() => _error = S.of(context).sendError(e));
    }
  }

  Future<void> _addFact() async {
    final s = S.of(context);
    final ctrl = TextEditingController();
    final text = await showDialog<String>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: Text(s.memoryAddFact),
        content: TextField(
          controller: ctrl,
          autofocus: true,
          maxLines: 3,
          decoration: InputDecoration(hintText: s.memoryAddFactHint),
        ),
        actions: [
          TextButton(onPressed: () => Navigator.pop(ctx), child: Text(s.cancel)),
          FilledButton(
            onPressed: () => Navigator.pop(ctx, ctrl.text.trim()),
            child: Text(s.save),
          ),
        ],
      ),
    );
    ctrl.dispose();
    if (text == null || text.isEmpty || !mounted) return;
    try {
      await AppScope.of(context).client.upsertMemoryFact(text: text);
      await _load();
    } on Object catch (e) {
      if (mounted) setState(() => _error = S.of(context).sendError(e));
    }
  }

  Future<void> _remove(String kind, String id) async {
    try {
      await AppScope.of(context).client.removeMemory(kind: kind, id: id);
      await _load();
    } on Object catch (e) {
      if (mounted) setState(() => _error = S.of(context).sendError(e));
    }
  }

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final c = context.colors;
    final t = context.type;
    final data = _data;
    return RefreshIndicator(
      onRefresh: _load,
      child: ListView(
        padding: const EdgeInsets.fromLTRB(Space.page, 0, Space.page, Space.x8),
        children: [
          if (_error.isNotEmpty) ...[
            Notice(text: _error, danger: true),
            const SizedBox(height: Space.x3),
          ],
          if (data != null)
            AppCard(
              padding: const EdgeInsets.symmetric(horizontal: Space.x3_5, vertical: Space.x2_5),
              child: Row(
                children: [
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Text(s.memoryEnabledTitle, style: t.rowTitle),
                        Text(
                          s.memoryCountSummary(data.factCount, data.episodeCount),
                          style: t.caption.copyWith(color: c.textSecondary),
                        ),
                      ],
                    ),
                  ),
                  Switch.adaptive(
                    value: data.settings.enabled,
                    activeTrackColor: c.accent,
                    onChanged: _toggleEnabled,
                  ),
                ],
              ),
            ),
          const SizedBox(height: Space.x3),
          Row(
            children: [
              Expanded(
                child: TextField(
                  controller: _filterCtrl,
                  onSubmitted: (_) => unawaited(_load()),
                  decoration: InputDecoration(
                    hintText: s.memorySearchHint,
                    isDense: true,
                    prefixIcon: Padding(
                      padding: const EdgeInsets.all(10),
                      child: NomiIcon(NomiIconData.search, size: IconSizes.sm, color: c.textSecondary),
                    ),
                  ),
                ),
              ),
              const SizedBox(width: Space.x2),
              FilledButton.icon(
                onPressed: _addFact,
                icon: NomiIcon(NomiIconData.plus, size: IconSizes.sm, color: c.onAccent),
                label: Text(s.memoryAddShort),
              ),
            ],
          ),
          const SizedBox(height: Space.x4),
          if (_loading && data == null)
            const Center(child: Padding(padding: EdgeInsets.all(Space.x8), child: CircularProgressIndicator()))
          else if (data != null && data.facts.isEmpty && data.episodes.isEmpty)
            Center(child: Padding(padding: const EdgeInsets.all(Space.x8), child: Text(s.memoryEmpty, style: t.subhead)))
          else if (data != null) ...[
            if (data.facts.isNotEmpty) ...[
              SectionHeader(title: s.memoryFactsHeader),
              for (final f in data.facts) ...[
                AppCard(
                  padding: const EdgeInsets.fromLTRB(Space.x3_5, Space.x2_5, Space.x1, Space.x2_5),
                  child: Row(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Expanded(
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: [
                            Text(f.text, style: t.callout),
                            if (f.kind.isNotEmpty)
                              Text(f.kind, style: t.caption.copyWith(color: c.textTertiary)),
                          ],
                        ),
                      ),
                      IconButton(
                        icon: NomiIcon(NomiIconData.trash, size: IconSizes.sm, color: c.textTertiary),
                        onPressed: () => unawaited(_remove('fact', f.id)),
                      ),
                    ],
                  ),
                ),
                const SizedBox(height: Space.x2),
              ],
            ],
            if (data.episodes.isNotEmpty) ...[
              const SizedBox(height: Space.x2),
              SectionHeader(title: s.memoryEpisodesHeader),
              for (final ep in data.episodes) ...[
                AppCard(
                  padding: const EdgeInsets.fromLTRB(Space.x3_5, Space.x2_5, Space.x1, Space.x2_5),
                  child: Row(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Expanded(
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: [
                            Text(ep.title, style: t.rowTitle),
                            if (ep.summary.isNotEmpty) ...[
                              const SizedBox(height: 2),
                              Text(ep.summary, maxLines: 3, overflow: TextOverflow.ellipsis, style: t.footnote),
                            ],
                          ],
                        ),
                      ),
                      IconButton(
                        icon: NomiIcon(NomiIconData.trash, size: IconSizes.sm, color: c.textTertiary),
                        onPressed: () => unawaited(_remove('episode', ep.id)),
                      ),
                    ],
                  ),
                ),
                const SizedBox(height: Space.x2),
              ],
            ],
          ],
        ],
      ),
    );
  }
}

class _KbPane extends StatefulWidget {
  const _KbPane();
  @override
  State<_KbPane> createState() => _KbPaneState();
}

class _KbPaneState extends State<_KbPane> {
  final _queryCtrl = TextEditingController();
  KbStateReport? _state;
  KbSearchReport? _search;
  bool _loading = true;
  bool _searching = false;
  String _error = '';

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) => _load());
  }

  @override
  void dispose() {
    _queryCtrl.dispose();
    super.dispose();
  }

  Future<void> _load() async {
    if (!mounted) return;
    final client = AppScope.of(context).client;
    if (client.phase != Phase.online) {
      setState(() {
        _loading = false;
        _error = S.of(context).offlineReadOnly;
      });
      return;
    }
    setState(() {
      _loading = true;
      _error = '';
    });
    try {
      final st = await client.getKbState();
      if (!mounted) return;
      setState(() {
        _state = st;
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

  Future<void> _doSearch() async {
    final q = _queryCtrl.text.trim();
    if (q.isEmpty || _searching) return;
    setState(() {
      _searching = true;
      _error = '';
    });
    try {
      final res = await AppScope.of(context).client.searchKb(q);
      if (!mounted) return;
      setState(() {
        _search = res;
        _searching = false;
      });
    } on Object catch (e) {
      if (!mounted) return;
      setState(() {
        _searching = false;
        _error = S.of(context).sendError(e);
      });
    }
  }

  Future<void> _reindex() async {
    try {
      await AppScope.of(context).client.reindexKb();
      await _load();
    } on Object catch (e) {
      if (mounted) setState(() => _error = S.of(context).sendError(e));
    }
  }

  Future<void> _toggleSource(String id, bool enabled) async {
    try {
      await AppScope.of(context).client.toggleKbSource(id, enabled);
      await _load();
    } on Object catch (e) {
      if (mounted) setState(() => _error = S.of(context).sendError(e));
    }
  }

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final c = context.colors;
    final t = context.type;
    final st = _state;
    final hits = _search?.hits ?? const [];
    return RefreshIndicator(
      onRefresh: _load,
      child: ListView(
        padding: const EdgeInsets.fromLTRB(Space.page, 0, Space.page, Space.x8),
        children: [
          if (_error.isNotEmpty) ...[
            Notice(text: _error, danger: true),
            const SizedBox(height: Space.x3),
          ],
          Row(
            children: [
              Expanded(
                child: TextField(
                  controller: _queryCtrl,
                  onSubmitted: (_) => unawaited(_doSearch()),
                  decoration: InputDecoration(
                    hintText: s.kbSearchHint,
                    isDense: true,
                    prefixIcon: Padding(
                      padding: const EdgeInsets.all(10),
                      child: NomiIcon(NomiIconData.search, size: IconSizes.sm, color: c.textSecondary),
                    ),
                  ),
                ),
              ),
              const SizedBox(width: Space.x2),
              FilledButton(
                onPressed: _searching ? null : () => unawaited(_doSearch()),
                child: Text(s.kbSearchAction),
              ),
            ],
          ),
          const SizedBox(height: Space.x3),
          if (_searching) const LinearProgressIndicator(),
          if (hits.isNotEmpty) ...[
            SectionHeader(title: s.kbHitsHeader(hits.length)),
            for (final h in hits) ...[
              AppCard(
                padding: const EdgeInsets.all(Space.x3),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Row(
                      children: [
                        Expanded(
                          child: Text(h.title, maxLines: 1, overflow: TextOverflow.ellipsis, style: t.rowTitle),
                        ),
                        if (h.page > 0)
                          Text('p.${h.page}', style: t.caption.copyWith(color: c.textTertiary)),
                      ],
                    ),
                    const SizedBox(height: 4),
                    Text(h.text, maxLines: 5, overflow: TextOverflow.ellipsis, style: t.footnote),
                  ],
                ),
              ),
              const SizedBox(height: Space.x2),
            ],
            const SizedBox(height: Space.x3),
          ],
          if (_loading && st == null)
            const Center(child: Padding(padding: EdgeInsets.all(Space.x8), child: CircularProgressIndicator()))
          else if (st != null) ...[
            AppCard(
              padding: const EdgeInsets.all(Space.x3_5),
              child: Row(
                children: [
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Text(s.kbStatsSummary(st.docs, st.chunks), style: t.rowTitle),
                        const SizedBox(height: 2),
                        Text(
                          st.progress.running ? s.kbIndexingProgress(st.progress.done, st.progress.total) : (st.localOnly ? s.kbLocalOnlyLabel : s.kbCloudEmbedLabel),
                          style: t.caption.copyWith(color: c.textSecondary),
                        ),
                      ],
                    ),
                  ),
                  OutlinedButton.icon(
                    onPressed: st.progress.running ? null : () => unawaited(_reindex()),
                    icon: NomiIcon(NomiIconData.refresh, size: IconSizes.sm, color: c.text),
                    label: Text(s.kbReindex),
                  ),
                ],
              ),
            ),
            const SizedBox(height: Space.x3),
            SectionHeader(title: s.kbSourcesHeader),
            if (st.sources.isEmpty)
              Center(child: Padding(padding: const EdgeInsets.all(Space.x6), child: Text(s.kbSourcesEmpty, style: t.subhead)))
            else
              for (final src in st.sources) ...[
                AppCard(
                  padding: const EdgeInsets.symmetric(horizontal: Space.x3_5, vertical: Space.x2),
                  child: Row(
                    children: [
                      NomiIcon(NomiIconData.folder, size: IconSizes.md, color: c.accentText),
                      const SizedBox(width: Space.x2_5),
                      Expanded(
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: [
                            Text(src.label, maxLines: 1, overflow: TextOverflow.ellipsis, style: t.rowTitle),
                            Text(s.kbStatsSummary(src.docs, src.chunks), style: t.caption.copyWith(color: c.textSecondary)),
                          ],
                        ),
                      ),
                      Switch.adaptive(
                        value: src.enabled,
                        activeTrackColor: c.accent,
                        onChanged: (v) => unawaited(_toggleSource(src.id, v)),
                      ),
                    ],
                  ),
                ),
                const SizedBox(height: Space.x2),
              ],
          ],
        ],
      ),
    );
  }
}
