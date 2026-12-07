package harness

import "time"

func (o *Orchestrator) cancelAcpTurn(live *acpLiveSession) {
	if live == nil {
		return
	}
	o.mu.Lock()
	var tabID string
	for id, gl := range o.live.acp {
		if gl == live {
			tabID = id
			break
		}
	}
	turn := live.turn
	perms := live.takePermsLocked()
	o.mu.Unlock()
	// Interrupt 会把还没答的提问直接拒绝掉；先按协议写回取消，卡片也收起来
	if o.OnQuestionsCleared != nil && tabID != "" {
		o.OnQuestionsCleared(tabID)
	}
	if live.driver != nil {
		live.driver.Interrupt()
	}
	for _, fn := range perms {
		fn()
	}
	if tabID != "" && turn != nil {
		time.AfterFunc(o.graceMs(o.d.ClaudeInterruptGraceMs, claudeInterruptGraceMs), func() {
			o.mu.Lock()
			need := o.live.acp[tabID] == live && live.turn == turn
			var act teardownActions
			if need {
				o.collectTeardownAcpLiveLocked(tabID, &act)
			}
			o.mu.Unlock()
			if need {
				act.run(o)
			}
		})
	}
}
