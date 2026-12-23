//go:build linux

package agents

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// readProcessesNative 直接遍历 /proc/<pid>（无 ps 子进程开销），采集 pgid 与 VmRSS+VmSwap。
func readProcessesNative() []RawProc {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	out := make([]RawProc, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		pidName := e.Name()
		pidInt, err := strconv.Atoi(pidName)
		if err != nil || pidInt <= 0 {
			continue
		}
		dir := "/proc/" + pidName
		statBytes, err := os.ReadFile(dir + "/stat")
		if err != nil {
			continue
		}
		st := parseLinuxProcStat(string(statBytes))
		if !st.OK {
			continue
		}
		var rss float64
		if statusBytes, err := os.ReadFile(dir + "/status"); err == nil {
			rss = parseLinuxProcStatusBytes(string(statusBytes))
		}
		name := st.Comm
		if commBytes, err := os.ReadFile(dir + "/comm"); err == nil {
			if c := strings.TrimSpace(string(commBytes)); c != "" {
				name = c
			}
		}
		var cmd string
		if cmdBytes, err := os.ReadFile(dir + "/cmdline"); err == nil && len(cmdBytes) > 0 {
			cmd = strings.TrimSpace(strings.ReplaceAll(string(cmdBytes), "\x00", " "))
			if parts := strings.Fields(cmd); len(parts) > 0 && name == "" {
				name = filepath.Base(parts[0])
			}
		}
		if cmd == "" {
			cmd = name
		}
		out = append(out, RawProc{
			Pid:       float64(pidInt),
			Ppid:      st.Ppid,
			Pgid:      st.Pgid,
			RSS:       rss,
			CPU:       st.CPU,
			StartTime: st.StartTime,
			Name:      name,
			Cmd:       cmd,
		})
	}
	return out
}
