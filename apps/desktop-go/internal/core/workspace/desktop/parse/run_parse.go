package parse

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ParseOptions：解析选项
type ParseOptions struct {
	TimeoutMs float64
	MaxBytes  int64
	MemoryMb  int // 子进程堆上限，默认 256（同 --max-old-space-size）
}

// ParseResult：ok=true 时带 Extracted 字段；否则 code/message
type ParseResult struct {
	OK bool `json:"ok"`
	Extracted
	Code    string `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
}

func (r ParseResult) MarshalJSON() ([]byte, error) {
	if r.OK {
		type ok struct {
			OK bool `json:"ok"`
			Extracted
		}
		return jsonMarshal(ok{true, r.Extracted})
	}
	return jsonMarshal(struct {
		OK      bool   `json:"ok"`
		Code    string `json:"code"`
		Message string `json:"message"`
	}{false, r.Code, r.Message})
}

// nodeFSErr：模拟 Node fs 错误的 code 与 message
func nodeFSErr(err error, syscall, p string) *Error {
	code, desc := "", ""
	switch {
	case errors.Is(err, fs.ErrNotExist):
		code, desc = "ENOENT", "no such file or directory"
	case errors.Is(err, fs.ErrPermission):
		code, desc = "EACCES", "permission denied"
	default:
		return parseErr(err.Error())
	}
	return &Error{code, fmt.Sprintf("%s: %s, %s '%s'", code, desc, syscall, p)}
}

var inlineTextExts = map[string]bool{
	".txt": true, ".md": true, ".markdown": true, ".mdx": true,
	".json": true, ".jsonl": true, ".yaml": true, ".yml": true, ".toml": true,
	".csv": true, ".tsv": true, ".log": true, ".xml": true,
	".html": true, ".htm": true, ".css": true, ".scss": true,
	".js": true, ".jsx": true, ".ts": true, ".tsx": true, ".mjs": true, ".cjs": true,
	".go": true, ".py": true, ".rs": true, ".java": true, ".kt": true,
	".c": true, ".h": true, ".cpp": true, ".hpp": true, ".cs": true,
	".rb": true, ".php": true, ".sh": true, ".bash": true, ".zsh": true, ".ps1": true,
	".sql": true, ".ini": true, ".cfg": true, ".conf": true, ".env": true,
}

const maxInlineTextBytes = 8 << 20

func needsIsolatedWorker(filePath string, size int64, opts ParseOptions) bool {
	if size > maxInlineTextBytes {
		return true
	}
	if opts.MemoryMb > 0 && size > int64(opts.MemoryMb)<<20 {
		return true
	}
	ext := strings.ToLower(filepath.Ext(filePath))
	return !inlineTextExts[ext]
}

// ParseFile：解析文件（worker 语义：先校验是文件、大小，再超时内解析）
func ParseFile(filePath string, opts ParseOptions) ParseResult {
	timeout := opts.TimeoutMs
	if timeout == 0 {
		timeout = 20_000
	}
	maxBytes := opts.MaxBytes
	if maxBytes == 0 {
		maxBytes = 50 * 1024 * 1024
	}
	st, statErr := os.Stat(filePath)
	if statErr != nil {
		e := nodeFSErr(statErr, "stat", filePath)
		return ParseResult{Code: e.Code, Message: e.Message}
	}
	if !st.Mode().IsRegular() {
		return ParseResult{Code: "not_file", Message: "不是文件"}
	}
	if st.Size() > maxBytes {
		return ParseResult{Code: "too_large", Message: "文件过大（" + strconv.FormatInt(st.Size(), 10) + " 字节）"}
	}
	if WorkerAvailable() && needsIsolatedWorker(filePath, st.Size(), opts) {
		mem := opts.MemoryMb
		if mem == 0 {
			mem = 256
		}
		return parseInWorker(filePath, maxBytes, mem, timeout)
	}
	ch := make(chan ParseResult, 1)
	go func() {
		defer func() {
			if v := recover(); v != nil {
				if e, ok := v.(*Error); ok {
					ch <- ParseResult{Code: e.Code, Message: e.Message}
					return
				}
				ch <- ParseResult{Code: "crashed", Message: "解析进程异常退出（1），可能超出内存限制"}
			}
		}()
		st, err := os.Stat(filePath)
		if err != nil {
			panic(nodeFSErr(err, "stat", filePath))
		}
		if !st.Mode().IsRegular() {
			panic(&Error{"not_file", "不是文件"})
		}
		if st.Size() > maxBytes {
			panic(&Error{"too_large", "文件过大（" + strconv.FormatInt(st.Size(), 10) + " 字节）"})
		}
		buf, err := os.ReadFile(filePath)
		if err != nil {
			panic(nodeFSErr(err, "open", filePath))
		}
		ch <- ParseResult{OK: true, Extracted: Extract(buf, filePath)}
	}()
	timer := time.NewTimer(time.Duration(timeout * float64(time.Millisecond)))
	defer timer.Stop()
	select {
	case r := <-ch:
		return r
	case <-timer.C:
		return ParseResult{Code: "timeout", Message: "解析超时（" + strconv.FormatFloat(timeout/1000, 'f', -1, 64) + "s）"}
	}
}
