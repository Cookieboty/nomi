package botrt

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/builtin"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/mainchat"
	mainchathost "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/mainchat/host"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli/accounts"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/deps"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/computer/mcpserve"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/hostports"
	util "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func maybeRunBotCLI(args []string, in io.Reader, out, errOut io.Writer) (bool, int) {
	if len(args) == 0 || args[0] != "bot" {
		return false, 0
	}
	userData := hostports.DefaultPaths().UserData()
	return true, runBotCLIWithUserData(args[1:], userData, in, out, errOut)
}

func printBotCLIUsage(w io.Writer) {
	fmt.Fprintln(w, `Usage: nomi bot <command> [options]

Commands:
  list [--enabled] [--query <text>] [--json]
  get <id-or-name> [--json]
  generate <prompt> [--name <n>] [--cli <id>] [--source <s>] [--account <id>] [--model <m>] [--effort <e>] [--model-ref <ref>] [--cron <expr> | --every <min>] [--save] [--enable] [--json]
  create [--name <n>] [--prompt <desc> | --role <persona>] [--cli <id>] [--source <s>] [--account <id>] [--model <m>] [--effort <e>] [--model-ref <ref>] [--trigger manual|schedule] [--cron <expr> | --every <min>] [--project <id>] [--enable] [--json]
  update <id-or-name> [--name <n>] [--desc <d>] [--prompt <desc>] [--cli <id>] [--source <s>] [--model <m>] [--model-ref <ref>] [--cron <expr> | --every <min>] [--project <id>] [--enable | --disable] [--json]
  schedule <id-or-name> (--cron <expr> | --every <min>) [--enable] [--json]
  enable <id-or-name> [--json]
  disable <id-or-name> [--json]
  run <id-or-name> [message] [--workflow <id>] [--payload <json>] [--wait] [--timeout <sec>] [--json]
  runs [<id-or-name>] [--limit <n>] [--json]
  inspect <run-id> [--json]
  cancel <run-id> [--json]
  inbox [<id-or-name>] [--status <pending|approved|rejected|aborted|all>] [--json]
  approve <inbox-id> [--json]
  reject <inbox-id> [--feedback <text>] [--json]
  delete <id-or-name> [--json]
  mcp`)
}

type botCLICreds struct {
	URL   string `json:"url"`
	Token string `json:"token"`
}

func readBotCLICreds(userData string) (botCLICreds, error) {
	b, err := os.ReadFile(botCliTokenPath(userData))
	if err != nil {
		return botCLICreds{}, err
	}
	var c botCLICreds
	if err := json.Unmarshal(b, &c); err != nil || c.URL == "" || c.Token == "" {
		return botCLICreds{}, errors.New("invalid bot-cli token file")
	}
	return c, nil
}

func callBotDaemon(ctx context.Context, creds botCLICreds, toolName string, args map[string]any) (rawJSON string, isErr bool, connErr error) {
	payload, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      toolName,
			"arguments": args,
		},
	})
	if err != nil {
		return "", true, err
	}
	dialer := &net.Dialer{Timeout: 1500 * time.Millisecond}
	tr := &http.Transport{DialContext: dialer.DialContext, DisableKeepAlives: true}
	defer tr.CloseIdleConnections()
	client := &http.Client{
		Transport: tr,
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, creds.URL, bytes.NewReader(payload))
	if err != nil {
		return "", true, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+creds.Token)
	resp, err := client.Do(req)
	if err != nil {
		return "", true, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", true, fmt.Errorf("daemon returned HTTP %d", resp.StatusCode)
	}
	var rpcResp struct {
		Result *struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
			IsError bool `json:"isError"`
		} `json:"result"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&rpcResp); err != nil {
		return "", true, err
	}
	if rpcResp.Error != nil {
		return fmt.Sprintf(`{"ok":false,"error":{"message":%q}}`, rpcResp.Error.Message), true, nil
	}
	if rpcResp.Result == nil || len(rpcResp.Result.Content) == 0 {
		return `{"ok":false,"error":{"message":"empty daemon response"}}`, true, nil
	}
	return rpcResp.Result.Content[0].Text, rpcResp.Result.IsError, nil
}

func offlineAuthenticatedCLI(acc *accounts.AccountService) *bots.BotRuntimeSpec {
	if os.Getenv("NOMI_BOT_OFFLINE_NO_CLI_PROBE") == "1" {
		return nil
	}
	for _, id := range builtin.AllOrdered() {
		if builtin.InteractiveOnly(id) {
			continue
		}
		if cli.ResolveCliBinAsync(id) == "" {
			continue
		}
		if builtin.WithAccounts(id) && acc != nil && acc.HasSignedInAccount(id) {
			accID := ""
			if resolved, err := acc.Resolve(id, nil); err == nil {
				accID = resolved
			}
			return &bots.BotRuntimeSpec{Kind: "cli", Cli: id, Source: "official", AccountID: accID}
		}
		if (builtin.WithAccounts(id) || builtin.LocalOnly(id)) && cli.DetectLocalLogin(id, "") {
			return &bots.BotRuntimeSpec{Kind: "cli", Cli: id, Source: "local"}
		}
	}
	return nil
}

func openOfflineBotDeps(userData string, startEngine bool, headlessFn HeadlessCLIFn) (botMcpDeps, func(), error) {
	acc, _ := accounts.NewAccountService(accounts.ServiceDeps{
		Root:   filepath.Join(userData, "cli-accounts"),
		Logger: deps.StdLogger{Prefix: "[cli-accounts]"},
	})
	var svc *bots.Service
	invoke := func(ctx context.Context, rt bots.BotRuntimeSpec, prompt string) (string, error) {
		if headlessFn != nil {
			return headlessFn(ctx, rt.Cli, mainchat.RuntimeConfig{
				Source: rt.Source, Model: rt.Model, AccountID: rt.AccountID, Effort: rt.ReasoningEffort,
			}, prompt, nil)
		}
		return mainchathost.GenerateWorkflow(ctx, rt.Cli, mainchat.RuntimeConfig{
			Source: rt.Source, Model: rt.Model, AccountID: rt.AccountID, Effort: rt.ReasoningEffort,
		}, mainchathost.Deps{Accounts: acc}, prompt)
	}
	defaultCLI := func() *bots.BotRuntimeSpec {
		return offlineAuthenticatedCLI(acc)
	}
	svc, err := bots.NewService(bots.ServiceDeps{
		DBFile: filepath.Join(userData, "bots.db"),
		LLM: func(ctx context.Context, req bots.LLMRequest) (bots.LLMResponse, error) {
			rt := req.Runtime
			if rt == nil || rt.Kind != "cli" {
				rt = defaultCLI()
			}
			if rt == nil {
				return bots.LLMResponse{}, errors.New("no configured gateway model or authenticated CLI available offline")
			}
			prompt := buildHeadlessCLIPrompt(nil, req.Schema)
			if req.System != "" {
				prompt = "System instructions:\n" + req.System + "\n\nCurrent request:\n" + req.Prompt + "\n\n" + prompt
			} else {
				prompt = "Current request:\n" + req.Prompt + "\n\n" + prompt
			}
			text, ierr := invoke(ctx, *rt, prompt)
			if ierr != nil {
				return bots.LLMResponse{}, ierr
			}
			out := any(text)
			if len(req.Schema) > 0 {
				var parsed any
				if json.Unmarshal([]byte(strings.TrimSpace(text)), &parsed) == nil {
					out = parsed
				}
			}
			return bots.LLMResponse{Output: out}, nil
		},
		Agent: func(ctx context.Context, req bots.AgentRequest) (bots.AgentResponse, error) {
			rt := req.Runtime
			if rt == nil || rt.Kind != "cli" {
				rt = defaultCLI()
			}
			if rt == nil {
				return bots.AgentResponse{}, errors.New("no configured gateway model or authenticated CLI available offline")
			}
			text, ierr := invoke(ctx, *rt, req.Brief+"\n\nDo not call tools or access files. Reply directly.")
			if ierr != nil {
				return bots.AgentResponse{}, ierr
			}
			return bots.AgentResponse{Summary: text}, nil
		},
	})
	if err != nil {
		return botMcpDeps{}, nil, err
	}
	if startEngine {
		if err := svc.Start(context.Background()); err != nil {
			_ = svc.Store.Close()
			return botMcpDeps{}, nil, err
		}
	}
	cleanup := func() {
		_ = svc.Stop()
	}
	return botMcpDeps{
		Bots:            func() *bots.Service { return svc },
		GenerateCLI:     invoke,
		DefaultCLI:      defaultCLI,
		HasGatewayModel: func() bool { return false },
		IsDelegatedTab:  func(context.Context) bool { return false },
	}, cleanup, nil
}

func runOfflineTool(ctx context.Context, userData, toolName string, args map[string]any, startEngine bool) (string, bool, error) {
	d, cleanup, err := openOfflineBotDeps(userData, startEngine, nil)
	if err != nil {
		return "", true, err
	}
	defer cleanup()
	var def *tools.Definition
	for _, item := range buildBotMcpTools(d) {
		if item.Name == toolName {
			it := item
			def = &it
			break
		}
	}
	if def == nil {
		return "", true, fmt.Errorf("unknown bot tool %q", toolName)
	}
	inBytes, _ := json.Marshal(args)
	inObj, err := util.Parse(inBytes)
	if err != nil {
		return "", true, err
	}
	out, err := def.Execute(ctx, inObj, tools.ExecContext{ToolCallID: "cli"})
	if err != nil {
		return "", true, err
	}
	isErr := false
	if o, ok := out.(*util.Obj); ok && o.Get("ok") == false {
		isErr = true
	}
	return util.Stringify(out), isErr, nil
}

func runBotMCPSubcommand(userData string, in io.Reader, out, errOut io.Writer) int {
	tokenPath := botCliTokenPath(userData)
	if creds, err := readBotCLICreds(userData); err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
		_, _, connErr := callBotDaemon(ctx, creds, "bot_list", map[string]any{})
		cancel()
		if connErr == nil {
			return mcpserve.Bridge(tokenPath, in, out, errOut)
		}
	}
	d, cleanup, err := openOfflineBotDeps(userData, true, nil)
	if err != nil {
		fmt.Fprintln(errOut, "nomi bot mcp:", err)
		return 1
	}
	defer cleanup()
	srv := mcpserve.New(mcpserve.Options{
		Dir:          filepath.Join(userData, "harness", "bot-offline-mcp"),
		ServerName:   botCliServerName,
		Instructions: "Offline Nomi Bot MCP server (desktop app not running).",
		IsReadTool:   isBotReadTool,
		Tools:        buildBotMcpTools(d),
		Version:      hostports.AppVersion,
	})
	if err := srv.Start(); err != nil {
		fmt.Fprintln(errOut, "nomi bot mcp:", err)
		return 1
	}
	defer srv.Close()
	file, err := srv.Launch("offline-cli", "nomi-cli", false)
	if err != nil {
		fmt.Fprintln(errOut, "nomi bot mcp:", err)
		return 1
	}
	return mcpserve.Bridge(file, in, out, errOut)
}

func invokeBotToolWithFallback(userData, toolName string, args map[string]any, timeout time.Duration, startEngine bool) (string, bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	if creds, err := readBotCLICreds(userData); err == nil {
		if raw, isErr, connErr := callBotDaemon(ctx, creds, toolName, args); connErr == nil {
			return raw, isErr, nil
		}
	}
	return runOfflineTool(ctx, userData, toolName, args, startEngine)
}

func parseInterspersedFlags(fs *flag.FlagSet, args []string) ([]string, error) {
	var flags, pos []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			pos = append(pos, args[i+1:]...)
			break
		}
		if len(arg) > 1 && arg[0] == '-' {
			flags = append(flags, arg)
			trimmed := strings.TrimLeft(arg, "-")
			name, _, hasEq := strings.Cut(trimmed, "=")
			if !hasEq {
				if f := fs.Lookup(name); f != nil {
					type boolFlag interface{ IsBoolFlag() bool }
					if bf, ok := f.Value.(boolFlag); !ok || !bf.IsBoolFlag() {
						if i+1 < len(args) {
							i++
							flags = append(flags, args[i])
						}
					}
				}
			}
			continue
		}
		pos = append(pos, arg)
	}
	if err := fs.Parse(flags); err != nil {
		return nil, err
	}
	return pos, nil
}

func runBotCLIWithUserData(args []string, userData string, in io.Reader, out, errOut io.Writer) int {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		printBotCLIUsage(out)
		return 0
	}
	sub := args[0]
	rest := args[1:]
	if sub == "mcp" {
		return runBotMCPSubcommand(userData, in, out, errOut)
	}

	fs := flag.NewFlagSet("nomi bot "+sub, flag.ContinueOnError)
	fs.SetOutput(errOut)
	asJSON := fs.Bool("json", false, "output raw JSON")
	enabledOnly := fs.Bool("enabled", false, "filter enabled bots")
	query := fs.String("query", "", "filter query")
	name := fs.String("name", "", "bot name")
	desc := fs.String("desc", "", "bot description")
	prompt := fs.String("prompt", "", "natural-language workflow prompt")
	role := fs.String("role", "", "system instruction / role")
	triggerKind := fs.String("trigger", "", "trigger kind (manual|schedule)")
	cron := fs.String("cron", "", "5-field local cron expression")
	every := fs.Int("every", 0, "interval in minutes")
	scheduleMode := fs.String("mode", "", "schedule mode")
	cliID := fs.String("cli", "", "CLI runtime id")
	source := fs.String("source", "", "CLI source (official|local|thirdParty)")
	accountID := fs.String("account", "", "official account id")
	model := fs.String("model", "", "CLI model override")
	effort := fs.String("effort", "", "CLI reasoning effort")
	modelRef := fs.String("model-ref", "", "Nomi gateway model ref")
	projectID := fs.String("project", "", "workspace project id")
	enable := fs.Bool("enable", false, "enable bot")
	disable := fs.Bool("disable", false, "disable bot")
	save := fs.Bool("save", false, "save generated bot")
	workflowID := fs.String("workflow", "", "attached workflow id")
	payloadRaw := fs.String("payload", "", "JSON payload object")
	wait := fs.Bool("wait", false, "wait for run completion")
	timeoutSec := fs.Int("timeout", 60, "wait timeout in seconds")
	limit := fs.Int("limit", 20, "max runs to list")
	statusFilter := fs.String("status", "", "inbox status filter")
	feedback := fs.String("feedback", "", "rejection feedback message")

	pos, err := parseInterspersedFlags(fs, rest)
	if err != nil {
		return 2
	}
	toolArgs := map[string]any{}
	var toolName string
	timeout := 3 * time.Minute
	startEngine := false

	applyRuntimeFlags := func() {
		if *cliID != "" {
			toolArgs["cli"] = *cliID
		}
		if *source != "" {
			toolArgs["source"] = *source
		}
		if *accountID != "" {
			toolArgs["accountId"] = *accountID
		}
		if *model != "" {
			toolArgs["model"] = *model
		}
		if *effort != "" {
			toolArgs["reasoningEffort"] = *effort
		}
		if *modelRef != "" {
			toolArgs["modelRef"] = *modelRef
		}
	}
	applyScheduleFlags := func() {
		if *cron != "" {
			toolArgs["cron"] = *cron
		}
		if *every > 0 {
			toolArgs["everyMinutes"] = *every
		}
		if *scheduleMode != "" {
			toolArgs["scheduleMode"] = *scheduleMode
		}
	}

	switch sub {
	case "list":
		toolName = "bot_list"
		if *enabledOnly {
			toolArgs["enabledOnly"] = true
		}
		if *query != "" {
			toolArgs["query"] = *query
		}
	case "get":
		if len(pos) < 1 {
			fmt.Fprintln(errOut, "usage: nomi bot get <id-or-name>")
			return 2
		}
		toolName = "bot_get"
		toolArgs["botId"] = pos[0]
	case "generate":
		p := strings.TrimSpace(*prompt)
		if p == "" && len(pos) > 0 {
			p = strings.Join(pos, " ")
		}
		if p == "" {
			fmt.Fprintln(errOut, "usage: nomi bot generate <prompt> [--save] [--enable]")
			return 2
		}
		toolArgs["prompt"] = p
		if *name != "" {
			toolArgs["name"] = *name
		}
		applyRuntimeFlags()
		applyScheduleFlags()
		if *save {
			toolName = "bot_create"
			if *projectID != "" {
				toolArgs["projectId"] = *projectID
			}
			if *enable {
				toolArgs["enable"] = true
			}
		} else {
			toolName = "bot_generate"
		}
	case "create":
		toolName = "bot_create"
		if *name != "" {
			toolArgs["name"] = *name
		}
		if *prompt != "" {
			toolArgs["prompt"] = *prompt
		}
		if *role != "" {
			toolArgs["role"] = *role
		}
		if *triggerKind != "" {
			toolArgs["triggerKind"] = *triggerKind
		}
		if *projectID != "" {
			toolArgs["projectId"] = *projectID
		}
		applyRuntimeFlags()
		applyScheduleFlags()
		if *enable {
			toolArgs["enable"] = true
		}
	case "update":
		if len(pos) < 1 {
			fmt.Fprintln(errOut, "usage: nomi bot update <id-or-name> [options]")
			return 2
		}
		toolName = "bot_update"
		toolArgs["botId"] = pos[0]
		if *name != "" {
			toolArgs["name"] = *name
		}
		if *desc != "" {
			toolArgs["description"] = *desc
		}
		if *prompt != "" {
			toolArgs["prompt"] = *prompt
		}
		if *projectID != "" {
			toolArgs["projectId"] = *projectID
		}
		applyRuntimeFlags()
		applyScheduleFlags()
		if *enable {
			toolArgs["enabled"] = true
		} else if *disable {
			toolArgs["enabled"] = false
		}
	case "schedule":
		if len(pos) < 1 || (*cron == "" && *every <= 0) {
			fmt.Fprintln(errOut, "usage: nomi bot schedule <id-or-name> (--cron <expr> | --every <minutes>) [--enable]")
			return 2
		}
		toolName = "bot_update"
		toolArgs["botId"] = pos[0]
		applyScheduleFlags()
		if *enable {
			toolArgs["enabled"] = true
		}
	case "enable":
		if len(pos) < 1 {
			fmt.Fprintln(errOut, "usage: nomi bot enable <id-or-name>")
			return 2
		}
		toolName = "bot_update"
		toolArgs["botId"] = pos[0]
		toolArgs["enabled"] = true
	case "disable":
		if len(pos) < 1 {
			fmt.Fprintln(errOut, "usage: nomi bot disable <id-or-name>")
			return 2
		}
		toolName = "bot_update"
		toolArgs["botId"] = pos[0]
		toolArgs["enabled"] = false
	case "run":
		if len(pos) < 1 {
			fmt.Fprintln(errOut, "usage: nomi bot run <id-or-name> [message] [--wait] [--timeout <sec>]")
			return 2
		}
		toolName = "bot_trigger"
		startEngine = true
		toolArgs["botId"] = pos[0]
		if len(pos) > 1 {
			toolArgs["message"] = strings.Join(pos[1:], " ")
		}
		if *workflowID != "" {
			toolArgs["workflowId"] = *workflowID
		}
		if *payloadRaw != "" {
			var p map[string]any
			if err := json.Unmarshal([]byte(*payloadRaw), &p); err != nil {
				fmt.Fprintln(errOut, "invalid --payload JSON:", err)
				return 2
			}
			toolArgs["payload"] = p
		}
		if *wait {
			if *timeoutSec > 1800 {
				*timeoutSec = 1800
			}
			toolArgs["wait"] = true
			toolArgs["timeoutSec"] = *timeoutSec
			timeout = time.Duration(*timeoutSec+15) * time.Second
		}
	case "runs":
		toolName = "bot_runs"
		if len(pos) > 0 {
			toolArgs["botId"] = pos[0]
		}
		toolArgs["limit"] = *limit
	case "inspect":
		if len(pos) < 1 {
			fmt.Fprintln(errOut, "usage: nomi bot inspect <run-id>")
			return 2
		}
		toolName = "bot_run_detail"
		toolArgs["runId"] = pos[0]
	case "cancel":
		if len(pos) < 1 {
			fmt.Fprintln(errOut, "usage: nomi bot cancel <run-id>")
			return 2
		}
		toolName = "bot_cancel_run"
		toolArgs["runId"] = pos[0]
	case "inbox":
		toolName = "bot_inbox"
		if len(pos) > 0 {
			toolArgs["botId"] = pos[0]
		}
		if *statusFilter != "" {
			toolArgs["status"] = *statusFilter
		}
	case "approve":
		if len(pos) < 1 {
			fmt.Fprintln(errOut, "usage: nomi bot approve <inbox-id>")
			return 2
		}
		toolName = "bot_resolve_inbox"
		toolArgs["inboxId"] = pos[0]
		toolArgs["action"] = bots.HITLActionApprove
	case "reject":
		if len(pos) < 1 {
			fmt.Fprintln(errOut, "usage: nomi bot reject <inbox-id> [--feedback <text>]")
			return 2
		}
		toolName = "bot_resolve_inbox"
		toolArgs["inboxId"] = pos[0]
		toolArgs["action"] = bots.HITLActionRejectWithFeedback
		if *feedback != "" {
			toolArgs["feedback"] = *feedback
		}
	case "delete":
		if len(pos) < 1 {
			fmt.Fprintln(errOut, "usage: nomi bot delete <id-or-name>")
			return 2
		}
		toolName = "bot_delete"
		toolArgs["botId"] = pos[0]
	default:
		fmt.Fprintf(errOut, "unknown subcommand %q\n", sub)
		printBotCLIUsage(errOut)
		return 2
	}

	raw, isErr, err := invokeBotToolWithFallback(userData, toolName, toolArgs, timeout, startEngine)
	if err != nil {
		fmt.Fprintln(errOut, "error:", err)
		return 1
	}
	if *asJSON {
		fmt.Fprintln(out, raw)
	} else {
		formatBotCLIOutput(out, sub, toolName, raw, isErr)
	}
	if isErr {
		return 1
	}
	return 0
}

func formatBotCLIOutput(out io.Writer, sub, toolName, raw string, isErr bool) {
	var parsed map[string]any
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		fmt.Fprintln(out, raw)
		return
	}
	if isErr || parsed["ok"] == false {
		if e, ok := parsed["error"].(map[string]any); ok {
			fmt.Fprintf(out, "Error: %v\n", e["message"])
			return
		}
		fmt.Fprintln(out, raw)
		return
	}
	switch toolName {
	case "bot_list":
		rows, _ := parsed["bots"].([]any)
		if len(rows) == 0 {
			fmt.Fprintln(out, "No bots found.")
			return
		}
		fmt.Fprintf(out, "%-16s  %-7s  %-18s  %-18s  %s\n", "ID", "ENABLED", "RUNTIME", "TRIGGERS", "NAME")
		for _, item := range rows {
			b, _ := item.(map[string]any)
			rtStr := "auto"
			if rt, ok := b["runtime"].(map[string]any); ok && rt != nil {
				if rt["kind"] == "cli" {
					rtStr = fmt.Sprintf("cli:%v", rt["cli"])
				} else if rt["modelRef"] != nil && rt["modelRef"] != "" {
					rtStr = fmt.Sprintf("nomi:%v", rt["modelRef"])
				} else {
					rtStr = "nomi"
				}
			}
			var tks []string
			if trs, ok := b["triggers"].([]any); ok {
				for _, t := range trs {
					tm, _ := t.(map[string]any)
					k := fmt.Sprint(tm["kind"])
					if cfg, ok := tm["config"].(map[string]any); ok {
						if c, ok := cfg["cron"].(string); ok && c != "" {
							k += "(" + c + ")"
						} else if m, ok := cfg["everyMinutes"].(float64); ok && m > 0 {
							k += "(" + strconv.Itoa(int(m)) + "m)"
						}
					}
					tks = append(tks, k)
				}
			}
			fmt.Fprintf(out, "%-16v  %-7v  %-18s  %-18s  %v\n", b["id"], b["enabled"], rtStr, strings.Join(tks, ","), b["name"])
		}
	case "bot_runs":
		rows, _ := parsed["runs"].([]any)
		if len(rows) == 0 {
			fmt.Fprintln(out, "No runs found.")
			return
		}
		fmt.Fprintf(out, "%-16s  %-16s  %-16s  %-10s  %s\n", "RUN ID", "BOT ID", "STATUS", "DURATION", "REPLY/ERROR")
		for _, item := range rows {
			r, _ := item.(map[string]any)
			dur := "-"
			if ms, ok := r["durationMs"].(float64); ok && ms > 0 {
				dur = fmt.Sprintf("%dms", int64(ms))
			}
			msg := strings.ReplaceAll(fmt.Sprint(nonEmptyAny(r["reply"], r["error"])), "\n", " ")
			if len([]rune(msg)) > 60 {
				msg = string([]rune(msg)[:60]) + "..."
			}
			fmt.Fprintf(out, "%-16v  %-16v  %-16v  %-10s  %s\n", r["id"], r["botId"], r["status"], dur, msg)
		}
	case "bot_trigger":
		run, _ := parsed["run"].(map[string]any)
		fmt.Fprintf(out, "Run %v: %v\n", run["id"], run["status"])
		if reply, _ := parsed["reply"].(string); strings.TrimSpace(reply) != "" {
			fmt.Fprintln(out, reply)
		}
	case "bot_inbox":
		rows, _ := parsed["items"].([]any)
		if len(rows) == 0 {
			fmt.Fprintln(out, "No inbox items found.")
			return
		}
		fmt.Fprintf(out, "%-16s  %-16s  %-10s  %s\n", "INBOX ID", "BOT ID", "STATUS", "TITLE")
		for _, item := range rows {
			it, _ := item.(map[string]any)
			fmt.Fprintf(out, "%-16v  %-16v  %-10v  %v\n", it["id"], it["botId"], it["status"], it["title"])
		}
	case "bot_resolve_inbox":
		it, _ := parsed["item"].(map[string]any)
		fmt.Fprintf(out, "Resolved %v: %v\n", it["id"], it["status"])
	default:
		if sub == "delete" {
			fmt.Fprintf(out, "Deleted bot %v\n", parsed["deleted"])
			return
		}
		b, _ := json.MarshalIndent(parsed, "", "  ")
		fmt.Fprintln(out, string(b))
	}
}

func nonEmptyAny(vals ...any) any {
	for _, v := range vals {
		if v == nil {
			continue
		}
		if s, ok := v.(string); ok && strings.TrimSpace(s) == "" {
			continue
		}
		return v
	}
	return ""
}
