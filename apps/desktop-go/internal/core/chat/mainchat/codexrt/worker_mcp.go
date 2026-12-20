package codexrt

import (
	"encoding/json"
	"strings"
)

func codexMcpTokenEnvVar(name string) string {
	var sb strings.Builder
	sb.WriteString("NOMI_MCP_TOKEN_")
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z':
			sb.WriteRune(r - 'a' + 'A')
		case (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9'):
			sb.WriteRune(r)
		default:
			sb.WriteByte('_')
		}
	}
	return sb.String()
}

func appendCodexMcpArgs(args []string, servers []McpServerConfig) []string {
	for _, m := range servers {
		if m.Name == "" {
			continue
		}
		k := "mcp_servers." + m.Name + "."
		if m.URL != "" && m.BearerToken != "" {
			urlVal, _ := json.Marshal(m.URL)
			envVar, _ := json.Marshal(codexMcpTokenEnvVar(m.Name))
			args = append(args,
				"-c", k+"url="+string(urlVal),
				"-c", k+"bearer_token_env_var="+string(envVar),
				"-c", k+"startup_timeout_sec=20",
				"-c", k+"tool_timeout_sec=600",
			)
			continue
		}
		if m.Command == "" {
			continue
		}
		cmd, _ := json.Marshal(m.Command)
		mArgs, _ := json.Marshal(m.Args)
		args = append(args,
			"-c", k+"command="+string(cmd),
			"-c", k+"args="+string(mArgs),
			"-c", k+"startup_timeout_sec=20",
			"-c", k+"tool_timeout_sec=600",
		)
	}
	return args
}
