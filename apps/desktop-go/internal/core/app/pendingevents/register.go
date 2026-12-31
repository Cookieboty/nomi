package pendingevents

import (
	"context"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract/gen"
)

// Register 接上事件总线的 pending.offer，并挂 nav.takePending：
// 取走 nav / openItem 组留着的事件；有内容时返回 { event?, openItem? }，否则 null。
func Register(r *contract.Router, p *Pending) {
	r.Pending = p.Offer
	contract.CallTyped(r, gen.ProcNavTakePending, func(context.Context, contract.Caller, gen.NavTakePendingInputT) (gen.NavTakePendingOutputT, error) {
		return contract.Transcode[gen.NavTakePendingOutputT](TakeNav(p))
	})
}

// TakeNav = nav.takePending 的处理函数体
func TakeNav(p *Pending) any {
	out := map[string]any{}
	if e := p.Take("nav"); e != nil && IsChatNavEvent(e.Event) {
		out["event"] = e.Event
	}
	if oi := p.Take("openItem"); oi != nil && oi.Event == "nav.openItemRequested" && oi.Payload != nil {
		out["openItem"] = oi.Payload
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
