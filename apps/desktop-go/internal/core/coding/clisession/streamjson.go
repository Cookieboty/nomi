package clisession

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli"
)

type osTreeChild struct{ proc *os.Process }

func (c osTreeChild) PID() int {
	if c.proc == nil {
		return 0
	}
	return c.proc.Pid
}

func (c osTreeChild) Kill(_ string) bool {
	if c.proc == nil {
		return false
	}
	return c.proc.Kill() == nil
}

const maxStreamJSONStderrBytes = 64 * 1024

type limitedStderr struct {
	b strings.Builder
}

func (l *limitedStderr) Write(p []byte) (int, error) {
	if rem := maxStreamJSONStderrBytes - l.b.Len(); rem > 0 {
		if len(p) > rem {
			l.b.Write(p[:rem])
		} else {
			l.b.Write(p)
		}
	}
	return len(p), nil
}

func (l *limitedStderr) String() string { return l.b.String() }

// RunOneShotStreamJSON runs a CLI speaking Claude-style stream-json over stdin/stdout
// (one user JSON frame in, newline-delimited events out) and streams extracted text.
func RunOneShotStreamJSON(
	ctx context.Context,
	command string,
	args []string,
	env []string,
	cwd string,
	prompt string,
	timeout time.Duration,
	emit func(string),
) error {
	runCtx := ctx
	var cancel context.CancelFunc
	if timeout > 0 {
		runCtx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}

	cmd := exec.CommandContext(runCtx, command, args...)
	cmd.WaitDelay = 2 * time.Second
	cmd.Dir = cwd
	cmd.Env = env
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var stderr limitedStderr
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("stream-json agent failed to start: %w", err)
	}

	watchDone := make(chan struct{})
	go func() {
		select {
		case <-runCtx.Done():
			if cmd.Process != nil {
				cli.KillProcessTree(osTreeChild{proc: cmd.Process})
			}
		case <-watchDone:
		}
	}()
	defer close(watchDone)

	frame, err := streamJSONUserFrame(prompt)
	if err != nil {
		_ = stdin.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return err
	}
	if _, err := stdin.Write(append(frame, '\n')); err != nil {
		_ = stdin.Close()
		_ = cmd.Wait()
		return fmt.Errorf("stream-json agent stdin: %w", err)
	}
	_ = stdin.Close()

	emitted := false
	sawDelta := false
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	for scanner.Scan() {
		kind, text := ParseStreamJSONLine(scanner.Text())
		if text == "" {
			continue
		}
		switch kind {
		case "delta":
			if emit != nil {
				emit(text)
			}
			emitted = true
			sawDelta = true
		case "assistant":
			if !sawDelta {
				if emit != nil {
					emit(text)
				}
				emitted = true
			}
		case "result":
			if !emitted {
				if emit != nil {
					emit(text)
				}
				emitted = true
			}
		}
	}
	scanErr := scanner.Err()
	waitErr := cmd.Wait()
	if scanErr != nil && scanErr != io.EOF {
		return fmt.Errorf("stream-json agent output: %w", scanErr)
	}
	if waitErr != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = waitErr.Error()
		}
		if err := runCtx.Err(); err != nil {
			return fmt.Errorf("stream-json agent failed (%w): %s", err, msg)
		}
		return fmt.Errorf("stream-json agent failed: %s", msg)
	}
	if !emitted {
		return fmt.Errorf("stream-json agent produced no text")
	}
	return nil
}

func streamJSONUserFrame(prompt string) ([]byte, error) {
	frame := map[string]any{
		"type": "user",
		"message": map[string]any{
			"role": "user",
			"content": []map[string]string{
				{"type": "text", "text": prompt},
			},
		},
	}
	return json.Marshal(frame)
}

// ParseStreamJSONLine extracts (kind, text) from one newline-delimited stream-json event.
func ParseStreamJSONLine(line string) (kind string, text string) {
	trimmed := strings.TrimSpace(line)
	if !strings.HasPrefix(trimmed, "{") {
		return "", ""
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(trimmed), &obj); err != nil {
		return "", ""
	}
	typ, _ := obj["type"].(string)
	switch typ {
	case "stream_event":
		ev, _ := obj["event"].(map[string]any)
		if ev == nil {
			return "", ""
		}
		delta, _ := ev["delta"].(map[string]any)
		if delta == nil {
			return "", ""
		}
		if dt, _ := delta["type"].(string); dt != "text_delta" {
			return "", ""
		}
		text, _ = delta["text"].(string)
		return "delta", text
	case "assistant":
		msg, _ := obj["message"].(map[string]any)
		if msg == nil {
			return "", ""
		}
		return "assistant", contentText(msg["content"])
	case "result":
		if s, ok := obj["result"].(string); ok {
			return "result", s
		}
		return "result", contentText(obj["result"])
	default:
		return "", ""
	}
}

func contentText(v any) string {
	switch c := v.(type) {
	case string:
		return c
	case []any:
		var b strings.Builder
		for _, item := range c {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if typ, _ := m["type"].(string); typ != "" && typ != "text" {
				continue
			}
			if txt, ok := m["text"].(string); ok {
				b.WriteString(txt)
			}
		}
		return b.String()
	default:
		return ""
	}
}
