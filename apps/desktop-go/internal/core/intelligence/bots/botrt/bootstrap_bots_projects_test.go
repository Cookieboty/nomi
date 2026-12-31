package botrt

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/runtime/igtools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/projects"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop"
	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func TestRegisterProjectToolsAndManualBotInteractiveRun(t *testing.T) {
	tmp := t.TempDir()
	repoDir := filepath.Join(tmp, "nomi-ai")
	otherDir := filepath.Join(tmp, "other-repo")
	outsideDir := filepath.Join(tmp, "outside-dir")
	for _, d := range []string{repoDir, otherDir, outsideDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(otherDir, "README.md"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	realRepoDir, err := filepath.EvalSymlinks(repoDir)
	if err != nil {
		realRepoDir = repoDir
	}
	realOtherDir, err := filepath.EvalSymlinks(otherDir)
	if err != nil {
		realOtherDir = otherDir
	}

	check := func(dir string) (string, string) {
		abs, aerr := filepath.Abs(dir)
		if aerr != nil {
			return "", aerr.Error()
		}
		if real, rerr := filepath.EvalSymlinks(abs); rerr == nil {
			return real, ""
		}
		return abs, ""
	}
	projs := projects.New(projects.Deps{
		File:  filepath.Join(tmp, "projects.json"),
		Check: check,
	})
	p1, err := projs.Create("nomi-ai", repoDir, nil)
	if err != nil {
		t.Fatalf("Create project 1: %v", err)
	}
	p2, err := projs.Create("other-repo", otherDir, nil)
	if err != nil {
		t.Fatalf("Create project 2: %v", err)
	}

	summaries := projectSummariesOf(projs)
	if len(summaries) != 2 || summaries[0].Name != "nomi-ai" || summaries[0].Primary != realRepoDir {
		t.Fatalf("unexpected project summaries: %+v", summaries)
	}

	reg := tools.NewInMemory()
	registerProjectTools(reg, projs)
	def, ok := reg.Get("nomi_list_projects")
	if !ok || !def.ReadOnly {
		t.Fatalf("nomi_list_projects not registered as read-only tool")
	}
	if !tools.IsRelevant(def, tools.Turn{ConversationID: "bot:manual:b1", UserText: "你好"}) {
		t.Fatalf("expected nomi_list_projects relevant inside bot conversation")
	}
	if tools.IsRelevant(def, tools.Turn{ConversationID: "chat-1", ConvoText: "你好", UserText: "你好"}) {
		t.Fatalf("expected nomi_list_projects hidden in casual non-project Nomi chat")
	}
	if !tools.IsRelevant(def, tools.Turn{ConversationID: "chat-1", ConvoText: "查看我的项目", UserText: "查看我的项目"}) {
		t.Fatalf("expected nomi_list_projects relevant when user asks about projects")
	}

	resAny, err := def.Execute(context.Background(), map[string]any{}, tools.ExecContext{ConversationID: "bot:manual:b1"})
	if err != nil {
		t.Fatalf("Execute nomi_list_projects: %v", err)
	}
	resObj, ok := resAny.(*u.Obj)
	if !ok || resObj.Get("ok") != true {
		t.Fatalf("unexpected result: %v", resAny)
	}

	broker := desktop.NewPermissionBroker(filepath.Join(tmp, "perm.json"), desktop.GuardEnv{Platform: desktop.Platform()}, desktop.BrokerOpts{})
	broker.ProjectRoots = func(id string) (string, []string) {
		r := projs.Roots(id)
		return r.Primary, r.Extra
	}
	broker.ProjectName = func(id string) string {
		p, _ := projs.Get(id)
		return p.Name
	}

	bgRun := buildBotManualInteractiveRun(context.Background(), []string{realRepoDir, realOtherDir}, []string{p1.ID, p2.ID}, broker)
	if bgRun.Level != 3 || bgRun.Trusted || !bgRun.AutoJudge || !bgRun.IgnoreLocalTaint {
		t.Fatalf("unexpected manual interactive run grant: level=%d trusted=%v autoJudge=%v ignoreLocalTaint=%v", bgRun.Level, bgRun.Trusted, bgRun.AutoJudge, bgRun.IgnoreLocalTaint)
	}
	cleanAgentBg := buildBotAgentBackgroundRun(bots.AgentRequest{Tainted: false, AllowedPaths: []string{realRepoDir}})
	if !cleanAgentBg.IgnoreLocalTaint {
		t.Fatal("expected clean agent BackgroundRun IgnoreLocalTaint=true")
	}
	taintedAgentBg := buildBotAgentBackgroundRun(bots.AgentRequest{Tainted: true, AllowedPaths: []string{realRepoDir}})
	if taintedAgentBg.IgnoreLocalTaint {
		t.Fatal("expected tainted agent BackgroundRun IgnoreLocalTaint=false")
	}
	if !slices.Equal(bgRun.Paths, []string{realRepoDir, realOtherDir}) {
		t.Fatalf("unexpected confined paths: %v", bgRun.Paths)
	}
	if bgRun.Ask("workspace_run", "run", "$ git status") {
		t.Fatalf("Ask without UI broker must fail closed (false)")
	}

	// Unbound multi-project manual turn (ExecContext.ProjectID == "") must allow fs_list on registered projects.
	var fsList tools.Definition
	for _, td := range igtools.DesktopTools(igtools.DeskDeps{Broker: broker, Audit: desktop.NewAuditLog(filepath.Join(tmp, "audit"), nil)}) {
		if td.Name == "fs_list" {
			fsList = td
			break
		}
	}
	bgCtx := desktop.WithBackground(context.Background(), bgRun)
	listResAny, err := fsList.Execute(bgCtx, u.NewObj("path", realOtherDir), tools.ExecContext{ConversationID: "bot:manual:b1"})
	if err != nil {
		t.Fatalf("fs_list on other-repo error: %v", err)
	}
	if listObj, ok := listResAny.(*u.Obj); !ok || listObj.Get("ok") != true {
		t.Fatalf("expected fs_list on registered project to succeed without Broker.Scopes, got: %v", listResAny)
	}
	outsideResAny, err := fsList.Execute(bgCtx, u.NewObj("path", outsideDir), tools.ExecContext{ConversationID: "bot:manual:b1"})
	if err != nil {
		t.Fatalf("fs_list outside error: %v", err)
	}
	if outsideObj, ok := outsideResAny.(*u.Obj); !ok || outsideObj.Get("ok") != false {
		t.Fatalf("expected fs_list outside registered projects to fail, got: %v", outsideResAny)
	}
}
