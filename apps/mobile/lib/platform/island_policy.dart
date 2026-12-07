/// Mobile mirror of desktop `internal/core/companion/island/policy.go`.
///
/// Desktop rules (灵动岛 + fallback system notifications share this gate):
/// - Progress (running / mid-task) never shows.
/// - While the workbench is visible and the user is viewing that session, nothing shows.
/// - While the workbench is visible but the user is elsewhere, only actionable + alert show.
/// - While the workbench is hidden (app backgrounded), non-progress classes show.
enum IslandClass {
  progress,
  completion,
  actionable,
  alert,
  other,
}

class IslandScreen {
  const IslandScreen({
    this.workbenchVisible = false,
    this.foregroundSession = '',
  });

  /// App UI is on screen (not backgrounded / not covered by OS as "hidden").
  final bool workbenchVisible;

  /// Session the user is currently viewing; empty when not focused on a session.
  final String foregroundSession;

  static const hidden = IslandScreen();
}

/// Classify a mobile live-island / reminder candidate the same way desktop does.
///
/// Mirrors `island.Classify`: status switch first, then kind fallthrough.
/// There is no dedicated `idle` status branch on desktop — idle falls through to
/// the kind switch (`agent` / `reminder` → completion).
IslandClass classifyIsland({required String status, String kind = 'agent'}) {
  switch (status) {
    case 'running':
      return IslandClass.progress;
    case 'failed':
    case 'error':
      return IslandClass.alert;
    case 'done':
      return IslandClass.completion;
    case 'waitingApproval':
    case 'approval':
    case 'attention':
      return kind == 'message' ? IslandClass.other : IslandClass.actionable;
    default:
      // Desktop: idle and other unknown statuses fall through to kind.
      if (kind == 'reminder') return IslandClass.completion;
      if (kind == 'agent') return IslandClass.completion;
      return IslandClass.other;
  }
}

/// Whether this class/session should surface on Dynamic Island / 流体云 / Live Updates /
/// the in-app LiveIslandBar (same gate as desktop `ShouldShow`).
bool shouldShowIsland({
  required IslandClass classification,
  required String sessionId,
  required IslandScreen screen,
}) {
  if (classification == IslandClass.progress) return false;
  if (screen.workbenchVisible &&
      sessionId.isNotEmpty &&
      sessionId == screen.foregroundSession) {
    return false;
  }
  if (!screen.workbenchVisible) return true;
  return classification == IslandClass.actionable || classification == IslandClass.alert;
}
