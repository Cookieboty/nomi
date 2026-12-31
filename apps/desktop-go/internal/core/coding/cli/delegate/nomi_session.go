package delegate

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	tasks "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/taskmodel"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

// BotConvMeta describes provenance metadata projected to a visible Assistant conversation.
type BotConvMeta struct {
	BotID     string `json:"botId"`
	BotName   string `json:"botName"`
	RunID     string `json:"runId"`
	NodeID    string `json:"nodeId,omitempty"`
	TaskID    string `json:"taskId"`
	ProjectID string `json:"projectId,omitempty"`
}

// ConvBridge projects Bot-delegated Nomi sessions to convstore conversations.
type ConvBridge interface {
	CreateBotConversation(meta BotConvMeta, title, userPrompt string) (convID string, err error)
	AppendBotTurn(convID, role, content, taskID string, changedFiles []string) error
	IsUserTurnActive(convID string) bool
}

func (s *Service) setBotConv(taskID, convID string) {
	if s == nil || taskID == "" || convID == "" {
		return
	}
	s.mu.Lock()
	if s.botConvs == nil {
		s.botConvs = map[string]string{}
	}
	s.botConvs[taskID] = convID
	s.mu.Unlock()
}

func (s *Service) botConvOf(taskID string) string {
	if s == nil || taskID == "" {
		return ""
	}
	s.mu.Lock()
	id := s.botConvs[taskID]
	s.mu.Unlock()
	return id
}

func (s *Service) resolveDelegateWorkspace(c *execCtx, in *util.Obj, toolName string) (ws desktop.Workspace, projectID string, targetCwd string, err error) {
	explicitProject := trim(optStr(in, "projectId"))
	targetProject := explicitProject
	defaultProject := trim(c.ec.ProjectID)
	reqCwd := trim(optStr(in, "cwd"))
	prov, hasProv := desktop.ProvenanceFrom(c.sig)
	if targetProject == "" && reqCwd != "" {
		candidates := []string{}
		if defaultProject != "" {
			candidates = append(candidates, defaultProject)
		}
		if hasProv {
			for _, id := range prov.AllowedProjectIDs {
				id = trim(id)
				if id != "" && !contains(candidates, id) {
					candidates = append(candidates, id)
				}
			}
		}
		for _, id := range candidates {
			candidate := s.d.Desktop.WorkspaceOfContext(c.sig, id)
			if workspaceContainsDelegatePath(candidate, reqCwd) {
				targetProject = id
				break
			}
		}
		if targetProject == "" && hasProv && prov.AllowedProjectIDs != nil {
			if s.d.Desktop != nil {
				g := s.d.Desktop.Guard(reqCwd, "write", false)
				tp, hasTP := s.d.Desktop.(interface{ WithinTaskPaths(context.Context, string) bool })
				if g.OK && (!hasTP || tp.WithinTaskPaths(c.sig, g.Real)) {
					return desktop.Workspace{Primary: g.Real}, "", g.Real, nil
				}
			}
			return desktop.Workspace{}, "", "", derr("cwd_outside_workspace", "工作目录不属于当前允许的任何项目")
		}
	}
	if targetProject == "" {
		targetProject = defaultProject
	}
	if hasProv && !prov.AllowsProject(targetProject) {
		return desktop.Workspace{}, "", "", derr("cwd_outside_workspace", "项目 "+targetProject+" 不在当前委派允许的项目范围内")
	}
	var projArg any
	if targetProject != "" {
		projArg = targetProject
	}
	ws = s.d.Desktop.WorkspaceOfContext(c.sig, projArg)
	if targetProject == "" && !ws.Empty() && ws.ProjectID != "" {
		targetProject = ws.ProjectID
	}
	if explicitProject != "" && reqCwd != "" && !workspaceContainsDelegatePath(ws, reqCwd) {
		return desktop.Workspace{}, "", "", derr("cwd_outside_workspace", "cwd 不属于显式指定的项目 "+explicitProject)
	}

	var isolatedWT string
	if hasProv && prov.EnsureWriteScope != nil {
		wt, werr := prov.EnsureWriteScope(c.sig, toolName, targetProject, reqCwd)
		if werr != nil {
			return desktop.Workspace{}, "", "", derr("cwd_outside_workspace", werr.Error())
		}
		isolatedWT = trim(wt)
	}
	if isolatedWT == "" && hasProv && prov.WorktreeFor != nil && targetProject != "" {
		isolatedWT = trim(prov.WorktreeFor(targetProject))
	}
	if isolatedWT != "" && !contains(ws.Extra, isolatedWT) && !strings.EqualFold(ws.Primary, isolatedWT) {
		ws.Extra = append(ws.Extra, isolatedWT)
	}

	targetCwd = reqCwd
	if isolatedWT != "" {
		baseTarget := targetCwd
		if baseTarget == "" {
			baseTarget = ws.Primary
		}
		if baseTarget != "" {
			targetCwd = rebaseDelegatePathIntoWorktree(baseTarget, ws, isolatedWT)
		} else {
			targetCwd = isolatedWT
		}
	}
	return ws, targetProject, targetCwd, nil
}

func canonicalDelegatePath(raw string) string {
	clean := filepath.Clean(raw)
	if eval, err := filepath.EvalSymlinks(clean); err == nil {
		return eval
	}
	var tail []string
	cur := clean
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			return clean
		}
		tail = append([]string{filepath.Base(cur)}, tail...)
		cur = parent
		if eval, err := filepath.EvalSymlinks(cur); err == nil {
			parts := append([]string{eval}, tail...)
			return filepath.Join(parts...)
		}
	}
}

func expandDelegateHome(raw string) string {
	if raw == "~" || strings.HasPrefix(raw, "~/") || strings.HasPrefix(raw, `~\`) {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if raw == "~" {
				return home
			}
			return filepath.Join(home, raw[2:])
		}
	}
	return raw
}

func workspaceContainsDelegatePath(ws desktop.Workspace, raw string) bool {
	raw = expandDelegateHome(trim(raw))
	if raw == "" || ws.Empty() {
		return false
	}
	if !filepath.IsAbs(raw) && ws.Primary != "" {
		raw = filepath.Join(ws.Primary, raw)
	}
	clean := canonicalDelegatePath(raw)
	plat := desktop.Platform()
	for _, root := range ws.Roots() {
		if desktop.IsInside(clean, canonicalDelegatePath(root), plat) {
			return true
		}
	}
	return false
}

func rebaseDelegatePathIntoWorktree(rawPath string, ws desktop.Workspace, wt string) string {
	rawPath = expandDelegateHome(trim(rawPath))
	if rawPath == "" || wt == "" {
		return rawPath
	}
	if !filepath.IsAbs(rawPath) {
		if ws.Primary != "" {
			rawPath = filepath.Join(ws.Primary, rawPath)
		} else {
			return filepath.Join(wt, rawPath)
		}
	}
	cleanRaw := canonicalDelegatePath(rawPath)
	cleanWT := canonicalDelegatePath(wt)
	plat := desktop.Platform()
	if desktop.IsInside(cleanRaw, cleanWT, plat) {
		return rawPath
	}
	if ws.Primary != "" {
		if gitRoot := ResolveGitRoot(ws.Primary); gitRoot != "" {
			cleanGit := canonicalDelegatePath(gitRoot)
			if desktop.IsInside(cleanRaw, cleanGit, plat) {
				if rel, err := filepath.Rel(cleanGit, cleanRaw); err == nil && !strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel) {
					return filepath.Join(wt, rel)
				}
			}
		} else {
			cleanPrimary := canonicalDelegatePath(ws.Primary)
			if desktop.IsInside(cleanRaw, cleanPrimary, plat) {
				if rel, err := filepath.Rel(cleanPrimary, cleanRaw); err == nil && !strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel) {
					return filepath.Join(wt, rel)
				}
			}
		}
	}
	if gitRoot := ResolveGitRoot(cleanRaw); gitRoot != "" {
		cleanGit := canonicalDelegatePath(gitRoot)
		if desktop.IsInside(cleanRaw, cleanGit, plat) {
			if rel, err := filepath.Rel(cleanGit, cleanRaw); err == nil && !strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel) {
				return filepath.Join(wt, rel)
			}
		}
	}
	return rawPath
}

func waitNomiTaskSettled(ctx context.Context, port TaskPort, taskID string, pauseParent func() func(), touchParent func()) *tasks.Record {
	if touchParent != nil {
		touchParent()
	}
	ch := make(chan struct{}, 8)
	signal := func(id string) {
		if id == "" || id == taskID {
			select {
			case ch <- struct{}{}:
			default:
			}
		}
	}
	off := port.OnChange(signal)
	defer off()
	if actPort, ok := port.(interface{ OnActivity(func(string)) func() }); ok {
		offAct := actPort.OnActivity(signal)
		defer offAct()
	}

	var resumeParent func()
	defer func() {
		if resumeParent != nil {
			resumeParent()
		}
	}()

	var done <-chan struct{}
	if ctx != nil {
		done = ctx.Done()
	}
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()

	for {
		rec := port.Get(taskID)
		if rec != nil {
			if contains(taskSettled, rec.Task.Status) || rec.Task.Status == tasks.StatusIdle {
				return rec
			}
			if rec.Task.Status == tasks.StatusWaitingUser && pauseParent != nil && resumeParent == nil {
				resumeParent = pauseParent()
			} else if rec.Task.Status != tasks.StatusWaitingUser && resumeParent != nil {
				resumeParent()
				resumeParent = nil
			}
		}
		select {
		case <-ch:
			if touchParent != nil {
				touchParent()
			}
		case <-ticker.C:
		case <-done:
			port.Command(taskID, tasks.Command{Type: "cancel"})
			return port.Get(taskID)
		}
	}
}

func isBotManualRoot(ctx context.Context) (desktop.CallProvenance, bool) {
	prov, ok := desktop.ProvenanceFrom(ctx)
	if !ok {
		return desktop.CallProvenance{}, false
	}
	return prov, prov.RootKind == desktop.ProvenanceBotManual && prov.Depth == 0 && !prov.Tainted
}
