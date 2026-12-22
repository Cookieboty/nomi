package desktop

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"path/filepath"
	"runtime"
	"strings"
)

// BrokerView：view()
type BrokerView struct {
	Scopes       []Scope  `json:"scopes"`
	Policies     *OMap    `json:"policies"`
	LocalOnly    bool     `json:"localOnly"`
	CloudAcked   []string `json:"cloudAcked"`
	CommandRules []string `json:"commandRules"`
	// ProtectedPaths：用户加的受保护文件夹
	ProtectedPaths []string `json:"protectedPaths"`
	// CliEnvAllow：放行给 agent 的环境变量名
	CliEnvAllow []string `json:"cliEnvAllow"`
	// CliSandbox：agent 的系统沙箱开关；CliSandboxAllow：沙箱里「始终允许」的授权
	CliSandbox      bool           `json:"cliSandbox"`
	CliSandboxAllow []SandboxAllow `json:"cliSandboxAllow"`
}

func (b *PermissionBroker) View() BrokerView {
	b.mu.Lock()
	defer b.mu.Unlock()
	pol := NewOMap()
	for _, k := range b.settings.Policies.Keys {
		pol.Set(k, b.settings.Policies.Vals[k])
	}
	return BrokerView{Scopes: b.scopesLocked(), Policies: pol, LocalOnly: b.settings.LocalOnly, CloudAcked: append([]string{}, b.settings.CloudAcked...),
		CommandRules: append([]string{}, b.settings.CommandRules...), ProtectedPaths: append([]string{}, b.settings.ProtectedPaths...),
		CliEnvAllow: append([]string{}, b.settings.CliEnvAllow...), CliSandbox: !b.settings.CliSandboxOff,
		CliSandboxAllow: append([]SandboxAllow{}, b.settings.CliSandboxAllow...)}
}

func (b *PermissionBroker) ResetAll() {
	b.mu.Lock()
	b.persisted = nil
	b.settings = DesktopSettings{Policies: NewOMap(), CloudAcked: []string{}}
	b.sessionScopes = nil
	b.sessionAllowed = map[string]bool{}
	b.convGrants = map[string]map[string]bool{}
	b.convCommandCwds = map[string]map[string]bool{}
	b.convApprovedOps = map[string]map[string]bool{}
	b.convRulesSuspended = map[string]float64{}
	b.saveLocked()
	b.mu.Unlock()
	b.notify()
}

// computerAlwaysTools：「始终允许」写入的工具策略。坐标点击是 destructive，不进这张表
// （破坏性工具的默认策略不能改成始终允许）；对话授权和这个开关仍然覆盖它，见 Authorize。
func computerAlwaysTools() []string {
	out := []string{}
	for _, k := range ToolDangerKeys {
		if ToolGroup(k) == "computer" && ToolDanger[k] != "destructive" {
			out = append(out, k)
		}
	}
	return out
}

// computerAlwaysLocked：桌面操作是不是都设成了「始终允许」（调用方持锁）
func (b *PermissionBroker) computerAlwaysLocked() bool {
	for _, k := range computerAlwaysTools() {
		v, ok := b.settings.Policies.Get(k)
		if !ok || string(v) != `"always"` {
			return false
		}
	}
	return true
}

// ComputerAlways：桌面操作是否「始终允许」（设置页的开关）
func (b *PermissionBroker) ComputerAlways() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.computerAlwaysLocked()
}

// SetComputerAlways：桌面操作都设成「始终允许」/ 恢复默认（每次运行第一次询问）
func (b *PermissionBroker) SetComputerAlways(on bool) {
	b.mu.Lock()
	for _, k := range computerAlwaysTools() {
		if on {
			b.settings.Policies.Set(k, "always")
		} else {
			b.settings.Policies.Delete(k)
		}
		delete(b.sessionAllowed, k)
	}
	b.saveLocked()
	b.mu.Unlock()
	b.notify()
}

// normalizeCommandCwd：Windows 下同一工作目录可能从不同调用路径以
// D:\\work、D:/work 或带尾部斜杠的形式传入；会话级命令授权应把它们视为同一目录。
func normalizeCommandCwd(cwd string) string {
	cwd = strings.TrimSpace(cwd)
	if cwd == "" {
		return ""
	}
	cwd = filepath.Clean(cwd)
	if runtime.GOOS == "windows" {
		cwd = strings.ToLower(cwd)
	}
	return cwd
}

// convCommandAllowed：这个对话里「本会话始终执行」过当前工作目录中的普通命令
func (b *PermissionBroker) convCommandAllowed(conv string, i AuthorizeInput) bool {
	if !ReviewedTools[i.Tool] {
		return false
	}
	cmd, cwd, ok := parseCommandArgs(i.Args)
	if !ok || normalizeCommandCwd(cwd) == "" {
		return false
	}
	// 即使用户允许了当前目录，凭据、发布、推送和其他明确的对外 / 不可逆命令仍要逐次确认。
	if cls := ClassifyCommand(cmd); cls == "credential" || cls == "never" || cls == "external" {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.convCommandCwds[conv][normalizeCommandCwd(cwd)]
}

func (b *PermissionBroker) allowConvCommand(conv string, i AuthorizeInput) {
	cmd, cwd, ok := parseCommandArgs(i.Args)
	if !ok || conv == "" || normalizeCommandCwd(cwd) == "" {
		return
	}
	if cls := ClassifyCommand(cmd); cls == "credential" || cls == "never" || cls == "external" {
		return
	}
	b.mu.Lock()
	if b.convCommandCwds[conv] == nil {
		b.convCommandCwds[conv] = map[string]bool{}
	}
	b.convCommandCwds[conv][normalizeCommandCwd(cwd)] = true
	b.mu.Unlock()
}

var readOnlyRepeatPrograms = map[string]bool{
	"cat": true, "head": true, "tail": true, "grep": true, "rg": true,
	"ag": true, "ack": true, "fd": true, "find": true, "wc": true,
	"stat": true, "file": true, "which": true, "whereis": true, "uname": true,
	"whoami": true, "id": true, "date": true, "du": true, "df": true,
	"ps": true, "lsof": true, "jq": true, "yq": true, "strings": true,
	"nm": true, "otool": true, "ldd": true, "readelf": true, "diff": true,
	"cmp": true, "sort": true, "uniq": true, "cut": true, "tr": true,
	"realpath": true, "dirname": true, "basename": true, "echo": true, "printf": true,
}

var unsafeFindArgs = map[string]bool{
	"-exec": true, "-execdir": true, "-ok": true, "-okdir": true,
	"-delete": true, "-fprint": true, "-fprintf": true, "-fls": true,
}

var sensitiveArgSubstrings = []string{
	".ssh/", "id_rsa", "id_ed25519", ".aws/credentials", "keychain",
}

func parseBrowserArgs(args any) (site string, submit, crossSite bool) {
	raw, err := json.Marshal(args)
	if err != nil {
		return "", false, false
	}
	var a struct {
		Site      string `json:"site"`
		Submit    bool   `json:"submit"`
		CrossSite bool   `json:"crossSite"`
	}
	if json.Unmarshal(raw, &a) != nil {
		return "", false, false
	}
	return a.Site, a.Submit, a.CrossSite
}

func parseCodeRunArgs(args any) (language, code string) {
	raw, err := json.Marshal(args)
	if err != nil {
		return "", ""
	}
	var a struct {
		Language string `json:"language"`
		Code     string `json:"code"`
	}
	if json.Unmarshal(raw, &a) != nil {
		return "", ""
	}
	return a.Language, a.Code
}

func commandRepeatFamily(cmd string) string {
	if rule, ok := CommandRuleOf(cmd); ok {
		return "rule:" + rule
	}
	if words, ok := commandWords(cmd); ok && len(words) > 0 {
		if ClassifyCommand(strings.Join(words, " ")) != "" {
			return ""
		}
		prog := words[0]
		if readOnlyRepeatPrograms[prog] {
			safe := true
			for _, a := range words[1:] {
				if unsafeRuleArg(a) {
					safe = false
					break
				}
				if prog == "find" && unsafeFindArgs[a] {
					safe = false
					break
				}
				if prog == "sort" && (a == "-o" || a == "--output" || strings.HasPrefix(a, "--output=")) {
					safe = false
					break
				}
				low := strings.ToLower(a)
				for _, sub := range sensitiveArgSubstrings {
					if strings.Contains(low, sub) {
						safe = false
						break
					}
				}
				if !safe {
					break
				}
			}
			if safe {
				return "ro:" + prog
			}
		}
	}
	norm := strings.Join(strings.Fields(cmd), " ")
	if norm == "" {
		return ""
	}
	return "exact:" + norm
}

func approvalRepeatKey(i AuthorizeInput) string {
	if i.IgnoreMode {
		return ""
	}
	if strings.HasPrefix(i.Tool, "browser_") {
		if i.Tool == "browser_close" {
			return "browser:browser_close"
		}
		site, submit, crossSite := parseBrowserArgs(i.Args)
		site = strings.ToLower(strings.TrimSpace(site))
		if submit || crossSite || site == "" {
			return ""
		}
		return "browser:" + i.Tool + ":" + site
	}
	if ReviewedTools[i.Tool] {
		cmd, cwd, ok := parseCommandArgs(i.Args)
		if !ok {
			return ""
		}
		if cls := ClassifyCommand(cmd); cls == "credential" || cls == "never" || cls == "external" {
			return ""
		}
		family := commandRepeatFamily(cmd)
		if family == "" {
			return ""
		}
		return "cmd:" + i.Tool + ":" + normalizeCommandCwd(cwd) + ":" + family
	}
	if i.Tool == "code_run" {
		lang, code := parseCodeRunArgs(i.Args)
		if lang == "javascript" && strings.TrimSpace(code) != "" {
			sum := sha256.Sum256([]byte(code))
			return "code:js:" + hex.EncodeToString(sum[:])
		}
		return ""
	}
	if i.Danger != "destructive" && i.Force == nil {
		return "tool:" + i.Tool
	}
	return ""
}

func (b *PermissionBroker) convOpApproved(conv string, i AuthorizeInput) bool {
	key := approvalRepeatKey(i)
	if key == "" {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.convApprovedOps[conv][key]
}

func (b *PermissionBroker) approveConvOp(conv string, i AuthorizeInput) {
	key := approvalRepeatKey(i)
	if key == "" || conv == "" {
		return
	}
	b.mu.Lock()
	if b.convApprovedOps[conv] == nil {
		b.convApprovedOps[conv] = map[string]bool{}
	}
	b.convApprovedOps[conv][key] = true
	b.mu.Unlock()
}

func (b *PermissionBroker) clearToolConvApprovalsLocked(tool string) {
	exactTool := "tool:" + tool
	browserExact := "browser:" + tool
	browserPrefix := "browser:" + tool + ":"
	cmdPrefix := "cmd:" + tool + ":"
	for _, ops := range b.convApprovedOps {
		for k := range ops {
			if k == exactTool || k == browserExact || strings.HasPrefix(k, browserPrefix) || strings.HasPrefix(k, cmdPrefix) || (tool == "code_run" && strings.HasPrefix(k, "code:js:")) {
				delete(ops, k)
			}
		}
	}
}

// RevokeConversationBrowserGrants 清除指定对话的浏览器会话授权缓存；
// site 非空时仅清除该站点，site 为空时清除该对话全部浏览器授权。
func (b *PermissionBroker) RevokeConversationBrowserGrants(conv, site string) {
	if conv == "" {
		return
	}
	site = strings.ToLower(strings.TrimSpace(site))
	b.mu.Lock()
	defer b.mu.Unlock()
	ops := b.convApprovedOps[conv]
	if ops == nil {
		return
	}
	suffix := ":" + site
	for k := range ops {
		if !strings.HasPrefix(k, "browser:") {
			continue
		}
		if site == "" || strings.HasSuffix(k, suffix) {
			delete(ops, k)
		}
	}
}
