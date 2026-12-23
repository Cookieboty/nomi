package agents

import (
	"strconv"
	"strings"
)

type linuxStatFields struct {
	Comm      string
	Ppid      float64
	Pgid      float64
	CPU       float64
	StartTime uint64
	OK        bool
}

// parseLinuxProcStat 解析 /proc/<pid>/stat（comm 可含空格和右括号，按最后一个 ')' 切分）。
// 第二个字段起为 state(0), ppid(1), pgrp(2), ..., utime(11), stime(12), ..., starttime(19)。
func parseLinuxProcStat(stat string) linuxStatFields {
	start := strings.IndexByte(stat, '(')
	end := strings.LastIndexByte(stat, ')')
	if end < 0 {
		return linuxStatFields{}
	}
	var out linuxStatFields
	if start >= 0 && start < end {
		out.Comm = stat[start+1 : end]
	}
	fields := strings.Fields(stat[end+1:])
	if len(fields) < 3 {
		return out
	}
	out.Ppid, _ = strconv.ParseFloat(fields[1], 64)
	out.Pgid, _ = strconv.ParseFloat(fields[2], 64)
	out.OK = true
	if len(fields) > 12 {
		utime, _ := strconv.ParseFloat(fields[11], 64)
		stime, _ := strconv.ParseFloat(fields[12], 64)
		out.CPU = (utime + stime) / 100.0
	}
	if len(fields) > 19 {
		out.StartTime, _ = strconv.ParseUint(fields[19], 10, 64)
	}
	return out
}

// parseLinuxProcStatusBytes 解析 /proc/<pid>/status 中的 VmRSS + VmSwap（单位 kB）并转为字节。
func parseLinuxProcStatusBytes(status string) float64 {
	var vmRSSKB, vmSwapKB float64
	for _, line := range strings.Split(status, "\n") {
		if val, ok := strings.CutPrefix(line, "VmRSS:"); ok {
			vmRSSKB = parseFirstKB(val)
		} else if val, ok := strings.CutPrefix(line, "VmSwap:"); ok {
			vmSwapKB = parseFirstKB(val)
		}
	}
	return (vmRSSKB + vmSwapKB) * 1024
}

func parseFirstKB(s string) float64 {
	f := strings.Fields(s)
	if len(f) == 0 {
		return 0
	}
	v, err := strconv.ParseFloat(f[0], 64)
	if err != nil || v < 0 {
		return 0
	}
	return v
}
