// Package nodeproc 复刻 Node child_process.spawn（libuv）的可观察行为：
// 按子进程 env 的 PATH 查找可执行文件（Windows：cwd 优先、.com/.exe、不跑 .cmd）、
// 'error'（spawn <file> ENOENT）后 'close'(-errno, null)、被信号杀死 close(null, 'SIGTERM')、
// stdout/stderr 按块回调（每块独立 UTF-8 解码，同 Buffer.toString('utf8')），
// 全部事件均在各自 goroutine 中以原生并发安全方式派发（无全局 GIL）。
package nodeproc

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	util "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/procbox"
)

// Options：spawn 的 options 子集。
type Options struct {
	Cwd string
	Env []string // nil = 继承 process.env
	// WindowsVerbatimArguments：参数原样拼进命令行（cmd.exe /d /s /c "..."）
	Verbatim bool
	// Detached（Unix：新进程组 setsid；Windows：CREATE_NEW_PROCESS_GROUP，保持 CREATE_NO_WINDOW 避免孙进程弹出控制台）
	Detached bool
	// Stdio "ignore" 的流（0/1/2）
	IgnoreStdin, IgnoreStdout, IgnoreStderr bool
	// RawCallbacks 保留兼容性：现已默认全部以原生并发安全方式派发，无 jsrt 全局锁。
	RawCallbacks bool
	// Setup 可选钩子：在启动 stdout/stderr 读取与 wait goroutine（或 spawn 失败事件）前同步调用，
	// 用于零竞态地注册 OnStdout/OnStderr/OnError/OnClose 回调。
	Setup func(*Child)
	// Meta 可选归属元数据：Managed=true 时自动纳入全局托管进程注册表与崩溃防孤儿账本。
	Meta ProcessMeta
}

// SpawnError = Node 的 spawn 错误（err.code / err.errno / err.syscall / err.path / err.message）。
type SpawnError struct {
	Code    string
	Errno   int
	Syscall string
	Path    string
}

func (e *SpawnError) Error() string { return e.Syscall + " " + e.Path + " " + e.Code }

// spawnPipeDrainTimeout：主进程退出后最多等待残留输出管道排空的时间，超时主动关闭读端以防孙进程占住 fd 假死。
var spawnPipeDrainTimeout = 2 * time.Second

// Stdin = child.stdin（Writable）。
type Stdin struct {
	c          *Child
	w          io.WriteCloser
	writable   bool
	closed     bool
	closeWOnce sync.Once
	mu         sync.Mutex
	queue      chan []byte
	// OnWrite：诊断记录（cliTrace.tap 改写 stdin.write）在写入前看到每个块
	OnWrite func(chunk string)
}

func (s *Stdin) Writable() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	w := s.writable
	s.mu.Unlock()
	return w
}

func (s *Stdin) closeWriter() {
	if s == nil {
		return
	}
	s.closeWOnce.Do(func() {
		if s.w != nil {
			_ = s.w.Close()
		}
	})
}

func (s *Stdin) closeQueueLocked() {
	s.writable = false
	if !s.closed && s.queue != nil {
		s.closed = true
		close(s.queue)
	}
}

// Write 异步写（不阻塞调用方；队列满说明子进程已无力消费，断开 stdin 避免持锁死锁）。
func (s *Stdin) Write(chunk string) bool {
	if s != nil && s.OnWrite != nil {
		s.OnWrite(chunk)
	}
	if s == nil {
		return false
	}
	s.mu.Lock()
	if !s.writable || s.closed || s.queue == nil {
		s.mu.Unlock()
		return false
	}
	select {
	case s.queue <- []byte(chunk):
		s.mu.Unlock()
		return true
	default:
		s.closeQueueLocked()
		s.mu.Unlock()
		s.closeWriter()
		return false
	}
}

// End = stdin.end()：写完排队的数据后关闭。
func (s *Stdin) End() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.closeQueueLocked()
	s.mu.Unlock()
}

// Abort 立即中止 stdin 写入并关闭底层写端，避免子进程退出后写协程卡死在管道写上。
func (s *Stdin) Abort() {
	if s == nil {
		return
	}
	s.End()
	s.closeWriter()
}

// Child = ChildProcess。全部回调均以原生并发安全方式派发。
type Child struct {
	mu         sync.Mutex
	Pid        int
	exitCode   *int
	signalCode string
	killed     bool
	termSignal string // Windows：libuv 记下发出的信号，退出时报 (null, signal)
	Stdin      *Stdin
	cmd        *exec.Cmd
	box        *procbox.Box

	errFired   bool
	errVal     error
	exitFired  bool
	closeFired bool
	replayQ    []func()
	replaying  bool

	onStdout, onStderr []func(string)
	onStdoutBytes      []func([]byte)
	onClose            []func(code *int, signal string)
	onError            []func(error)
	onExit             []func(code *int, signal string)
}

func (c *Child) ExitCode() *int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.exitCode
}

func (c *Child) SignalCode() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.signalCode
}

func (c *Child) Killed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.killed
}

func (c *Child) OnStdout(f func(string)) {
	c.mu.Lock()
	c.onStdout = append(c.onStdout, f)
	c.mu.Unlock()
}

// OnStdoutBytes = stdout 'data' 未设编码时收到的 Buffer（原始字节）。
func (c *Child) OnStdoutBytes(f func([]byte)) {
	c.mu.Lock()
	c.onStdoutBytes = append(c.onStdoutBytes, f)
	c.mu.Unlock()
}

func (c *Child) OnStderr(f func(string)) {
	c.mu.Lock()
	c.onStderr = append(c.onStderr, f)
	c.mu.Unlock()
}

func (c *Child) queueReplayLocked(fn func()) {
	c.replayQ = append(c.replayQ, fn)
	if c.replaying {
		return
	}
	c.replaying = true
	go func() {
		for {
			c.mu.Lock()
			if len(c.replayQ) == 0 {
				c.replaying = false
				c.mu.Unlock()
				return
			}
			next := c.replayQ[0]
			c.replayQ[0] = nil
			c.replayQ = c.replayQ[1:]
			c.mu.Unlock()
			util.Dispatch(next)
		}
	}()
}

func (c *Child) OnClose(f func(code *int, signal string)) {
	c.mu.Lock()
	if c.closeFired {
		code, sig := c.exitCode, c.signalCode
		c.queueReplayLocked(func() { f(code, sig) })
		c.mu.Unlock()
		return
	}
	c.onClose = append(c.onClose, f)
	c.mu.Unlock()
}

func (c *Child) OnExit(f func(code *int, signal string)) {
	c.mu.Lock()
	if c.exitFired {
		code, sig := c.exitCode, c.signalCode
		c.queueReplayLocked(func() { f(code, sig) })
		c.mu.Unlock()
		return
	}
	c.onExit = append(c.onExit, f)
	c.mu.Unlock()
}

func (c *Child) OnError(f func(error)) {
	c.mu.Lock()
	if c.errFired && c.errVal != nil {
		err := c.errVal
		c.queueReplayLocked(func() { f(err) })
		c.mu.Unlock()
		return
	}
	c.onError = append(c.onError, f)
	c.mu.Unlock()
}

func dispatchOne[A any](fns []func(A), arg A) {
	for _, f := range fns {
		if !util.Dispatch(func() { f(arg) }) {
			return
		}
	}
}

func dispatchExit(fns []func(*int, string), code *int, sig string) {
	for _, f := range fns {
		if !util.Dispatch(func() { f(code, sig) }) {
			return
		}
	}
}

func cloneFns[T any](mu *sync.Mutex, src *[]T) []T {
	mu.Lock()
	defer mu.Unlock()
	if len(*src) == 0 {
		return nil
	}
	out := make([]T, len(*src))
	copy(out, *src)
	return out
}

// Spawn 启动子进程；所有 stdio 与生命周期回调均以原生 goroutine 并发安全派发（无全局锁）。
func Spawn(file string, args []string, o Options) *Child {
	c := &Child{}
	env := o.Env
	if env == nil {
		env = os.Environ()
	} else {
		env = libuvEnv(env)
	}
	path, lerr := lookPath(file, o.Cwd, env)
	fail := func(errno int, code string) *Child {
		c.Stdin = &Stdin{c: c, writable: !o.IgnoreStdin, queue: make(chan []byte, 1024)}
		go func() {
			for range c.Stdin.queue {
			}
		}()
		e := &SpawnError{Code: code, Errno: errno, Syscall: "spawn", Path: file}
		runFail := func() {
			v := errno
			c.mu.Lock()
			c.exitCode = &v
			c.errVal = e
			c.errFired = true
			errs := append([]func(error){}, c.onError...)
			c.mu.Unlock()
			dispatchOne(errs, error(e))
			c.Stdin.End()
			c.mu.Lock()
			c.closeFired = true
			for _, fn := range c.onClose {
				closeFn := fn
				c.queueReplayLocked(func() { closeFn(&v, "") })
			}
			c.mu.Unlock()
		}
		if o.Setup != nil {
			o.Setup(c)
		}
		go runFail()
		return c
	}
	if lerr != nil {
		return fail(errnoOf(lerr), codeOf(lerr))
	}
	if o.Cwd != "" {
		if st, err := os.Stat(o.Cwd); err != nil || !st.IsDir() {
			return fail(errnoOf(errENOENT), "ENOENT")
		}
	}
	var stdinW io.WriteCloser
	var stdoutR, stdoutW, stderrR, stderrW *os.File
	closeWriteEnds := func() {
		if stdoutW != nil {
			_ = stdoutW.Close()
			stdoutW = nil
		}
		if stderrW != nil {
			_ = stderrW.Close()
			stderrW = nil
		}
	}
	closeAllPipes := func() {
		if stdinW != nil {
			_ = stdinW.Close()
			stdinW = nil
		}
		closeWriteEnds()
		if stdoutR != nil {
			_ = stdoutR.Close()
			stdoutR = nil
		}
		if stderrR != nil {
			_ = stderrR.Close()
			stderrR = nil
		}
	}
	buildCmd := func() (*exec.Cmd, error) {
		closeAllPipes()
		cmd := exec.Command(path, args...)
		cmd.Args = append([]string{file}, args...)
		cmd.Dir = o.Cwd
		cmd.Env = env
		setSysProcAttr(cmd, file, path, args, o)
		var inW io.WriteCloser
		var outR, outW, errR, errW *os.File
		var err error
		if !o.IgnoreStdin {
			if inW, err = cmd.StdinPipe(); err != nil {
				return nil, err
			}
		}
		if !o.IgnoreStdout {
			if outR, outW, err = os.Pipe(); err != nil {
				if inW != nil {
					_ = inW.Close()
				}
				return nil, err
			}
			cmd.Stdout = outW
		}
		if !o.IgnoreStderr {
			if errR, errW, err = os.Pipe(); err != nil {
				if inW != nil {
					_ = inW.Close()
				}
				if outR != nil {
					_ = outR.Close()
					_ = outW.Close()
				}
				return nil, err
			}
			cmd.Stderr = errW
		}
		stdinW, stdoutR, stdoutW, stderrR, stderrW = inW, outR, outW, errR, errW
		return cmd, nil
	}
	cmd, box, err := startChildCmdWithOpts(buildCmd, o)
	if err != nil {
		closeAllPipes()
		return fail(errnoOf(err), codeOf(err))
	}
	closeWriteEnds()
	c.cmd = cmd
	c.box = box
	c.Pid = cmd.Process.Pid
	registerManaged(c.Pid, o.Meta, func() int {
		if box != nil {
			if err := box.Terminate(); err == nil {
				return 1
			}
		}
		return 0
	})
	c.Stdin = &Stdin{c: c, w: stdinW, writable: stdinW != nil, queue: make(chan []byte, 4096)}
	if stdinW != nil {
		go func() {
			broken := false
			for b := range c.Stdin.queue {
				if broken {
					continue
				}
				if _, err := stdinW.Write(b); err != nil {
					broken = true // EPIPE：吞掉 stdin 的 error
				}
			}
			c.Stdin.closeWriter()
		}()
	}
	var wg sync.WaitGroup
	if o.Setup != nil {
		o.Setup(c)
	}
	pump := func(r io.Reader, cbs func() []func(string), raw func() []func([]byte)) {
		defer wg.Done()
		buf := make([]byte, 65536)
		var dec Decoder
		for {
			n, err := r.Read(buf)
			if n > 0 {
				strCbs := cbs()
				var rawCbs []func([]byte)
				if raw != nil {
					rawCbs = raw()
				}
				if len(strCbs) > 0 {
					if chunk := dec.DecodeStreamChunk(buf[:n], false); chunk != "" {
						dispatchOne(strCbs, chunk)
					}
				}
				if len(rawCbs) > 0 {
					rawc := append([]byte(nil), buf[:n]...)
					dispatchOne(rawCbs, rawc)
				}
			}
			if err != nil {
				if strCbs := cbs(); len(strCbs) > 0 {
					if tail := dec.DecodeStreamChunk(nil, true); tail != "" {
						dispatchOne(strCbs, tail)
					}
				}
				return
			}
		}
	}
	if stdoutR != nil {
		wg.Add(1)
		go pump(stdoutR, func() []func(string) { return cloneFns(&c.mu, &c.onStdout) }, func() []func([]byte) { return cloneFns(&c.mu, &c.onStdoutBytes) })
	}
	if stderrR != nil {
		wg.Add(1)
		go pump(stderrR, func() []func(string) { return cloneFns(&c.mu, &c.onStderr) }, nil)
	}
	go func() {
		werr := waitCmd(c.box, cmd)
		pipesDone := make(chan struct{})
		go func() {
			wg.Wait()
			close(pipesDone)
		}()
		if drain := spawnPipeDrainTimeout; drain <= 0 {
			<-pipesDone
		} else {
			timer := time.NewTimer(drain)
			select {
			case <-pipesDone:
				timer.Stop()
			case <-timer.C:
				if stdoutR != nil {
					_ = stdoutR.Close()
				}
				if stderrR != nil {
					_ = stderrR.Close()
				}
				select {
				case <-pipesDone:
				case <-time.After(500 * time.Millisecond):
				}
			}
		}
		if stdoutR != nil {
			_ = stdoutR.Close()
		}
		if stderrR != nil {
			_ = stderrR.Close()
		}
		c.mu.Lock()
		ts := c.termSignal
		code, sig := exitStatus(cmd, werr, ts)
		c.exitCode = code
		c.signalCode = sig
		c.exitFired = true
		c.closeFired = true
		unregisterManaged(c.Pid)
		releaseCmdBox(c.box, cmd)
		c.mu.Unlock()
		c.Stdin.Abort()
		dispatchExit(cloneFns(&c.mu, &c.onExit), code, sig)
		dispatchExit(cloneFns(&c.mu, &c.onClose), code, sig)
	}()
	return c
}

// Kill = child.kill(signal)（默认 SIGTERM）；返回是否送达，送达则 killed = true。
func (c *Child) Kill(signal string) bool {
	if signal == "" {
		signal = "SIGTERM"
	}
	c.mu.Lock()
	if c.cmd == nil || c.cmd.Process == nil || c.exitCode != nil {
		c.mu.Unlock()
		return false
	}
	proc := c.cmd.Process
	c.mu.Unlock()
	if err := killProcess(proc, signal); err != nil {
		return false
	}
	c.mu.Lock()
	c.killed = true
	c.termSignal = signal
	c.mu.Unlock()
	return true
}

// Decoder caches up to 3 incomplete trailing UTF-8 bytes across pipe Read chunks
// so multi-byte CJK/emoji sequences split across OS read boundaries never turn into U+FFFD.
type Decoder struct {
	pending    [4]byte
	pendingLen int
}

// DecodeStreamChunk decodes a streaming UTF-8 chunk while buffering any incomplete trailing
// multi-byte rune until the next chunk arrives (or flushing U+FFFD when eof is true).
func (d *Decoder) DecodeStreamChunk(b []byte, eof bool) string {
	var data []byte
	if d.pendingLen > 0 {
		data = make([]byte, d.pendingLen+len(b))
		copy(data, d.pending[:d.pendingLen])
		copy(data[d.pendingLen:], b)
		d.pendingLen = 0
	} else {
		data = b
	}
	if len(data) == 0 {
		return ""
	}
	if !eof {
		// Inspect up to the last 3 bytes for an incomplete UTF-8 lead/continuation sequence.
		start := len(data) - 3
		if start < 0 {
			start = 0
		}
		for i := len(data) - 1; i >= start; i-- {
			c := data[i]
			if c < 0x80 {
				break
			}
			if c >= 0xC0 {
				if !utf8.FullRune(data[i:]) {
					d.pendingLen = copy(d.pending[:], data[i:])
					data = data[:i]
				}
				break
			}
		}
	}
	if len(data) == 0 {
		return ""
	}
	return DecodeChunk(data)
}

// DecodeChunk = Buffer.toString('utf8')：WHATWG UTF-8 解码，非法序列按“最大子部分”换成 U+FFFD。
func DecodeChunk(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	var sb strings.Builder
	i := 0
	for i < len(b) {
		c := b[i]
		if c < 0x80 {
			sb.WriteByte(c)
			i++
			continue
		}
		need, lo, hi := 0, byte(0x80), byte(0xBF)
		switch {
		case c >= 0xC2 && c <= 0xDF:
			need = 1
		case c == 0xE0:
			need, lo = 2, 0xA0
		case c >= 0xE1 && c <= 0xEC, c == 0xEE, c == 0xEF:
			need = 2
		case c == 0xED:
			need, hi = 2, 0x9F
		case c == 0xF0:
			need, lo = 3, 0x90
		case c >= 0xF1 && c <= 0xF3:
			need = 3
		case c == 0xF4:
			need, hi = 3, 0x8F
		default:
			sb.WriteRune(utf8.RuneError)
			i++
			continue
		}
		j := i + 1
		ok := true
		for k := 0; k < need; k++ {
			if j >= len(b) {
				ok = false
				break
			}
			x := b[j]
			l, h := byte(0x80), byte(0xBF)
			if k == 0 {
				l, h = lo, hi
			}
			if x < l || x > h {
				ok = false
				break
			}
			j++
		}
		if ok {
			sb.Write(b[i:j])
		} else {
			sb.WriteRune(utf8.RuneError)
		}
		i = j
	}
	return sb.String()
}

var errENOENT = errors.New("ENOENT")

func envGet(env []string, key string, fold bool) (string, bool) {
	for i := len(env) - 1; i >= 0; i-- {
		kv := env[i]
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		if k == key || (fold && strings.EqualFold(k, key)) {
			return v, true
		}
	}
	return "", false
}

// LibuvEnv：给不走 Spawn、直接用 exec.Cmd 的调用方补上 Node child_process 在 Windows 上
// 自动注入的 libuv required_vars（其它平台原样返回）。
func LibuvEnv(env []string) []string { return libuvEnv(env) }

// parsePGIDPids 从 `ps -axo pid=,pgid=` 输出中解析属于指定进程组 pgid 的全部活跃进程 PID。
func parsePGIDPids(out string, pgid, selfPid int) []int {
	if pgid <= 1 {
		return nil
	}
	var pids []int
	seen := map[int]bool{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		p, err1 := strconv.Atoi(f[0])
		g, err2 := strconv.Atoi(f[1])
		if err1 != nil || err2 != nil || p <= 1 || p == selfPid || g != pgid || seen[p] {
			continue
		}
		seen[p] = true
		pids = append(pids, p)
	}
	return pids
}
