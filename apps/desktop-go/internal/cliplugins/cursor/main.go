// Package cursor：Cursor Agent CLI（cursor-agent / agent）。长驻会话走 ACP（acp），仅使用本机登录。
package cursor

import (
	"strings"

	sh "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/shared"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/clisdk"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/hostports"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

const HomeEnv = "CURSOR_CLI_HOME"

var Permissions = sh.AcpPermissions(Manifest)

// Models 解析 Cursor ACP 会话返回的可选模型列表。
var Models = &clisdk.ModelCatalogCapability{
	ParseSession: func(sessionRaw *util.Obj) *util.Obj {
		return ParseModels(sessionRaw)
	},
}

// ClientInfo：ACP initialize 握手声明的客户端标识。
func ClientInfo() *util.Obj {
	version := strings.TrimSpace(hostports.AppVersion)
	if version == "" {
		version = "0.0.0"
	}
	return util.NewObj(
		"name", "nomi",
		"title", "Nomi",
		"version", version,
	)
}

// ClientCapabilities：ACP initialize 声明本宿主不暴露额外文件或终端工具（由 Cursor Agent 原生处理）。
func ClientCapabilities() *util.Obj {
	return util.NewObj(
		"fs", util.NewObj("readTextFile", false, "writeTextFile", false),
		"terminal", false,
	)
}

// OfficialLaunch：复用本机登录或 CURSOR_API_KEY，不做凭据读取或默认跳过工具审批。
func OfficialLaunch(ctx clisdk.LaunchContext) clisdk.AgentLaunch {
	model := ""
	if ctx.Model != nil {
		model = *ctx.Model
	}
	args := ModelArgs(sh.ModelArgsIn{Model: model})
	return clisdk.AgentLaunch{Env: util.NewObj(), Args: args, Strip: []string{}}
}

func CreateMain() *clisdk.CliMainImpl {
	return &clisdk.CliMainImpl{
		Launch:      clisdk.LaunchCapability{Official: OfficialLaunch, ModelArgs: sh.ModelArgsFn(ModelArgs)},
		Models:      Models,
		Permissions: Permissions,
		Terminal:    sh.ResumeTerminal("cursor-agent", "--resume"),
		Acp: &clisdk.AcpCapability{
			ClientInfo:         ClientInfo,
			ClientCapabilities: ClientCapabilities,
		},
	}
}
