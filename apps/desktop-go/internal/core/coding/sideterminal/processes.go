package sideterminal

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/bgproc"
)

func (m *Manager) isProjectDirValid(dir string) bool {
	if !isExistingDir(dir) || m.isAllowed(dir) != "" {
		return false
	}
	if m.deps.CheckProjectDir != nil && m.deps.CheckProjectDir(dir) != "" {
		return false
	}
	return true
}

// resolveWorkspaceDir 仅解析经过安全校验的真实项目/工作区目录（绝不回退 HomeDir / Getwd）。
func (m *Manager) resolveWorkspaceDir(projectID, requestedCwd string, explicitCwd bool) string {
	requested := strings.TrimSpace(requestedCwd)
	if strings.HasPrefix(strings.ToLower(requested), "ssh://") {
		return ""
	}
	if projectID != "" && m.deps.ProjectPrimary != nil {
		if prim := strings.TrimSpace(m.deps.ProjectPrimary(projectID)); strings.HasPrefix(strings.ToLower(prim), "ssh://") {
			return ""
		}
	}
	if explicitCwd && requested != "" {
		cleaned := filepath.Clean(requested)
		if m.isProjectDirValid(cleaned) {
			return cleaned
		}
		return ""
	}
	if projectID != "" && m.deps.ProjectPrimary != nil {
		if prim := strings.TrimSpace(m.deps.ProjectPrimary(projectID)); prim != "" {
			cleaned := filepath.Clean(prim)
			if m.isProjectDirValid(cleaned) {
				return cleaned
			}
		}
	}
	if requested != "" {
		cleanedReq := filepath.Clean(requested)
		if m.deps.FindProjectPrimary != nil {
			if prim := strings.TrimSpace(m.deps.FindProjectPrimary(cleanedReq)); prim != "" {
				cleanedPrim := filepath.Clean(prim)
				if m.isProjectDirValid(cleanedPrim) {
					return cleanedPrim
				}
			}
		}
		if m.isProjectDirValid(cleanedReq) {
			return cleanedReq
		}
	}
	return ""
}

// ShellPIDs 返回当前活跃内置终端的 shell PID -> 目录快照。
func (m *Manager) ShellPIDs() map[int]string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.slots) == 0 {
		return nil
	}
	out := make(map[int]string, len(m.slots))
	for _, slot := range m.slots {
		if slot == nil || slot.current == nil || slot.current.closed || slot.current.pty == nil {
			continue
		}
		if pid := slot.current.pty.PID(); pid > 1 {
			out[pid] = slot.current.cwd
		}
	}
	return out
}

func (m *Manager) scanInputFor(wsDir, tabID string, maxAge time.Duration) bgproc.ScanInput {
	var tabPids []int
	if tabID != "" && m.deps.TabPids != nil {
		tabPids = m.deps.TabPids(tabID)
	}
	var allTabPids map[string][]int
	if m.deps.AllTabPids != nil {
		allTabPids = m.deps.AllTabPids()
	}
	return bgproc.ScanInput{
		SelfPid:            os.Getpid(),
		WorkspaceDir:       wsDir,
		TabID:              tabID,
		TabPids:            tabPids,
		AllTabPids:         allTabPids,
		SideTerminalShells: m.ShellPIDs(),
		MaxTableAge:        maxAge,
	}
}

// ListProcesses 列出当前工作区 / 会话关联的后台进程列表。
func (m *Manager) ListProcesses(in ListProcessesInput) ListProcessesResult {
	wsDir := m.resolveWorkspaceDir(in.ProjectID, in.Cwd, in.ExplicitCwd)
	tabID := strings.TrimSpace(in.TabID)
	if wsDir == "" && tabID == "" {
		return ListProcessesResult{Processes: []bgproc.Process{}}
	}
	procs, stale, _ := bgproc.ScanAndCollectStale(m.scanInputFor(wsDir, tabID, 2*time.Second))
	if len(stale) > 0 {
		m.reapStaleAsync(stale)
	}
	if procs == nil {
		procs = []bgproc.Process{}
	}
	for i := range procs {
		if procs[i].Ports == nil {
			procs[i].Ports = []int64{}
		}
		if procs[i].Children == nil {
			procs[i].Children = []bgproc.ChildProcess{}
		}
	}
	return ListProcessesResult{
		Cwd:       wsDir,
		Processes: procs,
	}
}

const reapCooldown = 10 * time.Second

func (m *Manager) filterReapTargets(stale []bgproc.StaleHelper, now time.Time) []bgproc.StaleHelper {
	if len(stale) == 0 {
		return nil
	}
	m.reapMu.Lock()
	defer m.reapMu.Unlock()
	if m.recentReaped == nil {
		m.recentReaped = map[int]time.Time{}
	}
	for pid, ts := range m.recentReaped {
		if now.Sub(ts) >= reapCooldown {
			delete(m.recentReaped, pid)
		}
	}
	var out []bgproc.StaleHelper
	for _, item := range stale {
		if ts, ok := m.recentReaped[item.Pid]; ok && now.Sub(ts) < reapCooldown {
			continue
		}
		m.recentReaped[item.Pid] = now
		out = append(out, item)
	}
	return out
}

func (m *Manager) reapStaleAsync(stale []bgproc.StaleHelper) {
	targets := m.filterReapTargets(stale, time.Now())
	if len(targets) == 0 {
		return
	}
	go bgproc.ReapStale(targets, bgproc.ReapOptions{
		SelfPid: os.Getpid(),
		KillFn:  m.deps.KillPid,
	})
}

// ReapOrphanHelpers 在启动或空闲时清理残留的失效 MCP 桥接与孤儿 node_repl 辅助进程。
func (m *Manager) ReapOrphanHelpers() {
	stale := bgproc.FindGlobalStaleHelpers(m.scanInputFor("", "", 0))
	targets := m.filterReapTargets(stale, time.Now())
	if len(targets) == 0 {
		return
	}
	bgproc.ReapStale(targets, bgproc.ReapOptions{
		SelfPid: os.Getpid(),
		KillFn:  m.deps.KillPid,
	})
}

// StopProcess 安全校验后终止当前工作区 / 会话下的指定后台进程树。
func (m *Manager) StopProcess(in StopProcessInput) StopProcessResult {
	wsDir := m.resolveWorkspaceDir(in.ProjectID, in.Cwd, in.ExplicitCwd)
	tabID := strings.TrimSpace(in.TabID)
	if wsDir == "" && tabID == "" {
		msg := "no valid workspace directory"
		return StopProcessResult{OK: false, Message: &msg}
	}
	res := bgproc.Stop(bgproc.StopInput{
		ScanInput: m.scanInputFor(wsDir, tabID, 0),
		Pid:       int(in.Pid),
		KillFn:    m.deps.KillPid,
	})
	if res.OK {
		return StopProcessResult{OK: true}
	}
	var msg *string
	if res.Message != "" {
		m := res.Message
		if len(m) > 500 {
			m = m[:500]
		}
		msg = &m
	}
	return StopProcessResult{OK: false, Message: msg}
}
