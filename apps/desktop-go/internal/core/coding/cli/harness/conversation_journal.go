package harness

import util "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"

func (o *Orchestrator) post(channel string, payload any) {
	if channel == "harness.tabMessage" {
		if p, ok := payload.(*util.Obj); ok {
			if m, ok := p.Get("message").(*util.Obj); ok {
				if o.d.RecordConversationMessage != nil {
					if err := o.d.RecordConversationMessage(str(p, "tabId"), m); err != nil {
						o.d.Logger.Warn("conversation journal write failed", err)
					}
				}
				if slim := SlimTabMessageForDisplay(m); slim != m {
					cloned := p.Clone()
					cloned.Set("message", slim)
					payload = cloned
				}
			}
		}
	}
	if channel == "harness.tabMessage" {
		o.eventBatcher.Flush()
	}
	o.broadcast(channel, payload)
}

func (o *Orchestrator) broadcast(channel string, payload any) {
	o.mu.Lock()
	ae := o.appEvents
	disposed := o.disposed
	o.mu.Unlock()
	if !disposed && ae != nil {
		ae.Publish(channel, payload, "chat")
	}
}
