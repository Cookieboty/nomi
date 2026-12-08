package cli

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/provider/usage"
)

func currentProcessEnvMap() map[string]string {
	envObj := usage.ProcessEnv()
	out := map[string]string{}
	for _, k := range envObj.Keys() {
		if s, ok := envObj.Get(k).(string); ok {
			out[k] = s
		}
	}
	return out
}

func isOfficialGoogleHost(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "" {
		return false
	}
	return host == "googleapis.com" ||
		strings.HasSuffix(host, ".googleapis.com") ||
		host == "google.com" ||
		strings.HasSuffix(host, ".google.com") ||
		host == "antigravity.google"
}

func hasThirdPartyEnvConfig(env map[string]string) bool {
	for _, k := range []string{
		"ANTIGRAVITY_API_KEY",
		"ANTIGRAVITY_BASE_URL",
		"ANTIGRAVITY_API_BASE",
		"ANTIGRAVITY_API_BASE_URL",
		"ANTIGRAVITY_ENDPOINT",
		"ANTIGRAVITY_API_URL",
	} {
		if strings.TrimSpace(env[k]) != "" {
			return true
		}
	}
	for _, k := range []string{"GOOGLE_GEMINI_BASE_URL", "GEMINI_API_BASE_URL"} {
		v := strings.TrimSpace(env[k])
		if v != "" && !isOfficialGoogleHost(v) {
			return true
		}
	}
	return false
}

func isThirdPartyAuthType(raw string) bool {
	low := strings.ToLower(strings.TrimSpace(raw))
	switch low {
	case "api_key", "api-key", "gemini-api-key", "custom", "third_party", "third-party", "openai", "anthropic", "proxy", "cc-switch":
		return true
	default:
		return false
	}
}

func inspectSettingsObjForThirdParty(obj map[string]any) bool {
	if len(obj) == 0 {
		return false
	}
	for _, key := range []string{"selectedType", "selectedAuthType", "authType", "authMode", "provider"} {
		if s, ok := obj[key].(string); ok && isThirdPartyAuthType(s) {
			return true
		}
	}
	for _, key := range []string{"apiKey", "api_key", "authToken", "auth_token"} {
		if s, ok := obj[key].(string); ok && strings.TrimSpace(s) != "" {
			return true
		}
	}
	for _, key := range []string{"baseUrl", "base_url", "apiBase", "api_base", "apiBaseUrl", "api_base_url", "apiUrl", "api_url", "endpoint"} {
		if s, ok := obj[key].(string); ok {
			v := strings.TrimSpace(s)
			if v != "" && !isOfficialGoogleHost(v) {
				return true
			}
		}
	}
	if envRaw, ok := obj["env"].(map[string]any); ok {
		envSub := map[string]string{}
		for k, v := range envRaw {
			if s, ok := v.(string); ok {
				envSub[k] = s
			}
		}
		if hasThirdPartyEnvConfig(envSub) {
			return true
		}
	}
	for _, subKey := range []string{"security", "auth", "api", "provider", "model"} {
		if sub, ok := obj[subKey].(map[string]any); ok {
			if inspectSettingsObjForThirdParty(sub) {
				return true
			}
		}
	}
	return false
}

// DetectAntigravityThirdPartyConfig reports whether public Antigravity settings files or
// process environment variables configure a third-party API endpoint or API key.
// Never reads jetski_state.pbtxt and never logs or returns any credential value.
func DetectAntigravityThirdPartyConfig(homeDir string, env map[string]string) bool {
	if env == nil {
		env = currentProcessEnvMap()
	}
	if hasThirdPartyEnvConfig(env) {
		return true
	}
	if strings.TrimSpace(homeDir) == "" {
		homeDir = usage.Homedir()
	}
	var paths []string
	if customHome := strings.TrimSpace(env["ANTIGRAVITY_CLI_HOME"]); customHome != "" {
		paths = append(paths, filepath.Join(customHome, "settings.json"))
	}
	if strings.TrimSpace(homeDir) != "" {
		paths = append(paths,
			filepath.Join(homeDir, ".gemini", "antigravity-cli", "settings.json"),
			filepath.Join(homeDir, ".gemini", "antigravity", "settings.json"),
		)
	}
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var doc map[string]any
		if json.Unmarshal(b, &doc) != nil {
			continue
		}
		if inspectSettingsObjForThirdParty(doc) {
			return true
		}
	}
	return false
}

// Status reports official sign-in status for kind; when probe=true, runs ACP initialize + session/new to verify real auth state.
