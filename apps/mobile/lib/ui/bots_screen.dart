import 'dart:async';

import 'package:material_ui/material_ui.dart';

import '../core/client.dart';
import '../core/models.dart';
import 'bot_approval_card.dart';
import 'bot_avatar.dart';
import 'bot_chat_screen.dart';
import 'bot_detail_sheet.dart';
import 'bot_quick_create_screen.dart';
import 'chrome.dart';
import 'devices_screen.dart';
import 'format.dart';
import 'icons.dart';
import 'scope.dart';
import 'strings.dart';
import 'theme.dart';
import 'widgets.dart';

enum BotListFilter { all, running, waiting, failed, disabled }

/// Primary "Bots" tab: pinned pending HITL approvals, filter chips, and Bot list.
class BotsTab extends StatefulWidget {
  const BotsTab({super.key, this.selectedBotId, this.onSelectBot});
  final String? selectedBotId;
  final ValueChanged<BotSummary>? onSelectBot;

  @override
  State<BotsTab> createState() => _BotsTabState();
}

class _BotsTabState extends State<BotsTab> {
  BotListFilter _filter = BotListFilter.all;
  bool _searching = false;
  final _searchCtrl = TextEditingController();
  String _query = '';

  @override
  void dispose() {
    _searchCtrl.dispose();
    super.dispose();
  }

  bool _matchesFilter(BotSummary b) => switch (_filter) {
        BotListFilter.all => true,
        BotListFilter.running => b.isRunning,
        BotListFilter.waiting => b.needsYou,
        BotListFilter.failed => b.openDlqCount > 0,
        BotListFilter.disabled => !b.enabled,
      };

  bool _matchesQuery(BotSummary b) {
    final q = _query.trim().toLowerCase();
    if (q.isEmpty) return true;
    return b.name.toLowerCase().contains(q) ||
        b.description.toLowerCase().contains(q) ||
        b.triggers.any((tr) => tr.kind.toLowerCase().contains(q) || tr.summary.toLowerCase().contains(q));
  }

  Future<void> _openBot(BuildContext context, BotSummary bot) async {
    if (widget.onSelectBot != null) {
      widget.onSelectBot!(bot);
      return;
    }
    await push(context, BotChatScreen(botId: bot.id, initialBot: bot));
    if (context.mounted) {
      unawaited(AppScope.of(context).client.refreshBots());
    }
  }

  @override
  Widget build(BuildContext context) {
    final client = AppScope.of(context).client;
    final s = S.of(context);
    final c = context.colors;
    final t = context.type;

    return SafeArea(
      bottom: false,
      child: SignalBuilder(
        signal: client.changed,
        builder: (context) {
          final online = client.phase == Phase.online;
          final all = client.bots;
          final inbox = client.botInbox;
          final shown = all.where((b) => _matchesFilter(b) && _matchesQuery(b)).toList();

          return Column(
            key: const Key('bots-tab'),
            children: [
              Padding(
                padding: const EdgeInsets.fromLTRB(Space.page, Space.x1_5, Space.page, Space.x1_5),
                child: _searching
                    ? Row(
                        children: [
                          Expanded(
                            child: TextField(
                              key: const Key('bots-search-input'),
                              controller: _searchCtrl,
                              autofocus: true,
                              onChanged: (v) => setState(() => _query = v),
                              decoration: InputDecoration(
                                hintText: s.botsSearchHint,
                                isDense: true,
                                filled: true,
                                fillColor: c.surfaceMuted,
                                prefixIcon: Padding(
                                  padding: const EdgeInsets.all(Space.x2),
                                  child: NomiIcon(NomiIconData.search, size: IconSizes.sm, color: c.textTertiary),
                                ),
                                border: OutlineInputBorder(
                                  borderRadius: BorderRadius.circular(Radii.pill),
                                  borderSide: BorderSide.none,
                                ),
                              ),
                            ),
                          ),
                          const SizedBox(width: Space.x2),
                          TextButton(
                            onPressed: () {
                              _searchCtrl.clear();
                              setState(() {
                                _query = '';
                                _searching = false;
                              });
                            },
                            child: Text(s.cancel),
                          ),
                        ],
                      )
                    : Row(
                        children: [
                          Expanded(
                            child: Align(
                              alignment: Alignment.centerLeft,
                              child: DeviceCapsule(onTap: () => showDeviceSheet(context)),
                            ),
                          ),
                          if (all.isNotEmpty) ...[
                            HeaderAction(
                              key: const Key('bots-search-toggle'),
                              icon: NomiIconData.search,
                              tooltip: s.botsSearchHint,
                              onTap: () => setState(() => _searching = true),
                            ),
                            const SizedBox(width: Space.x1_5),
                          ],
                          if (client.supportsBlackboards) ...[
                            HeaderAction(
                              key: const Key('bots-blackboards-btn'),
                              icon: NomiIconData.layers,
                              tooltip: s.botsBlackboardsTitle,
                              onTap: () => push(context, const BlackboardsScreen()),
                            ),
                            const SizedBox(width: Space.x1_5),
                          ],
                          Stack(
                            clipBehavior: Clip.none,
                            children: [
                              HeaderAction(
                                key: const Key('bots-inbox-btn'),
                                icon: NomiIconData.inbox,
                                tooltip: s.botsInboxTitle,
                                onTap: () => push(
                                  context,
                                  BotInboxScreen(
                                    onOpenBot: (botId) {
                                      final match = all.where((b) => b.id == botId).firstOrNull;
                                      push(context, BotChatScreen(botId: botId, initialBot: match));
                                    },
                                  ),
                                ),
                              ),
                              if (client.pendingBotInboxCount > 0)
                                Positioned(
                                  right: -2,
                                  top: -2,
                                  child: Container(
                                    padding: const EdgeInsets.symmetric(horizontal: 5, vertical: 1),
                                    decoration: BoxDecoration(
                                      color: c.accent,
                                      borderRadius: BorderRadius.circular(Radii.pill),
                                    ),
                                    child: Text(
                                      '${client.pendingBotInboxCount}',
                                      style: t.caption.copyWith(color: c.onAccent, fontSize: 10, fontWeight: FontWeight.w700),
                                    ),
                                  ),
                                ),
                            ],
                          ),
                          const SizedBox(width: Space.x1_5),
                          HeaderAction(
                            key: const Key('bots-create-btn'),
                            icon: NomiIconData.plus,
                            tooltip: s.botsCreateTitle,
                            onTap: () => push(context, const BotQuickCreateScreen()),
                          ),
                        ],
                      ),
              ),
              if (!online)
                const Padding(
                  padding: EdgeInsets.fromLTRB(Space.page, 0, Space.page, Space.x2),
                  child: Align(alignment: Alignment.centerLeft, child: StatusLine()),
                ),
              if (all.isNotEmpty)
                Padding(
                  padding: const EdgeInsets.fromLTRB(Space.page, 0, Space.page, Space.x2),
                  child: SingleChildScrollView(
                    scrollDirection: Axis.horizontal,
                    child: Row(
                      children: [
                        for (final entry in [
                          (BotListFilter.all, s.botsFilterAll, all.length),
                          (BotListFilter.running, s.botsFilterRunning, all.where((b) => b.isRunning).length),
                          (BotListFilter.waiting, s.botsFilterWaiting, all.where((b) => b.needsYou).length),
                          (BotListFilter.failed, s.botsFilterFailed, all.where((b) => b.openDlqCount > 0).length),
                          (BotListFilter.disabled, s.botsFilterDisabled, all.where((b) => !b.enabled).length),
                        ])
                          Padding(
                            padding: const EdgeInsets.only(right: Space.x2),
                            child: ChoiceChip(
                              key: Key('bots-filter-${entry.$1.name}'),
                              label: Text('${entry.$2}${entry.$3 > 0 ? ' ${entry.$3}' : ''}'),
                              selected: _filter == entry.$1,
                              onSelected: (_) => setState(() => _filter = entry.$1),
                            ),
                          ),
                      ],
                    ),
                  ),
                ),
              Expanded(
                child: RefreshIndicator(
                  onRefresh: () => client.refreshBots(),
                  color: c.accent,
                  child: all.isEmpty
                      ? ListView(
                          children: [
                            SizedBox(
                              height: MediaQuery.sizeOf(context).height * 0.62,
                              child: !online
                                  ? EmptyState(
                                      icon: NomiIconData.wifiOff,
                                      title: s.cannotReach,
                                      body: s.cannotReachBody,
                                      action: OutlinedButton(onPressed: client.resume, child: Text(s.retryNow)),
                                    )
                                  : EmptyState(
                                      icon: NomiIconData.sparkles,
                                      title: s.botsEmptyTitle,
                                      body: s.botsEmptyBody,
                                      action: FilledButton.icon(
                                        key: const Key('bots-empty-create-btn'),
                                        onPressed: () => push(context, const BotQuickCreateScreen()),
                                        icon: NomiIcon(NomiIconData.sparkles, size: IconSizes.sm, color: c.onAccent),
                                        label: Text(s.botsCreateFirst),
                                      ),
                                    ),
                            ),
                          ],
                        )
                      : ListView(
                          key: const Key('bots-list'),
                          padding: const EdgeInsets.fromLTRB(Space.page, Space.x1, Space.page, Space.x8),
                          children: [
                            if (inbox.isNotEmpty && _filter == BotListFilter.all && _query.trim().isEmpty) ...[
                              Row(
                                children: [
                                  Text(
                                    '${s.botsWaitingSection} (${inbox.length})',
                                    style: t.caption.copyWith(color: c.accentText, fontWeight: FontWeight.w700),
                                  ),
                                  const Spacer(),
                                  GestureDetector(
                                    onTap: () => push(context, const BotInboxScreen()),
                                    child: Text(s.viewAction, style: t.caption.copyWith(color: c.accentText)),
                                  ),
                                ],
                              ),
                              const SizedBox(height: Space.x1_5),
                              for (final item in inbox.take(2))
                                Padding(
                                  padding: const EdgeInsets.only(bottom: Space.x2),
                                  child: AppCard(
                                    key: Key('bots-pinned-inbox-${item.id}'),
                                    color: c.accentSoft,
                                    borderColor: c.accent.withValues(alpha: 0.35),
                                    onTap: () {
                                      final match = all.where((b) => b.id == item.botId).firstOrNull;
                                      push(context, BotChatScreen(botId: item.botId, initialBot: match));
                                    },
                                    child: Row(
                                      children: [
                                        Expanded(
                                          child: Column(
                                            crossAxisAlignment: CrossAxisAlignment.start,
                                            children: [
                                              Text(
                                                '${item.botName.isNotEmpty ? item.botName : item.botId} · ${ago(s, item.createdAt)}',
                                                style: t.caption.copyWith(color: c.accentText, fontWeight: FontWeight.w600),
                                              ),
                                              const SizedBox(height: 2),
                                              Text(
                                                item.summary.isNotEmpty ? item.summary : item.title,
                                                maxLines: 1,
                                                overflow: TextOverflow.ellipsis,
                                                style: t.rowTitle,
                                              ),
                                            ],
                                          ),
                                        ),
                                        NomiIcon(NomiIconData.chevronRight, size: IconSizes.sm, color: c.accentText),
                                      ],
                                    ),
                                  ),
                                ),
                              const SizedBox(height: Space.x2),
                            ],
                            SectionHeader(title: s.botsMySection),
                            for (final bot in shown)
                              Padding(
                                padding: const EdgeInsets.only(bottom: Space.x2),
                                child: AppCard(
                                  key: Key('bot-card-${bot.id}'),
                                  onTap: () => unawaited(_openBot(context, bot)),
                                  child: Row(
                                    children: [
                                      BotAvatarWidget(
                                        seed: bot.id,
                                        icon: bot.icon,
                                        size: 42,
                                        badge: !bot.enabled
                                            ? 'disabled'
                                            : (bot.needsYou ? 'pending' : (bot.isRunning ? 'running' : 'none')),
                                      ),
                                      const SizedBox(width: Space.x3),
                                      Expanded(
                                        child: Column(
                                          crossAxisAlignment: CrossAxisAlignment.start,
                                          children: [
                                            Row(
                                              children: [
                                                Expanded(
                                                  child: Text(
                                                    bot.name,
                                                    maxLines: 1,
                                                    overflow: TextOverflow.ellipsis,
                                                    style: t.rowTitle.copyWith(fontWeight: FontWeight.w600),
                                                  ),
                                                ),
                                                if (bot.updatedAt > 0)
                                                  Text(listTime(s, bot.updatedAt), style: t.caption),
                                              ],
                                            ),
                                            const SizedBox(height: 2),
                                            Text(
                                              _subtitleOf(s, bot),
                                              maxLines: 1,
                                              overflow: TextOverflow.ellipsis,
                                              style: t.caption.copyWith(color: c.textSecondary),
                                            ),
                                            if (bot.lastPreview.isNotEmpty || bot.description.isNotEmpty) ...[
                                              const SizedBox(height: 2),
                                              Text(
                                                bot.lastPreview.isNotEmpty ? bot.lastPreview : bot.description,
                                                maxLines: 1,
                                                overflow: TextOverflow.ellipsis,
                                                style: t.footnote,
                                              ),
                                            ],
                                          ],
                                        ),
                                      ),
                                    ],
                                  ),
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
    );
  }

  String _subtitleOf(S s, BotSummary bot) {
    final parts = <String>[];
    if (bot.triggers.isNotEmpty) {
      parts.add(s.botsTriggerSourceLabel(bot.triggers.first.kind));
    }
    if (bot.workflows.isNotEmpty) {
      parts.add(s.botsWorkflowCount(bot.workflows.length + 1));
    }
    if (bot.pendingInboxCount > 0) {
      parts.add(s.botsPendingCount(bot.pendingInboxCount));
    }
    if (bot.openDlqCount > 0) {
      parts.add(s.botsDlqCount(bot.openDlqCount));
    }
    if (!bot.enabled) {
      parts.add(s.botsFilterDisabled);
    }
    return parts.join(' · ');
  }
}
