//go:build windows

package cli

import (
	"strings"

	"golang.org/x/sys/windows/registry"
)

func readRegistryPathValue(root registry.Key, subkey string) string {
	k, err := registry.OpenKey(root, subkey, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	val, _, err := k.GetStringValue("Path")
	if err != nil || val == "" {
		return ""
	}
	if expanded, err := registry.ExpandString(val); err == nil && expanded != "" {
		return expanded
	}
	return val
}

// windowsRegistryPathDirs reads live User and Machine PATH entries from the Windows registry
// so Node.js installs made after app launch are picked up without restarting the app.
func windowsRegistryPathDirs() []string {
	var out []string
	seen := map[string]bool{}
	for _, entry := range []struct {
		root   registry.Key
		subkey string
	}{
		{registry.CURRENT_USER, `Environment`},
		{registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\Session Manager\Environment`},
	} {
		raw := readRegistryPathValue(entry.root, entry.subkey)
		for _, dir := range splitPathEntries(raw, "win32") {
			key := strings.ToLower(dir)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, dir)
		}
	}
	return out
}
