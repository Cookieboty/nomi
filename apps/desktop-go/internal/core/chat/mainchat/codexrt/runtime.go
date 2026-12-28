package codexrt

import (
	"context"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/codex"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/clisdk"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/clisdk/drivers"
	cr "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/conversationruntime"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

// Mutable adapter state is accessed under r.mu / w.mu. Product callbacks
// execute on the ordered consumer, NEVER under that lock or a factory lock.
type Runtime struct {
	mu       sync.Mutex
	config   Config
	identity cr.NativeIdentity
	env      cr.CompatibilityKey
	worker   *worker
	token    cr.AttemptToken
	closed   bool
	titleMu  sync.Mutex
	onTitle  func(string)
}
type turn struct {
	finished               chan struct{}
	request                cr.RuntimeRequest
	events                 chan cr.Event
	echoed, acked, success bool
	started, terminal      bool
	reconnecting           bool
	text                   string
	approvals              map[string]*util.Obj
	unsupported            bool
	startedAt              time.Time
	streamMu               sync.Mutex
	pendingText            strings.Builder
	pendingThinking        strings.Builder
	pendingThinkTrace      *cr.TraceEntry
	thinkingActive         bool
	streamDirty            bool
	streamWake             chan struct{}
	thinkSeq               int
	thinkID                string
	thinkBuf               strings.Builder
	thinkLen               int
	thinkStart             int64
	thinkTextAt            int
	model                  string
	responseModel          string
	usage                  *cr.TurnUsage
	ctxTokens              *int64
	ctxWindow              *int64
	costUsd                *float64
}

func (t *turn) releasePayloads() {
	if t == nil {
		return
	}
	t.text = ""
	t.thinkBuf.Reset()
	t.thinkLen = 0
	t.thinkID = ""
	t.approvals = nil
	t.usage = nil
	t.request.ArtifactRefs = ""
	t.request.WirePayload = nil
	t.request.Plan = cr.Plan{}
	t.request.Images = nil
	t.request.SystemExtra = ""
	t.streamMu.Lock()
	t.pendingText.Reset()
	t.pendingThinking.Reset()
	t.pendingThinkTrace = nil
	t.streamMu.Unlock()
}

func cloneTraceEntry(tr *cr.TraceEntry) *cr.TraceEntry {
	if tr == nil {
		return nil
	}
	cp := *tr
	if tr.TextAt != nil {
		v := *tr.TextAt
		cp.TextAt = &v
	}
	return &cp
}

func (t *turn) pushStream(textDelta, thinkingDelta string, thinking bool, thinkTrace ...*cr.TraceEntry) {
	if t == nil {
		return
	}
	t.streamMu.Lock()
	if textDelta != "" {
		t.pendingText.WriteString(textDelta)
	}
	if thinkingDelta != "" {
		t.pendingThinking.WriteString(thinkingDelta)
	}
	if len(thinkTrace) > 0 && thinkTrace[0] != nil {
		t.pendingThinkTrace = cloneTraceEntry(thinkTrace[0])
	}
	t.thinkingActive = thinking
	t.streamDirty = true
	t.streamMu.Unlock()
	select {
	case t.streamWake <- struct{}{}:
	default:
	}
}

func (t *turn) clearThinking(finalTrace ...*cr.TraceEntry) {
	if t == nil {
		return
	}
	t.streamMu.Lock()
	wake := false
	if len(finalTrace) > 0 && finalTrace[0] != nil {
		t.pendingThinkTrace = cloneTraceEntry(finalTrace[0])
		t.streamDirty = true
		wake = true
	} else if t.pendingThinkTrace != nil {
		t.pendingThinkTrace = nil
	}
	if t.thinkingActive {
		t.thinkingActive = false
		t.streamDirty = true
		wake = true
	}
	t.streamMu.Unlock()
	if wake {
		select {
		case t.streamWake <- struct{}{}:
		default:
		}
	}
}

func (t *turn) drainStream() (text, thinking string, thinkingActive bool, thinkTrace *cr.TraceEntry, ok bool) {
	if t == nil {
		return "", "", false, nil, false
	}
	t.streamMu.Lock()
	if !t.streamDirty {
		t.streamMu.Unlock()
		return "", "", false, nil, false
	}
	text = t.pendingText.String()
	thinking = t.pendingThinking.String()
	thinkTrace = cloneTraceEntry(t.pendingThinkTrace)
	t.pendingText.Reset()
	t.pendingThinking.Reset()
	t.pendingThinkTrace = nil
	thinkingActive = t.thinkingActive
	t.streamDirty = false
	t.streamMu.Unlock()
	return text, thinking, thinkingActive, thinkTrace, true
}

func (r *Runtime) SetTitleHandler(fn func(string)) {
	r.titleMu.Lock()
	r.onTitle = fn
	r.titleMu.Unlock()
}

func (r *Runtime) emitTitle(raw string) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return
	}
	r.titleMu.Lock()
	fn := r.onTitle
	r.titleMu.Unlock()
	if fn != nil {
		go fn(trimmed)
	}
}

// NativeSessionMeta reports the active Codex thread id and isolated CODEX_HOME
// config directory outside runtime/worker locks.
func (r *Runtime) NativeSessionMeta() (sessionID, configDir string) {
	r.mu.Lock()
	w := r.worker
	configDir = r.config.ConfigDir
	r.mu.Unlock()
	if w != nil {
		w.mu.Lock()
		sessionID = w.sid
		w.mu.Unlock()
	}
	return sessionID, configDir
}

func (r *Runtime) target() cr.Target {
	return cr.Target{Runtime: r, Identity: r.identity, Env: r.env, Effort: r.config.Effort}
}

func (r *Runtime) Capabilities() cr.Capabilities {
	return cr.Capabilities{
		Resume:      true,
		Cancel:      true,
		Approval:    true,
		Attachments: true,
		// The app-server turn/steer RPC injects into the running turn at the
		// next safe point; no tool start is required for delivery.
		Steer:           true,
		PermissionModes: PermissionModes(),
		Budget:          cr.DefaultHandoffBudget,
		RequestBudget:   cr.DefaultStreamRequestBudget,
		Degraded: []string{
			"Experimental official Codex profile: executable present; version and login not probed",
			"Warm-process resume only; cold thread/resume is proven solely by an exact same-ID result or the official JSON-RPC message \"thread not found\"",
			"Official app-server enforces the selected permission policy (default auto via auto_review; read-only plan fails closed on edits/commands); interactive approvals route via Nomi",
			"No Nomi computer/MCP/persona/memory/knowledge/skills bridge; no silent fallback to codex exec",
			"Assistant text is buffered until a successful native turn result; no reasoning or native tool state is transferred",
		},
		Bridges: &cr.CapabilityBridges{
			Computer:    cr.BridgeState{Status: "unsupported", Detail: "Official Codex app-server runs native tools via selected permission policy; Nomi computer-use tools disabled"},
			MCP:         cr.BridgeState{Status: "unsupported", Detail: "MCP tools and elicitations fail closed in official Codex profile"},
			Persona:     cr.BridgeState{Status: "degraded", Detail: "Official Codex profile does not inject Nomi persona prompts"},
			Memory:      cr.BridgeState{Status: "degraded", Detail: "Conversation history is synced via delta/full handoff only; Nomi memory store is not shared"},
			Knowledge:   cr.BridgeState{Status: "unsupported", Detail: "Nomi knowledge base is not mounted into Codex"},
			Skills:      cr.BridgeState{Status: "unsupported", Detail: "Nomi skills are not bridged into Codex app-server"},
			Attachments: cr.BridgeState{Status: "bridged", Detail: "Current-turn image attachments supported via Codex app-server localImage input"},
		},
	}
}

// Recover prepares native transport without sending user input. The previous
// attempt is never replayed implicitly.
func (r *Runtime) Recover(ctx context.Context, q cr.RecoveryRequest) cr.RecoveryResult {
	r.mu.Lock()
	r.token = q.Token
	w := r.worker
	closed := r.closed
	r.mu.Unlock()
	if closed || ctx.Err() != nil {
		return cr.RecoveryResult{Kind: cr.RecoveryError, Detail: "Codex owner closed before preparation"}
	}
	var warm bool
	var warmSID string
	if w != nil {
		w.mu.Lock()
		completed := w.completed
		failure := w.failure
		drv := w.driver
		sid := w.sid
		w.mu.Unlock()
		warm = completed && failure == "" && drv != nil && !drv.Closed() && q.Previous.ID != "" && sid == q.Previous.NativeSessionID
		warmSID = sid
	}
	if warm {
		return cr.RecoveryResult{Kind: cr.RecoveryResumed, NativeSessionID: warmSID, Detail: "same confirmed native process and immutable binding"}
	}
	if w != nil && !stop(ctx, w) {
		return cr.RecoveryResult{Kind: cr.RecoveryUnknown, Detail: "old native process termination unconfirmed"}
	}
	old := q.Previous.NativeSessionID
	w, sid, err, missing := r.prepare(ctx, old)
	// Once the caller withdrew the attempt (canceled while preparing), the
	// outcome proves nothing about the old session and must never resolve it.
	if ctx.Err() != nil {
		halt(w)
		return cr.RecoveryResult{Kind: cr.RecoveryUnknown, Detail: "preparation interrupted before any resume proof; no user input sent"}
	}
	if old != "" {
		switch {
		case missing:
			// Proven missing-session ONLY by the exact JSON-RPC error message
			// "thread not found". The long-lived app-server may stay alive; a
			// new thread (no user input) on this same process is allowed. The
			// old binding is preserved by the product, never overwritten here.
			var usable bool
			if w != nil {
				w.mu.Lock()
				failure := w.failure
				drv := w.driver
				w.mu.Unlock()
				usable = failure == "" && drv != nil && !drv.Closed()
			}
			if !usable {
				if w != nil && !stop(ctx, w) {
					return cr.RecoveryResult{Kind: cr.RecoveryUnknown, Detail: "missing-thread fallback process termination unconfirmed"}
				}
				return cr.RecoveryResult{Kind: cr.RecoveryUnknown, Detail: "official missing-thread process is gone; no new thread started"}
			}
			nsid, serr := r.startThread(ctx, w)
			if serr != nil || nsid == "" || nsid == old {
				// A typed official refusal is proof even when the caller already
				// withdrew; otherwise the bounded stop must be confirmed.
				stopped := false
				if explicitRefusal(serr) {
					stopped = stop(context.Background(), w)
				} else {
					stopped = stop(ctx, w)
				}
				if !stopped || ctx.Err() != nil || nsid == old || !explicitRefusal(serr) {
					// Unknown stop, interrupted preparation, an ambiguous
					// failure or a refused identity is never a safe failure.
					return cr.RecoveryResult{Kind: cr.RecoveryUnknown, Lost: true, Detail: "official missing-thread fallback could not start a new thread; no user input sent; previous native session is stale"}
				}
				// The official app-server answered thread/start with a typed
				// JSON-RPC refusal BEFORE any user frame, and the whole native
				// process group is confirmed stopped. That is a safe pre-input
				// failure; the old native session stays proven lost.
				return cr.RecoveryResult{Kind: cr.RecoveryError, Lost: true, Detail: "official thread/start explicitly refused before user input; previous native session is stale"}
			}
			return cr.RecoveryResult{Kind: cr.RecoveryFallback, NativeSessionID: nsid, Detail: "official thread/resume returned exact message \"thread not found\"; started a new thread; previous binding is preserved"}
		case err != nil:
			// Only a genuine initialize/startup failure may be RecoveryError.
			// An unproven thread/resume result (other text, empty result, wrong
			// thread id, hang, timeout) is NEVER proof that the old session is
			// gone, so it stays Unknown and the product must require an
			// explicit new native session.
			if startupFailed(err) && w != nil && stop(ctx, w) {
				return cr.RecoveryResult{Kind: cr.RecoveryError, Detail: startupFailureDetail(w, err)}
			}
			// The resumption was not proven: the existing binding stays as it
			// was (never staled by absence of proof, never rebuilt here).
			halt(w)
			return cr.RecoveryResult{Kind: cr.RecoveryUnknown, Detail: "cold native resumption not proven; NO user input sent; explicit stop/new decision required"}
		default:
			// Proven only when thread/resume returned the exact same thread id.
			return cr.RecoveryResult{Kind: cr.RecoveryResumed, NativeSessionID: sid, Detail: "official thread/resume returned the exact previous thread id"}
		}
	}
	if err != nil || sid == "" {
		if ctx.Err() == nil && err != nil && explicitRefusal(err) && w != nil && stop(context.Background(), w) {
			return cr.RecoveryResult{Kind: cr.RecoveryError, Detail: "official thread/start explicitly refused before user input"}
		}
		if w != nil && stop(ctx, w) {
			if err != nil && startupFailed(err) {
				return cr.RecoveryResult{Kind: cr.RecoveryError, Detail: startupFailureDetail(w, err)}
			}
			return cr.RecoveryResult{Kind: cr.RecoveryUnknown, Detail: "official CLI thread start failed before user input"}
		}
		return cr.RecoveryResult{Kind: cr.RecoveryUnknown, Detail: "CLI startup termination unconfirmed"}
	}
	return cr.RecoveryResult{Kind: cr.RecoveryNew, NativeSessionID: sid, Detail: "initialized official transport; native identity will be checked before delivery ACK"}
}

func (r *Runtime) Start(ctx context.Context, q cr.RuntimeRequest, accept func(cr.Event) error) cr.SubmitResult {
	t := &turn{
		request:    q,
		events:     make(chan cr.Event, 256),
		finished:   make(chan struct{}),
		approvals:  map[string]*util.Obj{},
		streamWake: make(chan struct{}, 1),
		startedAt:  time.Now(),
	}
	cliMode := toCliPermissionMode(effectivePermissionMode(r.config.PermissionMode))
	payload := q.Payload()
	if cliMode == "plan" && codex.Permissions.PlanPrefix != "" {
		payload = codex.Permissions.PlanPrefix + payload
	}
	policy := drivers.CodexTurnPolicy(cliMode, true, false, nil)
	var imgs []cli.NormalizedImage
	if len(q.Images) > 0 {
		for _, rawImg := range q.Images {
			im, ok := cli.ParseManagedDataImage(rawImg)
			if !ok {
				return cr.SubmitResult{Kind: cr.SubmitNotSent, Detail: "invalid image attachment"}
			}
			imgs = append(imgs, im)
		}
	}
	r.mu.Lock()
	closed := r.closed
	w := r.worker
	owns := r.token == q.Token
	cfgModel := r.config.Model
	r.mu.Unlock()
	if closed || ctx.Err() != nil || w == nil || !owns {
		return cr.SubmitResult{Kind: cr.SubmitNotSent, Detail: "native transport not ready; no user frame queued"}
	}
	w.mu.Lock()
	drv := w.driver
	failed := w.failure != ""
	busy := w.active != nil
	sidMatch := w.sid == q.NativeSessionID
	w.mu.Unlock()
	if failed || busy || !sidMatch || drv == nil || drv.Closed() {
		return cr.SubmitResult{Kind: cr.SubmitNotSent, Detail: "native transport not ready; no user frame queued"}
	}
	stageDir := ""
	in := clisdk.TurnInput{Text: payload, Params: policy}
	if len(imgs) > 0 {
		dir, err := os.MkdirTemp("", "nomi-codex-img-*")
		if err != nil {
			return cr.SubmitResult{Kind: cr.SubmitNotSent, Detail: "failed to stage image attachments"}
		}
		staged, err := cli.StageImages(dir, imgs)
		if err != nil {
			cli.CleanupStagedDir(dir)
			return cr.SubmitResult{Kind: cr.SubmitNotSent, Detail: "failed to stage image attachments"}
		}
		stageDir = dir
		in.Blocks = cli.CodexTurnInput(payload, staged)
	}
	cleanupStage := func() {
		if stageDir != "" {
			cli.CleanupStagedDir(stageDir)
			stageDir = ""
		}
	}
	w.mu.Lock()
	if w.failure != "" || w.active != nil || w.sid != q.NativeSessionID || w.driver == nil {
		w.mu.Unlock()
		cleanupStage()
		return cr.SubmitResult{Kind: cr.SubmitNotSent, Detail: "native transport not ready; no user frame queued"}
	}
	w.active = t
	w.last = t
	w.notify = nil
	w.completed = false
	// The turn/start request frame is about to be queued. Mark started before
	// sending so fast native responses are never ignored as pre-turn output.
	t.started = true
	drv = w.driver
	w.mu.Unlock()

	p := drv.Send(in)
	if p == nil {
		cleanupStage()
		w.mu.Lock()
		if w.active == t {
			w.active = nil
		}
		w.mu.Unlock()
		return cr.SubmitResult{Kind: cr.SubmitNotSent, Detail: "native transport not ready; no user frame queued"}
	}
	unwatch := context.AfterFunc(ctx, func() { w.kill() })
	go func() {
		defer close(t.finished)
		defer t.releasePayloads()
		defer unwatch()
		defer cleanupStage()
		for {
			select {
			case e := <-t.events:
				if err := accept(e); err != nil {
					w.fail("product rejected native event")
					return
				}
			case <-t.streamWake:
				if stText, stThink, thActive, thTrace, ok := t.drainStream(); ok {
					se := event(t, cr.EventStream)
					se.Text = stText
					se.Thinking = stThink
					se.ThinkingActive = thActive
					if accept(se) != nil {
						w.fail("product rejected native stream event")
						return
					}
					if thTrace != nil {
						te := event(t, cr.EventTrace)
						te.Trace = thTrace
						if accept(te) != nil {
							w.fail("product rejected native trace event")
							return
						}
					}
				}
			case <-p.Done():
				if stText, stThink, thActive, thTrace, ok := t.drainStream(); ok {
					se := event(t, cr.EventStream)
					se.Text = stText
					se.Thinking = stThink
					se.ThinkingActive = thActive
					if accept(se) != nil {
						w.fail("product rejected native stream event")
						return
					}
					if thTrace != nil {
						te := event(t, cr.EventTrace)
						te.Trace = thTrace
						if accept(te) != nil {
							w.fail("product rejected native trace event")
							return
						}
					}
				}
				for {
					select {
					case e := <-t.events:
						if accept(e) != nil {
							w.fail("product rejected native event")
							return
						}
					default:
						goto drained
					}
				}
			drained:
				res, err := p.Wait()
				var resText string
				if res != nil {
					resText, _ = res.Get("text").(string)
					resText = w.imageStore.NormalizeText(resText, "codex")
				}
				var text, modelName, responseModel, failure, stderr, status string
				var good, acked, unsupported bool
				var pendingApprovals int
				var usage *cr.TurnUsage
				durationMs := time.Since(t.startedAt).Milliseconds()
				w.mu.Lock()
				// ACK/delivery evidence is ONLY the validated native turn
				// result: turn/completed status=completed (the driver maps it
				// to stopReason). initialize / thread/start / thread/resume
				// and a locally echoed user item are never ACK by themselves.
				if res != nil {
					status, _ = res.Get("stopReason").(string)
				}
				unsupported = t.unsupported
				pendingApprovals = len(t.approvals)
				good = err == nil && w.failure == "" && ctx.Err() == nil && !t.unsupported && pendingApprovals == 0 && status == "completed" && w.sid == q.NativeSessionID
				text = t.text
				if text == "" && resText != "" {
					text = resText
					t.text = text
				}
				acked = t.acked
				failure = w.failure
				stderr = w.stderr
				if good {
					t.success = true
					modelName = t.model
					if modelName == "" && cfgModel != "" && cfgModel != "cli-default" {
						modelName = cfgModel
					}
					responseModel = t.responseModel
					usage = t.usage
					if usage == nil {
						var rawUsage any
						if res != nil {
							rawUsage = res.Get("usage")
						}
						usage = buildTurnUsage(rawUsage, t.ctxTokens, t.ctxWindow, t.costUsd, durationMs)
					} else {
						if usage.ContextTokens == nil && t.ctxTokens != nil {
							v := *t.ctxTokens
							usage.ContextTokens = &v
						}
						if usage.ContextWindow == nil && t.ctxWindow != nil {
							v := *t.ctxWindow
							usage.ContextWindow = &v
						}
						if usage.CostUsd == nil && t.costUsd != nil {
							v := *t.costUsd
							usage.CostUsd = &v
						}
						if usage.DurationMs == nil && durationMs > 0 {
							v := durationMs
							usage.DurationMs = &v
						}
					}
				}
				w.mu.Unlock()
				if !good && failure == "" && err == nil {
					switch {
					case ctx.Err() != nil:
						failure = ctx.Err().Error()
					case unsupported:
						failure = "unsupported native capability requested"
					case pendingApprovals > 0:
						failure = "native turn ended with unresolved approval"
					case status != "" && status != "completed":
						failure, _ = res.Get("error").(string)
						if strings.TrimSpace(failure) == "" {
							failure = "native turn ended with status: " + status
						}
						// Process-wide stderr can contain unrelated startup warnings.
						stderr = ""
					}
				}
				e := event(t, cr.EventFailed)
				e.Detail = formatFailureDetail(failure, err, stderr, "native turn failed/terminated without a validated success result; no automatic replay")
				if good {
					// A successful native turn is delivery evidence even if the
					// CLI omitted the user_message echo.
					if !acked {
						a := event(t, cr.EventDelivered)
						a.Delivery = cr.Delivery{PlanID: q.Plan.ID, NativeSessionID: q.NativeSessionID, Kind: cr.DeliveredFull}
						if accept(a) != nil {
							w.fail("product rejected delivery")
							return
						}
					}
					if text != "" {
						a := event(t, cr.EventText)
						a.Text = text
						if accept(a) != nil {
							w.fail("product rejected text")
							return
						}
					}
					// Session cancels an idle completed attempt context. Remove
					// ONLY this turn's watcher before publishing that transition;
					// factory ownership still closes the warm process on release.
					stoppedWatch := unwatch()
					var lateFailure, lateStderr string
					w.mu.Lock()
					if w.failure != "" {
						// A cancelled/closed attempt context is not idleness.
						good = false
						lateFailure = w.failure
						lateStderr = w.stderr
					} else if !stoppedWatch && ctx.Err() != nil {
						good = false
						lateFailure = ctx.Err().Error()
						lateStderr = w.stderr
					} else {
						w.completed = true
						w.active = nil
					}
					w.mu.Unlock()
					if !good {
						e.Detail = formatFailureDetail(lateFailure, err, lateStderr, e.Detail)
					} else {
						e = event(t, cr.EventCompleted)
						e.Work = cr.Activity{Known: true}
						e.Model = modelName
						e.ResponseModel = responseModel
						e.DurationMs = durationMs
						e.Usage = usage
					}
				}
				accepted := accept(e) == nil
				if !good || !accepted {
					w.fail("native completion unconfirmed")
					return
				}
				w.mu.Lock()
				if w.failure == "" && w.active == nil && w.last == t && w.completed {
					w.notify = accept
				}
				w.mu.Unlock()
				return
			}
		}
	}()
	return cr.SubmitResult{Kind: cr.SubmitAccepted}
}

func event(t *turn, k cr.EventKind) cr.Event {
	return cr.Event{Token: t.request.Token, NativeSessionID: t.request.NativeSessionID, Kind: k}
}

func startupFailureDetail(w *worker, err error) string {
	msg := "official CLI startup/initialization failed before user input"
	var failure, stderr string
	if w != nil {
		w.mu.Lock()
		failure = w.failure
		stderr = w.stderr
		w.mu.Unlock()
	}
	if detail := formatFailureDetail(failure, err, stderr, ""); detail != "" {
		msg += ": " + detail
	}
	return msg
}

var ansiCSIRE = regexp.MustCompile("\x1b\\[[0-9;?]*[ -/]*[@-~]")

func formatFailureDetail(failure string, err error, stderr string, fallback string) string {
	var parts []string
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" {
			return
		}
		for _, prev := range parts {
			if prev == s || strings.Contains(prev, s) {
				return
			}
		}
		parts = append(parts, s)
	}
	add(failure)
	if err != nil {
		msg := strings.TrimSpace(err.Error())
		if failure == "" || (msg != "process exited" && msg != "signal: killed" && msg != "exit code -1") {
			add(msg)
		}
	}
	if trimmed := strings.TrimSpace(ansiCSIRE.ReplaceAllString(stderr, "")); trimmed != "" && trimmed != "[truncated]" {
		rawLines := strings.Split(trimmed, "\n")
		var kept []string
		var all []string
		for _, line := range rawLines {
			line = strings.Join(strings.Fields(line), " ")
			if line == "" || line == "[truncated]" {
				continue
			}
			all = append(all, line)
			if strings.Contains(line, "Codex is ignoring ") && strings.Contains(line, "unrecognized configuration setting") {
				continue
			}
			kept = append(kept, line)
		}
		if len(kept) == 0 {
			kept = all
		}
		compact := strings.Join(kept, " ")
		runes := []rune(compact)
		if len(runes) > 400 {
			compact = "..." + string(runes[len(runes)-400:])
		}
		add(compact)
	}
	if len(parts) == 0 {
		return fallback
	}
	return strings.Join(parts, "; ")
}
