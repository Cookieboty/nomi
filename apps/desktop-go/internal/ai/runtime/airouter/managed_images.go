package airouter

import blm "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/llm"

// A newly submitted image can already appear in the durable active projection.
// Send its pixels only once; repeated refs must not double the byte/token budget.
func mergeManagedImages(active, current []blm.ChatImage) []blm.ChatImage {
	out := make([]blm.ChatImage, 0, len(active)+len(current))
	seen := map[string]bool{}
	for _, group := range [][]blm.ChatImage{active, current} {
		for _, img := range group {
			if key, ok := img.Data.(string); ok {
				if seen[key] {
					continue
				}
				seen[key] = true
			}
			out = append(out, img)
		}
	}
	return out
}
