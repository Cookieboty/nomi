package airouter

import (
	"context"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	cr "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/conversationruntime"
)

var (
	_ cr.SteerableRuntime            = (*managedAgent)(nil)
	_ cr.SteerableRuntimeWithOptions = (*managedAgent)(nil)
)

// Steer 将用户消息插入当前正在执行的托管 Nomi 工具循环（不打断本轮）。
func (m *managedAgent) Steer(ctx context.Context, token cr.AttemptToken, text string) (bool, error) {
	return m.SteerWithOptions(ctx, token, text, cr.SteerOptions{})
}

// SteerWithOptions 支持静默注入（Silent=true 时不写入用户 interject 轨迹）。
func (m *managedAgent) SteerWithOptions(ctx context.Context, token cr.AttemptToken, text string, opts cr.SteerOptions) (bool, error) {
	if m == nil || ctx == nil || ctx.Err() != nil || strings.TrimSpace(text) == "" || !utf8.ValidString(text) {
		return false, nil
	}
	m.mu.Lock()
	run := m.runs[token]
	h := m.h
	m.mu.Unlock()
	if run == nil || h == nil || h.o.Chat == nil {
		return false, nil
	}
	select {
	case <-run.done:
		return false, nil
	default:
	}

	body := strings.TrimSpace(text)
	emitInterject := func(accept func(cr.Event) error, nativeID string, seq int64, textAt int) {
		if opts.Silent || accept == nil {
			return
		}
		now := time.Now().UnixMilli()
		at := textAt
		_ = accept(cr.Event{
			Token:           token,
			NativeSessionID: nativeID,
			Kind:            cr.EventTrace,
			Trace: &cr.TraceEntry{
				ID:      "interject-" + strconv.FormatInt(now, 36) + "-" + strconv.FormatInt(seq, 36),
				Kind:    "interject",
				Summary: text,
				Status:  "start",
				At:      now,
				TextAt:  &at,
			},
		})
	}

	run.mu.Lock()
	if run.textOnly || run.finished {
		run.mu.Unlock()
		return false, nil
	}
	if !run.streaming {
		run.earlySteers = append(run.earlySteers, body)
		run.steerSeq++
		seq := run.steerSeq
		textAt := run.utf16Len
		nativeID := run.nativeSessionID
		accept := run.accept
		run.mu.Unlock()
		emitInterject(accept, nativeID, seq, textAt)
		return true, nil
	}
	run.mu.Unlock()

	accepted := false
	for attempt := 0; attempt <= 6; attempt++ {
		if h.o.Chat.Steer(token.AttemptID, body) {
			accepted = true
			break
		}
		run.mu.Lock()
		finished := run.finished
		run.mu.Unlock()
		if finished || attempt == 6 {
			break
		}
		timer := time.NewTimer(5 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return false, nil
		case <-run.done:
			timer.Stop()
			return false, nil
		case <-timer.C:
		}
	}
	if !accepted {
		return false, nil
	}

	run.mu.Lock()
	run.steerSeq++
	seq := run.steerSeq
	textAt := run.utf16Len
	nativeID := run.nativeSessionID
	accept := run.accept
	finished := run.finished
	run.mu.Unlock()
	if !finished {
		emitInterject(accept, nativeID, seq, textAt)
	}
	return true, nil
}
