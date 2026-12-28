package bootstrap

import (
	"context"
	"log"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/filewatch"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/hooks"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/projects"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/sshremote"
)

// wireFileWatch starts the on-demand filesystem watcher on active project roots (never $HOME).
// Scanning halts with zero polling whenever neither enabled file:* hooks nor enabled filewatch bots exist (A3).
func (a *bootstrapApp) wireFileWatch(projs *projects.Store) {
	fw := filewatch.New(func() []string {
		var roots []string
		seen := map[string]struct{}{}
		for _, v := range projs.List() {
			for _, r := range projs.Roots(v.ID).All() {
				if r == "" || sshremote.IsURI(r) {
					continue
				}
				if _, ok := seen[r]; ok {
					continue
				}
				seen[r] = struct{}{}
				roots = append(roots, r)
			}
		}
		return roots
	}, func(_ context.Context, event string, payload map[string]string) {
		if a.bundle != nil && a.bundle.Hooks != nil {
			_ = hooks.FireAsync(a.bundle.Hooks, event, payload)
		}
		if a.b8 != nil && a.b8.Bots != nil {
			a.b8.Bots.TriggerFileWatch(event, payload)
		}
	})
	fw.SetDemand(func() bool {
		if a.bundle != nil && a.bundle.Hooks != nil && a.bundle.Hooks.HasActivePrefix("file:") {
			return true
		}
		if a.b8 != nil && a.b8.Bots != nil && a.b8.Bots.HasActiveFileWatchTriggers() {
			return true
		}
		return false
	})
	if a.bundle != nil && a.bundle.Hooks != nil {
		a.bundle.Hooks.AddOnChange(func() { fw.NotifyDemandChanged() })
	}
	if a.b8 != nil && a.b8.Bots != nil {
		a.b8.Bots.SetOnBotsChange(func() { fw.NotifyDemandChanged() })
	}
	if err := fw.Start(); err != nil {
		log.Printf("[hooks] filewatch start: %v", err)
		return
	}
	projs.OnChange(func(string) { fw.Resync() })
	a.addCleanup("filewatch", fw.Stop)
}
