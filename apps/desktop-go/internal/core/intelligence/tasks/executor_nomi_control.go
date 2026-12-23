package tasks

import (
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func (e *nomiExecutor) Resume(taskID string, gen int, answer Answer) {
	e.mu.Lock()
	defer e.mu.Unlock()
	run := e.runs[taskID]
	if run == nil || run.gen != gen {
		return
	}
	if answer.RequestID != nil {
		if ch, ok := run.waiting[*answer.RequestID]; ok {
			delete(run.waiting, *answer.RequestID)
			ch <- answer.Approve
			return
		}
	}
}

func (e *nomiExecutor) Stop(taskID string, gen int, reason string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	delete(e.progress, taskID)
	run := e.runs[taskID]
	if run == nil || run.gen != gen {
		return
	}
	delete(e.runs, taskID)
	for id, ch := range run.waiting {
		ch <- false
		delete(run.waiting, id)
	}
	run.cancel()
}

// Steer：用户在子任务侧栏里插话。交给这次执行的工具循环，下一步并进上下文（和主对话的插话同一条路）；
// 没在跑、或这一步已经不收插入消息（最后一步在写结论）时 false，由调用方改成做完后的追问。
func (e *nomiExecutor) Steer(taskID, text string) bool {
	body := strings.TrimSpace(text)
	if body == "" || e.d.Steer == nil {
		return false
	}
	e.mu.Lock()
	run := e.runs[taskID]
	var reqID, attemptID string
	textAt := 0
	if run != nil {
		reqID, attemptID = run.reqID, run.ctx.Attempt.ID
		textAt = util.UTF16Len(run.live.text.String())
	}
	e.mu.Unlock()
	if run == nil || !e.d.Steer(reqID, body) {
		return false
	}
	line := map[string]any{"at": e.d.Now(), "user": shortN(body, 2000), "textAt": textAt}
	if e.d.Trace != nil {
		e.d.Trace(taskID, attemptID, line)
	}
	if e.d.Live != nil {
		e.d.Live(taskID, attemptID, map[string]any{"type": "interject", "text": line["user"], "at": line["at"], "textAt": textAt})
	}
	return true
}

// LiveView：正在跑的这次执行写到一半的正文、思考与进行中的工具；没在跑时 nil
func (e *nomiExecutor) LiveView(taskID string) map[string]any {
	e.mu.Lock()
	defer e.mu.Unlock()
	run := e.runs[taskID]
	if run == nil {
		return nil
	}
	tools := make([]liveTool, len(run.live.tools))
	copy(tools, run.live.tools)
	return map[string]any{
		"attemptId": run.ctx.Attempt.ID,
		"text":      run.live.text.String(),
		"reasoning": shortN(run.live.reasoning.String(), 8000),
		"tools":     tools,
	}
}
