package harness

import (
	"path/filepath"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

// 侧栏手动「标记为未读 / 已读」（#503）：unreadAt 记在标签上，切走、重启都在；进标签（点开）就清掉。
func TestMarkTabUnreadPersistsUntilOpened(t *testing.T) {
	tmp := t.TempDir()
	o := New(Deps{Root: filepath.Join(tmp, "h"), Home: tmp, DefaultCwd: filepath.Join(tmp, "docs", "nomi"),
		LegacyDefaultCwd: filepath.Join(tmp, "docs"), Logger: nopLogger{}, Ports: nopPorts{}})
	defer o.Dispose()

	tab := o.CreateTab(util.NewObj("backend", "claude", "activate", false))
	id := util.Str(tab.Get("id"))
	// 主标签在前：这个标签不在前台，标未读才会写下 unreadAt
	o.SetActiveTab(MainTabID)

	at := int64(1700000000000)
	o.MarkTabUnread(id, &at)
	if v := jsToNumber(o.tab(id).Get("unreadAt")); v != float64(at) {
		t.Fatalf("标记为未读后 unreadAt = %v (%T)", o.tab(id).Get("unreadAt"), o.tab(id).Get("unreadAt"))
	}

	// 切走再切回别的标签：标记还在（不是内存里的临时状态）
	other := o.CreateTab(util.NewObj("backend", "codex", "activate", true))
	o.SetActiveTab(util.Str(other.Get("id")))
	if v := jsToNumber(o.tab(id).Get("unreadAt")); v != float64(at) {
		t.Fatalf("切走后面 unreadAt = %v", o.tab(id).Get("unreadAt"))
	}

	// 点开 = 已读：清掉未读标记与完成点
	o.SetActiveTab(id)
	if o.tab(id).Get("unreadAt") != nil {
		t.Fatal("进过会话后未读标记应该消失")
	}
	if truthy(o.tab(id).Get("finished")) {
		t.Fatal("进过会话后完成点应该消失")
	}
}

func TestMarkTabUnreadReadAndFrontTab(t *testing.T) {
	tmp := t.TempDir()
	o := New(Deps{Root: filepath.Join(tmp, "h"), Home: tmp, DefaultCwd: filepath.Join(tmp, "docs", "nomi"),
		LegacyDefaultCwd: filepath.Join(tmp, "docs"), Logger: nopLogger{}, Ports: nopPorts{}})
	defer o.Dispose()

	tab := o.CreateTab(util.NewObj("backend", "claude", "activate", false))
	id := util.Str(tab.Get("id"))
	o.SetActiveTab(MainTabID)
	at := int64(1700000000000)
	o.MarkTabUnread(id, &at)

	// 手动标为已读：即使不在前台也清掉
	o.MarkTabUnread(id, nil)
	if o.tab(id).Get("unreadAt") != nil {
		t.Fatal("标为已读后未读标记应该消失")
	}

	// 正在看的标签不会被标成未读：点它就是看到了
	o.SetActiveTab(id)
	o.MarkTabUnread(id, &at)
	if o.tab(id).Get("unreadAt") != nil {
		t.Fatal("前台标签不该被标为未读")
	}
}
