package harness

import (
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

// interruptClaudeTurn：打断进行中的一轮。
func (o *Orchestrator) interruptClaudeTurn(id string, live *claudeLiveSession, turn *claudeTurnWaiter) {
	// 先拒绝还挂着的提问，Claude 才读得进随后的 interrupt
	if o.OnQuestionsCleared != nil {
		o.OnQuestionsCleared(id)
	}
	fallback := func() {
		o.mu.Lock()
		need := o.live.claude[id] == live && live.turn == turn && !turn.settled
		o.mu.Unlock()
		if need {
			o.teardownClaudeLive(id)
		}
	}
	grace := time.AfterFunc(o.graceMs(o.d.ClaudeInterruptGraceMs, claudeInterruptGraceMs), fallback)
	ctl := o.requestClaudeControl(live, util.NewObj("subtype", "interrupt"))
	go func() {
		r, err := ctl.Wait()
		if err != nil {
			grace.Stop()
			fallback()
			return
		}
		o.mu.Lock()
		uuid := live.turnUUID
		same := o.live.claude[id] == live
		o.mu.Unlock()
		queued, _ := r.Get("still_queued").([]any)
		hit := false
		if uuid != nil {
			for _, q := range queued {
				if q == *uuid {
					hit = true
				}
			}
		}
		if hit {
			grace.Stop()
			fallback()
		} else if same {
			o.clearPermissionTimeouts(id)
		}
	}()
}

// dropRecycledClaude：供应商已换且这一轮已经结束。
func (o *Orchestrator) dropRecycledClaude(tabID string, live *claudeLiveSession) {
	sbxStatus := o.SandboxStatus()
	o.mu.Lock()
	if !live.recycleAfterTurn || live.turn != nil {
		o.mu.Unlock()
		return
	}
	live.recycleAfterTurn = false
	if o.live.claude[tabID] != live {
		o.mu.Unlock()
		return
	}
	var act teardownActions
	o.collectTeardownClaudeLiveLocked(tabID, &act, sbxStatus)
	if len(o.live.claude) == 0 && len(o.live.acp) == 0 && len(o.live.codex) == 0 {
		o.stopIdleSweepLocked()
	}
	o.mu.Unlock()
	act.run(o)
}

// collectTeardownClaudeLiveLocked：同时拆 ACP / Codex（须持 o.mu）。
func (o *Orchestrator) collectTeardownClaudeLiveLocked(tabID string, act *teardownActions, sbxStatus string) {
	if f := o.collectThawLocked(tabID); f != nil {
		act.thaws = append(act.thaws, f)
	}
	o.collectTeardownAcpLiveLocked(tabID, act)
	o.collectTeardownCodexLiveLocked(tabID, act)
	delete(o.dormant, tabID)
	live := o.live.claude[tabID]
	if live == nil {
		return
	}
	if live.auto != nil {
		if ae := o.finishAutoTurnLocked(tabID, live, nil, true, sbxStatus); ae != nil {
			act.autoEnds = append(act.autoEnds, *ae)
		}
	}
	bgChanged := false
	if len(live.bgTasks) > 0 {
		live.bgTasks = map[string]bool{}
		live.bgOrder = nil
		bgChanged = true
	}
	if o.clearBackgroundAgentsLocked(tabID) {
		bgChanged = true
	}
	if bgChanged {
		act.mergeChanged(o.prepareChangedLocked(sbxStatus))
	}
	o.live.delClaude(tabID)
	o.children.Delete(tabID)
	o.collectClearPermissionTimeoutsLocked(tabID, act)
	turn := live.turn
	o.stopClaudeTurnIdleLocked(turn)
	live.turn = nil
	live.pendingQuestions = nil
	live.child.removeAllListeners()
	if live.driver != nil {
		act.claudeDrvs = append(act.claudeDrvs, live.driver)
	}
	if turn != nil && !turn.settled {
		turn.settled = true
		act.claudeRejectTurns = append(act.claudeRejectTurns, turn)
	}
}

func (o *Orchestrator) teardownClaudeLive(tabID string) {
	sbxStatus := o.SandboxStatus()
	o.mu.Lock()
	var act teardownActions
	o.collectTeardownClaudeLiveLocked(tabID, &act, sbxStatus)
	o.mu.Unlock()
	act.run(o)
}
