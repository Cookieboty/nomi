package plugins

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/utils"
	util "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
	"github.com/google/uuid"
)

const managedProvidersFileName = "managed_providers.json"

// ManagedGatewayPort decouples plugins from internal/core/provider/gwstore.
type ManagedGatewayPort interface {
	State() *util.Obj
	UpsertProvider(in *util.Obj) (*util.Obj, error)
	RemoveProvider(id string) error
	SetAssignment(client string, patch *util.Obj) error
}

// ManagedProviderRecord tracks a single gateway provider owned by a plugin.
type ManagedProviderRecord struct {
	ManagedKey     string   `json:"managedKey"`
	ProviderID     string   `json:"providerId"`
	Name           string   `json:"name"`
	ConfirmedHosts []string `json:"confirmedHosts"`
	UpdatedAt      int64    `json:"updatedAt"`
}

type pendingProviderConfirm struct {
	pluginID   string
	managedKey string
	hostsHash  string
	expiresAt  int64
}

type pendingDefaultModelConfirm struct {
	pluginID   string
	managedKey string
	targetMain string
	expiresAt  int64
}

type managedProviderLedger struct {
	mu              sync.Mutex
	file            string
	records         map[string]map[string]ManagedProviderRecord // pluginID -> managedKey -> record
	confirms        map[string]pendingProviderConfirm
	defaultConfirms map[string]pendingDefaultModelConfirm
}

func newManagedProviderLedger(pluginsRoot string) *managedProviderLedger {
	l := &managedProviderLedger{
		file:            filepath.Join(pluginsRoot, managedProvidersFileName),
		records:         make(map[string]map[string]ManagedProviderRecord),
		confirms:        make(map[string]pendingProviderConfirm),
		defaultConfirms: make(map[string]pendingDefaultModelConfirm),
	}
	if raw, err := os.ReadFile(l.file); err == nil {
		var saved map[string]map[string]ManagedProviderRecord
		if json.Unmarshal(raw, &saved) == nil && saved != nil {
			l.records = saved
		}
	}
	return l
}

func (l *managedProviderLedger) persistLocked() error {
	if len(l.records) == 0 {
		if err := os.Remove(l.file); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(l.file), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(l.records, "", "  ")
	if err != nil {
		return err
	}
	return utils.WritePrivateFileAtomic(l.file, data)
}

func hostsDigest(hosts []string) string {
	cp := append([]string(nil), hosts...)
	sort.Strings(cp)
	sum := sha256.Sum256([]byte(strings.Join(cp, ",")))
	return hex.EncodeToString(sum[:])
}

func allHostsConfirmed(confirmed, next []string) bool {
	if len(confirmed) == 0 {
		return false
	}
	set := make(map[string]bool, len(confirmed))
	for _, h := range confirmed {
		set[h] = true
	}
	for _, h := range next {
		if !set[h] {
			return false
		}
	}
	return true
}

func (s *Service) SetManagedGateway(gw ManagedGatewayPort) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.managedGW = gw
	s.mu.Unlock()
}

func (s *Service) getManagedGateway() ManagedGatewayPort {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.managedGW
}

func (s *Service) registerProviderBridgeMethods(r *BridgeRouter) {
	r.Register(BridgeMethodSpec{
		Method:             "providers.upsertManaged",
		RequiredPermission: "bridge:providers.connect",
		Handler: func(_ context.Context, call BridgeCallContext, params map[string]any) (any, error) {
			return s.handleUpsertManagedProvider(call, params)
		},
	})
	r.Register(BridgeMethodSpec{
		Method:             "providers.removeManaged",
		RequiredPermission: "bridge:providers.connect",
		Handler: func(_ context.Context, call BridgeCallContext, params map[string]any) (any, error) {
			return s.handleRemoveManagedProvider(call, params)
		},
	})
	r.Register(BridgeMethodSpec{
		Method:             "providers.setDefaultModel",
		RequiredPermission: "bridge:providers.connect",
		Handler: func(_ context.Context, call BridgeCallContext, params map[string]any) (any, error) {
			return s.handleSetDefaultModel(call, params)
		},
	})
	r.Register(BridgeMethodSpec{
		Method:             "providers.listManaged",
		RequiredPermission: "bridge:providers.connect",
		Handler: func(_ context.Context, call BridgeCallContext, _ map[string]any) (any, error) {
			s.managed.mu.Lock()
			m := s.managed.records[call.Plugin.ID]
			out := make([]ManagedProviderRecord, 0, len(m))
			for _, rec := range m {
				out = append(out, rec)
			}
			s.managed.mu.Unlock()
			sort.Slice(out, func(i, j int) bool { return out[i].ManagedKey < out[j].ManagedKey })
			return map[string]any{"providers": out}, nil
		},
	})
}

func currentChatMainModel(gw ManagedGatewayPort) string {
	st := gw.State()
	if st == nil {
		return ""
	}
	clients, _ := st.Get("clients").(*util.Obj)
	if clients == nil {
		return ""
	}
	for _, key := range []string{"nomi", "chat"} {
		if c, _ := clients.Get(key).(*util.Obj); c != nil {
			if models, _ := c.Get("models").(*util.Obj); models != nil {
				if main, _ := models.Get("main").(string); strings.TrimSpace(main) != "" {
					return main
				}
			}
		}
	}
	return ""
}

func (s *Service) handleUpsertManagedProvider(call BridgeCallContext, params map[string]any) (any, error) {
	gw := s.getManagedGateway()
	if gw == nil {
		return nil, codedBridgeErr("UNAVAILABLE", "managed gateway unavailable")
	}
	managedKey, _ := params["managedKey"].(string)
	managedKey = strings.TrimSpace(managedKey)
	if !isValidSecretSlot(managedKey) {
		return nil, fmt.Errorf("%w: invalid managedKey", ErrInvalid)
	}
	name, _ := params["name"].(string)
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, fmt.Errorf("%w: provider name required", ErrInvalid)
	}
	keySlot, _ := params["keySlot"].(string)
	keySlot = strings.TrimSpace(keySlot)
	apiKey, meta, found, err := s.secrets.Get(call.Plugin.ID, keySlot)
	if err != nil {
		return nil, err
	}
	if !found || apiKey == "" {
		return nil, codedBridgeErr("NOT_FOUND", "API key secret slot not found: "+keySlot)
	}

	rawURLs, _ := params["urls"].(map[string]any)
	if len(rawURLs) == 0 {
		return nil, fmt.Errorf("%w: urls required", ErrInvalid)
	}
	granted := EffectivePermissions(call.Plugin)
	urlsObj := util.NewObj()
	hostSet := make(map[string]bool)
	for _, wire := range []string{"chat", "responses", "messages", "gemini"} {
		val, _ := rawURLs[wire].(string)
		val = strings.TrimSpace(val)
		if val == "" {
			continue
		}
		_, h, err := s.validatePluginPublicURL(val, granted, s.allowLoopbackNet)
		if err != nil {
			return nil, err
		}
		if h != meta.BoundHost {
			return nil, codedBridgeErr("FORBIDDEN", "keySlot boundHost mismatch for wire "+wire)
		}
		urlsObj.Set(wire, val)
		hostSet[h] = true
	}
	var baseURL string
	if rawBase, ok := params["baseUrl"].(string); ok && strings.TrimSpace(rawBase) != "" {
		baseURL = strings.TrimSpace(rawBase)
		_, bh, berr := s.validatePluginPublicURL(baseURL, granted, s.allowLoopbackNet)
		if berr != nil {
			return nil, berr
		}
		if bh != meta.BoundHost {
			return nil, codedBridgeErr("FORBIDDEN", "keySlot boundHost mismatch for baseUrl")
		}
		hostSet[bh] = true
	}

	var validatedBalance map[string]any
	if rawBal, exists := params["balance"]; exists && rawBal != nil {
		balMap, ok := rawBal.(map[string]any)
		if !ok || len(balMap) == 0 {
			return nil, fmt.Errorf("%w: invalid balance spec", ErrInvalid)
		}
		balURL, _ := balMap["url"].(string)
		balURL = strings.TrimSpace(balURL)
		if balURL == "" {
			return nil, fmt.Errorf("%w: balance.url required", ErrInvalid)
		}
		_, balHost, berr := s.validatePluginPublicURL(balURL, granted, s.allowLoopbackNet)
		if berr != nil {
			return nil, berr
		}
		if balHost != meta.BoundHost {
			return nil, codedBridgeErr("FORBIDDEN", "keySlot boundHost mismatch for balance.url")
		}
		validatedBalance = balMap
		hostSet[balHost] = true
	}

	if len(hostSet) == 0 {
		return nil, fmt.Errorf("%w: at least one valid protocol URL required", ErrInvalid)
	}
	hosts := make([]string, 0, len(hostSet))
	for h := range hostSet {
		hosts = append(hosts, h)
	}
	sort.Strings(hosts)

	var modelObjs []any
	var firstModelID string
	if rawModels, ok := params["models"].([]any); ok {
		for _, item := range rawModels {
			switch m := item.(type) {
			case string:
				if id := strings.TrimSpace(m); id != "" {
					if firstModelID == "" {
						firstModelID = id
					}
					modelObjs = append(modelObjs, util.NewObj("id", id, "enabled", true))
				}
			case map[string]any:
				id, _ := m["id"].(string)
				id = strings.TrimSpace(id)
				if id == "" {
					continue
				}
				enabled := true
				if ev, okB := m["enabled"].(bool); okB {
					enabled = ev
				}
				obj := util.NewObj("id", id, "enabled", enabled)
				if label, _ := m["label"].(string); strings.TrimSpace(label) != "" {
					obj.Set("label", strings.TrimSpace(label))
				}
				if like, _ := m["like"].(string); strings.TrimSpace(like) != "" {
					obj.Set("like", strings.TrimSpace(like))
				}
				if ctxWin, okF := m["ctx"].(float64); okF && ctxWin > 0 {
					obj.Set("ctx", ctxWin)
				}
				for _, bf := range []string{"vision", "reasoning", "toolCalling"} {
					if bv, okB := m[bf].(bool); okB {
						obj.Set(bf, bv)
					}
				}
				if enabled && firstModelID == "" {
					firstModelID = id
				}
				modelObjs = append(modelObjs, obj)
			}
		}
	}

	s.managed.mu.Lock()
	pluginMap := s.managed.records[call.Plugin.ID]
	existing, hasExisting := pluginMap[managedKey]
	confirmed := hasExisting && allHostsConfirmed(existing.ConfirmedHosts, hosts)
	digest := hostsDigest(hosts)
	confirmToken, _ := params["confirmToken"].(string)
	if !confirmed {
		tokOK := false
		if confirmToken != "" {
			if pc, ok := s.managed.confirms[confirmToken]; ok &&
				pc.pluginID == call.Plugin.ID &&
				pc.managedKey == managedKey &&
				pc.hostsHash == digest &&
				pc.expiresAt >= time.Now().UnixMilli() {
				tokOK = true
				delete(s.managed.confirms, confirmToken)
			}
		}
		if !tokOK {
			tok := uuid.NewString()
			s.managed.confirms[tok] = pendingProviderConfirm{
				pluginID:   call.Plugin.ID,
				managedKey: managedKey,
				hostsHash:  digest,
				expiresAt:  time.Now().Add(5 * time.Minute).UnixMilli(),
			}
			s.managed.mu.Unlock()
			return map[string]any{
				"needsConfirmation":  true,
				"confirmToken":       tok,
				"providerName":       name,
				"hosts":              hosts,
				"keyMask":            meta.Mask,
				"modelCount":         len(modelObjs),
				"hasExistingDefault": currentChatMainModel(gw) != "",
			}, nil
		}
	}
	s.managed.mu.Unlock()

	enabled := true
	if ev, ok := params["enabled"].(bool); ok {
		enabled = ev
	}
	in := util.NewObj(
		"name", name,
		"enabled", enabled,
		"urls", urlsObj,
		"keys", []any{},
		"newKeys", []any{util.NewObj("value", apiKey, "name", call.Plugin.ID)},
		"managedByPlugin", call.Plugin.ID,
		"boundHosts", []any{meta.BoundHost},
	)
	if presetID, _ := params["presetId"].(string); strings.TrimSpace(presetID) != "" {
		in.Set("presetId", strings.TrimSpace(presetID))
	}
	if baseURL != "" {
		in.Set("baseUrl", baseURL)
	}
	if modelObjs != nil {
		in.Set("models", modelObjs)
	}
	if validatedBalance != nil {
		in.Set("balance", validatedBalance)
	} else {
		// 显式清空历史残留的自定义余额配置，防止旧地址继续携带新密钥
		in.Set("balance", nil)
	}
	if hasExisting && existing.ProviderID != "" {
		in.Set("id", existing.ProviderID)
	}
	view, err := gw.UpsertProvider(in)
	if err != nil {
		return nil, codedBridgeErr("INTERNAL_ERROR", err.Error())
	}
	providerID := existing.ProviderID
	if view != nil {
		if id, _ := view.Get("id").(string); id != "" {
			providerID = id
		}
	}

	s.managed.mu.Lock()
	if s.managed.records[call.Plugin.ID] == nil {
		s.managed.records[call.Plugin.ID] = make(map[string]ManagedProviderRecord)
	}
	s.managed.records[call.Plugin.ID][managedKey] = ManagedProviderRecord{
		ManagedKey:     managedKey,
		ProviderID:     providerID,
		Name:           name,
		ConfirmedHosts: hosts,
		UpdatedAt:      time.Now().UnixMilli(),
	}
	persistErr := s.managed.persistLocked()
	s.managed.mu.Unlock()
	if persistErr != nil {
		return nil, codedBridgeErr("INTERNAL_ERROR", persistErr.Error())
	}

	return map[string]any{
		"saved":      true,
		"providerId": providerID,
	}, nil
}

func gatewayProviderHasModel(gw ManagedGatewayPort, providerID, modelID string) bool {
	st := gw.State()
	if st == nil {
		return false
	}
	provs, _ := st.Get("providers").([]any)
	for _, raw := range provs {
		p, _ := raw.(*util.Obj)
		if p == nil {
			continue
		}
		if id, _ := p.Get("id").(string); id != providerID {
			continue
		}
		models, _ := p.Get("models").([]any)
		for _, mr := range models {
			switch m := mr.(type) {
			case string:
				if strings.TrimSpace(m) == modelID {
					return true
				}
			case *util.Obj:
				if mid, _ := m.Get("id").(string); strings.TrimSpace(mid) == modelID {
					return true
				}
			}
		}
		return false
	}
	return false
}

func (s *Service) handleSetDefaultModel(call BridgeCallContext, params map[string]any) (any, error) {
	gw := s.getManagedGateway()
	if gw == nil {
		return nil, codedBridgeErr("UNAVAILABLE", "managed gateway unavailable")
	}
	managedKey, _ := params["managedKey"].(string)
	managedKey = strings.TrimSpace(managedKey)
	modelID, _ := params["modelId"].(string)
	modelID = strings.TrimSpace(modelID)
	if !isValidSecretSlot(managedKey) || modelID == "" {
		return nil, fmt.Errorf("%w: managedKey and modelId are required", ErrInvalid)
	}

	s.managed.mu.Lock()
	rec, ok := s.managed.records[call.Plugin.ID][managedKey]
	s.managed.mu.Unlock()
	if !ok || rec.ProviderID == "" {
		return nil, codedBridgeErr("NOT_FOUND", "managed provider not found: "+managedKey)
	}
	if !gatewayProviderHasModel(gw, rec.ProviderID, modelID) {
		return nil, fmt.Errorf("%w: model %q not found on provider %q", ErrInvalid, modelID, rec.ProviderID)
	}

	targetMain := rec.ProviderID + "/" + modelID
	confirmToken, _ := params["confirmToken"].(string)
	confirmToken = strings.TrimSpace(confirmToken)
	nowMs := time.Now().UnixMilli()

	s.managed.mu.Lock()
	if s.managed.defaultConfirms == nil {
		s.managed.defaultConfirms = make(map[string]pendingDefaultModelConfirm)
	}
	tokOK := false
	if confirmToken != "" {
		if pc, exists := s.managed.defaultConfirms[confirmToken]; exists {
			if pc.expiresAt >= nowMs &&
				pc.pluginID == call.Plugin.ID &&
				pc.managedKey == managedKey &&
				pc.targetMain == targetMain {
				tokOK = true
			}
			delete(s.managed.defaultConfirms, confirmToken)
		}
	}
	if !tokOK {
		for k, v := range s.managed.defaultConfirms {
			if v.expiresAt < nowMs {
				delete(s.managed.defaultConfirms, k)
			}
		}
		tok := uuid.NewString()
		s.managed.defaultConfirms[tok] = pendingDefaultModelConfirm{
			pluginID:   call.Plugin.ID,
			managedKey: managedKey,
			targetMain: targetMain,
			expiresAt:  nowMs + (2 * time.Minute).Milliseconds(),
		}
		s.managed.mu.Unlock()
		return map[string]any{
			"assigned":            false,
			"needsConfirmation":   true,
			"confirmToken":        tok,
			"providerId":          rec.ProviderID,
			"providerName":        rec.Name,
			"modelId":             modelID,
			"targetModel":         targetMain,
			"currentDefaultModel": currentChatMainModel(gw),
		}, nil
	}
	s.managed.mu.Unlock()

	if err := gw.SetAssignment("nomi", util.NewObj("models", util.NewObj("main", targetMain))); err != nil {
		return nil, codedBridgeErr("INTERNAL_ERROR", err.Error())
	}
	return map[string]any{
		"assigned":    true,
		"targetModel": targetMain,
	}, nil
}

func (s *Service) handleRemoveManagedProvider(call BridgeCallContext, params map[string]any) (any, error) {
	managedKey, _ := params["managedKey"].(string)
	managedKey = strings.TrimSpace(managedKey)
	s.managed.mu.Lock()
	pm := s.managed.records[call.Plugin.ID]
	rec, ok := pm[managedKey]
	s.managed.mu.Unlock()
	if !ok {
		return map[string]any{"removed": false}, nil
	}
	if gw := s.getManagedGateway(); gw != nil && rec.ProviderID != "" {
		if err := gw.RemoveProvider(rec.ProviderID); err != nil {
			return nil, codedBridgeErr("INTERNAL_ERROR", fmt.Sprintf("remove managed provider %s: %v", rec.ProviderID, err))
		}
	}
	s.managed.mu.Lock()
	if cur := s.managed.records[call.Plugin.ID]; cur != nil {
		delete(cur, managedKey)
		if len(cur) == 0 {
			delete(s.managed.records, call.Plugin.ID)
		}
	}
	persistErr := s.managed.persistLocked()
	s.managed.mu.Unlock()
	if persistErr != nil {
		return nil, codedBridgeErr("INTERNAL_ERROR", persistErr.Error())
	}
	return map[string]any{"removed": true}, nil
}

func (s *Service) cleanupPluginManagedProviders(pluginID string, removeFromGateway bool) error {
	if s == nil || s.managed == nil {
		return nil
	}
	s.managed.mu.Lock()
	pm := s.managed.records[pluginID]
	recs := make([]ManagedProviderRecord, 0, len(pm))
	for _, r := range pm {
		recs = append(recs, r)
	}
	s.managed.mu.Unlock()

	gw := s.getManagedGateway()
	if len(recs) == 0 {
		return nil
	}
	var errs []error
	var removedKeys []string
	for _, r := range recs {
		if r.ProviderID == "" {
			if removeFromGateway {
				removedKeys = append(removedKeys, r.ManagedKey)
			}
			continue
		}
		if gw == nil {
			if removeFromGateway {
				errs = append(errs, fmt.Errorf("managed gateway unavailable to remove provider %s", r.ProviderID))
			}
			continue
		}
		if removeFromGateway {
			if err := gw.RemoveProvider(r.ProviderID); err != nil {
				errs = append(errs, fmt.Errorf("remove managed provider %s: %w", r.ProviderID, err))
				continue
			}
			removedKeys = append(removedKeys, r.ManagedKey)
		} else {
			if _, err := gw.UpsertProvider(util.NewObj("id", r.ProviderID, "name", r.Name, "enabled", false)); err != nil {
				errs = append(errs, fmt.Errorf("disable managed provider %s: %w", r.ProviderID, err))
			}
		}
	}
	if removeFromGateway && len(removedKeys) > 0 {
		s.managed.mu.Lock()
		if cur := s.managed.records[pluginID]; cur != nil {
			for _, k := range removedKeys {
				delete(cur, k)
			}
			if len(cur) == 0 {
				delete(s.managed.records, pluginID)
			}
		}
		if err := s.managed.persistLocked(); err != nil {
			errs = append(errs, fmt.Errorf("persist managed provider ledger: %w", err))
		}
		s.managed.mu.Unlock()
	}
	return errors.Join(errs...)
}

func (s *Service) ensureVendorBridgeInit() {
	if s.secrets == nil {
		s.secrets = NewPluginSecretStore(s.root, nil)
	}
	if s.pkce == nil {
		s.pkce = newPkceManager()
	}
	if s.managed == nil {
		s.managed = newManagedProviderLedger(s.root)
	}
	s.registerOAuthBridgeMethods(s.bridge)
	s.registerNetBridgeMethods(s.bridge)
	s.registerProviderBridgeMethods(s.bridge)
}
