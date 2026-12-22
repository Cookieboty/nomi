package harness

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/clisdk/drivers"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func TestReclaimIdleRemovesCodexAndAcpLiveSessions(t *testing.T) {
	tmp := t.TempDir()
	work := filepath.Join(tmp, "work")
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	idleMs := 1000.0
	o := New(Deps{
		Root:             filepath.Join(tmp, "harness"),
		Home:             tmp,
		DefaultCwd:       work,
		LegacyDefaultCwd: filepath.Join(tmp, "docs"),
		Logger:           nopLogger{},
		Ports:            nopPorts{},
		IdleReclaimMs:    &idleMs,
	})
	defer o.Dispose()

	acpTab := o.CreateTab(util.NewObj("backend", "kimi", "activate", false))
	acpID := str(acpTab, "id")
	codexTab := o.CreateTab(util.NewObj("backend", "codex", "activate", false))
	codexID := str(codexTab, "id")

	staleAt := float64(time.Now().UnixMilli() - 60_000)
	o.mu.Lock()
	acpDrv := drivers.NewAcpDriver(drivers.AcpDriverOptions{Child: &fakeAcpPipe{}, NewID: func() string { return "1" }})
	o.live.setAcp(acpID, &acpLiveSession{backend: "kimi", driver: acpDrv, lastActivityAt: staleAt})
	o.live.setCodex(codexID, &codexLiveSession{lastActivityAt: staleAt})
	o.mu.Unlock()

	picked := o.reclaimIdle(float64(time.Now().UnixMilli()), idleMs)
	if len(picked) != 2 {
		t.Fatalf("picked = %v, want 2 reclaimed tabs", picked)
	}
	o.mu.Lock()
	acpLeft := len(o.live.acp)
	codexLeft := len(o.live.codex)
	o.mu.Unlock()
	if acpLeft != 0 || codexLeft != 0 {
		t.Fatalf("live sessions not reclaimed: acp=%d codex=%d", acpLeft, codexLeft)
	}
}
