//go:build linux

package procbox

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

var (
	systemdProbeOnce  sync.Once
	systemdScopeReady bool
	systemdUnitSeq    atomic.Uint64
)

type platformState struct {
	cmd      *exec.Cmd
	unitName string
}

// DefaultCLIMemoryBytes 在 Linux 下读取 /proc/meminfo 的 MemTotal 计算单个 CLI 进程树上限。
func DefaultCLIMemoryBytes() uintptr {
	var totalPhys uint64
	if b, err := os.ReadFile("/proc/meminfo"); err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			if rest, ok := strings.CutPrefix(line, "MemTotal:"); ok {
				f := strings.Fields(rest)
				if len(f) > 0 {
					if kb, err := strconv.ParseUint(f[0], 10, 64); err == nil {
						totalPhys = kb * 1024
					}
				}
				break
			}
		}
	}
	return ComputeCLIMemoryBytes(totalPhys, os.Getenv("NOMI_CLI_MAX_MEMORY_MB"))
}

func linuxScopeAvailable() bool {
	systemdProbeOnce.Do(func() {
		if strings.TrimSpace(os.Getenv("NOMI_LINUX_CGROUP")) == "0" {
			return
		}
		if _, err := exec.LookPath("systemd-run"); err != nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "systemd-run", "--user", "--scope", "--quiet", "--collect", "--", "true")
		if err := cmd.Run(); err == nil {
			systemdScopeReady = true
		}
	})
	return systemdScopeReady
}

func canWrapLinuxExec(cmd *exec.Cmd) bool {
	if cmd == nil || cmd.Err != nil || cmd.Path == "" {
		return false
	}
	p := cmd.Path
	if !filepath.IsAbs(p) {
		if strings.Contains(p, "/") {
			if cmd.Dir != "" {
				p = filepath.Join(cmd.Dir, p)
			}
		} else {
			resolved, err := exec.LookPath(p)
			if err != nil {
				return false
			}
			p = resolved
		}
	}
	st, err := os.Stat(p)
	if err != nil || !st.Mode().IsRegular() || st.Mode()&0o111 == 0 {
		return false
	}
	f, err := os.Open(p)
	if err != nil {
		return false
	}
	defer f.Close()
	var hdr [4]byte
	n, _ := f.Read(hdr[:])
	if n >= 4 && hdr[0] == 0x7f && hdr[1] == 'E' && hdr[2] == 'L' && hdr[3] == 'F' {
		return true
	}
	return n >= 2 && hdr[0] == '#' && hdr[1] == '!'
}

func (b *Box) wrapLinuxScope(cmd *exec.Cmd) string {
	if cmd == nil || b.cfg.JobMemoryBytes == 0 || !canWrapLinuxExec(cmd) || !linuxScopeAvailable() {
		return ""
	}
	systemdRun, err := exec.LookPath("systemd-run")
	if err != nil {
		return ""
	}
	prefix := b.cfg.UnitPrefix
	if prefix == "" {
		prefix = "nomi-cli"
	}
	unitName := fmt.Sprintf("%s-%d-%d.scope", prefix, os.Getpid(), systemdUnitSeq.Add(1))
	var origArgs []string
	if len(cmd.Args) > 1 {
		origArgs = cmd.Args[1:]
	}
	scopeArgs := BuildLinuxScopeArgs(unitName, b.cfg, cmd.Path, origArgs)
	cmd.Path = systemdRun
	cmd.Args = append([]string{systemdRun}, scopeArgs...)
	return unitName
}

// Start 在 Linux 下优先以单任务独立的 systemd-run --user --scope 启动（含 OOMPolicy=continue）；
// 不可用时平滑退回直接启动（不设 Pdeathsig 以免 Go 回收 OS 线程误杀正常 CLI）。
func (b *Box) Start(cmd *exec.Cmd) error {
	if cmd == nil {
		return errors.New("procbox: nil cmd")
	}
	unit := b.wrapLinuxScope(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	b.mu.Lock()
	b.cmd = cmd
	b.unitName = unit
	b.mu.Unlock()
	return nil
}

// StartFactory 在 Linux 下构建并以可选独立 systemd scope 启动子进程。
func (b *Box) StartFactory(build func() (*exec.Cmd, error)) (*exec.Cmd, error) {
	if build == nil {
		return nil, errors.New("procbox: nil cmd builder")
	}
	cmd, err := build()
	if err != nil {
		return nil, err
	}
	if err := b.Start(cmd); err != nil {
		return nil, err
	}
	return cmd, nil
}

// Wait 等待启动的命令结束。
func (b *Box) Wait() error {
	b.mu.Lock()
	cmd := b.cmd
	b.mu.Unlock()
	if cmd == nil {
		return errors.New("procbox: not started")
	}
	return cmd.Wait()
}

// Terminate 终止进程树：若运行在独立 systemd scope 中，通过 systemctl --user kill 彻底清组，
// 同时兜底对进程组发 SIGKILL。
func (b *Box) Terminate() error {
	b.mu.Lock()
	cmd := b.cmd
	unit := b.unitName
	b.mu.Unlock()
	var err error
	if unit != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		killCmd := exec.CommandContext(ctx, "systemctl", "--user", "kill", "--signal=SIGKILL", unit)
		err = killCmd.Run()
		cancel()
	}
	if cmd != nil && cmd.Process != nil && cmd.Process.Pid > 1 {
		if kerr := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); kerr != nil {
			_ = cmd.Process.Kill()
			if err == nil {
				err = kerr
			}
		} else {
			err = nil
		}
	}
	return err
}

// Close 在 Linux 下无需额外句柄关闭（scope 带 --collect 自动回收）。
func (b *Box) Close() error { return nil }

// ProcessIDs 在 Linux 下返回 nil（由 agents/nodeproc 按进程组枚举）。
func (b *Box) ProcessIDs() []int { return nil }
