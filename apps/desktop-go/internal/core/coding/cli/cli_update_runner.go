package cli

import (
	"regexp"
	"sync"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/i18n"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/provider/usage"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/nodeproc"
)

// CliRunOutput = runner 的结果（Code nil = null）。
type CliRunOutput struct {
	Code   *int
	Output string
}

// CliRunner = CliRunner。
type CliRunner func(argv []string, onLine func(string), timeoutMs int) CliRunOutput

var lineSplitRe = regexp.MustCompile(`\r?\n`)

// DefaultCliRunner = defaultRunner。
func DefaultCliRunner(argv []string, onLine func(string), timeoutMs int) CliRunOutput {
	env := usage.EnvSlice(WithCliPath(nil))

	var mu sync.Mutex
	output, pending := "", ""
	settled := false
	var res CliRunOutput
	doneCh := make(chan struct{})
	var timer *time.Timer

	finish := func(code *int, extra string) {
		mu.Lock()
		if settled {
			mu.Unlock()
			return
		}
		settled = true
		rem := pending
		pending = ""
		out := output
		if extra != "" {
			out = out + "\n" + extra
		}
		t := timer
		timer = nil
		res = CliRunOutput{Code: code, Output: util.JSTrim(out)}
		close(doneCh)
		mu.Unlock()
		if t != nil {
			t.Stop()
		}
		if util.JSTrim(rem) != "" && onLine != nil {
			onLine(rem)
		}
	}

	feed := func(text string) {
		mu.Lock()
		if settled {
			mu.Unlock()
			return
		}
		output = util.UTF16Tail(output+text, 64*1024)
		pending += text
		lines := lineSplitRe.Split(pending, -1)
		pending = lines[len(lines)-1]
		mu.Unlock()
		if onLine != nil {
			for _, l := range lines[:len(lines)-1] {
				if util.JSTrim(l) != "" {
					onLine(l)
				}
			}
		}
	}

	setup := func(c *nodeproc.Child) {
		c.OnStdout(feed)
		c.OnStderr(feed)
		mu.Lock()
		if !settled {
			timer = time.AfterFunc(time.Duration(timeoutMs)*time.Millisecond, func() {
				mu.Lock()
				if !settled {
					output += "\n" + i18n.T("electron.common.timed-out-and-stopped")
				}
				mu.Unlock()
				c.Kill("")
			})
		}
		mu.Unlock()
		c.OnError(func(e error) {
			finish(nil, e.Error())
		})
		c.OnClose(func(code *int, _ string) {
			finish(code, "")
		})
	}

	if cuIsWin() && isCmdBat(argv[0]) {
		f, a, verbatim := execOpts(CommandLine(argv), nil, true)
		nodeproc.Spawn(f, a, nodeproc.Options{Env: env, Verbatim: verbatim, IgnoreStdin: true, Setup: setup})
	} else {
		nodeproc.Spawn(argv[0], argv[1:], nodeproc.Options{Env: env, IgnoreStdin: true, Setup: setup})
	}

	<-doneCh
	return res
}
