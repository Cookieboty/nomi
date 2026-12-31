// Nomi 桌面应用（Go 内核 + Wails v3 外壳），视图是 packages/renderer 与 packages/ai-chat 的构建产物。
// 说明见 README.md 与 docs/development/architecture.md。
//
//	NOMI_POC_CTL=127.0.0.1:PORT：测量 / CI 用的控制口（/ctl?op=show-chat|close-chat|hide-mascot|show-mascot|island-test|renderer&v=svg|rive|quit）。
//	NOMI_USER_DATA / NOMI_APP_DATA：覆盖正式版 userData / appData 根（测试与迁移用）。
//	NOMI_DEV_USER_DATA / NOMI_DEV_APP_DATA：nomi_dev 构建专用覆盖，不继承正式版路径。
//	NOMI_DEV_VIEWS：开发态视图改由 Vite 开发服务器提供（pnpm dev:go 设置，见 internal/shell/devviews）。
//	NOMI_PPROF=127.0.0.1:PORT：在回环地址提供 /debug/pprof/（排查内存 / CPU，见 pprof.go）。
package bootstrap

import (
	"errors"
	"io/fs"
	"log"
	"os"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	aiproviders "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/providers"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/runtime/aifacade"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/runtime/airouter"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/sdk/facade"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/browserwindow"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/mobilecp"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/remotepeers"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/chatassets"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convstore"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli/accounts"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli/delegate"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli/harness"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/companion/character"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/companion/island"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/companion/persona"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots/botrt"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/knowledgehandlers"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/mascothandlers"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/mediahandlers"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/provider/gwstore"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/provider/providerlink"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/provider/usage"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/services"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/shellhandlers"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/computer"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop/parse"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/resourcepreview"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/hostports"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/shell"
)

// Options 注入只读前端资源与具体外壳构造工厂，隔离 Wails 框架依赖。
type Options struct {
	Dist            fs.FS
	NewShell        func(shell.Config) shell.Shell
	OnPhoneCtlReady func(*mobilecp.Service)
	BootstrapLink   string
}

type namedCleanup struct {
	name string
	fn   func()
}

type bootstrapApp struct {
	opts        Options
	cleanupsMu  sync.Mutex
	cleanupOnce sync.Once
	cleanups    []namedCleanup

	shuttingDown   atomic.Bool
	forceQuitMu    sync.Mutex
	forceQuitTimer *time.Timer
	forceQuitArmed bool
	forceQuitDelay time.Duration
	forceExitFn    func(int)

	userData   string
	home       string
	assetsRoot string
	rootLog    *services.LoggerService
	router     *contract.Router
	sh         shell.Shell
	shRef      atomic.Pointer[shell.Shell]
	ports      hostPorts

	bundle        *shellhandlers.Bundle
	isl           *island.Service
	charSvc       *character.Service
	personaSvc    *persona.Service
	chatAssetsLib *chatassets.Library
	mascotCtl     *mascothandlers.Controller
	desktopSvc    *desktop.Service
	browsers      *browserwindow.Manager
	remotePeers   *remotepeers.Service

	chatFacadeRef atomic.Pointer[facade.Chat]
	gatewaySvc    *gwstore.Service
	aiFacade      *aifacade.Facade
	b8            *knowledgehandlers.Bundle
	providerSvc   *aiproviders.Service
	toolRegistry  *tools.InMemory
	chatHandlers  *airouter.Handlers
	providerLinks *providerlink.Service

	shellP           *shellProcs
	previewResources *resourcepreview.Service

	shellPathMu    sync.Mutex
	shellPathReady bool
	onShellPath    []func()

	handlersReady atomic.Bool
	secretsReady  atomic.Bool

	botRT        *botrt.Runtime
	botRTMu      sync.Mutex
	cliAvailable atomic.Pointer[func() bool]
}

func (a *bootstrapApp) ensureBotRT() *botrt.Runtime {
	a.botRTMu.Lock()
	defer a.botRTMu.Unlock()
	var conv *convstore.Store
	if a.bundle != nil {
		conv = a.bundle.Conversations
	}
	opts := botrt.Options{
		UserData:            a.userData,
		ConvStore:           conv,
		Router:              a.router,
		ToolRegistry:        a.toolRegistry,
		GatewaySvc:          a.gatewaySvc,
		ProviderSvc:         a.providerSvc,
		DesktopSvc:          a.desktopSvc,
		DelegateSvc:         func() *delegate.Service { return delegateSvc.Load() },
		HarnessOrch:         func() *harness.Orchestrator { return harnessOrch },
		HarnessAccounts:     func() *accounts.AccountService { return harnessAccounts },
		ComputerSvc:         func() *computer.Service { return computerSvc },
		UsageSvc:            func() *usage.UsageService { return usageRef.Load() },
		ExternalGitRepoBusy: externalGitRepoBusy,
		AppendContext:       appendContextMcpTools,
	}
	if a.browsers != nil {
		opts.Browsers = a.browsers
	}
	if a.b8 != nil {
		opts.Bots, opts.BotConnectors, opts.Tasks, opts.Complete, opts.SetBotRunners = a.b8.Bots, a.b8.BotConnectors, a.b8.Tasks, a.b8.Complete, a.b8.SetBotRunners
	}
	if a.bundle != nil {
		opts.CustomAgents, opts.Hooks = a.bundle.CustomAgents, a.bundle.Hooks
	}
	if a.botRT == nil {
		a.botRT = botrt.New(opts)
	} else if !a.handlersReady.Load() {
		// During bootstrap late-bound services are installed in several domains.
		// Once handlers are exposed, Runtime dependencies are immutable so request
		// execution never races with another ensureBotRT call.
		a.botRT.UpdateDeps(opts)
	}
	setComputerBotCanceller(a.botRT.CancelComputerBotRuns)
	return a.botRT
}

func (a *bootstrapApp) hasCLI() bool {
	if fn := a.cliAvailable.Load(); fn != nil && *fn != nil {
		return (*fn)()
	}
	return true
}

const (
	defaultCleanupTimeout   = 2500 * time.Millisecond
	defaultForceQuitTimeout = 6 * time.Second
)

func (a *bootstrapApp) addCleanup(name string, fn func()) {
	if fn == nil {
		return
	}
	a.cleanupsMu.Lock()
	a.cleanups = append(a.cleanups, namedCleanup{name: name, fn: fn})
	a.cleanupsMu.Unlock()
}

func (a *bootstrapApp) requestQuit() {
	if a.shuttingDown.CompareAndSwap(false, true) {
		a.armForceQuitWatchdog()
		if a.sh != nil {
			a.sh.Quit()
		}
	}
}

func (a *bootstrapApp) runCleanups() {
	a.runCleanupsBounded(defaultCleanupTimeout)
}

// armForceQuitWatchdog 在触发退出时启动强制退出兜底：若主线程或 WebView 假死导致无法按期退出，
// 超时后尝试有限清理并直接结束进程，避免僵尸单实例阻塞用户重新打开应用。
func (a *bootstrapApp) armForceQuitWatchdog() {
	a.forceQuitMu.Lock()
	if a.forceQuitArmed {
		a.forceQuitMu.Unlock()
		return
	}
	a.forceQuitArmed = true
	delay := a.forceQuitDelay
	if delay <= 0 {
		delay = defaultForceQuitTimeout
	}
	exitFn := a.forceExitFn
	if exitFn == nil {
		exitFn = os.Exit
	}
	a.forceQuitTimer = time.AfterFunc(delay, func() {
		log.Printf("[bootstrap] shutdown watchdog timed out after %v; forcing exit", delay)
		a.runCleanupsBounded(defaultCleanupTimeout)
		if a.rootLog != nil {
			a.rootLog.FlushSync()
		}
		exitFn(0)
	})
	a.forceQuitMu.Unlock()
}

func (a *bootstrapApp) cancelForceQuitWatchdog() {
	a.forceQuitMu.Lock()
	a.forceQuitArmed = true
	if a.forceQuitTimer != nil {
		a.forceQuitTimer.Stop()
		a.forceQuitTimer = nil
	}
	a.forceQuitMu.Unlock()
}

func (a *bootstrapApp) runCleanupsBounded(timeout time.Duration) {
	a.cleanupOnce.Do(func() {
		a.cleanupsMu.Lock()
		cleanups := make([]namedCleanup, len(a.cleanups))
		copy(cleanups, a.cleanups)
		a.cleanupsMu.Unlock()

		if len(cleanups) > 0 {
			var wg sync.WaitGroup
			var activeMu sync.Mutex
			active := make(map[string]time.Time, len(cleanups))
			var deadline time.Time
			if timeout > 0 {
				deadline = time.Now().Add(timeout)
			}
			// 按注册逆序（LIFO）推进：前一项完成后再启动下一项；单项卡死时仅让出配额避免阻塞后续底层清理。
			for i := len(cleanups) - 1; i >= 0; i-- {
				item := cleanups[i]
				itemDone := make(chan struct{})
				activeMu.Lock()
				active[item.name] = time.Now()
				activeMu.Unlock()
				wg.Add(1)
				go func() {
					defer wg.Done()
					defer close(itemDone)
					defer func() {
						activeMu.Lock()
						delete(active, item.name)
						activeMu.Unlock()
						if r := recover(); r != nil {
							log.Printf("[bootstrap] cleanup %s panic: %v", item.name, r)
						}
					}()
					item.fn()
				}()
				if timeout <= 0 {
					<-itemDone
					continue
				}
				rem := time.Until(deadline)
				if rem <= 0 {
					continue
				}
				stepWait := rem / time.Duration(i+1)
				if stepWait < 5*time.Millisecond {
					stepWait = rem
				}
				t := time.NewTimer(stepWait)
				select {
				case <-itemDone:
				case <-t.C:
				}
				t.Stop()
			}
			done := make(chan struct{})
			go func() {
				wg.Wait()
				close(done)
			}()
			logPending := func() {
				activeMu.Lock()
				pending := make([]string, 0, len(active))
				for name, started := range active {
					pending = append(pending, name+"("+time.Since(started).Round(time.Millisecond).String()+")")
				}
				activeMu.Unlock()
				log.Printf("[bootstrap] cleanup timed out after %v; pending=%v", timeout, pending)
			}
			if timeout <= 0 {
				<-done
			} else if rem := time.Until(deadline); rem <= 0 {
				select {
				case <-done:
				default:
					logPending()
				}
			} else {
				t := time.NewTimer(rem)
				select {
				case <-done:
				case <-t.C:
					logPending()
				}
				t.Stop()
			}
		}
		if a.rootLog != nil {
			a.rootLog.FlushSync()
		}
	})
}

func (a *bootstrapApp) bootTasksReady() bool {
	return a.handlersReady.Load() && a.secretsReady.Load()
}

func (a *bootstrapApp) maybeWakeTasks() {
	if a.bootTasksReady() && a.b8 != nil {
		if a.b8.Tasks != nil {
			go a.b8.Tasks.Runtime.Tick()
		}
		a.b8.StartBots()
	}
}

// aiGateway 返回当前网关实例，未初始化时返回 nil 接口值（供知识库与语音延迟绑定）。
func (a *bootstrapApp) aiGateway() mediahandlers.GatewayLike {
	if a.gatewaySvc == nil {
		return nil
	}
	return a.gatewaySvc
}

func configureDesktopMemoryBudget() {
	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(50)
	}
	if os.Getenv("GOMEMLIMIT") == "" {
		debug.SetMemoryLimit(512 << 20)
	}
}

// Run 完成应用内核、契约服务与各域编排器装配，并启动桌面事件循环。
func Run(opts Options) error {
	if opts.NewShell == nil {
		return errors.New("bootstrap: Options.NewShell is required")
	}
	hostports.Stage("main-enter")
	// 文档解析子进程：同一可执行文件以 NOMI_PARSE_WORKER=1 拉起
	if parse.IsWorker() {
		parse.WorkerMain()
		return nil
	}
	// agent 拉起的桌面操作 MCP 桥接（--computer-mcp）：只转发 stdio，不起界面
	if runComputerBridge() {
		return nil
	}
	// agent 拉起的记忆与知识库 MCP 桥接（--context-mcp）：只转发 stdio，不起界面
	if runContextBridge() {
		return nil
	}
	// agent 拉起的蜂群共享消息板 MCP 桥接（--swarm-mcp）：只转发 stdio，不起界面
	if runSwarmBridge() {
		return nil
	}
	// 无头命令行操控 Bot（nomi bot <subcommand>）：连接运行中的桌面内核或回退到离线 bots.db
	if handled, code := botrt.MaybeRunCLI(os.Args[1:], os.Stdin, os.Stdout, os.Stderr); handled {
		if code != 0 {
			os.Exit(code)
		}
		return nil
	}
	configureDesktopMemoryBudget()
	useMemoryKeyringForTests()
	if exe, err := os.Executable(); err == nil {
		parse.EnableWorker(exe)
	}
	isolateDevelopmentCLIEnvironment()

	app := &bootstrapApp{opts: opts}
	defer app.runCleanups()

	app.initFoundation()
	app.initDomains()
	app.initHandlers()
	return app.runLifecycle()
}
