package terminal

import (
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/sshremote"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/procbox"
)

// OpenTarget opens a local directory or ssh:// project URI in an OS terminal window.
func OpenTarget(dir string) error {
	if sshremote.IsURI(dir) {
		p, err := sshremote.ParseURI(dir)
		if err != nil {
			return err
		}
		return OpenSSHAt(p.Host, p.User, p.Port, p.RemotePath)
	}
	return OpenAt(dir)
}

// OpenSSHAt opens an OS terminal window running ssh into the given remote POSIX directory.
func OpenSSHAt(host, user string, port int, remotePath string) error {
	return openSSHAt(runtime.GOOS, host, user, port, remotePath, exec.LookPath, start)
}

func sshShellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func openSSHAt(goos, host, user string, port int, remotePath string, look func(string) (string, error), run func(*exec.Cmd) error) error {
	target := strings.TrimSpace(host)
	if u := strings.TrimSpace(user); u != "" {
		target = u + "@" + target
	}
	sshArgs := []string{}
	if port > 0 && port != 22 {
		sshArgs = append(sshArgs, "-p", fmt.Sprintf("%d", port))
	}
	if remotePath == "" {
		remotePath = "/"
	}
	remoteCmd := fmt.Sprintf(`cd -- %s 2>/dev/null || cd "$HOME"; exec "${SHELL:-/bin/sh}" -l`, sshShellQuote(remotePath))
	sshArgs = append(sshArgs, "-t", target, remoteCmd)

	switch goos {
	case "darwin":
		full := "ssh"
		for _, a := range sshArgs {
			full += " " + sshShellQuote(a)
		}
		script := fmt.Sprintf(`tell application "Terminal" to do script %q`, full)
		_ = run(exec.Command("osascript", "-e", script))
		return run(exec.Command("open", "-a", "Terminal"))
	case "windows":
		if wt, err := look("wt.exe"); err == nil {
			return run(exec.Command(wt, append([]string{"ssh"}, sshArgs...)...))
		}
		c := exec.Command("cmd.exe", append([]string{"/c", "start", "", "ssh"}, sshArgs...)...)
		procbox.HideWindow(c)
		return run(c)
	default:
		for _, t := range []struct {
			bin  string
			args []string
		}{
			{"x-terminal-emulator", append([]string{"-e", "ssh"}, sshArgs...)},
			{"gnome-terminal", append([]string{"--", "ssh"}, sshArgs...)},
			{"konsole", append([]string{"-e", "ssh"}, sshArgs...)},
			{"xfce4-terminal", []string{"-e", "ssh " + strings.Join(sshArgs, " ")}},
			{"xterm", append([]string{"-e", "ssh"}, sshArgs...)},
		} {
			p, err := look(t.bin)
			if err != nil {
				continue
			}
			return run(exec.Command(p, t.args...))
		}
		return ErrNoTerminal
	}
}

// ErrNoTerminal：本机找不到能打开的终端程序（Linux 上没装常见的终端）
var ErrNoTerminal = errors.New("TERMINAL_NOT_FOUND")

// OpenAt：在 dir 打开一个新的终端窗口（会话里的「在终端打开当前项目」快捷键）。dir 由调用方先校验过。
// macOS 用系统自带的「终端」；Windows 有 Windows Terminal（wt）就用它，否则开 PowerShell；
// Linux 依次试 x-terminal-emulator / gnome-terminal / konsole / xfce4-terminal / xterm。只启动、不等它退出。
func OpenAt(dir string) error {
	return openAt(runtime.GOOS, dir, exec.LookPath, start)
}

func start(c *exec.Cmd) error {
	if err := c.Start(); err != nil {
		return err
	}
	go func() { _ = c.Wait() }() // 收掉子进程，不留僵尸
	return nil
}

// openAt：按平台拼出启动命令（拆出来便于测试）
func openAt(goos, dir string, look func(string) (string, error), run func(*exec.Cmd) error) error {
	switch goos {
	case "darwin":
		return run(exec.Command("open", "-a", "Terminal", dir))
	case "windows":
		if wt, err := look("wt.exe"); err == nil {
			return run(exec.Command(wt, "-d", dir))
		}
		// start 起一个独立的 PowerShell 窗口；/D 设它的工作目录（cmd 本身不弹窗）
		c := exec.Command("cmd.exe", "/c", "start", "", "/D", dir, "powershell.exe", "-NoExit")
		procbox.HideWindow(c)
		return run(c)
	default:
		for _, t := range []struct {
			bin  string
			args []string
		}{
			{"x-terminal-emulator", nil},
			{"gnome-terminal", []string{"--working-directory=" + dir}},
			{"konsole", []string{"--workdir", dir}},
			{"xfce4-terminal", []string{"--working-directory=" + dir}},
			{"xterm", nil},
		} {
			p, err := look(t.bin)
			if err != nil {
				continue
			}
			c := exec.Command(p, t.args...)
			c.Dir = dir
			return run(c)
		}
		return ErrNoTerminal
	}
}
