package host

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/builtin"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/askuser"
	cr "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/conversationruntime"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convstore"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/mainchat"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/mainchat/acprt"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/mainchat/claudert"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/mainchat/codexrt"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/mainchat/dshrt"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli/accounts"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/projects"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/provider/gwstore"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/provider/usage"
	gwmodels "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/gateway/models"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

type McpServerSpec struct {
	Name        string
	Command     string
	Args        []string
	URL         string
	BearerToken string
	OnRelease   func()
}

type Deps struct {
	Gateway              *gwstore.Service
	Accounts             *accounts.AccountService
	AskBroker            *askuser.Broker
	ContextMcp           func(convID, backend, label string, readOnly bool) *McpServerSpec
	ExtraMcps            func(convID, backend, label string, readOnly bool) []*McpServerSpec
	ContextBridgeStatus  func() (memEnabled, kbEnabled bool)
	ComputerBridgeStatus func() bool
	OnModelCatalog       func(backend, source string, catalog *util.Obj)
	ImageStore           *cli.MessageImageStore
}

func imageStoreFor(base *cli.MessageImageStore, cwd string) *cli.MessageImageStore {
	if base == nil {
		return nil
	}
	store := *base
	store.Cwd = cwd
	return &store
}

type resolvedSourceConfig struct {
	Source        string
	AccountID     string
	ConfigDir     string
	Model         string
	ExtraEnv      map[string]string
	StripEnv      []string
	ExtraArgs     []string
	ModelInConfig bool
	LaunchSig     string
	OnRelease     func()
}

func gatewayOfficialStrip(gw *gwstore.Service) []string {
	if gw == nil {
		return nil
	}
	baseEnv := usage.ProcessEnv()
	cleaned := gw.OfficialEnv(baseEnv)
	var strip []string
	for _, k := range baseEnv.Keys() {
		if !cleaned.Has(k) {
			strip = append(strip, k)
		}
	}
	return strip
}

func boolPtr(v bool) *bool { return &v }

func defaultThirdPartyModel(gw *gwstore.Service, cliID string) string {
	if gw == nil {
		return ""
	}
	if m, _ := gw.EffectiveClientModels(cliID, "").Get("main").(string); m != "" {
		return m
	}
	if gw.Store == nil {
		return ""
	}
	snap := gw.Store.View().Snapshot()
	provs, _ := snap.Get("providers").([]any)
	for _, rawP := range provs {
		p, ok := rawP.(*util.Obj)
		if !ok || p == nil {
			continue
		}
		if en, ok := p.Get("enabled").(bool); ok && !en {
			continue
		}
		pID, _ := p.Get("id").(string)
		if pID == "" {
			continue
		}
		models, _ := p.Get("models").([]any)
		for _, rawM := range models {
			m, ok := rawM.(*util.Obj)
			if !ok || m == nil {
				continue
			}
			if en, ok := m.Get("enabled").(bool); ok && !en {
				continue
			}
			if tc, ok := m.Get("toolCalling").(bool); ok && !tc {
				continue
			}
			mID, _ := m.Get("id").(string)
			if mID == "" {
				continue
			}
			if tc, _ := m.Get("toolCalling").(bool); !tc && gwmodels.IsNonChatModel(mID) {
				continue
			}
			return pID + "/" + mID
		}
	}
	return ""
}

func defaultManagedSource(cliID string, deps Deps) string {
	if builtin.WithAccounts(cliID) && !cli.LauncherManagesLogin(cliID) && deps.Accounts != nil {
		if deps.Accounts.HasSignedInAccount(cliID) {
			return "official"
		}
	}
	if cli.DetectLocalLogin(cliID, "") {
		return "local"
	}
	if builtin.WithThirdParty(cliID) && deps.Gateway != nil && defaultThirdPartyModel(deps.Gateway, cliID) != "" {
		return "thirdParty"
	}
	return "local"
}

func applyManagedSource(cliID, convID, defaultDir string, pref mainchat.RuntimeConfig, deps Deps, cache *managedLaunchCache) (resolvedSourceConfig, error) {
	if pref.Source == "" && deps.Gateway == nil && deps.Accounts == nil {
		return resolvedSourceConfig{
			Source:    "",
			ConfigDir: resolveAccountConfigDir(defaultDir, pref.AccountID),
			Model:     pref.Model,
		}, nil
	}
	source := pref.Source
	if source == "" {
		source = defaultManagedSource(cliID, deps)
	}
	res := resolvedSourceConfig{
		Source:    source,
		ConfigDir: defaultDir,
		Model:     pref.Model,
	}
	if source == "local" && builtin.WithAccounts(cliID) && !cli.LauncherManagesLogin(cliID) &&
		!cli.DetectLocalLogin(cliID, "") && deps.Accounts != nil && deps.Accounts.HasSignedInAccount(cliID) {
		source = "official"
		res.Source = "official"
	} else if source == "official" && (pref.AccountID == "" || pref.AccountID == "default") &&
		builtin.WithAccounts(cliID) && (deps.Accounts == nil || !deps.Accounts.HasSignedInAccount(cliID)) &&
		cli.DetectLocalLogin(cliID, "") {
		source = "local"
		res.Source = "local"
	}
	switch source {
	case "local":
		cache.leaveGateway(convID, cliID)
		res.LaunchSig = "local"
		res.StripEnv = gatewayOfficialStrip(deps.Gateway)
		return res, nil
	case "official":
		if !builtin.WithAccounts(cliID) {
			return resolvedSourceConfig{}, fmt.Errorf("%s does not support Nomi managed official accounts", builtin.FullName(cliID))
		}
		if deps.Accounts == nil {
			return resolvedSourceConfig{}, errors.New("official account service unavailable")
		}
		cache.leaveGateway(convID, cliID)
		var accPtr *string
		if pref.AccountID != "" && pref.AccountID != "default" {
			idCopy := pref.AccountID
			accPtr = &idCopy
		}
		resolvedID, callErr := deps.Accounts.Resolve(cliID, accPtr)
		var launch accounts.OfficialLaunch
		if callErr == nil {
			launch, callErr = deps.Accounts.OfficialLaunch(cliID, accPtr)
		}
		if callErr != nil {
			return resolvedSourceConfig{}, callErr
		}
		if launch.Dir == nil || *launch.Dir == "" {
			return resolvedSourceConfig{}, fmt.Errorf("official account directory unavailable for %s", cliID)
		}
		res.AccountID = resolvedID
		res.ConfigDir = *launch.Dir
		if launch.Env != nil {
			res.ExtraEnv = map[string]string{}
			for _, k := range launch.Env.Keys() {
				if v, ok := launch.Env.Get(k).(string); ok {
					res.ExtraEnv[k] = v
				}
			}
		}
		stripSet := map[string]bool{}
		for _, k := range launch.Strip {
			stripSet[k] = true
		}
		for _, k := range gatewayOfficialStrip(deps.Gateway) {
			stripSet[k] = true
		}
		for k := range stripSet {
			res.StripEnv = append(res.StripEnv, k)
		}
		if cliID != "codex" {
			res.ExtraArgs = append([]string{}, launch.Args...)
		}
		res.LaunchSig = launch.Sig
		return res, nil
	case "thirdParty":
		if !builtin.WithThirdParty(cliID) {
			return resolvedSourceConfig{}, fmt.Errorf("%s does not support thirdParty gateway models", builtin.FullName(cliID))
		}
		if deps.Gateway == nil {
			return resolvedSourceConfig{}, errors.New("gateway service unavailable for thirdParty source")
		}
		modelRef := res.Model
		if modelRef == "" || modelRef == "cli-default" {
			modelRef = defaultThirdPartyModel(deps.Gateway, cliID)
		}
		if modelRef == "" {
			return resolvedSourceConfig{}, fmt.Errorf("no third-party model selected or configured for %s", builtin.FullName(cliID))
		}
		tl, err := cache.acquireThirdParty(cliID, convID, modelRef, pref.Effort, pref.RestoredConfigDir, pref.LongContext, pref.ContextLimit)
		if err != nil {
			return resolvedSourceConfig{}, err
		}
		res.Model = modelRef
		res.AccountID = "thirdParty"
		if tl.Env != nil {
			res.ExtraEnv = map[string]string{}
			for _, k := range tl.Env.Keys() {
				if v, ok := tl.Env.Get(k).(string); ok {
					res.ExtraEnv[k] = v
				}
			}
			switch cliID {
			case "claude":
				if dir := strings.TrimSpace(res.ExtraEnv["CLAUDE_CONFIG_DIR"]); dir != "" && filepath.IsAbs(dir) {
					res.ConfigDir = dir
				}
			case "codex":
				if dir := strings.TrimSpace(res.ExtraEnv["CODEX_HOME"]); dir != "" && filepath.IsAbs(dir) {
					res.ConfigDir = dir
				}
			}
		}
		res.StripEnv = append([]string{}, tl.Strip...)
		res.ExtraArgs = append([]string{}, tl.Args...)
		res.ModelInConfig = tl.ModelInConfig != nil && *tl.ModelInConfig
		lcTag := "default"
		if pref.LongContext != nil {
			if *pref.LongContext {
				lcTag = "on"
			} else {
				lcTag = "off"
			}
		}
		if pref.ContextLimit != nil && *pref.ContextLimit > 0 {
			lcTag = fmt.Sprintf("%s:%.0f", lcTag, *pref.ContextLimit)
		}
		res.LaunchSig = fmt.Sprintf("thirdParty:%s:%s:%s", modelRef, pref.Effort, lcTag)
		res.OnRelease = func() { cache.releaseBackend(convID, cliID) }
		return res, nil
	default:
		return resolvedSourceConfig{}, fmt.Errorf("unsupported runtime source %q", source)
	}
}

// Registration does not execute the CLI or inspect a login. A missing executable
// is not advertised as installed or logged-in. Adoption stays explicit and platform-gated.
// All builtin CLIs register independently: one failing discovery never suppresses another.
func WireManagedClaude(r *mainchat.Registry, s *convstore.Store, p *projects.Store) {
	_ = WireManagedCLIs(r, s, p, Deps{})
}

var apiManagedPermissionModes = []string{"deny", "ask", "acceptEdits", "auto", "bypass"}

func managedPermissionModesLookup(backend string) []string {
	if backend == "api" {
		return append([]string(nil), apiManagedPermissionModes...)
	}
	if strings.HasPrefix(backend, "ext.") {
		return []string{"ask"}
	}
	if !builtin.IsBuiltinCliID(backend) {
		return nil
	}
	switch builtin.Transport(backend) {
	case "stream-json":
		return claudert.PermissionModes()
	case "app-server":
		return codexrt.PermissionModes()
	case "acp":
		return acprt.PermissionModes(backend)
	case "exec":
		return dshrt.PermissionModes(backend)
	default:
		return nil
	}
}

func managedSteerLookup(backend string) (bool, bool) {
	if !builtin.IsBuiltinCliID(backend) {
		return false, false
	}
	switch builtin.Transport(backend) {
	case "stream-json", "app-server":
		return true, true
	case "acp":
		cap := builtin.Acp(backend)
		return cap != nil && strings.TrimSpace(cap.SteerMethod) != "", true
	case "exec":
		return false, true
	default:
		return false, false
	}
}

func WireManagedCLIs(r *mainchat.Registry, s *convstore.Store, p *projects.Store, deps Deps) func(cliID string) {
	r.SetPermissionModesLookup(managedPermissionModesLookup)
	r.SetSteerLookup(managedSteerLookup)
	if deps.ContextMcp != nil {
		r.SetBridgesLookup(func(backend, _ string) *cr.CapabilityBridges {
			return liveBridgesFor(backend, deps)
		})
	}
	r.SetNativeTitleLookup(func(_ context.Context, backend, nativeSessionID, configDir string) string {
		return cli.LookupNativeSessionTitle(backend, nativeSessionID, configDir)
	})
	if !convstore.ManagedSupported() {
		r.SetProbe(func(id string) []mainchat.RuntimeChoice { return managedChoicesWith(s, p, r, id, deps) })
		return func(string) {}
	}
	cache := newManagedLaunchCache(deps.Gateway)
	var regMu sync.Mutex
	registered := map[string]bool{}
	registeredManifests := map[string]string{}
	manifestFingerprint := func(cliID string) string {
		if builtin.IsBuiltinSeedID(cliID) {
			return ""
		}
		return util.Stringify(builtin.Manifest(cliID)) + "\x00" + builtin.SpecFingerprint(cliID)
	}
	ensureBuiltinCLI := func(cliID string) bool {
		if !builtin.IsRegisteredCliID(cliID) {
			return false
		}
		currentManifest := manifestFingerprint(cliID)
		replaced := false
		regMu.Lock()
		if registered[cliID] {
			unchanged := builtin.IsBuiltinSeedID(cliID) || registeredManifests[cliID] == currentManifest
			if unchanged {
				regMu.Unlock()
				return false
			}
			delete(registered, cliID)
			delete(registeredManifests, cliID)
			replaced = true
		}
		regMu.Unlock()
		if replaced {
			r.Unregister(cliID)
		}
		changed := registerBuiltinCLIOnce(cliID, r, s, p, deps, cache, &regMu, registered)
		if changed && currentManifest != "" {
			regMu.Lock()
			registeredManifests[cliID] = currentManifest
			regMu.Unlock()
		}
		return changed
	}
	syncManagedCLIRegistry := func() {
		active := make(map[string]bool)
		for _, cliID := range builtin.AllOrdered() {
			active[cliID] = true
			ensureBuiltinCLI(cliID)
		}
		regMu.Lock()
		var stale []string
		for cliID := range registeredManifests {
			if !active[cliID] {
				stale = append(stale, cliID)
				delete(registered, cliID)
				delete(registeredManifests, cliID)
			}
		}
		regMu.Unlock()
		for _, cliID := range stale {
			r.Unregister(cliID)
		}
	}
	r.SetProbe(func(id string) []mainchat.RuntimeChoice {
		return managedChoicesWithEnsurer(s, p, r, id, deps, ensureBuiltinCLI)
	})
	r.SetFactoryEnsurer(func(name string) { ensureBuiltinCLI(name) })
	syncManagedCLIRegistry()
	return func(cliID string) {
		_ = cliID
		syncManagedCLIRegistry()
	}
}

func registerBuiltinCLIOnce(cliID string, r *mainchat.Registry, s *convstore.Store, p *projects.Store, deps Deps, cache *managedLaunchCache, regMu *sync.Mutex, registered map[string]bool) bool {
	wrapRelease := func(rel func(string)) func(string) {
		return func(id string) {
			rel(id)
			// Select may already have registered a different CLI for this conversation.
			cache.releaseBackend(id, cliID)
		}
	}
	var factoryTarget mainchat.Factory
	var factoryRelease func(string)
	var begin func(string) func(bool)
	var keepWarm func(string) bool
	switch builtin.Transport(cliID) {
	case "stream-json":
		base, err := claudert.DefaultConfig("")
		if err != nil {
			return false
		}
		factory := claudert.New(func(id string) (claudert.Config, error) {
			curBase := base
			if fresh, err := claudert.DefaultConfig(""); err == nil {
				curBase.Executable = fresh.Executable
			}
			return claudeConfigFor(s, p, curBase, r.ConfigFor(id, cliID), id, deps, cache)
		})
		factoryTarget, factoryRelease, begin, keepWarm = factory.Target, factory.Release, factory.Begin, factory.KeepWarm
	case "app-server":
		base, err := codexrt.DefaultConfig("")
		if err != nil {
			return false
		}
		factory := codexrt.New(func(id string) (codexrt.Config, error) {
			curBase := base
			if fresh, err := codexrt.DefaultConfig(""); err == nil {
				curBase.Executable = fresh.Executable
			}
			return codexConfigFor(s, p, curBase, r.ConfigFor(id, cliID), id, deps, cache)
		})
		factoryTarget, factoryRelease, begin, keepWarm = factory.Target, factory.Release, factory.Begin, factory.KeepWarm
	case "acp":
		base, err := acprt.DefaultConfig(cliID, "")
		if err != nil {
			return false
		}
		factory := acprt.New(cliID, func(id string) (acprt.Config, error) {
			curBase := base
			if fresh, err := acprt.DefaultConfig(cliID, ""); err == nil {
				curBase.Executable = fresh.Executable
			}
			return acpConfigFor(s, p, curBase, r.ConfigFor(id, cliID), id, deps, cache)
		})
		factoryTarget, factoryRelease, begin, keepWarm = factory.Target, factory.Release, factory.Begin, factory.KeepWarm
	case "exec":
		base, err := dshrt.DefaultConfig(cliID, "")
		if err != nil {
			return false
		}
		factory := dshrt.New(cliID, func(id string) (dshrt.Config, error) {
			curBase := base
			if fresh, err := dshrt.DefaultConfig(cliID, ""); err == nil {
				curBase.Executable = fresh.Executable
			}
			return dshConfigFor(s, p, curBase, r.ConfigFor(id, cliID), id, deps, cache)
		})
		factoryTarget, factoryRelease, begin, keepWarm = factory.Target, factory.Release, factory.Begin, factory.KeepWarm
	default:
		return false
	}
	regMu.Lock()
	defer regMu.Unlock()
	if registered[cliID] {
		return false
	}
	r.RegisterStaged(cliID, factoryTarget, wrapRelease(factoryRelease), func(id string) func(bool) {
		finishLaunch := cache.begin(id, cliID)
		finishRuntime := begin(id)
		return func(ok bool) { finishRuntime(ok); finishLaunch(ok) }
	}, keepWarm)
	registered[cliID] = true
	return true
}

// projectCwd returns the selected project's primary folder for one conversation.
// There is no implicit home directory, temp directory or untracked workspace.
func ProjectCwd(s *convstore.Store, p *projects.Store, id string) (string, error) {
	return projectCwd(s, p, id)
}

func projectCwd(s *convstore.Store, p *projects.Store, id string) (string, error) {
	raw, ok, err := s.ConversationMeta(id)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", errNoConversation
	}
	var meta struct {
		ProjectID string `json:"projectId"`
	}
	if json.Unmarshal(raw, &meta) != nil {
		return "", errNoProject
	}
	if project, ok := p.Get(meta.ProjectID); ok && project.Primary != "" {
		return project.Primary, nil
	}
	return "", errNoProject
}

var errNoProject = errors.New("experimental managed chat requires an existing selected project; no implicit home-directory access")
var errNoConversation = errors.New("conversation not found")

func resolveAccountConfigDir(defaultDir, accountID string) string {
	if accountID == "" || accountID == "default" || accountID == "config-source:"+defaultDir {
		return defaultDir
	}
	if strings.Contains(accountID, "..") || strings.ContainsAny(accountID, `/\`) {
		return defaultDir
	}
	candidate := filepath.Join(filepath.Dir(defaultDir), "profiles", accountID)
	if info, err := os.Stat(candidate); err == nil && info.IsDir() {
		return candidate
	}
	return defaultDir
}

func chainRelease(a, b func()) func() {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	return func() {
		a()
		b()
	}
}

func contextMcpFor(deps Deps, convID, backend, effPerm string) *McpServerSpec {
	if deps.ContextMcp == nil || builtin.InteractiveOnly(backend) || builtin.Transport(backend) == "exec" {
		return nil
	}
	label := builtin.DisplayName(backend)
	if label == "" {
		label = builtin.FullName(backend)
	}
	if label == "" {
		label = backend
	}
	return deps.ContextMcp(convID, backend, label, effPerm == "deny" || effPerm == "plan")
}

func claudeConfigFor(s *convstore.Store, p *projects.Store, base claudert.Config, pref mainchat.RuntimeConfig, id string, deps Deps, cache *managedLaunchCache) (claudert.Config, error) {
	roots, err := projectRoots(s, p, id)
	if err != nil {
		return claudert.Config{}, err
	}
	cfg, err := claudeConfigAt(roots.Primary, base, pref, id, deps, cache)
	if err != nil {
		return claudert.Config{}, err
	}
	for _, extra := range roots.Extra {
		if d := strings.TrimSpace(extra); d != "" {
			cfg.ExtraArgs = append(cfg.ExtraArgs, "--add-dir", d)
		}
	}
	return cfg, nil
}

func claudeConfigAt(cwd string, base claudert.Config, pref mainchat.RuntimeConfig, id string, deps Deps, cache *managedLaunchCache) (claudert.Config, error) {
	res, err := applyManagedSource("claude", id, base.ConfigDir, pref, deps, cache)
	if err != nil {
		return claudert.Config{}, err
	}
	cfg := base
	cfg.Cwd = cwd
	cfg.ConfigDir = res.ConfigDir
	cfg.Source = res.Source
	cfg.AccountID = res.AccountID
	cfg.Model = res.Model
	if pref.Effort != "" {
		cfg.Effort = pref.Effort
	}
	if pref.PermissionMode != "" {
		cfg.PermissionMode = pref.PermissionMode
	}
	cfg.ExtraEnv = res.ExtraEnv
	cfg.StripEnv = res.StripEnv
	cfg.ExtraArgs = res.ExtraArgs
	cfg.ModelInConfig = res.ModelInConfig
	cfg.LaunchSig = res.LaunchSig
	cfg.OnRelease = res.OnRelease
	cfg.ImageStore = imageStoreFor(deps.ImageStore, cfg.Cwd)
	if specs, sig, rel := managedMcpsFor(deps, id, "claude", cfg.PermissionMode); len(specs) > 0 {
		extra := append([]claudert.ComputerMcpConfig(nil), cfg.ExtraMcp...)
		for _, spec := range specs {
			if spec.Command != "" {
				extra = append(extra, claudert.ComputerMcpConfig{Name: spec.Name, Command: spec.Command, Args: spec.Args})
			}
		}
		cfg.ExtraMcp = extra
		cfg.LaunchSig += sig
		cfg.OnRelease = chainRelease(cfg.OnRelease, rel)
	}
	return cfg, nil
}

func codexConfigFor(s *convstore.Store, p *projects.Store, base codexrt.Config, pref mainchat.RuntimeConfig, id string, deps Deps, cache *managedLaunchCache) (codexrt.Config, error) {
	cwd, err := projectCwd(s, p, id)
	if err != nil {
		return codexrt.Config{}, err
	}
	return codexConfigAt(cwd, base, pref, id, deps, cache)
}

func codexConfigAt(cwd string, base codexrt.Config, pref mainchat.RuntimeConfig, id string, deps Deps, cache *managedLaunchCache) (codexrt.Config, error) {
	res, err := applyManagedSource("codex", id, base.ConfigDir, pref, deps, cache)
	if err != nil {
		return codexrt.Config{}, err
	}
	cfg := base
	cfg.Cwd = cwd
	cfg.ConfigDir = res.ConfigDir
	cfg.Source = res.Source
	cfg.AccountID = res.AccountID
	cfg.Model = res.Model
	if pref.Effort != "" {
		cfg.Effort = pref.Effort
	}
	if pref.PermissionMode != "" {
		cfg.PermissionMode = pref.PermissionMode
	}
	cfg.ExtraEnv = res.ExtraEnv
	cfg.StripEnv = res.StripEnv
	cfg.ExtraArgs = res.ExtraArgs
	cfg.ModelInConfig = res.ModelInConfig
	cfg.LaunchSig = res.LaunchSig
	cfg.OnRelease = res.OnRelease
	cfg.ImageStore = imageStoreFor(deps.ImageStore, cfg.Cwd)
	if specs, sig, rel := managedMcpsFor(deps, id, "codex", cfg.PermissionMode); len(specs) > 0 {
		extra := append([]codexrt.McpServerConfig(nil), cfg.McpServers...)
		for _, spec := range specs {
			extra = append(extra, codexrt.McpServerConfig{
				Name: spec.Name, Command: spec.Command, Args: spec.Args, URL: spec.URL, BearerToken: spec.BearerToken,
			})
		}
		cfg.McpServers = extra
		cfg.LaunchSig += sig
		cfg.OnRelease = chainRelease(cfg.OnRelease, rel)
	}
	return cfg, nil
}

func projectRoots(s *convstore.Store, p *projects.Store, id string) (projects.Roots, error) {
	raw, ok, err := s.ConversationMeta(id)
	if err != nil {
		return projects.Roots{}, err
	}
	if !ok {
		return projects.Roots{}, errNoConversation
	}
	var meta struct {
		ProjectID string `json:"projectId"`
	}
	if json.Unmarshal(raw, &meta) != nil {
		return projects.Roots{}, errNoProject
	}
	if r := p.Roots(meta.ProjectID); !r.Empty() {
		return r, nil
	}
	return projects.Roots{}, errNoProject
}

func acpConfigFor(s *convstore.Store, p *projects.Store, base acprt.Config, pref mainchat.RuntimeConfig, id string, deps Deps, cache *managedLaunchCache) (acprt.Config, error) {
	roots, err := projectRoots(s, p, id)
	if err != nil {
		return acprt.Config{}, err
	}
	return acpConfigAt(roots, base, pref, id, deps, cache)
}

func acpConfigAt(roots projects.Roots, base acprt.Config, pref mainchat.RuntimeConfig, id string, deps Deps, cache *managedLaunchCache) (acprt.Config, error) {
	res, err := applyManagedSource(base.BackendID, id, base.ConfigDir, pref, deps, cache)
	if err != nil {
		return acprt.Config{}, err
	}
	cfg := base
	cfg.Cwd = roots.Primary
	cfg.ExtraDirs = roots.Extra
	cfg.ConfigDir = res.ConfigDir
	cfg.Source = res.Source
	cfg.AccountID = res.AccountID
	cfg.Model = res.Model
	if pref.Effort != "" {
		cfg.Effort = pref.Effort
	}
	if pref.PermissionMode != "" {
		cfg.PermissionMode = pref.PermissionMode
	}
	cfg.ExtraEnv = res.ExtraEnv
	cfg.StripEnv = res.StripEnv
	cfg.ExtraArgs = res.ExtraArgs
	cfg.ModelInConfig = res.ModelInConfig
	cfg.LaunchSig = res.LaunchSig
	cfg.OnRelease = res.OnRelease
	cfg.ImageStore = imageStoreFor(deps.ImageStore, cfg.Cwd)
	cfg.OnModelCatalog = deps.OnModelCatalog
	if specs, sig, rel := managedMcpsFor(deps, id, base.BackendID, cfg.PermissionMode); len(specs) > 0 {
		extra := append([]acprt.McpServerConfig(nil), cfg.McpServers...)
		for _, spec := range specs {
			if spec.Command != "" {
				extra = append(extra, acprt.McpServerConfig{Name: spec.Name, Command: spec.Command, Args: spec.Args})
			}
		}
		cfg.McpServers = extra
		cfg.LaunchSig += sig
		cfg.OnRelease = chainRelease(cfg.OnRelease, rel)
	}
	if deps.AskBroker != nil {
		cfg.OnQuestion = func(qid string, params *util.Obj, reply func(body *util.Obj, cancel bool)) {
			if qid == "" {
				return
			}
			form, ok := askuser.QuestionsFromElicitation(params)
			if !ok {
				reply(askuser.ElicitationResult(askuser.ElicitationForm{}, askuser.Result{Action: askuser.ActionCancel}), false)
				return
			}
			if !deps.AskBroker.Offer(qid, askuser.SourceAcp, id, "", form.Questions, func(res askuser.Result) {
				reply(askuser.ElicitationResult(form, res), false)
			}) {
				reply(askuser.ElicitationResult(askuser.ElicitationForm{}, askuser.Result{Action: askuser.ActionCancel}), false)
			}
		}
		cfg.OnQuestionsCleared = func() {
			deps.AskBroker.CancelConversation(id)
		}
	}
	return cfg, nil
}

func dshConfigFor(s *convstore.Store, p *projects.Store, base dshrt.Config, pref mainchat.RuntimeConfig, id string, deps Deps, cache *managedLaunchCache) (dshrt.Config, error) {
	cwd, err := projectCwd(s, p, id)
	if err != nil {
		return dshrt.Config{}, err
	}
	return dshConfigAt(cwd, base, pref, id, deps, cache)
}

func dshConfigAt(cwd string, base dshrt.Config, pref mainchat.RuntimeConfig, id string, deps Deps, cache *managedLaunchCache) (dshrt.Config, error) {
	res, err := applyManagedSource(base.BackendID, id, base.ConfigDir, pref, deps, cache)
	if err != nil {
		return dshrt.Config{}, err
	}
	cfg := base
	cfg.Cwd = cwd
	cfg.ConfigDir = res.ConfigDir
	cfg.Source = res.Source
	cfg.AccountID = res.AccountID
	cfg.Model = res.Model
	if pref.Effort != "" {
		cfg.Effort = pref.Effort
	}
	if pref.PermissionMode != "" {
		cfg.PermissionMode = pref.PermissionMode
	}
	cfg.ExtraEnv = res.ExtraEnv
	cfg.StripEnv = res.StripEnv
	cfg.ExtraArgs = res.ExtraArgs
	cfg.ModelInConfig = res.ModelInConfig
	cfg.LaunchSig = res.LaunchSig
	cfg.OnRelease = res.OnRelease
	cfg.ImageStore = imageStoreFor(deps.ImageStore, cfg.Cwd)
	return cfg, nil
}

func scanAccountOptions(defaultDir string) []mainchat.RuntimeAccountOption {
	out := []mainchat.RuntimeAccountOption{{ID: "default", Label: "default"}}
	if defaultDir == "" {
		return out
	}
	entries, err := os.ReadDir(filepath.Join(filepath.Dir(defaultDir), "profiles"))
	if err != nil {
		return out
	}
	for _, entry := range entries {
		if entry.IsDir() && !strings.HasPrefix(entry.Name(), ".") {
			out = append(out, mainchat.RuntimeAccountOption{ID: entry.Name(), Label: entry.Name()})
		}
	}
	return out
}

func applyContextBridges(backend string, bridges *cr.CapabilityBridges, deps Deps) *cr.CapabilityBridges {
	if bridges == nil || deps.ContextMcp == nil || builtin.InteractiveOnly(backend) || builtin.Transport(backend) == "exec" {
		return bridges
	}
	memOn, kbOn := false, false
	if deps.ContextBridgeStatus != nil {
		memOn, kbOn = deps.ContextBridgeStatus()
	}
	b := *bridges
	b.MCP = cr.BridgeState{
		Status: "bridged",
		Detail: "Nomi context MCP bridge (nomi-context) attached; user MCP settings remain isolated",
	}
	if memOn {
		b.Memory = cr.BridgeState{
			Status: "bridged",
			Detail: "Nomi long-term memory is bridged via nomi-context MCP (memory_search / memory_remember)",
		}
	}
	if kbOn {
		b.Knowledge = cr.BridgeState{
			Status: "bridged",
			Detail: "Nomi local knowledge base is bridged via nomi-context MCP (kb_search)",
		}
	}
	applyExtraBridges(&b, deps)
	return &b
}

func baseBridgesFor(backend string) *cr.CapabilityBridges {
	switch builtin.Transport(backend) {
	case "stream-json":
		return &cr.CapabilityBridges{
			Computer:    cr.BridgeState{Status: "unsupported", Detail: "Official Claude profile runs native tools via selected permission policy; Nomi computer-use tools disabled"},
			MCP:         cr.BridgeState{Status: "unsupported", Detail: "Strict empty MCP config; Nomi MCP servers not attached"},
			Persona:     cr.BridgeState{Status: "degraded", Detail: "Runs official CLI without injecting Nomi persona prompts"},
			Memory:      cr.BridgeState{Status: "degraded", Detail: "Conversation history is synced via delta/full handoff only; Nomi memory store is not shared"},
			Knowledge:   cr.BridgeState{Status: "unsupported", Detail: "Nomi knowledge base is not mounted into Claude Code"},
			Skills:      cr.BridgeState{Status: "degraded", Detail: "Host customization discovery (--setting-sources \"\") is disabled; Nomi skills are not bridged"},
			Attachments: cr.BridgeState{Status: "unsupported", Detail: "Image attachments cannot be bridged in official Claude profile"},
		}
	case "app-server":
		return &cr.CapabilityBridges{
			Computer:    cr.BridgeState{Status: "unsupported", Detail: "Official Codex app-server runs native tools via selected permission policy; Nomi computer-use tools disabled"},
			MCP:         cr.BridgeState{Status: "unsupported", Detail: "MCP tools and elicitations fail closed in official Codex profile"},
			Persona:     cr.BridgeState{Status: "degraded", Detail: "Official Codex profile does not inject Nomi persona prompts"},
			Memory:      cr.BridgeState{Status: "degraded", Detail: "Conversation history is synced via delta/full handoff only; Nomi memory store is not shared"},
			Knowledge:   cr.BridgeState{Status: "unsupported", Detail: "Nomi knowledge base is not mounted into Codex"},
			Skills:      cr.BridgeState{Status: "unsupported", Detail: "Nomi skills are not bridged into Codex app-server"},
			Attachments: cr.BridgeState{Status: "bridged", Detail: "Current-turn image attachments supported via Codex app-server localImage input"},
		}
	case "acp":
		name := builtin.FullName(backend)
		memoryDetail := "Conversation history is synced via delta/full handoff only; Nomi memory store is not shared"
		if builtin.InteractiveOnly(backend) {
			memoryDetail = name + " owns its own native conversation history; cross-model context replay is disabled"
		}
		attachState := cr.BridgeState{Status: "unsupported", Detail: "Image attachments cannot be bridged in managed " + name + " profile"}
		if cli.ImageSupportFor(backend) != "none" {
			attachState = cr.BridgeState{Status: "bridged", Detail: "Current-turn image attachments supported via ACP content blocks"}
		}
		return &cr.CapabilityBridges{
			Computer:    cr.BridgeState{Status: "unsupported", Detail: name + " ACP runs without Nomi computer-use tools"},
			MCP:         cr.BridgeState{Status: "unsupported", Detail: "Strict empty MCP list; Nomi MCP servers not attached"},
			Persona:     cr.BridgeState{Status: "degraded", Detail: "Official " + name + " profile does not inject Nomi persona prompts"},
			Memory:      cr.BridgeState{Status: "degraded", Detail: memoryDetail},
			Knowledge:   cr.BridgeState{Status: "unsupported", Detail: "Nomi knowledge base is not mounted into " + name},
			Skills:      cr.BridgeState{Status: "degraded", Detail: "Nomi skills are not bridged into " + name + " ACP"},
			Attachments: attachState,
		}
	default:
		return nil
	}
}

func liveBridgesFor(backend string, deps Deps) *cr.CapabilityBridges {
	base := baseBridgesFor(backend)
	if base == nil {
		return nil
	}
	return applyContextBridges(backend, base, deps)
}

func ConversationProjectID(s *convstore.Store, id string) string {
	if s == nil || id == "" {
		return ""
	}
	raw, ok, err := s.ConversationMeta(id)
	if err != nil || !ok {
		return ""
	}
	var meta struct {
		ProjectID string `json:"projectId"`
	}
	if json.Unmarshal(raw, &meta) == nil {
		return meta.ProjectID
	}
	return ""
}

func ConversationNomiOverrides(s *convstore.Store, id string) (effort string, longModel string, longOn *bool) {
	effort, longModel, longOn, _ = ConversationNomiOverridesWithWindow(s, id)
	return effort, longModel, longOn
}

func ConversationNomiOverridesWithWindow(s *convstore.Store, id string) (effort string, longModel string, longOn *bool, longTokens *float64) {
	if s == nil || id == "" {
		return "", "", nil, nil
	}
	raw, ok, err := s.ConversationMeta(id)
	if err != nil || !ok {
		return "", "", nil, nil
	}
	var meta struct {
		ReasoningEffort string `json:"reasoningEffort"`
		LongContext     *struct {
			Model  string   `json:"model"`
			On     bool     `json:"on"`
			Tokens *float64 `json:"tokens"`
		} `json:"longContext"`
	}
	if json.Unmarshal(raw, &meta) == nil {
		if meta.LongContext != nil && meta.LongContext.Model != "" {
			on := meta.LongContext.On
			var tok *float64
			if meta.LongContext.Tokens != nil && *meta.LongContext.Tokens > 0 {
				v := *meta.LongContext.Tokens
				tok = &v
			}
			return meta.ReasoningEffort, meta.LongContext.Model, &on, tok
		}
		return meta.ReasoningEffort, "", nil, nil
	}
	return "", "", nil, nil
}
