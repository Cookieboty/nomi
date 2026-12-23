// Package procbox 提供跨平台子进程原生沙箱封装。
//
// Windows 下组合 Job Object（进程树强杀、活跃进程上限、作业内存上限、UI/剪贴板限制）
// 与 Restricted Token（禁用高危特权、管理员 SID 转 deny-only）并以 CREATE_SUSPENDED
// 零竞态挂起入组；非 Windows 平台为透明直通包装（各平台自身的路径/FS 隔离由上层负责）。
package procbox

import (
	"strconv"
	"strings"
	"sync"
)

// Profile 定义进程沙箱隔离档位。
type Profile string

const (
	// ProfileStrict 适用于代码执行、文件解析等不可信/独立计算 worker：
	// 开启全 8 项 UI 隔离，并施加更严格的活跃进程数与作业内存上限。
	ProfileStrict Profile = "strict"

	// ProfileCLI 适用于 Agent CLI、shell、MCP stdio 等子进程：
	// 保留剪贴板与句柄访问，开启 5 项系统级 UI 隔离与活跃进程数上限。
	ProfileCLI Profile = "cli"
)

// Windows Job Object / UI Restriction / Restricted Token 标志常量（与 Win32 API 一致）。
const (
	JobLimitActiveProcess           uint32 = 0x00000008
	JobLimitProcessMemory           uint32 = 0x00000100
	JobLimitJobMemory               uint32 = 0x00000200
	JobLimitDieOnUnhandledException uint32 = 0x00000400
	JobLimitBreakawayOK             uint32 = 0x00000800
	JobLimitSilentBreakawayOK       uint32 = 0x00001000
	JobLimitKillOnJobClose          uint32 = 0x00002000

	UILimitHandles          uint32 = 0x00000001
	UILimitReadClipboard    uint32 = 0x00000002
	UILimitWriteClipboard   uint32 = 0x00000004
	UILimitSystemParameters uint32 = 0x00000008
	UILimitDisplaySettings  uint32 = 0x00000010
	UILimitGlobalAtoms      uint32 = 0x00000020
	UILimitDesktop          uint32 = 0x00000040
	UILimitExitWindows      uint32 = 0x00000080

	TokenDisableMaxPrivilege uint32 = 0x00000001
	TokenSandboxInert        uint32 = 0x00000002
	TokenLuaToken            uint32 = 0x00000004
)

const (
	defaultStrictMaxProcesses uint32  = 16
	defaultStrictMemoryBytes  uintptr = 512 << 20 // 512 MiB
	defaultCLIMaxProcesses    uint32  = 256

	cliMinMemoryBytes      uint64 = 4 << 30
	cliMaxMemoryBytes      uint64 = 16 << 30
	cliFallbackMemoryBytes uint64 = 8 << 30
	cliEnvMinMemoryBytes   uint64 = 512 << 20

	cliTotalMinBudgetBytes uint64 = 6 << 30
	cliTotalMaxReserve     uint64 = 4 << 30
	cliLinuxMaxSwapBytes   uint64 = 2 << 30
	minLinuxTasksMax       uint32 = 64
)

// ComputeTotalCLIMemoryBytes 根据宿主机物理内存与环境变量 NOMI_CLI_TOTAL_MEMORY_MB
// 计算全部托管 CLI 进程树合计内存总预算。返回 0 表示显式禁用。
func ComputeTotalCLIMemoryBytes(totalPhys uint64, envMB string) uintptr {
	maxPtr := uint64(^uintptr(0))
	clampPtr := func(v uint64) uintptr {
		if v > maxPtr {
			return uintptr(maxPtr)
		}
		return uintptr(v)
	}
	s := strings.ToLower(strings.TrimSpace(envMB))
	switch s {
	case "0", "off", "none", "unlimited":
		return 0
	}
	if s != "" {
		if mb, err := strconv.ParseUint(s, 10, 64); err == nil && mb > 0 {
			var bytes uint64
			if mb > (^uint64(0))>>20 {
				bytes = ^uint64(0)
			} else {
				bytes = mb << 20
			}
			if bytes < cliEnvMinMemoryBytes {
				bytes = cliEnvMinMemoryBytes
			}
			if totalPhys > 0 && bytes > totalPhys {
				bytes = totalPhys
			}
			return clampPtr(bytes)
		}
	}
	if totalPhys == 0 {
		return clampPtr(cliTotalMinBudgetBytes)
	}
	bytes := totalPhys * 65 / 100
	if bytes < cliTotalMinBudgetBytes {
		bytes = cliTotalMinBudgetBytes
	}
	if totalPhys > cliTotalMaxReserve {
		if capBytes := totalPhys - cliTotalMaxReserve; bytes > capBytes {
			bytes = capBytes
		}
	} else {
		capBytes := totalPhys * 75 / 100
		if bytes > capBytes {
			bytes = capBytes
		}
	}
	return clampPtr(bytes)
}

// ComputeCLIMemoryBytes 根据宿主机物理内存与环境变量 NOMI_CLI_MAX_MEMORY_MB 计算 CLI 进程树作业内存上限。
// 返回 0 表示显式禁用（off/none/unlimited/0）。
func ComputeCLIMemoryBytes(totalPhys uint64, envMB string) uintptr {
	maxPtr := uint64(^uintptr(0))
	clampPtr := func(v uint64) uintptr {
		if v > maxPtr {
			return uintptr(maxPtr)
		}
		return uintptr(v)
	}

	s := strings.ToLower(strings.TrimSpace(envMB))
	switch s {
	case "0", "off", "none", "unlimited":
		return 0
	}
	if s != "" {
		if mb, err := strconv.ParseUint(s, 10, 64); err == nil && mb > 0 {
			var bytes uint64
			if mb > (^uint64(0))>>20 {
				bytes = ^uint64(0)
			} else {
				bytes = mb << 20
			}
			if bytes < cliEnvMinMemoryBytes {
				bytes = cliEnvMinMemoryBytes
			}
			if totalPhys > 0 && bytes > totalPhys {
				bytes = totalPhys
			}
			return clampPtr(bytes)
		}
	}

	var bytes uint64
	if totalPhys == 0 {
		bytes = cliFallbackMemoryBytes
	} else {
		bytes = totalPhys / 2
		if bytes < cliMinMemoryBytes {
			bytes = cliMinMemoryBytes
		}
		capPhys := totalPhys - totalPhys/4
		if bytes > capPhys {
			bytes = capPhys
		}
		if bytes > cliMaxMemoryBytes {
			bytes = cliMaxMemoryBytes
		}
	}
	return clampPtr(bytes)
}

// Config 是 Box 的隔离配置。
type Config struct {
	Profile         Profile
	MaxProcesses    uint32
	JobMemoryBytes  uintptr
	SwapMemoryBytes uintptr // 可选：Linux cgroup MemorySwapMax（0 表示默认 min(MemoryMax/4, 2 GiB)）
	UnitPrefix      string  // 可选：Linux systemd scope 命名前缀（默认 "nomi-cli"）
	// Backend 预留未来隔离后端扩展点（空 = 原生平台隔离；未来可扩展 docker / microvm 等）。
	Backend string
}

// BuildLinuxScopeArgs 构造单任务独立的 systemd-run --user --scope 参数。
// 遵循 OOMPolicy=continue（避免单任务 OOM 连坐杀掉全部其他终端，参考 stablyai/orca #28320）
// 与独立 TasksMax / MemorySwapMax（防止 fork 炸弹与写爆 Swap）。
func BuildLinuxScopeArgs(unitName string, cfg Config, origPath string, origArgs []string) []string {
	maxProcs := cfg.MaxProcesses
	if maxProcs == 0 {
		if cfg.Profile == ProfileStrict {
			maxProcs = defaultStrictMaxProcesses
		} else {
			maxProcs = defaultCLIMaxProcesses
		}
	}
	mem := cfg.JobMemoryBytes
	if mem == 0 && (cfg.Profile == "" || cfg.Profile == ProfileStrict) {
		mem = defaultStrictMemoryBytes
	}
	args := []string{
		"--user", "--scope", "--quiet", "--collect",
		"--unit=" + unitName,
		"-p", "OOMPolicy=continue",
	}
	if mem > 0 {
		args = append(args, "-p", "MemoryMax="+strconv.FormatUint(uint64(mem), 10))
		swap := uint64(cfg.SwapMemoryBytes)
		if swap == 0 {
			swap = uint64(mem) / 4
			if swap > cliLinuxMaxSwapBytes {
				swap = cliLinuxMaxSwapBytes
			}
		}
		args = append(args, "-p", "MemorySwapMax="+strconv.FormatUint(swap, 10))
	}
	tasksMax := maxProcs
	if tasksMax > 0 && tasksMax < minLinuxTasksMax {
		tasksMax = minLinuxTasksMax
	}
	if tasksMax > 0 {
		args = append(args, "-p", "TasksMax="+strconv.FormatUint(uint64(tasksMax), 10))
	}
	args = append(args, "--", origPath)
	args = append(args, origArgs...)
	return args
}

// WindowsPolicy 是纯函数 BuildWindowsPolicy 计算出的 Windows 沙箱策略，
// 供 box_windows.go 应用到 Job Object 与 Restricted Token，也供跨平台单测验证。
type WindowsPolicy struct {
	Profile              Profile
	JobLimitFlags        uint32
	UIRestrictionFlags   uint32
	ActiveProcessLimit   uint32
	ProcessMemoryBytes   uintptr
	JobMemoryBytes       uintptr
	RestrictedTokenFlags uint32
}

// BuildWindowsPolicy 根据 Config 纯计算 Windows 沙箱策略（无任何 OS 系统调用）。
func BuildWindowsPolicy(cfg Config) WindowsPolicy {
	prof := cfg.Profile
	if prof == "" {
		prof = ProfileStrict
	}

	p := WindowsPolicy{
		Profile:              prof,
		JobLimitFlags:        JobLimitKillOnJobClose | JobLimitDieOnUnhandledException,
		RestrictedTokenFlags: TokenDisableMaxPrivilege | TokenLuaToken,
	}

	switch prof {
	case ProfileCLI:
		maxProc := cfg.MaxProcesses
		if maxProc == 0 {
			maxProc = defaultCLIMaxProcesses
		}
		p.ActiveProcessLimit = maxProc
		p.JobLimitFlags |= JobLimitActiveProcess
		if cfg.JobMemoryBytes > 0 {
			p.JobMemoryBytes = cfg.JobMemoryBytes
			p.JobLimitFlags |= JobLimitJobMemory
			if procMem := (cfg.JobMemoryBytes / 4) * 3; procMem > 0 {
				p.ProcessMemoryBytes = procMem
				p.JobLimitFlags |= JobLimitProcessMemory
			}
		}
		p.UIRestrictionFlags = UILimitSystemParameters |
			UILimitDisplaySettings |
			UILimitGlobalAtoms |
			UILimitDesktop |
			UILimitExitWindows
	default: // ProfileStrict 及未知档位均按最严格策略收敛（fail-closed）
		maxProc := cfg.MaxProcesses
		if maxProc == 0 {
			maxProc = defaultStrictMaxProcesses
		}
		p.ActiveProcessLimit = maxProc
		p.JobLimitFlags |= JobLimitActiveProcess

		mem := cfg.JobMemoryBytes
		if mem == 0 {
			mem = defaultStrictMemoryBytes
		}
		p.JobMemoryBytes = mem
		p.JobLimitFlags |= JobLimitJobMemory

		p.UIRestrictionFlags = UILimitHandles |
			UILimitReadClipboard |
			UILimitWriteClipboard |
			UILimitSystemParameters |
			UILimitDisplaySettings |
			UILimitGlobalAtoms |
			UILimitDesktop |
			UILimitExitWindows
	}

	return p
}

// Box 封装跨平台子进程隔离容器。
type Box struct {
	cfg    Config
	policy WindowsPolicy

	mu sync.Mutex
	platformState
}

// New 创建进程沙箱容器。
func New(cfg Config) *Box {
	return &Box{
		cfg:    cfg,
		policy: BuildWindowsPolicy(cfg),
	}
}

// Policy 返回计算后的 Windows 策略。
func (b *Box) Policy() WindowsPolicy {
	return b.policy
}
