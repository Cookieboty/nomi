package computer

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

// RunCommandWithEnv 以指定环境变量执行命令，隐藏 Windows 控制台并返回合并输出与退出码。
func RunCommandWithEnv(ctx context.Context, argv, env []string) (string, int, error) {
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	HideConsole(cmd)
	cmd.Env = env
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return out.String(), ee.ExitCode(), nil
	}
	if err != nil {
		return out.String(), -1, err
	}
	return out.String(), 0, nil
}

// ResolveBinary 按 NOMI_AGENT_DESKTOP → NOMI_RESOURCES → fallbackOnPath 顺序定位 agent-desktop。
func ResolveBinary(fallbackOnPath func(name string) string) string {
	name := "agent-desktop"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	exists := func(p string) bool {
		fi, err := os.Stat(p)
		return err == nil && !fi.IsDir()
	}
	if p := os.Getenv("NOMI_AGENT_DESKTOP"); p != "" && exists(p) {
		return p
	}
	if res := os.Getenv("NOMI_RESOURCES"); res != "" {
		if p := filepath.Join(res, "agent-desktop", name); exists(p) {
			return p
		}
	}
	if fallbackOnPath == nil {
		return ""
	}
	return fallbackOnPath("agent-desktop")
}
