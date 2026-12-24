package harness

import (
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/clisdk"
	util "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func (o *Orchestrator) noteLiveSessionLocked(tabID, backend, cwd, sid, sbxStatus string) (func(), *changedEffect) {
	tab := o.tabLocked(tabID)
	if tab == nil || sid == "" || str(tab, "backend") != backend || str(tab, "cwd") != cwd {
		return nil, nil
	}
	if tab.Get("cliSessionId") == sid {
		return nil, nil
	}
	noteFn := o.bindCliSessionLocked(tab, sid)
	eff := o.prepareChangedLocked(sbxStatus)
	return noteFn, &eff
}

// noteLiveSession：常驻 CLI 一拿到会话 id 就记到标签上，不等一轮成功结束——
// 否则第一轮出错（API 报错、限流）后，下一轮（如沙箱授权后重开进程的「请继续」）不带续接参数，成了空的新会话。
// 和 turnOk 一样只在后端与工作目录没变时记。
func (o *Orchestrator) noteLiveSession(tabID, backend, cwd, sid string) {
	sbxStatus := o.SandboxStatus()
	o.mu.Lock()
	noteFn, eff := o.noteLiveSessionLocked(tabID, backend, cwd, sid, sbxStatus)
	o.mu.Unlock()
	if noteFn != nil {
		noteFn()
	}
	if eff != nil {
		o.flushChanged(*eff)
	}
}

// onClaudeMetaLocked：回显与后台任务（须持 o.mu；返回 done=true 表示这一行已处理完）。
func (o *Orchestrator) onClaudeMetaLocked(tabID string, live *claudeLiveSession, line, sbxStatus string) (done bool, autoEnd *autoTurnEffect, ch *changedEffect) {
	replay := strings.Contains(line, `"isReplay"`)
	task := strings.Contains(line, `"subtype":"task_`)
	if !replay && !task {
		return false, nil, nil
	}
	v, err := util.ParseString(line)
	if err != nil {
		return false, nil, nil
	}
	j := util.AsObj(v)
	if j == nil {
		// JSON.parse 得到非对象：属性读都是 undefined
		j = util.NewObj()
	}
	if replay && j.Get("type") == "user" && j.Get("isReplay") == true {
		live.replaySeen = true
		if u, ok := j.Get("uuid").(string); ok && live.turnUUID != nil && u == *live.turnUUID && live.turn != nil {
			if live.auto != nil {
				autoEnd = o.finishAutoTurnLocked(tabID, live, nil, false, sbxStatus)
			}
			live.turnStarted = true
		}
		return true, autoEnd, nil
	}
	if task && j.Get("type") == "system" {
		id, _ := j.Get("task_id").(string)
		patch := util.AsObj(j.Get("patch"))
		if patch == nil {
			patch = util.NewObj()
		}
		st := j.Get("status")
		if st == nil {
			st = patch.Get("status")
		}
		status := ""
		if st != nil {
			status = util.JSString(st)
		}
		before := len(live.bgTasks)
		sub := j.Get("subtype")
		if id != "" && sub == "task_started" && j.Get("is_backgrounded") == true {
			live.addBgLocked(id)
		} else if id != "" && (sub == "task_notification" || (sub == "task_updated" && terminalTaskStatus[status])) {
			live.delBgLocked(id)
		}
		if len(live.bgTasks) != before {
			eff := o.prepareChangedLocked(sbxStatus)
			ch = &eff
		}
	}
	return false, autoEnd, ch
}

// startAutoTurnLocked：没有进行中的用户轮次时 CLI 自己开始输出（须持 o.mu）。
func (o *Orchestrator) startAutoTurnLocked(tabID string, live *claudeLiveSession, sbxStatus string) (*claudeTurnWaiter, *changedEffect) {
	tab := o.tabLocked(tabID)
	var sid any
	if tab != nil {
		sid = tab.Get("cliSessionId")
	}
	auto := &claudeTurnWaiter{resolve: func(*util.Obj) {}, reject: func(error) {}, events: []*util.Obj{}, breaks: []float64{}, sessionID: sid, startedAt: nowMs()}
	live.auto = auto
	var ch *changedEffect
	if tab != nil && tab.Get("status") != "running" {
		tab.Set("status", "running")
		eff := o.prepareChangedLocked(sbxStatus)
		ch = &eff
	}
	return auto, ch
}

// finishAutoTurnLocked(tabId, live, error?, stopped=false)（须持 o.mu）。
func (o *Orchestrator) finishAutoTurnLocked(tabID string, live *claudeLiveSession, errStr *string, stopped bool, sbxStatus string) *autoTurnEffect {
	auto := live.auto
	if auto == nil {
		return nil
	}
	live.auto = nil
	tab := o.tabLocked(tabID)
	if tab == nil {
		return nil
	}
	var noteFn func()
	if s, _ := auto.sessionID.(string); s != "" && tab.Get("backend") == "claude" {
		noteFn = o.bindCliSessionLocked(tab, s)
	}
	trace := clisdk.BuildTrace(auto.events)
	usage := clisdk.MergeUsage(auto.events)
	content := auto.text
	if errStr != nil && *errStr != "" && util.JSTrim(auto.text) == "" {
		content = *errStr
	}
	now := nowMs()
	msg := util.NewObj("id", clisdk.RandomUUID(), "role", "assistant", "content", content, "timestamp", now,
		"durationMs", nowMs()-auto.startedAt, "origin", "background")
	withModel(msg, o.turnModelResolverLocked(tab)(auto.events, usage))
	noteResponseModel(msg, tabID, auto.startedAt)
	if errStr != nil && *errStr != "" {
		msg.Set("error", true)
	}
	if stopped {
		msg.Set("stopped", true)
	}
	if usage != nil {
		msg.Set("usage", usage)
	}
	if len(trace) > 0 {
		msg.Set("trace", evsAny(trace))
	}
	if len(auto.breaks) > 0 {
		msg.Set("textBreaks", breaksAny(auto.breaks))
	}
	var postPayload *util.Obj
	if tabID == MainTabID {
		tab.Set("updatedAt", msg.Get("timestamp"))
		postPayload = util.NewObj("tabId", tabID, "message", msg.Clone())
	} else {
		postPayload = o.appendMessageLocked(tabID, msg)
	}
	if live.turn == nil && tab.Get("status") == "running" {
		tab.Set("status", "idle")
	}
	if stopped {
		fin := &finishEffect{}
		o.recordChangedLocked(&fin.changed, sbxStatus)
		return &autoTurnEffect{tabID: tabID, noteFn: noteFn, postPayload: postPayload, finish: fin}
	}
	var e *string
	if errStr != nil && *errStr != "" {
		e = errStr
	}
	fin := o.prepareFinishLocked(tab, true && e == nil, content, e, sbxStatus)
	return &autoTurnEffect{tabID: tabID, noteFn: noteFn, postPayload: postPayload, finish: fin}
}
