package security

import "strings"

// IsSensitiveBootstrapEnvKey reports env vars that must never be inherited by
// CLI agent subprocesses, tool executions, or side terminals.
func IsSensitiveBootstrapEnvKey(key string) bool {
	return strings.HasPrefix(strings.ToUpper(strings.TrimSpace(key)), "NOMI_LINK")
}

// StripSensitiveBootstrapEnv returns a copy of env with all NOMI_LINK* entries removed.
func StripSensitiveBootstrapEnv(env []string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		if k, _, ok := strings.Cut(kv, "="); ok && IsSensitiveBootstrapEnvKey(k) {
			continue
		}
		out = append(out, kv)
	}
	return out
}
