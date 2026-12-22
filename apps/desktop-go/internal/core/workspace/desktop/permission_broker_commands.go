package desktop

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
)

// commandRulesApply：这次能不能按白名单直接放行
func (b *PermissionBroker) commandRulesApply(i AuthorizeInput, mode PermMode) bool {
	if mode == "manual" || b.IsTainted(i.Signal) {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.nowFn() < b.rulesSuspendedUntil {
		return false
	}
	if conv := tools.ConversationFrom(i.Signal); conv != "" && b.nowFn() < b.convRulesSuspended[conv] {
		return false
	}
	if raw := b.policyRaw(i.Tool); raw != nil && SanitizePolicy(i.Danger, raw) == "ask" {
		return false
	}
	return true
}

// commandRuleFor：跑命令的工具、命令命中白名单时返回命中的规则；否则 ""
func (b *PermissionBroker) commandRuleFor(i AuthorizeInput) string {
	if !ReviewedTools[i.Tool] {
		return ""
	}
	cmd, _, ok := parseCommandArgs(i.Args)
	if !ok {
		return ""
	}
	b.mu.Lock()
	rules := slices.Clone(b.settings.CommandRules)
	b.mu.Unlock()
	rule, _ := MatchCommandRule(cmd, rules)
	return rule
}

// CommandRules：命令白名单（按加入先后）
func (b *PermissionBroker) CommandRules() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string{}, b.settings.CommandRules...)
}

// AddCommandRule：记一条命令前缀；不合法的不记，已有的不重复，超过上限丢最早的
func (b *PermissionBroker) AddCommandRule(rule string) bool {
	n := NormalizeCommandRule(rule)
	if n == "" {
		return false
	}
	b.mu.Lock()
	if !slices.Contains(b.settings.CommandRules, n) {
		b.settings.CommandRules = append(b.settings.CommandRules, n)
		if over := len(b.settings.CommandRules) - MaxCommandRules; over > 0 {
			b.settings.CommandRules = b.settings.CommandRules[over:]
		}
		b.saveLocked()
	}
	b.mu.Unlock()
	b.notify()
	return true
}

// RemoveCommandRule：删掉一条命令前缀
func (b *PermissionBroker) RemoveCommandRule(rule string) bool {
	b.mu.Lock()
	before := len(b.settings.CommandRules)
	b.settings.CommandRules = slices.DeleteFunc(b.settings.CommandRules, func(r string) bool { return r == rule })
	changed := len(b.settings.CommandRules) != before
	if changed {
		b.saveLocked()
	}
	b.mu.Unlock()
	if changed {
		b.notify()
	}
	return changed
}

// reviewable：只审跑命令的工具；开关关着 / 没有审核器 / 计划档 / 没有命令不审
func (b *PermissionBroker) reviewable(i AuthorizeInput) (cmd, cwd string, ok bool) {
	if !ReviewedTools[i.Tool] || b.Reviewer == nil || b.AIReview == nil || !b.AIReview() {
		return "", "", false
	}
	if b.PermissionMode() == "plan" {
		return "", "", false
	}
	return parseCommandArgs(i.Args)
}

// parseCommandArgs：取工具参数里的 command / cwd（没有命令时 ok=false）
func parseCommandArgs(args any) (cmd, cwd string, ok bool) {
	raw, err := json.Marshal(args)
	if err != nil {
		return "", "", false
	}
	var a struct {
		Command string `json:"command"`
		Cwd     string `json:"cwd"`
	}
	if json.Unmarshal(raw, &a) != nil || strings.TrimSpace(a.Command) == "" {
		return "", "", false
	}
	return a.Command, a.Cwd, true
}

func (b *PermissionBroker) review(i AuthorizeInput, cmd, cwd string) (r *CommandReview) {
	defer func() {
		if recover() != nil {
			r = nil
		}
	}()
	r = b.Reviewer(i.Signal, CommandReviewInput{Tool: i.Tool, Command: cmd, Cwd: cwd, UserText: i.UserText, Tainted: b.reviewTainted(i.Signal)})
	if r != nil && b.OnReviewed != nil {
		b.OnReviewed(i.Tool, r)
	}
	return r
}
