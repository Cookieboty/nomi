package delegate

import (
	"fmt"
	"regexp"
	"strings"

	tr "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/i18n"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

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
			if summary == "" && (len(images) > 0 || len(files) > 0) {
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
