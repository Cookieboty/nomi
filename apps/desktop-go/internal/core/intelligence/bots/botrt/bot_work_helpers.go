package botrt

import (
	"slices"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/i18n"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func workToolSchema(raw string) *u.Obj {
	v, err := u.ParseString(raw)
	if err != nil {
		panic(err)
	}
	return v.(*u.Obj)
}

func isPostReviewReadOnlyBlockedTool(name string) bool {
	switch name {
	case "fs_write_text", "fs_edit", "fs_move", "fs_copy", "fs_trash", "delegate_to_cli", "bot_submit_review":
		return true
	default:
		return false
	}
}

func clipDigestRunes(s string, maxRunes int) string {
	s = strings.TrimSpace(s)
	if maxRunes <= 0 || s == "" {
		return ""
	}
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes]) + "…"
}

func buildPriorTraceResumeDigest(prior []map[string]any) string {
	if len(prior) == 0 {
		return ""
	}
	const (
		maxTotalRunes  = 6000
		maxThinkRunes  = 400
		maxToolIORunes = 300
	)
	var lines []string
	total := 0
	for i := len(prior) - 1; i >= 0; i-- {
		ev := prior[i]
		if ev == nil {
			continue
		}
		typ, _ := ev["type"].(string)
		var line string
		switch typ {
		case "thinking":
			text, _ := ev["text"].(string)
			clipped := clipDigestRunes(text, maxThinkRunes)
			if clipped == "" {
				continue
			}
			line = "- [thinking] " + clipped
		case "tool":
			status, _ := ev["status"].(string)
			if status != "done" && status != "error" {
				continue
			}
			name, _ := ev["name"].(string)
			if name == "" {
				name = "tool"
			}
			inStr, _ := ev["input"].(string)
			outStr, _ := ev["output"].(string)
			errStr, _ := ev["error"].(string)
			detail := clipDigestRunes(inStr, maxToolIORunes)
			result := clipDigestRunes(outStr, maxToolIORunes)
			if status == "error" && strings.TrimSpace(errStr) != "" {
				result = clipDigestRunes(errStr, maxToolIORunes)
			}
			var b strings.Builder
			b.WriteString("- [tool ")
			b.WriteString(name)
			b.WriteString(" ")
			b.WriteString(status)
			b.WriteString("]")
			if detail != "" {
				b.WriteString(" in: ")
				b.WriteString(detail)
			}
			if result != "" {
				b.WriteString(" out: ")
				b.WriteString(result)
			}
			line = b.String()
		default:
			continue
		}
		lineLen := len([]rune(line)) + 1
		if len(lines) > 0 && total+lineLen > maxTotalRunes {
			break
		}
		lines = append(lines, line)
		total += lineLen
	}
	if len(lines) == 0 {
		return ""
	}
	slices.Reverse(lines)
	return strings.Join(lines, "\n")
}

func fallbackMultiReviewReply(state bots.WorkProgress) string {
	if s := strings.TrimSpace(state.ReviewSummary); s != "" {
		return s
	}
	switch state.AggregateStatus {
	case "discarded":
		return i18n.T("ui.bots.multi-project-done-discarded")
	case "preserved", "partially_applied":
		var branches []string
		for _, tx := range state.ProjectTxs {
			if b := strings.TrimSpace(tx.BranchName); b != "" && !slices.Contains(branches, b) {
				branches = append(branches, b)
			}
		}
		branchText := "-"
		if len(branches) > 0 {
			branchText = strings.Join(branches, ", ")
		}
		return i18n.T("ui.bots.multi-project-done-branch", branchText)
	default:
		return i18n.T("ui.bots.multi-project-done-applied")
	}
}
