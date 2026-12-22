package cli

import "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/utils"

// GatewayAgentDir 已下沉至 core/foundation/utils，此处保留转发以兼容现有引用方。
func GatewayAgentDir(gatewayDir, kind, tabID string) string {
	return utils.GatewayAgentDir(gatewayDir, kind, tabID)
}
