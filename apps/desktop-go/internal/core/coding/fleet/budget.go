package fleet

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/agents"
)

// ManagedUnit 描述一个受内存守护统一监管的子进程单元（覆盖 harness 标签、mainchat、mcp、shell）。
type ManagedUnit struct {
	Kind       string // "tab" | "mainchat" | "mcp" | "shell"
	ID         string
	Title      string
	RootPids   []int
	Foreground bool
	Paused     *Paused
	Origin     string // "conversation" | "task" | "workbench" | "chat" | "mcp" | "shell"
}

func (u ManagedUnit) key() string {
	return u.Kind + ":" + u.ID
}

// AbortReason 描述内存守护强杀某个托管单元的原因与现场诊断摘要。
type AbortReason struct {
	Code        string // "single_limit" | "extreme_limit" | "rapid_spike" | "total_budget" | "frozen_escalation"
	UsedBytes   float64
	LimitBytes  float64
	TotalBytes  float64
	BudgetBytes float64
	TopProcs    []string // Top-3 进程 "name(pid):size" 诊断摘要
}

type unitSample struct {
	unit            ManagedUnit
	pids            []int
	bytes           float64
	topProcs        []string
	protectedPids   []int
	descendantPids  []int
	protectedBytes  float64
	descendantBytes float64
}

type prevSample struct {
	bytes float64
	at    time.Time
}

const (
	rapidSpikeBytes    = 3.0 * 1024 * 1024 * 1024 // 单个周期暴涨 >= 3 GiB 且接近限额即提前强杀
	rapidSpikeMaxGap   = 5 * time.Second
	crashLoopHoldTTL   = 10 * time.Minute
	maxAbortsPerCycle  = 2
	budgetReleaseRatio = 0.8
	trimMinCooldown    = 15 * time.Second
	trimWindow         = 10 * time.Minute
	maxTrimsPerWindow  = 3
	mcpHelperMaxBytes  = 512.0 * 1024 * 1024
)

func isWrapperProc(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	n = strings.TrimSuffix(n, ".exe")
	switch n {
	case "sandbox-exec", "bwrap", "sh", "bash", "zsh", "cmd", "env", "node", "npx", "pnpm", "npm":
		return true
	}
	return false
}

// classifyUnitProcesses 将单元内进程划分为受保护主干（根进程、沙箱/壳包装层下的 CLI 主进程、轻量 MCP helper）
// 与可精准清理的后代子进程（按深度从深到浅、同深度按 RSS 降序排列，优先终止叶节点）。
func classifyUnitProcesses(table *agents.ProcTable, u ManagedUnit, allPids []int, selfPid int) (protectedPids, descendantPids []int, protectedBytes, descendantBytes float64) {
	if table == nil || len(allPids) == 0 {
		return nil, nil, 0, 0
	}
	memberSet := make(map[int]bool, len(allPids))
	for _, p := range allPids {
		if p > 1 && p != selfPid {
			memberSet[p] = true
		}
	}
	children := make(map[int][]int)
	for p := range memberSet {
		rp, ok := table.Get(float64(p))
		if !ok {
			continue
		}
		ppid := int(rp.Ppid)
		if ppid != p && memberSet[ppid] {
			children[ppid] = append(children[ppid], p)
		}
	}
	type node struct {
		pid   int
		depth int
	}
	protected := make(map[int]bool)
	protDepth := make(map[int]int)
	var queue []node
	for _, r := range u.RootPids {
		if r > 1 && r != selfPid && memberSet[r] && !protected[r] {
			protected[r] = true
			protDepth[r] = 0
			queue = append(queue, node{pid: r, depth: 0})
		}
	}
	for i := 0; i < len(queue); i++ {
		cur := queue[i]
		curProc, curOK := table.Get(float64(cur.pid))
		canPenetrateAgent := cur.depth < 2 && (cur.depth == 0 || (curOK && isWrapperProc(curProc.Name)))
		canProtectMcp := cur.depth < 3
		if !canPenetrateAgent && !canProtectMcp {
			continue
		}
		for _, c := range children[cur.pid] {
			if protected[c] {
				continue
			}
			cp, ok := table.Get(float64(c))
			if !ok {
				continue
			}
			if canPenetrateAgent && len(agents.Classify([]agents.RawProc{cp}, float64(selfPid))) > 0 {
				protected[c] = true
				protDepth[c] = cur.depth + 1
				queue = append(queue, node{pid: c, depth: cur.depth + 1})
				continue
			}
			if canProtectMcp && (strings.Contains(cp.Cmd, "--computer-mcp") || strings.Contains(cp.Cmd, "--context-mcp")) && cp.RSS < mcpHelperMaxBytes {
				protected[c] = true
				protDepth[c] = cur.depth + 1
			}
		}
	}

	depthOf := func(pid int) int {
		seen := map[int]bool{pid: true}
		cur := pid
		d := 0
		for {
			rp, ok := table.Get(float64(cur))
			if !ok {
				return math.MaxInt32
			}
			ppid := int(rp.Ppid)
			if protected[ppid] {
				return d + 1
			}
			if !memberSet[ppid] || seen[ppid] {
				return math.MaxInt32
			}
			seen[ppid] = true
			cur = ppid
			d++
		}
	}

	type descItem struct {
		pid   int
		depth int
		rss   float64
	}
	var descItems []descItem
	for _, p := range allPids {
		if !memberSet[p] {
			continue
		}
		var rss float64
		if rp, ok := table.Get(float64(p)); ok {
			rss = rp.RSS
		}
		if protected[p] {
			protectedPids = append(protectedPids, p)
			protectedBytes += rss
		} else {
			descItems = append(descItems, descItem{pid: p, depth: depthOf(p), rss: rss})
			descendantBytes += rss
		}
	}
	sort.Slice(descItems, func(i, j int) bool {
		if descItems[i].depth != descItems[j].depth {
			return descItems[i].depth > descItems[j].depth
		}
		return descItems[i].rss > descItems[j].rss
	})
	if len(descItems) > 0 {
		descendantPids = make([]int, len(descItems))
		for i, it := range descItems {
			descendantPids[i] = it.pid
		}
	}
	return protectedPids, descendantPids, protectedBytes, descendantBytes
}

// FormatBytes 将字节数格式化为易读的人类字符串（MiB / GiB）。
func FormatBytes(b float64) string {
	const (
		mib = 1024.0 * 1024
		gib = 1024.0 * mib
	)
	if b >= gib {
		return fmt.Sprintf("%.1f GB", b/gib)
	}
	return fmt.Sprintf("%.0f MB", b/mib)
}

// collectUnitUsage 通过 GroupSubtree（含孤儿同组孙进程与 Windows Job 成员）汇总单元的真实占用与 Top-3 进程。
func collectUnitUsage(table *agents.ProcTable, roots []int, selfPid int, jobPids func(int) []int) (pids []int, total float64, topProcs []string) {
	if table == nil || len(roots) == 0 {
		return nil, 0, nil
	}
	seen := map[int]bool{}
	type procMem struct {
		pid  int
		name string
		rss  float64
	}
	var list []procMem
	for _, r := range roots {
		if r <= 1 || r == selfPid {
			continue
		}
		var extra []int
		if jobPids != nil {
			extra = jobPids(r)
		}
		sub := table.GroupSubtree(float64(r), extra)
		if len(sub) == 0 {
			if !seen[r] {
				seen[r] = true
				pids = append(pids, r)
			}
			continue
		}
		for _, pf := range sub {
			p := int(pf)
			if p <= 1 || p == selfPid || seen[p] {
				continue
			}
			seen[p] = true
			pids = append(pids, p)
			if rp, ok := table.Get(pf); ok {
				total += rp.RSS
				list = append(list, procMem{pid: p, name: rp.Name, rss: rp.RSS})
			}
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].rss > list[j].rss })
	n := min(3, len(list))
	if n > 0 {
		topProcs = make([]string, n)
		for i := 0; i < n; i++ {
			topProcs[i] = fmt.Sprintf("%s(%d):%s", list[i].name, list[i].pid, FormatBytes(list[i].rss))
		}
	}
	return pids, total, topProcs
}

// SetBootCrashLoopHold 启动检测到崩溃循环残留时调用，临时扣留自动后台任务调度。
func (s *Service) SetBootCrashLoopHold(on bool) {
	wasHolding := s.Holding()
	s.mu.Lock()
	s.gov.bootCrashLoop = on
	if on {
		s.gov.bootCrashLoopAt = s.d.Now()
	} else {
		s.gov.bootCrashLoopAt = time.Time{}
	}
	s.mu.Unlock()
	if wasHolding && !s.Holding() {
		s.release()
	}
	s.Changed()
}

// allManagedUnits 汇总编排器标签与外部托管单元（mainchat / mcp / shell）。
func (s *Service) allManagedUnits() []ManagedUnit {
	fg := ""
	if s.d.Foreground != nil {
		fg = s.d.Foreground()
	}
	var out []ManagedUnit
	if s.d.Tabs != nil {
		for _, t := range s.d.Tabs() {
			if len(t.Pids) == 0 && t.Paused == nil {
				continue
			}
			out = append(out, ManagedUnit{
				Kind:       "tab",
				ID:         t.ID,
				Title:      t.Title,
				RootPids:   t.Pids,
				Foreground: t.ID != "" && t.ID == fg,
				Paused:     t.Paused,
				Origin:     tabOrigin(t),
			})
		}
	}
	if s.d.ManagedUnits != nil {
		for _, u := range s.d.ManagedUnits() {
			if len(u.RootPids) == 0 {
				continue
			}
			out = append(out, u)
		}
	}
	return out
}

func (s *Service) emitMemoryEvent(level, action string, detail map[string]any) {
	if s.d.OnMemoryEvent != nil {
		s.d.OnMemoryEvent(level, action, detail)
	}
}

func (s *Service) totalBudgetBytes() float64 {
	if s.d.TotalMemoryBudgetBytes != nil {
		return s.d.TotalMemoryBudgetBytes()
	}
	return 0
}
