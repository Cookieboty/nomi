package bots

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// ProjectSummary describes an available workspace project registered in Nomi.
type ProjectSummary struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Primary string   `json:"primary"`
	Folders []string `json:"folders,omitempty"`
}

// DialogueTurnSummary holds a compact historical manual exchange for multi-turn Bot continuity.
type DialogueTurnSummary struct {
	User      string `json:"user"`
	Assistant string `json:"assistant"`
}

// AllPaths returns deduplicated non-empty workspace directories for the project (primary first).
func (p ProjectSummary) AllPaths() []string {
	var out []string
	seen := make(map[string]struct{}, 1+len(p.Folders))
	add := func(dir string) {
		trimmed := strings.TrimSpace(dir)
		if trimmed == "" {
			return
		}
		if _, ok := seen[trimmed]; ok {
			return
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}
	add(p.Primary)
	for _, f := range p.Folders {
		add(f)
	}
	return out
}

func isASCIIWordByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9')
}

func containsTokenRespectingASCIIBoundary(haystack, needle string) bool {
	if needle == "" || haystack == "" {
		return false
	}
	start := 0
	for {
		idx := strings.Index(haystack[start:], needle)
		if idx < 0 {
			return false
		}
		pos := start + idx
		end := pos + len(needle)
		leftOK := pos == 0 || !isASCIIWordByte(haystack[pos-1])
		rightOK := end == len(haystack) || !isASCIIWordByte(haystack[end])
		if leftOK && rightOK {
			return true
		}
		start = pos + len(needle)
	}
}

// MatchProjectForText finds a unique project matching user text by ID, name, folder basename, or unique token.
func MatchProjectForText(text string, projects []ProjectSummary) (ProjectSummary, bool) {
	lower := strings.ToLower(strings.TrimSpace(text))
	if lower == "" || len(projects) == 0 {
		return ProjectSummary{}, false
	}

	bestLen := 0
	bestIdx := -1
	tied := false

	checkCandidate := func(idx int, raw string) {
		cand := strings.ToLower(strings.TrimSpace(raw))
		if len([]rune(cand)) < 2 {
			return
		}
		if !containsTokenRespectingASCIIBoundary(lower, cand) {
			return
		}
		candLen := len(cand)
		if candLen > bestLen {
			bestLen = candLen
			bestIdx = idx
			tied = false
		} else if candLen == bestLen && idx != bestIdx {
			tied = true
		}
	}

	// Pass 1: exact match on project ID, project name, or primary folder basename.
	for i, p := range projects {
		checkCandidate(i, p.ID)
		checkCandidate(i, p.Name)
		if p.Primary != "" {
			checkCandidate(i, filepath.Base(p.Primary))
		}
	}
	if bestIdx >= 0 && !tied {
		return projects[bestIdx], true
	}

	// Pass 2: unique token match (e.g. "nomi" matching "nomi-ai").
	splitTokens := func(s string) []string {
		return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
			return r == '-' || r == '_' || r == '.' || r == ' ' || r == '/' || r == '\\'
		})
	}
	matchedIndices := make(map[int]struct{})
	for i, p := range projects {
		var tokens []string
		tokens = append(tokens, splitTokens(p.Name)...)
		if p.Primary != "" {
			tokens = append(tokens, splitTokens(filepath.Base(p.Primary))...)
		}
		for _, tok := range tokens {
			if len([]rune(tok)) < 3 {
				continue
			}
			if containsTokenRespectingASCIIBoundary(lower, tok) {
				matchedIndices[i] = struct{}{}
				break
			}
		}
	}
	if len(matchedIndices) == 1 {
		for idx := range matchedIndices {
			return projects[idx], true
		}
	}
	return ProjectSummary{}, false
}

// MatchProjectForTurns resolves a project from the current user turn first, falling back to recent history (newest to oldest).
func MatchProjectForTurns(currentText string, history []DialogueTurnSummary, projects []ProjectSummary) (ProjectSummary, bool) {
	if p, ok := MatchProjectForText(currentText, projects); ok {
		return p, true
	}
	for i := len(history) - 1; i >= 0; i-- {
		if strings.TrimSpace(history[i].User) == "" {
			continue
		}
		if p, ok := MatchProjectForText(history[i].User, projects); ok {
			return p, true
		}
	}
	return ProjectSummary{}, false
}

// BuildProjectsPromptContext formats Nomi workspace projects and tool guidance for Bot LLM/Agent prompts.
func BuildProjectsPromptContext(projects []ProjectSummary, active *ProjectSummary, bound bool) string {
	return BuildProjectsPromptContextWithScratch(projects, active, bound, "")
}

// BuildProjectsPromptContextWithScratch formats Nomi workspace projects and optional Bot scratchpad guidance.
func BuildProjectsPromptContextWithScratch(projects []ProjectSummary, active *ProjectSummary, bound bool, scratchDir string) string {
	scratchDir = strings.TrimSpace(scratchDir)
	if len(projects) == 0 && active == nil {
		if scratchDir == "" {
			return ""
		}
		return fmt.Sprintf("## 独立临时工作区\n非代码仓库任务（如生成文档、处理数据、编写临时脚本）可使用独立目录 `%s`；如配有 `office_create` 工具且用户要求保存到桌面/下载/文档目录，请优先直接调用 `office_create` 并指定 `destination`。", scratchDir)
	}
	var sb strings.Builder
	sb.WriteString("## Nomi 已登记项目与工程环境\n")
	if len(projects) > 0 {
		sb.WriteString("以下是 Nomi 当前已添加并经过工作区校验的本地项目：\n")
		for _, p := range projects {
			sb.WriteString(fmt.Sprintf("- %s (id: %s, primary: %s", p.Name, p.ID, p.Primary))
			if len(p.Folders) > 0 {
				sb.WriteString(", extra: ")
				sb.WriteString(strings.Join(p.Folders, ", "))
			}
			sb.WriteString(")\n")
		}
	}
	if active != nil && active.Primary != "" {
		if bound {
			sb.WriteString(fmt.Sprintf("当前 Bot 已绑定默认工作区项目：%s (%s)。\n", active.Name, active.Primary))
		} else {
			sb.WriteString(fmt.Sprintf("已根据对话自动定位到当前工作区项目：%s (%s)。\n", active.Name, active.Primary))
		}
		if scratchDir != "" {
			sb.WriteString(fmt.Sprintf("只读审查、构建测试或文本比对产生的临时文件、草稿及重定向日志（如 `> xxx.log`）必须写入独立临时目录 `%s`（或系统临时目录），请勿留在项目 Git 工作区，也不要 `cd` 回主仓库目录写入临时文件，以免污染仓库并触发代码合并审批。\n", scratchDir))
		}
	} else if len(projects) > 0 {
		sb.WriteString("当前对话尚未指向任何已登记的代码仓库：")
		sb.WriteString("对于生成 Word/Excel/PDF 文档、处理数据或运行临时脚本等通用任务，请优先使用 `office_create`（支持 `destination: \"desktop\" | \"downloads\" | \"documents\" | \"scratch\"`）；")
		if scratchDir != "" {
			sb.WriteString(fmt.Sprintf("如需写入临时文件或运行辅助脚本，请使用独立临时目录 `%s`，不要借用任何 Git 代码仓库。", scratchDir))
		} else {
			sb.WriteString("不要借用未提及的 Git 代码仓库作为临时目录。")
		}
		sb.WriteString("仅在用户明确提及要查看或修改某个项目时，才传对应的 `projectId` 或项目路径。\n")
	}
	sb.WriteString("可直接基于以上已知项目路径使用工程工具完成任务：\n")
	sb.WriteString("- 需要时可调用 `nomi_list_projects` 重新查询项目列表；\n")
	sb.WriteString("- 已有工作区读写与命令能力（`fs_list`、`fs_search`、`fs_read_text`、`fs_edit`、`fs_write_text`、`workspace_run`、`delegate_to_cli`）；\n")
	sb.WriteString("- 执行需要确认的文件修改或工作区命令时会弹窗请求用户批准；不要要求用户重复提供已知的本地仓库路径。")
	return sb.String()
}

// LoadRecentManualHistory retrieves recent manual conversation turns (including
// interrupted/failed/cancelled turns with branch/progress notes and general dialogue)
// for continuity across runs.
func LoadRecentManualHistory(store *Store, botID, excludeRunID string, limit int) []DialogueTurnSummary {
	if store == nil || strings.TrimSpace(botID) == "" {
		return nil
	}
	if limit <= 0 {
		limit = 6
	}
	type histEntry struct {
		at        int64
		user      string
		assistant string
	}
	var entries []histEntry
	runs, err := store.ListRuns(botID, limit*4)
	if err == nil {
		for _, r := range runs {
			if r.ID == excludeRunID || r.TriggerKind != "manual" {
				continue
			}
			switch r.Status {
			case RunCompleted, RunFailed, RunDeadLettered, RunCancelled:
			default:
				continue
			}
			userText := extractTriggerUserText(r.TriggerPayload)
			cps, cerr := store.ListCheckpoints(r.ID)
			if cerr != nil {
				cps = nil
			}
			assistantText := ""
			if r.Status == RunCompleted {
				assistantText = extractRunReplyOutput(cps)
			} else {
				assistantText = formatInterruptedRunSummary(store, r, cps)
			}
			if userText == "" && assistantText == "" {
				continue
			}
			at := r.StartedAt
			if r.FinishedAt != nil && *r.FinishedAt > at {
				at = *r.FinishedAt
			}
			entries = append(entries, histEntry{
				at:        at,
				user:      userText,
				assistant: assistantText,
			})
		}
	}
	if dialogues, derr := store.Dialogue(botID, limit*2); derr == nil {
		for _, d := range dialogues {
			if strings.TrimSpace(d.Message) == "" && strings.TrimSpace(d.Reply) == "" {
				continue
			}
			entries = append(entries, histEntry{
				at:        d.CreatedAt,
				user:      strings.TrimSpace(d.Message),
				assistant: strings.TrimSpace(d.Reply),
			})
		}
	}
	if len(entries) == 0 {
		return nil
	}
	sort.SliceStable(entries, func(i, j int) bool {
		return entries[i].at < entries[j].at
	})

	const maxTotalChars = 8000
	totalChars := 0
	var reversed []DialogueTurnSummary
	for i := len(entries) - 1; i >= 0; i-- {
		e := entries[i]
		turnChars := len([]rune(e.user)) + len([]rune(e.assistant))
		if len(reversed) > 0 && totalChars+turnChars > maxTotalChars {
			break
		}
		totalChars += turnChars
		reversed = append(reversed, DialogueTurnSummary{
			User:      e.user,
			Assistant: e.assistant,
		})
		if len(reversed) >= limit {
			break
		}
	}
	slices.Reverse(reversed)
	return reversed
}

func formatInterruptedRunSummary(store *Store, r BotRun, cps []StepCheckpoint) string {
	var parts []string
	parts = append(parts, fmt.Sprintf("[Interrupted previous turn (status=%s)]", r.Status))
	if out := extractRunReplyOutput(cps); out != "" {
		if rs := []rune(out); len(rs) > 600 {
			out = string(rs[:600]) + "…"
		}
		parts = append(parts, "Partial output: "+out)
	} else if tail := extractTraceTailDigest(cps); tail != "" {
		parts = append(parts, "Last tool steps: "+tail)
	}
	if errMsg := strings.TrimSpace(r.Error); errMsg != "" {
		if rs := []rune(errMsg); len(rs) > 300 {
			errMsg = string(rs[:300]) + "…"
		}
		parts = append(parts, "Reason: "+errMsg)
	}
	var branches []string
	seen := map[string]bool{}
	for _, cp := range cps {
		if cp.NodeID == "n_trigger" {
			continue
		}
		prog, err := store.LoadProgress(r.ID, cp.NodeID)
		if err != nil {
			continue
		}
		for _, tx := range prog.ProjectTxs {
			b := strings.TrimSpace(tx.BranchName)
			if b == "" || tx.Status == "applied" || tx.Status == "aborted" || seen[b] {
				continue
			}
			seen[b] = true
			branches = append(branches, b)
		}
	}
	if len(branches) > 0 {
		parts = append(parts, "Preserved isolated branches: "+strings.Join(branches, ", "))
	}
	return strings.Join(parts, "\n")
}

func extractTraceTailDigest(cps []StepCheckpoint) string {
	var steps []string
	for i := len(cps) - 1; i >= 0 && len(steps) < 3; i-- {
		cp := cps[i]
		for j := len(cp.Trace) - 1; j >= 0 && len(steps) < 3; j-- {
			ev := cp.Trace[j]
			if ev["type"] != "tool" {
				continue
			}
			name, _ := ev["name"].(string)
			status, _ := ev["status"].(string)
			if name == "" {
				continue
			}
			if status != "" {
				steps = append(steps, name+"("+status+")")
			} else {
				steps = append(steps, name)
			}
		}
	}
	slices.Reverse(steps)
	return strings.Join(steps, " -> ")
}

func extractTriggerUserText(payload any) string {
	switch v := payload.(type) {
	case string:
		return strings.TrimSpace(v)
	case map[string]any:
		for _, k := range []string{"message", "text", "prompt", "query", "content"} {
			if s, ok := v[k].(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
	}
	return ""
}

func extractRunReplyOutput(cps []StepCheckpoint) string {
	for _, cp := range cps {
		if cp.NodeID == "n_reply" && cp.Status == StepCompleted && cp.Output != nil {
			if text := stringifyCheckpointOutput(cp.Output); text != "" {
				return text
			}
		}
	}
	for i := len(cps) - 1; i >= 0; i-- {
		cp := cps[i]
		if cp.Status != StepCompleted || cp.Output == nil || cp.NodeID == "n_trigger" {
			continue
		}
		if text := stringifyCheckpointOutput(cp.Output); text != "" {
			return text
		}
	}
	return ""
}

func stringifyCheckpointOutput(out any) string {
	switch v := out.(type) {
	case string:
		return strings.TrimSpace(v)
	case map[string]any:
		for _, k := range []string{"output", "text", "message", "summary", "content", "reply"} {
			if s, ok := v[k].(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
		if b, err := json.Marshal(v); err == nil {
			return strings.TrimSpace(string(b))
		}
	default:
		if b, err := json.Marshal(v); err == nil {
			return strings.TrimSpace(string(b))
		}
	}
	return ""
}

type resolvedProjectScope struct {
	Projects     []ProjectSummary
	Active       *ProjectSummary
	Bound        bool
	ProjectID    string
	Cwd          string
	AllowedPaths []string
}

func resolveManualProjectScope(bot BotSpec, cfg map[string]any, currentText string, history []DialogueTurnSummary, explicitCwd string, d NodeExecutorDeps) resolvedProjectScope {
	return resolveManualProjectScopeWithOpts(bot, cfg, currentText, history, explicitCwd, d, false)
}

func resolveManualProjectScopeWithOpts(bot BotSpec, cfg map[string]any, currentText string, history []DialogueTurnSummary, explicitCwd string, d NodeExecutorDeps, allowSingleFallback bool) resolvedProjectScope {
	var allProjects []ProjectSummary
	if d.ListProjects != nil {
		for _, p := range d.ListProjects() {
			var safePaths []string
			for _, dir := range p.AllPaths() {
				if !isBroadOrSensitiveRoot(dir) {
					safePaths = append(safePaths, dir)
				}
			}
			if len(safePaths) == 0 {
				continue
			}
			p.Primary = safePaths[0]
			p.Folders = safePaths[1:]
			allProjects = append(allProjects, p)
		}
	}

	projectID, _ := configString(cfg, "projectId")
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		projectID = strings.TrimSpace(bot.Capabilities.ProjectID)
	}

	scope := resolvedProjectScope{
		Projects: allProjects,
	}

	addAllowed := func(paths []string) {
		for _, dir := range paths {
			if dir == "" || isBroadOrSensitiveRoot(dir) {
				continue
			}
			if !slices.Contains(scope.AllowedPaths, dir) {
				scope.AllowedPaths = append(scope.AllowedPaths, dir)
			}
		}
	}

	if projectID != "" {
		scope.Bound = true
		scope.ProjectID = projectID
		for i := range allProjects {
			if allProjects[i].ID == projectID {
				cp := allProjects[i]
				scope.Active = &cp
				addAllowed(cp.AllPaths())
				scope.Cwd = cp.Primary
				break
			}
		}
		if scope.Cwd == "" && d.ResolveProjectRoot != nil {
			root := strings.TrimSpace(d.ResolveProjectRoot(projectID))
			if root != "" && !isBroadOrSensitiveRoot(root) {
				scope.Cwd = root
				addAllowed([]string{root})
				scope.Active = &ProjectSummary{ID: projectID, Name: projectID, Primary: root}
			}
		}
		return scope
	}

	// Unbound: auto-discover all safe Nomi projects for manual turns.
	for _, p := range allProjects {
		addAllowed(p.AllPaths())
	}
	if explicitCwd != "" {
		if matched, ok := projectForPath(explicitCwd, allProjects); ok {
			cp := matched
			scope.Active = &cp
			scope.ProjectID = cp.ID
		}
		scope.Cwd = explicitCwd
		return scope
	}
	if matched, ok := MatchProjectForTurns(currentText, history, allProjects); ok {
		cp := matched
		scope.Active = &cp
		scope.ProjectID = cp.ID
		scope.Cwd = cp.Primary
	} else if allowSingleFallback && len(allProjects) == 1 {
		cp := allProjects[0]
		scope.Active = &cp
		scope.ProjectID = cp.ID
		scope.Cwd = cp.Primary
	}
	return scope
}

func projectForPath(candidate string, projects []ProjectSummary) (ProjectSummary, bool) {
	for _, p := range projects {
		if isPathWithinAllowed(candidate, p.AllPaths()) {
			return p, true
		}
	}
	return ProjectSummary{}, false
}

func isManualReplyNode(bot BotSpec, node DAGNode) bool {
	if node.ID == "n_reply" {
		return true
	}
	for _, e := range bot.Playbook.Edges {
		if e.Source == node.ID {
			return false
		}
	}
	return true
}
