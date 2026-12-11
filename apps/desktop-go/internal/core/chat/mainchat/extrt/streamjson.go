package extrt

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/extagents"
)

// runStreamJSON starts the configured CLI and speaks Claude-style stream-json
// over stdin/stdout: one user frame in, newline-delimited events out.
func (r *runtime) runStreamJSON(ctx context.Context, prompt string, emit func(string)) error {
	cwd := ""
	if r.f.cwd != nil {
		dir, err := r.f.cwd(r.convID)
		if err != nil {
			return err
		}
		cwd = dir
	}
	if cwd == "" {
		return fmt.Errorf("external stream-json agent requires a project working directory")
	}
	if r.f.checkCwd != nil {
		if reason := r.f.checkCwd(cwd); reason != "" {
			return fmt.Errorf("%s", reason)
		}
	}
	if r.f.launch == nil {
		return fmt.Errorf("launch builder unavailable")
	}
	spec, err := r.f.launch(r.f.driver.ID, prompt, cwd)
	if err != nil {
		return err
	}
	timeout := time.Duration(r.f.driver.TimeoutMs) * time.Millisecond
	if timeout <= 0 {
		timeout = time.Duration(extagents.DefaultTimeoutMs) * time.Millisecond
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(runCtx, spec.Command, spec.Args...)
	cmd.WaitDelay = 2 * time.Second
	cmd.Dir = cwd
	cmd.Env = spec.Env
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("external stream-json agent failed to start: %w", err)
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
		return fmt.Errorf("external stream-json agent stdin: %w", err)
	}
	_ = stdin.Close()

	emitted := false
	sawDelta := false
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	for scanner.Scan() {
		kind, text := parseStreamJSONLine(scanner.Text())
		if text == "" {
			continue
		}
		switch kind {
		case "delta":
			emit(text)
			emitted = true
			sawDelta = true
		case "assistant":
			if !sawDelta {
				emit(text)
				emitted = true
			}
		case "result":
			if !emitted {
				emit(text)
				emitted = true
			}
		}
	}
	scanErr := scanner.Err()
	waitErr := cmd.Wait()
	if scanErr != nil && scanErr != io.EOF {
		return fmt.Errorf("external stream-json agent output: %w", scanErr)
	}
	if waitErr != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = waitErr.Error()
		}
		if emitted {
			return nil
		}
		return fmt.Errorf("external stream-json agent failed: %s", msg)
	}
	if !emitted {
		return fmt.Errorf("external stream-json agent produced no text")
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

func parseStreamJSONLine(line string) (kind string, text string) {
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
			if t, _ := m["type"].(string); t != "" && t != "text" {
				continue
			}
			if s, ok := m["text"].(string); ok {
				b.WriteString(s)
			}
		}
		return b.String()
	default:
		return ""
	}
}
