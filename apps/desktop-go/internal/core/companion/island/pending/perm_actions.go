package pending

import (
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/companion/island"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/i18n"
)

// ConvertPermOptions converts a slice of option structs via fn while preserving nil for empty slices.
func ConvertPermOptions[T any](in []T, fn func(T) PermOption) []PermOption {
	if len(in) == 0 {
		return nil
	}
	out := make([]PermOption, len(in))
	for i, o := range in {
		out[i] = fn(o)
	}
	return out
}

func isRejectPermKind(kind string) bool {
	k := strings.ToLower(strings.TrimSpace(kind))
	return strings.Contains(k, "reject") || strings.Contains(k, "deny")
}

func isAllowOncePermKind(kind string) bool {
	return strings.ToLower(strings.TrimSpace(kind)) == "allow_once"
}

func isAllowAlwaysPermKind(kind string) bool {
	return strings.ToLower(strings.TrimSpace(kind)) == "allow_always"
}

func isSessionPermOption(o PermOption) bool {
	id := strings.ToLower(strings.TrimSpace(o.ID))
	switch id {
	case "allow_session", "acceptforsession", "accept_session", "scope_session", "allow-edits-session":
		return true
	}
	return strings.Contains(strings.ToLower(o.Name), "session")
}

// islandPermActions maps CLI permission options into at most three compact island buttons:
// allow (primary when present), session/always allow, and deny.
func islandPermActions(opts []PermOption, reply func(allow bool, optionID string) func() error) ([]island.Action, map[string]func() error) {
	if len(opts) == 0 {
		return []island.Action{islandAllow(), islandDeny()}, map[string]func() error{
			"allow": reply(true, ""),
			"deny":  reply(false, ""),
		}
	}

	var allowOnce *PermOption
	var allowRemember *PermOption
	var firstAllowAlways *PermOption
	var rejectOpt *PermOption
	var firstReject *PermOption

	for i := range opts {
		o := &opts[i]
		if isRejectPermKind(o.Kind) {
			if firstReject == nil {
				firstReject = o
			}
			if rejectOpt == nil && strings.ToLower(strings.TrimSpace(o.Kind)) == "reject_once" {
				rejectOpt = o
			}
			continue
		}
		if isAllowAlwaysPermKind(o.Kind) {
			if firstAllowAlways == nil {
				firstAllowAlways = o
			}
			if allowRemember == nil && isSessionPermOption(*o) {
				allowRemember = o
			}
			continue
		}
		if allowOnce == nil && isAllowOncePermKind(o.Kind) {
			allowOnce = o
		}
	}
	if allowOnce == nil {
		for i := range opts {
			o := &opts[i]
			if !isRejectPermKind(o.Kind) && !isAllowAlwaysPermKind(o.Kind) {
				allowOnce = o
				break
			}
		}
	}
	if allowRemember == nil {
		allowRemember = firstAllowAlways
	}
	if rejectOpt == nil {
		rejectOpt = firstReject
	}
	if allowOnce == nil && allowRemember == nil {
		return []island.Action{islandAllow(), islandDeny()}, map[string]func() error{
			"allow": reply(true, ""),
			"deny":  reply(false, ""),
		}
	}

	actions := make([]island.Action, 0, 3)
	fns := make(map[string]func() error, 3)

	if allowOnce != nil {
		actions = append(actions, islandAllow())
		fns["allow"] = reply(true, allowOnce.ID)
	}
	if allowRemember != nil {
		actID := "always"
		labelKey := "ui.chat-settings.sandbox-allow-always"
		if isSessionPermOption(*allowRemember) {
			actID = "session"
			labelKey = "ui.chat-settings.sandbox-allow-session"
		}
		actions = append(actions, island.Action{
			ID:      actID,
			Label:   i18n.T(labelKey),
			Primary: allowOnce == nil,
		})
		fns[actID] = reply(true, allowRemember.ID)
	}
	denyOptID := ""
	if rejectOpt != nil {
		denyOptID = rejectOpt.ID
	}
	actions = append(actions, islandDeny())
	fns["deny"] = reply(false, denyOptID)

	return actions, fns
}
