package mcpserve

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime/debug"
	"sync"
	"time"
)

// BridgeFlag：Nomi 可执行文件以 `--computer-mcp <token 文件>` 启动时只做 stdio ↔ HTTP 转发（不起界面）
const BridgeFlag = "--computer-mcp"

// ContextServerName：Nomi 上下文桥（记忆 + 知识库）在 agent 里看到的 MCP 服务器名
const ContextServerName = "nomi-context"

// ContextBridgeFlag：Nomi 可执行文件以 `--context-mcp <token 文件>` 启动时转发记忆与知识库 MCP 请求
const ContextBridgeFlag = "--context-mcp"

// SwarmServerName：Nomi 蜂群协作桥在 agent 里看到的 MCP 服务器名
const SwarmServerName = "nomi-swarm"

// SwarmBridgeFlag：Nomi 可执行文件以 `--swarm-mcp <token 文件>` 启动时转发蜂群消息板 MCP 请求
const SwarmBridgeFlag = "--swarm-mcp"

type bridgeWatchOptions struct {
	interval time.Duration
	origPPID int
	ppidFn   func() int
	statFn   func(string) (os.FileInfo, error)
}

func shouldExitOrphaned(tokenFile string, watch *bridgeWatchOptions) bool {
	if watch == nil {
		return false
	}
	if watch.origPPID > 1 && watch.ppidFn != nil {
		if cur := watch.ppidFn(); cur <= 1 || cur != watch.origPPID {
			return true
		}
	}
	if tokenFile != "" && watch.statFn != nil {
		if _, err := watch.statFn(tokenFile); os.IsNotExist(err) {
			return true
		}
	}
	return false
}

// Bridge：读 stdin 上的 JSON-RPC（一行一条），POST 给内核的端点，把回复写回 stdout。
// 请求并发转发（等用户确认的 tools/call 不挡住 ping），写回按行加锁。返回进程退出码。
func Bridge(tokenFile string, in io.Reader, out io.Writer, errOut io.Writer) int {
	var watch *bridgeWatchOptions
	if in == os.Stdin {
		if os.Getenv("GOGC") == "" {
			debug.SetGCPercent(15)
		}
		if os.Getenv("GOMEMLIMIT") == "" {
			debug.SetMemoryLimit(16 << 20)
		}
		debug.FreeOSMemory()
		watch = &bridgeWatchOptions{
			interval: 2 * time.Second,
			origPPID: os.Getppid(),
			ppidFn:   os.Getppid,
			statFn:   os.Stat,
		}
	}
	return bridgeLoop(tokenFile, in, out, errOut, watch)
}

func bridgeLoop(tokenFile string, in io.Reader, out io.Writer, errOut io.Writer, watch *bridgeWatchOptions) int {
	b, err := os.ReadFile(tokenFile)
	if err != nil {
		fmt.Fprintln(errOut, "nomi computer mcp: cannot read token file:", err)
		return 1
	}
	var cfg struct{ URL, Token string }
	if json.Unmarshal(b, &cfg) != nil || cfg.URL == "" || cfg.Token == "" {
		fmt.Fprintln(errOut, "nomi computer mcp: bad token file")
		return 1
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// 用户确认最长等 120 秒，再加执行时间
	client := &http.Client{Timeout: 10 * time.Minute}
	var wmu sync.Mutex
	write := func(p []byte) {
		wmu.Lock()
		defer wmu.Unlock()
		_, _ = out.Write(append(bytes.TrimRight(p, "\r\n"), '\n'))
	}

	lines := make(chan []byte)
	go func() {
		defer close(lines)
		sc := bufio.NewScanner(in)
		sc.Buffer(make([]byte, 64*1024), 16<<20)
		for sc.Scan() {
			line := append([]byte(nil), bytes.TrimSpace(sc.Bytes())...)
			if len(line) == 0 {
				continue
			}
			select {
			case lines <- line:
			case <-ctx.Done():
				return
			}
		}
	}()

	var orphaned chan struct{}
	if watch != nil && watch.interval > 0 {
		orphaned = make(chan struct{})
		done := make(chan struct{})
		defer close(done)
		go func() {
			ticker := time.NewTicker(watch.interval)
			defer ticker.Stop()
			for {
				select {
				case <-done:
					return
				case <-ticker.C:
					if shouldExitOrphaned(tokenFile, watch) {
						close(orphaned)
						return
					}
				}
			}
		}()
	}

	var wg sync.WaitGroup
loop:
	for {
		select {
		case <-orphaned:
			cancel()
			return 0
		case line, ok := <-lines:
			if !ok {
				break loop
			}
			wg.Add(1)
			go func(line []byte) {
				defer wg.Done()
				var head struct {
					ID json.RawMessage `json:"id"`
				}
				_ = json.Unmarshal(line, &head)
				fail := func(msg string) {
					if len(head.ID) == 0 || string(head.ID) == "null" {
						return
					}
					e, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": head.ID,
						"error": map[string]any{"code": -32603, "message": msg}})
					write(e)
				}
				req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.URL, bytes.NewReader(line))
				if err != nil {
					fail(err.Error())
					return
				}
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Accept", "application/json")
				req.Header.Set("Authorization", "Bearer "+cfg.Token)
				resp, err := client.Do(req)
				if err != nil {
					if ctx.Err() != nil {
						return
					}
					fail("Nomi 没有在运行，或者桌面操作服务不可用：" + err.Error())
					return
				}
				defer resp.Body.Close()
				body, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
				if resp.StatusCode == http.StatusAccepted || len(bytes.TrimSpace(body)) == 0 {
					return
				}
				if resp.StatusCode != http.StatusOK {
					fail(fmt.Sprintf("Nomi 拒绝了请求（HTTP %d）：重启这个 agent 会话后再试", resp.StatusCode))
					return
				}
				write(body)
			}(line)
		}
	}
	wg.Wait()
	return 0
}
