package desktop

import (
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/nodepath"
)

// PathLib aliases nodepath.PathLib for desktop path guard and workspace helpers.
type PathLib = nodepath.PathLib

// Platform returns the process.platform style OS name.
func Platform() string { return nodepath.Platform() }

func lib(platform string) PathLib { return nodepath.Lib(platform) }

func splitNonEmpty(s, sep string) []string {
	out := []string{}
	for _, p := range strings.Split(s, sep) {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}
