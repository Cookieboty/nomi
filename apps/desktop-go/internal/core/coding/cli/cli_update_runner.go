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
	env := usage.EnvSlice(withCliUpdateEnv(WithCliPath(nil)))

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
				timedOutMsg := i18n.T("electron.common.timed-out-and-stopped")
				firstTimeout := false
				mu.Lock()
				if !settled {
					output += "\n" + timedOutMsg
					firstTimeout = true
				}
				mu.Unlock()
				if firstTimeout && onLine != nil {
					onLine(timedOutMsg)
				}
				killUpdateTree(c, func() bool {
					mu.Lock()
					defer mu.Unlock()
					return settled
				})
				if firstTimeout {
					time.AfterFunc(5*time.Second, func() {
						finish(nil, "")
					})
				}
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

	opts := nodeproc.Options{
		Cwd:         neutralCliCwd(),
		Env:         env,
		Detached:    true,
		IgnoreStdin: true,
		Setup:       setup,
	}
	if cuIsWin() && isCmdBat(argv[0]) {
		f, a, verbatim := execOpts(argv[0], argv[1:], true)
		opts.Verbatim = verbatim
		nodeproc.Spawn(f, a, opts)
	} else {
		nodeproc.Spawn(argv[0], argv[1:], opts)
	}

	<-doneCh
	return res
}
