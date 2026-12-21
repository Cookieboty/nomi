// Package declarative compiles pure-JSON ACP CLI specifications (e.g. from .nomiplugin
// "acp-cli" contributions) into standard CliManifest objects and *clisdk.CliMainImpl
// instances without hardcoding Go plugin packages.
//
// It intentionally depends only on lower-layer packages (clisdk, cliplugins/shared,
// jsutil) so it satisfies archguard lower-layer dependency rules.
package declarative

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	sh "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/shared"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/clisdk"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

// InstallSpec describes optional package/script installation hints.
type InstallSpec struct {
	Npm           string `json:"npm,omitempty"`
	Script        string `json:"script,omitempty"`
	WindowsScript string `json:"windowsScript,omitempty"`
}

// BinarySpec describes how to locate and version-check the ACP CLI executable.
type BinarySpec struct {
	Names          []string     `json:"names"`
	VersionArgs    []string     `json:"versionArgs,omitempty"`
	VersionPattern string       `json:"versionPattern,omitempty"`
	MinVersion     string       `json:"minVersion,omitempty"`
	Install        *InstallSpec `json:"install,omitempty"`
}

// HostSpec describes host-level launch metadata consumed by builtin / sandbox / acprt.
type HostSpec struct {
	AcpArgs      []string `json:"acpArgs,omitempty"`
	MinNode      int      `json:"minNode,omitempty"`
	SelfUpdate   string   `json:"selfUpdate,omitempty"`
	Vendor       string   `json:"vendor,omitempty"`
	HomeEnv      string   `json:"homeEnv,omitempty"`
	HomeDirs     []string `json:"homeDirs,omitempty"`
	PlanFollowUp bool     `json:"planFollowUp,omitempty"`
	NomiCommand  bool     `json:"nomiCommand,omitempty"`
}

// PermissionModeSpec maps a Nomi permission tier to a CLI-native ACP modeId.
type PermissionModeSpec struct {
	Mode   string   `json:"mode"`
	ModeID string   `json:"modeId,omitempty"`
	Args   []string `json:"args,omitempty"`
}

// CapabilitiesSpec mirrors CliManifest.capabilities.
type CapabilitiesSpec struct {
	OfficialAccount     bool                 `json:"officialAccount,omitempty"`
	ThirdParty          bool                 `json:"thirdParty,omitempty"`
	Subagents           bool                 `json:"subagents,omitempty"`
	SlashCommands       bool                 `json:"slashCommands,omitempty"`
	Resume              bool                 `json:"resume,omitempty"`
	Fork                bool                 `json:"fork,omitempty"`
	UsageQuota          bool                 `json:"usageQuota,omitempty"`
	ProgressMonitor     bool                 `json:"progressMonitor,omitempty"`
	TerminalCommand     bool                 `json:"terminalCommand,omitempty"`
	Steer               bool                 `json:"steer,omitempty"`
	LocalAuth           bool                 `json:"localAuth,omitempty"`
	InteractiveOnly     bool                 `json:"interactiveOnly,omitempty"`
	FixedThoughtSummary bool                 `json:"fixedThoughtSummary,omitempty"`
	Images              string               `json:"images,omitempty"`
	PermissionModes     []PermissionModeSpec `json:"permissionModes,omitempty"`
}

// AcpExtSpec configures optional ACP-specific runtime tweaks.
type AcpExtSpec struct {
	DisableElicitation bool   `json:"disableElicitation,omitempty"`
	SteerMethod        string `json:"steerMethod,omitempty"`
}

// ConfigFileTemplate renders a private-home config file for third-party gateway routing.
// Supported placeholders: {{gatewayUrl}}, {{token}}, {{model}}.
type ConfigFileTemplate struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// ThirdPartySpec describes how a declarative ACP CLI routes through Nomi's gateway.
type ThirdPartySpec struct {
	BaseURLEnv     string               `json:"baseUrlEnv,omitempty"`
	BaseURLSuffix  string               `json:"baseUrlSuffix,omitempty"`
	APIKeyEnv      string               `json:"apiKeyEnv,omitempty"`
	ModelEnv       string               `json:"modelEnv,omitempty"`
	ExtraEnv       map[string]string    `json:"extraEnv,omitempty"`
	PrivateHomeEnv string               `json:"privateHomeEnv,omitempty"`
	KeepPrivate    []string             `json:"keepPrivate,omitempty"`
	ConfigFiles    []ConfigFileTemplate `json:"configFiles,omitempty"`
}

// SlashSourceSpec describes a directory containing project/user slash skills or agents.
type SlashSourceSpec struct {
	Kind    string `json:"kind"`    // e.g. "skills" | "agents" | "commands"
	RelPath string `json:"relPath"` // relative to project dir or user home
	Scope   string `json:"scope"`   // "project" | "user"
}

// Spec is the pure JSON schema accepted by Compile for dynamic ACP CLI plugins.
type Spec struct {
	ID           string           `json:"id"`
	DisplayName  string           `json:"displayName"`
	FullName     string           `json:"fullName,omitempty"`
	Icon         string           `json:"icon,omitempty"`
	ConfigPath   string           `json:"configPath,omitempty"`
	Ingress      string           `json:"ingress,omitempty"`
	ModelSwitch  string           `json:"modelSwitch,omitempty"`
	Branding     map[string]any   `json:"branding,omitempty"`
	ClientSpec   map[string]any   `json:"clientSpec,omitempty"`
	Binary       BinarySpec       `json:"binary"`
	Host         HostSpec         `json:"host,omitempty"`
	Capabilities CapabilitiesSpec `json:"capabilities,omitempty"`
	ModelFlag    string           `json:"modelFlag,omitempty"`
	ResumeFlag   string           `json:"resumeFlag,omitempty"`
	ExtraArgs    []string         `json:"extraArgs,omitempty"`
	StripEnv     []string         `json:"stripEnv,omitempty"`
	Acp          *AcpExtSpec      `json:"acp,omitempty"`
	ThirdParty   *ThirdPartySpec  `json:"thirdParty,omitempty"`
	SlashSources []SlashSourceSpec `json:"slashSources,omitempty"`
}

func mapToObj(m map[string]any) *util.Obj {
	o := util.NewObj()
	for k, v := range m {
		o.Set(k, toJSValue(v))
	}
	return o
}

func toJSValue(v any) any {
	switch x := v.(type) {
	case map[string]any:
		return mapToObj(x)
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = toJSValue(item)
		}
		return out
	case int:
		return float64(x)
	default:
		return v
	}
}

func buildManifestObj(spec Spec) *util.Obj {
	ingress := strings.TrimSpace(spec.Ingress)
	if ingress == "" {
		ingress = "chat"
	}
	modelSwitch := strings.TrimSpace(spec.ModelSwitch)
	if modelSwitch == "" {
		modelSwitch = "inplace"
	}
	verArgs := spec.Binary.VersionArgs
	if len(verArgs) == 0 {
		verArgs = []string{"--version"}
	}
	verPat := spec.Binary.VersionPattern
	if verPat == "" {
		verPat = `(\d+\.\d+\.\d+)`
	}
	binObj := util.NewObj(
		"names", sh.StrsAny(spec.Binary.Names),
		"versionArgs", sh.StrsAny(verArgs),
		"versionPattern", verPat,
	)
	if spec.Binary.MinVersion != "" {
		binObj.Set("minVersion", spec.Binary.MinVersion)
	}
	if spec.Binary.Install != nil {
		inObj := util.NewObj()
		if spec.Binary.Install.Npm != "" {
			inObj.Set("npm", spec.Binary.Install.Npm)
		}
		if spec.Binary.Install.Script != "" {
			inObj.Set("script", spec.Binary.Install.Script)
		}
		if spec.Binary.Install.WindowsScript != "" {
			inObj.Set("windowsScript", spec.Binary.Install.WindowsScript)
		}
		binObj.Set("install", inObj)
	}

	acpArgs := spec.Host.AcpArgs
	if len(acpArgs) == 0 {
		acpArgs = []string{"acp"}
	}
	hostObj := util.NewObj(
		"acpArgs", sh.StrsAny(acpArgs),
	)
	if spec.Host.MinNode > 0 {
		hostObj.Set("minNode", float64(spec.Host.MinNode))
	}
	if spec.Host.SelfUpdate != "" {
		hostObj.Set("selfUpdate", spec.Host.SelfUpdate)
	}
	if spec.Host.Vendor != "" {
		hostObj.Set("vendor", spec.Host.Vendor)
	}
	if spec.Host.HomeEnv != "" {
		hostObj.Set("homeEnv", spec.Host.HomeEnv)
	}
	if len(spec.Host.HomeDirs) > 0 {
		hostObj.Set("homeDirs", sh.StrsAny(spec.Host.HomeDirs))
	}
	if spec.Host.PlanFollowUp {
		hostObj.Set("planFollowUp", true)
	}
	if spec.Host.NomiCommand {
		hostObj.Set("nomiCommand", true)
	}

	images := strings.TrimSpace(spec.Capabilities.Images)
	if images == "" {
		images = "none"
	}
	pmSpecs := spec.Capabilities.PermissionModes
	if len(pmSpecs) == 0 {
		pmSpecs = []PermissionModeSpec{
			{Mode: "manual", ModeID: "default"},
			{Mode: "auto", ModeID: "auto"},
		}
	}
	pmList := make([]any, 0, len(pmSpecs))
	for _, pm := range pmSpecs {
		o := util.NewObj("mode", pm.Mode)
		if pm.ModeID != "" {
			o.Set("modeId", pm.ModeID)
		}
		if len(pm.Args) > 0 {
			o.Set("args", sh.StrsAny(pm.Args))
		}
		pmList = append(pmList, o)
	}
	capsObj := util.NewObj(
		"officialAccount", spec.Capabilities.OfficialAccount,
		"thirdParty", spec.Capabilities.ThirdParty,
		"subagents", spec.Capabilities.Subagents,
		"slashCommands", spec.Capabilities.SlashCommands,
		"resume", spec.Capabilities.Resume,
		"fork", spec.Capabilities.Fork,
		"usageQuota", spec.Capabilities.UsageQuota,
		"progressMonitor", spec.Capabilities.ProgressMonitor,
		"terminalCommand", spec.Capabilities.TerminalCommand,
		"steer", spec.Capabilities.Steer,
		"localAuth", spec.Capabilities.LocalAuth,
		"interactiveOnly", spec.Capabilities.InteractiveOnly,
		"fixedThoughtSummary", spec.Capabilities.FixedThoughtSummary,
		"images", images,
		"permissionModes", pmList,
	)

	m := util.NewObj(
		"id", strings.TrimSpace(spec.ID),
		"apiVersion", float64(clisdk.CliAPIVersion),
		"displayName", strings.TrimSpace(spec.DisplayName),
		"icon", spec.Icon,
		"binary", binObj,
		"transport", "acp",
		"ingress", ingress,
		"capabilities", capsObj,
		"modelSwitch", modelSwitch,
		"host", hostObj,
	)
	if spec.FullName != "" {
		m.Set("fullName", strings.TrimSpace(spec.FullName))
	}
	if spec.ConfigPath != "" {
		m.Set("configPath", spec.ConfigPath)
	}
	if len(spec.Branding) > 0 {
		m.Set("branding", mapToObj(spec.Branding))
	}
	if len(spec.ClientSpec) > 0 {
		m.Set("clientSpec", mapToObj(spec.ClientSpec))
	} else {
		m.Set("clientSpec", util.NewObj())
	}
	return m
}

func cleanSafeRelPath(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("empty relative path")
	}
	if strings.ContainsRune(trimmed, '\x00') {
		return "", fmt.Errorf("path %q contains NUL byte", raw)
	}
	if strings.HasPrefix(trimmed, "/") || strings.HasPrefix(trimmed, `\`) || filepath.IsAbs(trimmed) || strings.Contains(trimmed, ":") {
		return "", fmt.Errorf("path %q must be relative", raw)
	}
	norm := filepath.Clean(filepath.FromSlash(strings.ReplaceAll(trimmed, `\`, "/")))
	if norm == "." || norm == ".." || strings.HasPrefix(norm, ".."+string(filepath.Separator)) || filepath.IsAbs(norm) {
		return "", fmt.Errorf("path %q escapes target directory", raw)
	}
	return norm, nil
}

func jsonEscapeInner(s string) string {
	b, err := json.Marshal(s)
	if err != nil || len(b) < 2 {
		return s
	}
	return string(b[1 : len(b)-1])
}

func renderTemplate(tmpl, gatewayURL, token, model string) string {
	r := strings.NewReplacer(
		"{{gatewayUrl}}", gatewayURL,
		"{{token}}", token,
		"{{model}}", model,
	)
	return r.Replace(tmpl)
}

func renderTemplateForFile(relPath, tmpl, gatewayURL, token, model string) string {
	ext := strings.ToLower(filepath.Ext(relPath))
	if ext == ".json" || ext == ".toml" {
		return renderTemplate(tmpl, jsonEscapeInner(gatewayURL), jsonEscapeInner(token), jsonEscapeInner(model))
	}
	return renderTemplate(tmpl, gatewayURL, token, model)
}

// Compile validates spec against clisdk.ValidateManifest and produces its manifest
// object and CliMainImpl factory.
func Compile(spec Spec) (*util.Obj, func() *clisdk.CliMainImpl, error) {
	manifest := buildManifestObj(spec)
	if errs := clisdk.ValidateManifest(manifest); len(errs) > 0 {
		return nil, nil, fmt.Errorf("declarative acp plugin %q invalid: %s", spec.ID, strings.Join(errs, "; "))
	}
	if spec.Capabilities.ThirdParty && spec.ThirdParty == nil {
		return nil, nil, fmt.Errorf("declarative acp plugin %q enables thirdParty without thirdParty config", spec.ID)
	}

	var safeConfigFiles []ConfigFileTemplate
	if spec.ThirdParty != nil && len(spec.ThirdParty.ConfigFiles) > 0 {
		safeConfigFiles = make([]ConfigFileTemplate, 0, len(spec.ThirdParty.ConfigFiles))
		for _, cf := range spec.ThirdParty.ConfigFiles {
			if strings.TrimSpace(cf.Path) == "" {
				continue
			}
			norm, err := cleanSafeRelPath(cf.Path)
			if err != nil {
				return nil, nil, fmt.Errorf("declarative acp plugin %q invalid thirdParty configFile: %w", spec.ID, err)
			}
			safeConfigFiles = append(safeConfigFiles, ConfigFileTemplate{Path: norm, Content: cf.Content})
		}
	}
	var safeSlashSources []SlashSourceSpec
	if len(spec.SlashSources) > 0 {
		safeSlashSources = make([]SlashSourceSpec, 0, len(spec.SlashSources))
		for _, ss := range spec.SlashSources {
			norm, err := cleanSafeRelPath(ss.RelPath)
			if err != nil {
				return nil, nil, fmt.Errorf("declarative acp plugin %q invalid slashSource: %w", spec.ID, err)
			}
			sc := ss
			sc.RelPath = norm
			safeSlashSources = append(safeSlashSources, sc)
		}
	}

	copied := spec
	copied.Binary.Names = append([]string(nil), spec.Binary.Names...)
	copied.ExtraArgs = append([]string(nil), spec.ExtraArgs...)
	copied.StripEnv = append([]string(nil), spec.StripEnv...)
	copied.SlashSources = safeSlashSources
	if spec.ThirdParty != nil {
		tp := *spec.ThirdParty
		if len(spec.ThirdParty.ExtraEnv) > 0 {
			tp.ExtraEnv = make(map[string]string, len(spec.ThirdParty.ExtraEnv))
			for k, v := range spec.ThirdParty.ExtraEnv {
				tp.ExtraEnv[k] = v
			}
		}
		tp.KeepPrivate = append([]string(nil), spec.ThirdParty.KeepPrivate...)
		tp.ConfigFiles = safeConfigFiles
		copied.ThirdParty = &tp
	}
	if spec.Acp != nil {
		acpCopy := *spec.Acp
		copied.Acp = &acpCopy
	}

	createMain := func() *clisdk.CliMainImpl {
		launch := clisdk.LaunchCapability{
			Official: func(ctx clisdk.LaunchContext) clisdk.AgentLaunch {
				envObj := util.NewObj()
				if copied.Host.HomeEnv != "" {
					envObj = sh.HomeEnvObj(ctx.AccountDir, copied.Host.HomeEnv)
				}
				return clisdk.AgentLaunch{
					Env:   envObj,
					Args:  append([]string(nil), copied.ExtraArgs...),
					Strip: sh.StripFor(copied.StripEnv, ctx.AccountDir, copied.Host.HomeEnv),
				}
			},
		}
		if copied.ModelFlag != "" {
			flag := copied.ModelFlag
			launch.ModelArgs = sh.ModelArgsFn(func(o sh.ModelArgsIn) []string {
				if m := sh.TrimModel(o.Model); m != "" {
					return []string{flag, m}
				}
				return []string{}
			})
		}
		if copied.Capabilities.ThirdParty && copied.ThirdParty != nil {
			tp := copied.ThirdParty
			launch.ThirdParty = func(ctx clisdk.ThirdPartyLaunchContext) clisdk.AgentLaunch {
				model := ""
				if ctx.Model != nil {
					model = *ctx.Model
				}
				gwURL := strings.TrimRight(ctx.GatewayURL, "/") + tp.BaseURLSuffix
				envObj := util.NewObj()
				if tp.BaseURLEnv != "" {
					envObj.Set(tp.BaseURLEnv, gwURL)
				}
				if tp.APIKeyEnv != "" {
					envObj.Set(tp.APIKeyEnv, ctx.Token)
				}
				if tp.ModelEnv != "" && model != "" {
					envObj.Set(tp.ModelEnv, model)
				}
				for k, v := range tp.ExtraEnv {
					envObj.Set(k, renderTemplate(v, ctx.GatewayURL, ctx.Token, model))
				}
				res := clisdk.AgentLaunch{
					Env:   envObj,
					Args:  append([]string(nil), copied.ExtraArgs...),
					Strip: append([]string(nil), copied.StripEnv...),
				}
				if tp.PrivateHomeEnv != "" {
					res.PrivateHome = &clisdk.PrivateHome{
						EnvVar:      tp.PrivateHomeEnv,
						KeepPrivate: append([]string(nil), tp.KeepPrivate...),
					}
				}
				if len(tp.ConfigFiles) > 0 {
					files := make([]clisdk.LaunchFile, 0, len(tp.ConfigFiles))
					for _, cf := range tp.ConfigFiles {
						if strings.TrimSpace(cf.Path) == "" {
							continue
						}
						files = append(files, clisdk.LaunchFile{
							Path:    cf.Path,
							Content: renderTemplateForFile(cf.Path, cf.Content, ctx.GatewayURL, ctx.Token, model),
						})
					}
					res.Files = files
				}
				return res
			}
		}

		impl := &clisdk.CliMainImpl{
			Launch:      launch,
			Permissions: sh.AcpPermissions(manifest),
		}
		if copied.Acp != nil && (copied.Acp.DisableElicitation || copied.Acp.SteerMethod != "") {
			impl.Acp = &clisdk.AcpCapability{
				DisableElicitation: copied.Acp.DisableElicitation,
				SteerMethod:        copied.Acp.SteerMethod,
			}
		}
		if len(copied.SlashSources) > 0 {
			sources := copied.SlashSources
			impl.Slash = &clisdk.SlashDiscoveryCapability{
				Sources: func(projectChain []string, home string) []clisdk.SlashSource {
					out := make([]clisdk.SlashSource, 0, len(sources))
					for _, s := range sources {
						if s.Scope == "project" {
							for _, dir := range projectChain {
								out = append(out, clisdk.SlashSource{
									Kind:  s.Kind,
									Path:  filepath.Join(dir, s.RelPath),
									Scope: "project",
								})
							}
						} else if s.Scope == "user" && home != "" {
							out = append(out, clisdk.SlashSource{
								Kind:  s.Kind,
								Path:  filepath.Join(home, s.RelPath),
								Scope: "user",
							})
						}
					}
					return out
				},
			}
		}
		if copied.Capabilities.TerminalCommand && len(copied.Binary.Names) > 0 {
			cmd := copied.Binary.Names[0]
			if copied.ResumeFlag != "" {
				impl.Terminal = sh.ResumeTerminal(cmd, copied.ResumeFlag)
			} else {
				impl.Terminal = &clisdk.TerminalCapability{
					Command: func(string, *string, *util.Obj) clisdk.Command {
						return clisdk.Command{Command: cmd, Args: []string{}}
					},
				}
			}
		}
		return impl
	}
	return manifest, createMain, nil
}
