package delegate

import (
	"fmt"
	"math"
	"regexp"
	"strings"

	tr "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/i18n"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

// ManagedResultUsage 是后台委派 / 任务回写到托管会话账本时的用量统计。
type ManagedResultUsage struct {
	InputTokens  *int64
	OutputTokens *int64
	CostUsd      *float64
}

// ManagedResult 是需要写入内核托管会话账本的后台任务 / 跟进结果。
type ManagedResult struct {
	ConversationID string
	EntryID        string
	TaskID         string
	Content        string
	Timestamp      int64
	FollowUp       bool
	HasImages      bool
	RuntimeBackend string
	Model          string
	ResponseModel  string
	DurationMs     int64
	Usage          *ManagedResultUsage
}

func finiteFloat(v any) (float64, bool) {
	var f float64
	switch n := v.(type) {
	case float64:
		f = n
	case float32:
		f = float64(n)
	case int:
		f = float64(n)
	case int64:
		f = float64(n)
	case int32:
		f = float64(n)
	case uint:
		f = float64(n)
	case uint64:
		f = float64(n)
	case uint32:
		f = float64(n)
	default:
		return 0, false
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	return f, true
}

func nonNegInt64Ptr(v any) *int64 {
	f, ok := finiteFloat(v)
	if !ok || f < 0 {
		return nil
	}
	n := int64(math.Round(f))
	return &n
}

func managedResultFromObj(convID, entryID, taskID, content string, ts int64, followUp, hasImages bool, res *util.Obj) ManagedResult {
	rec := ManagedResult{
		ConversationID: convID,
		EntryID:        entryID,
		TaskID:         taskID,
		Content:        content,
		Timestamp:      ts,
		FollowUp:       followUp,
		HasImages:      hasImages,
	}
	if res == nil {
		return rec
	}
	rec.RuntimeBackend = trim(util.Str(res.Get("cli")))
	rec.Model = trim(util.Str(res.Get("model")))
	rec.ResponseModel = trim(util.Str(res.Get("responseModel")))
	if dur, ok := finiteFloat(res.Get("durationMs")); ok && dur > 0 {
		rec.DurationMs = int64(math.Round(dur))
	}
	if uObj, ok := res.Get("usage").(*util.Obj); ok && uObj != nil {
		inTok := nonNegInt64Ptr(uObj.Get("inputTokens"))
		outTok := nonNegInt64Ptr(uObj.Get("outputTokens"))
		var cost *float64
		if c, ok := finiteFloat(uObj.Get("costUsd")); ok && c >= 0 {
			cost = &c
		}
		hasTokens := (inTok != nil && *inTok > 0) || (outTok != nil && *outTok > 0)
		if hasTokens || cost != nil {
			usage := &ManagedResultUsage{CostUsd: cost}
			if hasTokens {
				usage.InputTokens = inTok
				usage.OutputTokens = outTok
			}
			rec.Usage = usage
		}
	}
	return rec
}

const managedChangedFilesShown = 20

var (
	cliOutputWrapperRe = regexp.MustCompile(`^<cli-output>\n[^\n]*\n([\s\S]*)\n</cli-output>$`)
	validImageAssetRe  = regexp.MustCompile(`^chat-asset://images/[A-Za-z0-9._-]+$`)
)

func plainDelegateSummary(s string) string {
	trimmed := strings.TrimSpace(s)
	if m := cliOutputWrapperRe.FindStringSubmatch(trimmed); len(m) == 2 {
		return strings.TrimSpace(m[1])
	}
	return trimmed
}

func validDelegateImages(res *util.Obj) []string {
	if res == nil {
		return nil
	}
	raw := strList(res.Get("images"))
	if len(raw) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(raw))
	out := make([]string, 0, len(raw))
	for _, u := range raw {
		if validImageAssetRe.MatchString(u) && !seen[u] {
			seen[u] = true
			out = append(out, u)
		}
	}
	return out
}

var validVideoAssetRe = regexp.MustCompile(`^chat-asset://videos/[A-Za-z0-9._-]+$`)

func validDelegateVideos(res *util.Obj) []string {
	if res == nil {
		return nil
	}
	raw := strList(res.Get("videos"))
	if len(raw) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(raw))
	out := make([]string, 0, len(raw))
	for _, u := range raw {
		if validVideoAssetRe.MatchString(u) && !seen[u] {
			seen[u] = true
			out = append(out, u)
		}
	}
	return out
}

func reportedChangedFiles(res *util.Obj) []string {
	if res == nil {
		return nil
	}
	if report, ok := res.Get("report").(*util.Obj); ok && report != nil {
		if files := strList(report.Get("changedFiles")); len(files) > 0 {
			return files
		}
	}
	return strList(res.Get("changedFiles"))
}

func formatManagedResultBody(res *util.Obj) string {
	if res == nil {
		return ""
	}
	cli := util.Str(res.Get("cli"))
	name := cliNameOf(cli)
	status := util.Str(res.Get("status"))
	followUp := util.Truthy(res.Get("followUp"))
	images := validDelegateImages(res)
	videos := validDelegateVideos(res)
	files := reportedChangedFiles(res)

	var body string
	if status == "error" {
		errMsg := util.Str(res.Get("error"))
		if followUp {
			body = tr.T("ui.session-workspace.subagent-followup-failed", name, errMsg)
		} else {
			body = tr.T("ui.session-workspace.s-handoff-failed", name, errMsg)
		}
	} else {
		summary := plainDelegateSummary(util.Str(res.Get("summary")))
		report, hasReport := res.Get("report").(*util.Obj)
		if !hasReport || report == nil {
			if summary == "" && (len(images) > 0 || len(videos) > 0 || len(files) > 0) {
				body = tr.T("ui.session-workspace.completed-the-handoff", name)
			} else {
				if summary == "" {
					summary = tr.T("ui.session-workspace.no-report")
				}
				if followUp {
					body = tr.T("ui.session-workspace.subagent-followup-done", name, summary)
				} else {
					body = tr.T("ui.session-workspace.completed-the-handoff-with-body", name, summary)
				}
			}
		} else {
			done := plainDelegateSummary(util.Str(report.Get("done")))
			unfinished := plainDelegateSummary(util.Str(report.Get("unfinished")))
			needsUser := plainDelegateSummary(util.Str(report.Get("needsUser")))
			parts := make([]string, 0, 4)
			if followUp {
				parts = append(parts, tr.T("ui.session-workspace.subagent-followup-done", name, done))
			} else {
				parts = append(parts, tr.T("ui.session-workspace.completed-the-handoff", name))
				if done != "" {
					parts = append(parts, done)
				}
			}
			if unfinished != "" {
				parts = append(parts, tr.T("ui.session-workspace.not-finished-detail", unfinished))
			}
			if needsUser != "" {
				parts = append(parts, tr.T("ui.session-workspace.needs-your-decision-detail", needsUser))
			}
			body = strings.Join(parts, "\n\n")
		}
	}

	if len(images) > 0 {
		lines := make([]string, 0, len(images))
		for i, u := range images {
			lines = append(lines, fmt.Sprintf("![%d](%s)", i+1, u))
		}
		body += "\n\n" + strings.Join(lines, "\n")
	}

	// 视频写成 markdown 图片语法，对话的 Markdown 渲染遇到 chat-asset://videos/ 时用 <video controls> 播放
	if len(videos) > 0 {
		lines := make([]string, 0, len(videos))
		for i, u := range videos {
			lines = append(lines, fmt.Sprintf("![video %d](%s)", i+1, u))
		}
		body += "\n\n" + strings.Join(lines, "\n")
	}

	if len(files) > 0 {
		shown := files
		more := 0
		if len(shown) > managedChangedFilesShown {
			more = len(shown) - managedChangedFilesShown
			shown = shown[:managedChangedFilesShown]
		}
		lines := make([]string, 0, len(shown)+1)
		for _, f := range shown {
			lines = append(lines, "- `"+f+"`")
		}
		if more > 0 {
			lines = append(lines, tr.T("ui.session-workspace.handoff-changed-files-more", more))
		}
		body += "\n\n" + tr.T("ui.session-workspace.handoff-changed-files", len(files), strings.Join(lines, "\n"))
	}

	return body
}
