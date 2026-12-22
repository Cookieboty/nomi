package extrt

import (
	"context"
	"fmt"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/clisession"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/extagents"
)

// runStreamJSON delegates to the shared clisession.RunOneShotStreamJSON implementation.
func (r *runtime) runStreamJSON(ctx context.Context, prompt string, emit func(string)) error {
	cwd := ""
	if r.f.cwd != nil {
		dir, err := r.f.cwd(r.convID)
		if err != nil {
			return err
		}
		cwd = dir
	}
	if cwd == "" {
		return fmt.Errorf("external stream-json agent requires a project working directory")
	}
	if r.f.checkCwd != nil {
		if reason := r.f.checkCwd(cwd); reason != "" {
			return fmt.Errorf("%s", reason)
		}
	}
	if r.f.launch == nil {
		return fmt.Errorf("launch builder unavailable")
	}
	spec, err := r.f.launch(r.f.driver.ID, prompt, cwd)
	if err != nil {
		return err
	}
	timeout := time.Duration(r.f.driver.TimeoutMs) * time.Millisecond
	if timeout <= 0 {
		timeout = time.Duration(extagents.DefaultTimeoutMs) * time.Millisecond
	}
	return clisession.RunOneShotStreamJSON(ctx, spec.Command, spec.Args, spec.Env, cwd, prompt, timeout, emit)
}
