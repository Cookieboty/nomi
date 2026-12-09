package customagents

import "strings"

// ResolveFallbackChainID interprets fallbackChainId as a gateway "provider/model" ref.
// There is no fallback-chain registry in this repo (provider-level fallback chains were removed;
// see packages/ai-chat/tests/modelsPage.test.tsx "no longer has a per-provider fallback chain").
// Values that are not "provider/model" (missing slash, empty sides) cannot be resolved.
func ResolveFallbackChainID(raw string) (providerID, modelID string, ok bool) {
	id := strings.TrimSpace(raw)
	if id == "" {
		return "", "", false
	}
	i := strings.Index(id, "/")
	if i <= 0 || i >= len(id)-1 {
		return "", "", false
	}
	providerID = strings.TrimSpace(id[:i])
	modelID = strings.TrimSpace(id[i+1:])
	if providerID == "" || modelID == "" {
		return "", "", false
	}
	return providerID, modelID, true
}
