//go:build darwin && cgo

package agents

/*
#include <libproc.h>
#include <sys/proc_info.h>
#include <sys/resource.h>
#include <sys/sysctl.h>
#include <mach/mach_time.h>
#include <stdlib.h>
#include <string.h>

// 一个进程的父进程、物理内存占用（优先 ri_phys_footprint，含压缩内存与 Swap，读不到时回退 pti_resident_size）、
// 累计 CPU（纳秒）、可执行文件路径；读不到的字段留 0 / 空。
// 返回 0 = 至少拿到了父进程（进程还在）。
static int nomi_proc_info(int pid, int *ppid, int *pgid, unsigned long long *rss, unsigned long long *cpuNs, unsigned long long *started,
                          char *path, int pathLen, char *name, int nameLen) {
	struct proc_bsdshortinfo sb;
	*ppid = 0; *pgid = 0; *rss = 0; *cpuNs = 0; *started = 0; path[0] = 0; name[0] = 0;
	if (proc_pidinfo(pid, PROC_PIDT_SHORTBSDINFO, 1, &sb, sizeof(sb)) != sizeof(sb)) return -1;
	*ppid = (int)sb.pbsi_ppid;
	*pgid = (int)sb.pbsi_pgid;
	strlcpy(name, sb.pbsi_comm, nameLen);
	struct proc_bsdinfo bi;
	if (proc_pidinfo(pid, PROC_PIDTBSDINFO, 0, &bi, sizeof(bi)) == sizeof(bi)) {
		*started = (unsigned long long)bi.pbi_start_tvsec * 1000000ULL + (unsigned long long)bi.pbi_start_tvusec;
	}
	struct proc_taskinfo ti;
	if (proc_pidinfo(pid, PROC_PIDTASKINFO, 0, &ti, sizeof(ti)) == sizeof(ti)) {
		static mach_timebase_info_data_t tb;
		if (tb.denom == 0) mach_timebase_info(&tb);
		*rss = ti.pti_resident_size;
		// pti_total_* 是 mach 时钟数（Apple 芯片上不是纳秒），按时基换算
		*cpuNs = (ti.pti_total_user + ti.pti_total_system) * tb.numer / tb.denom;
	}
	// 与活动监视器「内存」/ top MEM / Jetsam 同源：包含匿名内存、压缩内存与 Swap，避免压缩后误读为几 MB。
	struct rusage_info_v4 ru;
	if (proc_pid_rusage(pid, RUSAGE_INFO_V4, (rusage_info_t *)&ru) == 0 && ru.ri_phys_footprint > 0) {
		*rss = ru.ri_phys_footprint;
	}
	if (proc_pidpath(pid, path, pathLen) <= 0) path[0] = 0;
	return 0;
}

static int nomi_argmax(void) {
	static int argmax = 0;
	if (argmax == 0) {
		int m[2] = {CTL_KERN, KERN_ARGMAX};
		size_t sz = sizeof(argmax);
		if (sysctl(m, 2, &argmax, &sz, NULL, 0) != 0 || argmax <= 0) argmax = 1 << 18;
	}
	return argmax;
}

// 命令行（KERN_PROCARGS2：argc + 可执行路径 + 若干 \0 + argv[0..argc)），参数之间用空格接起来。
// 返回写入的字节数；读不到（别的用户的进程等）返回 -1。复用外部分配的 argBuf 避免每个 PID 重复 malloc/free。
static int nomi_proc_args(int pid, char *argBuf, int argBufSize, char *out, int outLen) {
	int mib[3] = {CTL_KERN, KERN_PROCARGS2, pid};
	size_t size = (size_t)argBufSize;
	if (sysctl(mib, 3, argBuf, &size, NULL, 0) != 0 || size < sizeof(int)) return -1;
	int argc; memcpy(&argc, argBuf, sizeof(int));
	char *p = argBuf + sizeof(int), *end = argBuf + size;
	while (p < end && *p) p++;          // 可执行文件路径
	while (p < end && !*p) p++;         // 填充的 \0
	int n = 0;
	for (int i = 0; i < argc && p < end; i++) {
		size_t l = strnlen(p, end - p);
		if (n > 0 && n < outLen - 1) out[n++] = ' ';
		size_t c = l < (size_t)(outLen - 1 - n) ? l : (size_t)(outLen - 1 - n);
		memcpy(out + n, p, c); n += (int)c;
		p += l + 1;
	}
	out[n] = 0;
	return n;
}
*/
import "C"

import (
	"path/filepath"
	"unsafe"
)

// readProcessesNative：用 libproc / sysctl 直接读进程表（不起 ps 子进程）；nil = 读不到，调用方退回 ps。
// 内存优先取 proc_pid_rusage 的 ri_phys_footprint（含压缩与 Swap），无权限读取时回退 pti_resident_size。
// 字段与 ps 的 pid / ppid / rss / time / comm / args 对应：Name = 可执行文件名（读不到路径时用内核记的短名），
// Cmd = 完整命令行（读不到参数时用可执行文件路径，再不行用 Name）。
func readProcessesNative() []RawProc {
	n := C.proc_listallpids(nil, 0)
	if n <= 0 {
		return nil
	}
	pids := make([]C.int, int(n)+64)
	n = C.proc_listallpids(unsafe.Pointer(&pids[0]), C.int(len(pids))*C.int(unsafe.Sizeof(pids[0])))
	if n <= 0 {
		return nil
	}
	const pathLen, nameLen, argsLen = 4096, 64, 8192
	argMax := C.nomi_argmax()
	argBuf := (*C.char)(C.malloc(C.size_t(argMax)))
	path := (*C.char)(C.malloc(pathLen))
	name := (*C.char)(C.malloc(nameLen))
	args := (*C.char)(C.malloc(argsLen))
	defer C.free(unsafe.Pointer(argBuf))
	defer C.free(unsafe.Pointer(path))
	defer C.free(unsafe.Pointer(name))
	defer C.free(unsafe.Pointer(args))
	out := make([]RawProc, 0, int(n))
	for _, pid := range pids[:int(n)] {
		if pid <= 0 {
			continue
		}
		var ppid, pgid C.int
		var rss, cpuNs, started C.ulonglong
		if C.nomi_proc_info(pid, &ppid, &pgid, &rss, &cpuNs, &started, path, pathLen, name, nameLen) != 0 {
			continue // 进程刚退出
		}
		p := RawProc{Pid: float64(pid), Ppid: float64(ppid), Pgid: float64(pgid), RSS: float64(rss), CPU: float64(cpuNs) / 1e9, StartTime: uint64(started)}
		exe := C.GoString(path)
		if exe != "" {
			p.Name = filepath.Base(exe)
		} else {
			p.Name = C.GoString(name)
		}
		switch {
		case C.nomi_proc_args(pid, argBuf, argMax, args, argsLen) > 0:
			p.Cmd = C.GoString(args)
		case exe != "": // 别的用户的进程读不到参数：同 ps，至少给出可执行文件路径
			p.Cmd = exe
		default:
			p.Cmd = p.Name
		}
		out = append(out, p)
	}
	return out
}
